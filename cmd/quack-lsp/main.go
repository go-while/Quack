// quack-lsp serves one Quack project over stdin/stdout. Only the most
// recently used language server stays warm, for at most five idle minutes.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func (p *project) languageFor(name string) (language, command string, args []string) {
	language, group := lspbridge.Language(name)
	switch group {
	case "go":
		return language, "gopls", nil
	case "rust":
		return language, "rust-analyzer", nil
	case "python":
		return language, "pyright-langserver", []string{"--stdio"}
	case "cpp":
		return language, "clangd", nil
	case "":
		return "", "", nil
	}
	// TypeScript 7 ships its own LSP server. Prefer the project's version
	// over a global bridge that expects the old tsserver.js API.
	if tsc := localTypeScript(p.root); tsc != "" {
		return language, "node", []string{tsc, "--lsp", "--stdio"}
	}
	if _, err := exec.LookPath("typescript-language-server"); err != nil {
		if _, err := exec.LookPath("tsc"); err == nil {
			return language, "tsc", []string{"--lsp", "--stdio"}
		}
	}
	return language, "typescript-language-server", []string{"--stdio"}
}

// Desktop launchers often see Go but omit the directory used by go install.
// Ask Go only on a PATH miss at server startup, including settings from go env -w.
func serverCommand(name string, args []string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	if name != "gopls" || !errors.Is(cmd.Err, exec.ErrNotFound) {
		return cmd
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	goEnv := exec.CommandContext(ctx, "go", "env", "-json", "GOBIN", "GOPATH")
	goEnv.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	configure(goEnv)
	data, err := goEnv.Output()
	var env struct{ GOBIN, GOPATH string }
	if err != nil || json.Unmarshal(data, &env) != nil {
		return cmd
	}
	bin := env.GOBIN
	if paths := filepath.SplitList(env.GOPATH); bin == "" && len(paths) > 0 {
		bin = filepath.Join(paths[0], "bin")
	}
	if filepath.IsAbs(bin) {
		if path, err := exec.LookPath(filepath.Join(bin, name)); err == nil {
			// Keep Args[0] stable for session reuse and protocol options.
			cmd.Path, cmd.Err = path, nil
		}
	}
	return cmd
}

func localTypeScript(root string) string {
	dir := filepath.Join(root, "node_modules", "typescript")
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	var pkg struct{ Name, Version string }
	if err != nil || json.Unmarshal(data, &pkg) != nil || pkg.Name != "typescript" {
		return ""
	}
	major, _, _ := strings.Cut(pkg.Version, ".")
	if v, err := strconv.Atoi(major); err != nil || v < 7 {
		return ""
	}
	// Use the package's launcher so it resolves the correct platform
	// binary on every OS, including Windows without a shell shim.
	launcher := filepath.Join(dir, "bin", "tsc")
	if info, err := os.Stat(launcher); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return launcher
}

type project struct {
	root   string
	active *server
	events *json.Encoder
	status lspbridge.ServerStatus
	whole  bool // the editor wants problems from the whole project
}

func (p *project) report(state, reason string) {
	p.status.State, p.status.Reason = state, reason
	if state == lspbridge.Idle || state == lspbridge.Failed {
		p.status.PID = 0
	}
	if p.events != nil {
		p.events.Encode(lspbridge.Reply{Server: &p.status})
	}
}

func (p *project) close() {
	if p.active != nil {
		p.active.close()
		p.active = nil
	}
}

func (p *project) failed(err error) error {
	reason := err.Error()
	if s := p.active; s != nil {
		p.close()
		if exit := s.cmd.ProcessState; exit != nil && exit.ExitCode() > 0 {
			reason += " · " + exit.String()
		}
		if p.status.State == lspbridge.Starting {
			// Wait has finished draining the child's stderr.
			if detail := strings.TrimSpace(string(s.stderr)); detail != "" {
				reason += " · " + detail
			}
		}
	}
	if len(reason) > 2048 {
		reason = reason[:2048] + "…"
	}
	p.report(lspbridge.Failed, reason)
	return err
}

func (p *project) query(ctx context.Context, q lspbridge.Request) (r lspbridge.Reply, err error) {
	if !filepath.IsLocal(q.Name) || len(q.Text) > lspbridge.MaxDocument || q.Offset < 0 || q.Offset > len(q.Text) || !utf8.ValidString(q.Text[:q.Offset]) {
		return r, errors.New("invalid draft or cursor")
	}
	switch q.Action {
	case lspbridge.Diagnostics, lspbridge.Hover, lspbridge.Definition, lspbridge.TypeDefinition, lspbridge.Implementation, lspbridge.References:
	case lspbridge.Rename:
		if strings.TrimSpace(q.NewName) == "" {
			return r, errors.New("empty symbol name")
		}
	default:
		return r, errors.New("unsupported action")
	}
	language, command, args := p.languageFor(q.Name)
	_, group := q.Server.Language(q.Name)
	if command == "" && group != "" {
		language, _ = q.Server.Language(q.Name)
		command, args = q.Server.Command[0], q.Server.Command[1:]
	} else {
		q.Server = nil // Quack's own servers go first
	}
	if command == "" {
		return r, errors.New("no language server configured for this file type")
	}
	starting := p.active == nil || p.active.cmd.Args[0] != command || !reflect.DeepEqual(p.active.config, q.Server)
	if starting {
		name := command
		if q.Server != nil {
			name = q.Server.Title
		} else if command == "node" {
			name = "tsc"
		}
		p.status = lspbridge.ServerStatus{Group: group, Name: name}
		p.close()
		folder := map[string]string{"uri": fileURI(p.root), "name": filepath.Base(p.root)}
		p.active, err = startServer(command, args, folder)
		if err == nil {
			p.active.config = q.Server
			cmd := p.active.cmd
			p.status.Path, p.status.Args, p.status.PID = cmd.Path, cmd.Args[1:], cmd.Process.Pid
		}
		p.report(lspbridge.Starting, "")
		if err != nil {
			if errors.Is(err, exec.ErrNotFound) {
				switch command {
				case "typescript-language-server":
					err = errors.New("install TypeScript 7 in the project or add typescript-language-server to PATH")
				case "gopls":
					err = errors.New("gopls was not found on PATH or in Go’s bin directory")
				default:
					err = fmt.Errorf("%s was not found on PATH", command)
				}
			}
			return r, p.failed(err)
		}
	}
	// A stalled server may block a write, even before we start waiting
	// for its response. A cancelled query discards this session.
	cmd := p.active.cmd
	stop := context.AfterFunc(ctx, func() { terminate(cmd) })
	defer stop()
	if p.whole && (starting || q.Action == lspbridge.Diagnostics) {
		if err = p.active.syncDisk(p.root, group); err != nil {
			return r, p.failed(err)
		}
	}
	if starting {
		if err = p.active.initialize(ctx); err != nil {
			if command == "tsc" {
				err = fmt.Errorf("install typescript-language-server or TypeScript 7+ · %w", err)
			}
			return r, p.failed(err)
		}
		p.report(lspbridge.Running, "")
	}
	uri := fileURI(filepath.Join(p.root, q.Name))
	if err = p.active.syncWorkspace(p.root, q); err != nil {
		return r, p.failed(err)
	}
	if q.Action == lspbridge.Diagnostics {
		p.active.diagnosticURI = uri
		p.active.diagnostics.focus(uri, q.Revision)
		t := &p.active.tokens
		if !q.Highlight || t.uri != uri {
			t.clear()
		}
		if q.Highlight {
			t.uri, t.revision, t.version = uri, q.Revision, p.active.drafts[uri].version
			r.TokenMode = t.provider.mode
		}
		return r, p.active.pullDiagnostics(ctx)
	}
	params := map[string]any{
		"textDocument": map[string]string{"uri": uri},
		"position":     endPosition(q.Text[:q.Offset]),
	}
	switch q.Action {
	case lspbridge.References:
		params["context"] = map[string]bool{"includeDeclaration": true}
	case lspbridge.Rename:
		params["newName"] = q.NewName
	}
	result, err := p.active.lookup(ctx, "textDocument/"+q.Action, params, starting && language == "rust" && q.Action != lspbridge.Rename)
	if err != nil {
		var rpcErr *responseError
		if errors.As(err, &rpcErr) {
			return r, err
		}
		return r, p.failed(err)
	}
	switch q.Action {
	case lspbridge.Hover:
		r.HoverContent, err = hover(result, language)
	case lspbridge.Rename:
		r.Edits, err = p.active.renameEdits(ctx, p.root, params, result)
	default:
		r.Definitions, err = definitions(p.root, result)
	}
	return r, err
}

func (p *project) serve(in io.Reader, out io.Writer, idle time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer p.close()
	requests := make(chan lspbridge.Request)
	// Keep watching stdin during a slow initialize or query. Closing the
	// editor or disabling LSP closes the pipe and cancels that work.
	go func() {
		defer cancel()
		dec := json.NewDecoder(in)
		for {
			var q lspbridge.Request
			if dec.Decode(&q) != nil {
				return
			}
			select {
			case requests <- q:
			case <-ctx.Done():
				return
			}
		}
	}()
	enc := json.NewEncoder(out)
	timer := time.NewTimer(idle)
	defer func() { timer.Stop() }()
	for {
		var changed, refresh, listed, colorRefresh, disconnected <-chan struct{}
		var colors <-chan tokenResult
		if p.active != nil {
			disconnected = p.active.disconnected
			changed, refresh = p.active.diagnostics.changed, p.active.diagnostics.refresh
			if p.whole {
				listed = p.active.diagnostics.project
			}
			colors, colorRefresh = p.active.tokens.result, p.active.tokens.refresh
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if p.active != nil {
				p.report(lspbridge.Idle, "")
			}
			return
		case <-disconnected:
			p.failed(errors.New("Language server disconnected unexpectedly"))
		case result := <-colors:
			t := &p.active.tokens
			t.stop()
			t.base = result.base
			if enc.Encode(lspbridge.Reply{Colors: &result.report}) != nil {
				return
			}
		case <-colorRefresh:
			t := &p.active.tokens
			if t.id != 0 && t.result == nil && enc.Encode(lspbridge.Reply{Colors: &lspbridge.TokenReport{ID: t.id, Refresh: true}}) != nil {
				return
			}
		case <-changed:
			if report := p.active.diagnostics.report(); report != nil && enc.Encode(lspbridge.Reply{Report: report}) != nil {
				return
			}
		case <-listed:
			if enc.Encode(lspbridge.Reply{Project: p.active.diagnostics.projectReport(p.root, p.status.Group)}) != nil {
				return
			}
		case <-refresh:
			// A server-initiated refresh must not extend the idle lifetime.
			timeout, stop := context.WithTimeout(ctx, 30*time.Second)
			cmd := p.active.cmd
			kill := context.AfterFunc(timeout, func() { terminate(cmd) })
			p.active.pullDiagnostics(timeout)
			kill()
			stop()
			p.active.pullOpen(ctx)
		case q := <-requests:
			timer.Stop()
			if q.Action == lspbridge.Semantic {
				// Acknowledge scheduling without holding the editor's request
				// lock while the server computes colors. Never start a server.
				ok := p.active != nil && p.active.startTokens(ctx, q)
				if enc.Encode(lspbridge.Reply{}) != nil {
					return
				}
				if !ok && q.View != nil && enc.Encode(lspbridge.Reply{Colors: &lspbridge.TokenReport{ID: q.View.ID}}) != nil {
					return
				}
				timer = time.NewTimer(idle)
				continue
			}
			if p.active != nil && p.active.tokens.result != nil {
				t := &p.active.tokens
				t.stop()
				if q.Action != lspbridge.Diagnostics && enc.Encode(lspbridge.Reply{Colors: &lspbridge.TokenReport{ID: t.id, Retry: true}}) != nil {
					return
				}
			}
			// Older editors expect exactly one reply per request.
			if q.WatchServer {
				p.events = enc
			}
			p.whole = p.whole || q.Project
			if p.active != nil && q.Action == lspbridge.Diagnostics {
				p.active.cancelPull()
			}
			r, err := p.query(ctx, q)
			if err != nil {
				r.Error = err.Error()
			}
			if enc.Encode(r) != nil {
				return
			}
			if err == nil && q.Action == lspbridge.Diagnostics {
				p.active.pullOpen(ctx)
			}
			timer = time.NewTimer(idle)
		}
	}
}

func main() {
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	p := project{root: root}
	p.serve(os.Stdin, os.Stdout, 5*time.Minute)
}

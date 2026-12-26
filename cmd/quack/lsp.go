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
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Only enabled LSP interactions allocate a client. The UI can cancel it
// without waiting for a pipe, a language server or a previous request.
type lspClient struct {
	ctx         context.Context
	stop        context.CancelFunc
	mu          sync.Mutex
	input       *json.Encoder
	replies     chan lspbridge.Reply
	reports     chan *lspbridge.DiagnosticReport
	project     problemInbox
	hover       hoverState // owned by the UI
	diagnostics diagnosticState
	colors      chan *lspbridge.TokenReport
	semantic    *semanticState
	tokenID     atomic.Uint64
	latest      atomic.Pointer[lspbridge.ServerStatus]
	status      *lspbridge.ServerStatus // last state consumed by the UI
}

func (a *app) stopLSP() {
	if a.lsp != nil {
		a.dismissHover()
		if a.lsp.semantic != nil {
			a.rows = nil
		}
		a.lsp.stop()
		a.lsp, a.extensions.serving = nil, nil
		a.releaseHoverFonts()
	}
}

func helperPath() (string, error) {
	name := "quack-lsp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		if path, err := exec.LookPath(filepath.Join(filepath.Dir(exe), name)); err == nil {
			return path, nil
		}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", errors.New("Install quack-lsp beside quack or on PATH")
	}
	return path, nil
}

func (c *lspClient) start(dir string) error {
	path, err := helperPath()
	if err != nil {
		return err
	}
	cmd := backgroundCommand(c.ctx, path)
	cmd.Dir = dir
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, writer, err := os.Pipe()
	if err != nil {
		in.Close()
		return err
	}
	cmd.Stdout = writer
	defer writer.Close()
	// EOF asks quack-lsp to shut down its server, including during startup.
	cmd.Cancel = in.Close
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		out.Close()
		return err
	}
	c.input = json.NewEncoder(in)
	c.replies = make(chan lspbridge.Reply, 1)
	go func() {
		c.receive(out)
		c.helperClosed()
		c.stop()
		cmd.Wait()
		out.Close()
	}()
	return nil
}

// Publications can arrive between requests, including while quack is idle.
// Never block a symbol reply on the UI consuming an older diagnostic set.
func (c *lspClient) receive(out io.Reader) {
	defer close(c.replies)
	dec := json.NewDecoder(out)
	for {
		var r lspbridge.Reply
		if dec.Decode(&r) != nil {
			return
		}
		if r.Server != nil {
			c.latest.Store(r.Server)
			continue
		}
		if r.Colors != nil {
			if r.Colors.ID != c.tokenID.Load() {
				continue
			}
			select {
			case prior := <-c.colors:
				if prior.ID == r.Colors.ID && r.Colors.Refresh && !prior.Refresh {
					r.Colors = prior
				}
			default:
			}
			c.colors <- r.Colors
			continue
		}
		if r.Project != nil {
			c.project.add(r.Project)
			continue
		}
		if r.Report != nil {
			select {
			case <-c.reports:
			default:
			}
			c.reports <- r.Report
			continue
		}
		select {
		case c.replies <- r:
		case <-c.ctx.Done():
			return
		}
	}
}

func (c *lspClient) request(ctx context.Context, dir string, q lspbridge.Request) (r lspbridge.Reply, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exchange(ctx, dir, q)
}

func (c *lspClient) exchange(ctx context.Context, dir string, q lspbridge.Request) (r lspbridge.Reply, err error) {
	if err := ctx.Err(); err != nil {
		return r, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, c.stop)
	defer func() {
		stop()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			c.helperError(q, err)
			c.stop()
		}
	}()
	if c.input == nil {
		if err = c.start(dir); err != nil {
			return
		}
	}
	q.WatchServer = true
	if err = c.input.Encode(q); err != nil {
		return
	}
	var ok bool
	select {
	case r, ok = <-c.replies:
		if !ok {
			err = io.EOF
		}
	case <-c.ctx.Done():
		err = c.ctx.Err()
	}
	return
}

var symbolActions = [...]editorAction{
	{command{"Go to Definition", "F12", 0, lspDefinition}, lspbridge.Definition, iconRight},
	{command{"Go to Type Definition", "F12", alt, lspTypeDefinition}, lspbridge.TypeDefinition, iconFile},
	{command{"Go to Implementation", "F12", ctrl, lspImplementation}, lspbridge.Implementation, iconBranch},
	{command{"Find References", "F12", shift, lspReferences}, lspbridge.References, iconSearch},
	{command{"Rename Symbol", "F2", ctrl, lspRename}, lspbridge.Rename, iconRename},
}

// Language servers can run code from the project, so the shared preference
// is not enough to start one. The answer is stored outside the project.
func (a *app) lspAvailable() bool {
	return a.lspSupported() && a.serverTrusted()
}

func (a *app) needsTrust() bool {
	return a.lspSupported() && !a.serverTrusted() && a.doc().root.len() <= lspbridge.MaxDocument
}

func (a *app) trustProject() {
	if a.remote == nil && !a.TrustLSP {
		a.TrustLSP = true
		a.checkpoint = time.Now()
	}
}

func (a *app) lspSupported() bool {
	if !a.prefs.EnableLSP || a.remote != nil || a.doc() == nil || a.doc().readOnly || a.doc().binary() {
		return false
	}
	lang, _ := a.language(a.activeName())
	return lang != ""
}

func (a *app) languageClient() *lspClient {
	if a.lsp == nil || a.lsp.ctx.Err() != nil {
		a.dismissHover()
		ctx, stop := context.WithCancel(context.Background())
		a.lsp = &lspClient{ctx: ctx, stop: stop, reports: make(chan *lspbridge.DiagnosticReport, 1), colors: make(chan *lspbridge.TokenReport, 1)}
	}
	return a.lsp
}

// These immutable snapshots are collected only when a request is made.
// Related unsaved tabs must agree with the positions used by the server.
type lspSnapshot struct {
	dir   string
	query lspbridge.Request
	roots map[string]*tree
	asked time.Time
}

func (a *app) lspSnapshot(action string, offset int, newName string) (lspSnapshot, error) {
	name := a.activeName()
	_, group := a.language(name)
	s := lspSnapshot{a.root, lspbridge.Request{Action: action, Name: name, Offset: offset, NewName: newName}, map[string]*tree{}, time.Now()}
	s.query.Server = a.serveWith(name)
	total := 0
	for _, t := range a.Tabs {
		if t.Name != name && !t.dirty() {
			if a.reportsOpen(t, group) {
				s.query.Open = append(s.query.Open, t.Name)
			}
			continue
		}
		if _, g := a.language(t.Name); g != group || t.Binary {
			continue
		}
		if t.doc == nil {
			// Only Rename needs every draft. Recovering edits of a file that
			// has changed can be slow, so leave that until the tab is opened.
			if action != lspbridge.Rename {
				info, err := a.stat(t.Name)
				if err != nil || t.Size > lspbridge.MaxDocument || info.Size() != t.Size || info.ModTime().UnixNano() != t.Stamp {
					continue
				}
			}
			if err := a.loadTab(t); err != nil {
				if action != lspbridge.Rename {
					continue
				}
				return s, err
			}
		}
		if t.doc.binary() {
			continue
		}
		if t.doc.root.len() > lspbridge.MaxDocument {
			if action != lspbridge.Rename && t.Name != name {
				continue
			}
			return s, errors.New("LSP supports drafts up to 8 MiB each")
		}
		total += t.doc.root.len()
		if total > 32<<20 {
			return s, errors.New("save some drafts before using LSP")
		}
		s.roots[t.Name] = t.doc.root
	}
	return s, nil
}

func (s lspSnapshot) run(ctx context.Context, c *lspClient) (lspbridge.Reply, error) {
	q := s.query
	q.Drafts = make(map[string]string)
	for name, root := range s.roots {
		if ctx.Err() != nil {
			return lspbridge.Reply{}, ctx.Err()
		}
		buf := make([]byte, root.len())
		if err := readWindow(root, 0, buf); err != nil || !utf8.Valid(buf) {
			return lspbridge.Reply{}, fmt.Errorf("could not read %s as UTF-8", name)
		}
		if name == q.Name {
			q.Text = string(buf)
		} else {
			q.Drafts[name] = string(buf)
		}
	}
	return c.request(ctx, s.dir, q)
}

func (a *app) askLSP(id commandID) {
	if d := a.doc(); d != nil {
		a.askLSPAt(id, d.main().Head)
	}
}

func (a *app) askLSPAt(id commandID, at int) {
	if !a.lspAvailable() {
		return
	}
	a.dismissHover()
	d := a.doc()
	if id == lspRename {
		span := symbolSpan(d.root, at, true)
		if span.empty() {
			a.message("Place the cursor on a symbol to rename")
			return
		}
		name := string(d.root.read(span.lo(), span.hi()))
		version := d.version
		a.askText("Rename symbol", name, func(next string) {
			next = strings.TrimSpace(next)
			if next == "" || strings.ContainsAny(next, "\n\r\x00") || next == name || a.doc() != d || d.version != version {
				return
			}
			a.queryLSP(lspbridge.Rename, span.lo(), next, nil)
		})
		return
	}
	for _, action := range symbolActions {
		if action.id == id {
			if at > 0 && (at == d.root.len() || d.root.kind(at) != 1) && d.root.kind(d.root.prev(at)) == 1 {
				at = d.root.prev(at)
			}
			a.queryLSP(action.method, at, "", nil)
			return
		}
	}
}

func (a *app) queryLSP(method string, at int, newName string, fallback func()) {
	s, err := a.lspSnapshot(method, at, newName)
	if err != nil {
		if fallback != nil {
			fallback()
		} else {
			a.message(err.Error())
		}
		return
	}
	c := a.languageClient()
	a.asyncScan(func(ctx context.Context) func() {
		r, err := s.run(ctx, c)
		return func() {
			if a.lsp != c {
				return
			}
			if fallback != nil {
				// A definition on the clicked declaration itself isn't a jump.
				r.Definitions = slices.DeleteFunc(r.Definitions, func(loc lspbridge.Location) bool {
					if loc.Name != s.query.Name {
						return !a.projectFile(loc.Name)
					}
					pos, ok := lspOffset(a.doc().root, lspbridge.Position{Line: loc.Line, Character: loc.Character})
					return !ok || pos == at
				})
				if err != nil || r.Error != "" || len(r.Definitions) == 0 {
					fallback()
					return
				}
			}
			switch {
			case err != nil:
				a.message("LSP · " + err.Error())
			case r.Error != "":
				a.message("LSP · " + r.Error)
			case method == lspbridge.Rename:
				a.reviewRename(s, r.Edits)
			default:
				a.lspLocations(method, r.Definitions)
			}
		}
	})
}

// Convert LSP UTF-16 columns to bytes without treating tabs as tab stops.
// Reject split surrogate pairs and positions past the end of the line.
func lspOffset(root *tree, p lspbridge.Position) (int, bool) {
	if p.Line < 0 || p.Line >= root.lines() || p.Character < 0 || p.Character > lspbridge.MaxDocument {
		return 0, false
	}
	at := root.start(p.Line)
	end := min(root.end(p.Line), at+3*p.Character)
	line := root.read(at, end)
	for p.Character > 0 && len(line) > 0 {
		r, n := utf8.DecodeRune(line)
		if r == utf8.RuneError && n == 1 {
			return 0, false
		}
		p.Character--
		if r > 0xffff {
			p.Character--
		}
		at += n
		line = line[n:]
	}
	return at, p.Character == 0
}

func (a *app) lspLocations(method string, defs []lspbridge.Location) {
	if len(defs) == 0 {
		a.message("No matching locations in this project")
		return
	}
	jump := func(i int) {
		loc := defs[i]
		from := a.location()
		if loc.Name != a.activeName() {
			if !a.projectFile(loc.Name) {
				a.message("Location is outside the project or missing")
				return
			}
			a.openMode(loc.Name, true)
		}
		d := a.doc()
		if d == nil || loc.Name != a.activeName() || d.binary() {
			return
		}
		p := lspbridge.Position{Line: loc.Line, Character: loc.Character}
		at, ok := lspOffset(d.root, p)
		if !ok && d.src != nil && d.src.ready != nil && p.Line >= d.root.lines()-1 {
			a.goTo(jumpTarget{line: p.Line + 1, column: 1, symbol: &p}, from)
			return
		}
		if !ok {
			a.message("Invalid symbol position")
			return
		}
		a.goTo(jumpTarget{at: at}, from)
	}
	if len(defs) == 1 && method != lspbridge.References {
		jump(0)
		return
	}
	names := make([]string, len(defs))
	for i, loc := range defs {
		names[i] = fmt.Sprintf("%s:%d:%d", loc.Name, loc.Line+1, loc.Character+1)
	}
	for _, action := range symbolActions {
		if action.method == method {
			a.choices(action.name, names, jump)
			return
		}
	}
}

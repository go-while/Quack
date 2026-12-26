package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Git and OpenSSH launch this short-lived copy of the editor through
// ASKPASS. Only the private socket path is inherited by the process.
func askpassMain(path string) int {
	if path == "-" || len(os.Args) != 2 {
		return 1
	}
	c, e := net.DialTimeout("unix", path, time.Second)
	if e != nil {
		return 1
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Minute))
	prompt := strings.ToLower(os.Args[1])
	kind := "Password or token"
	switch {
	case strings.Contains(prompt, "username"):
		kind = "Username"
	case strings.Contains(prompt, "passphrase"):
		kind = "Key passphrase"
	case strings.Contains(prompt, "verification code"):
		kind = "Verification code"
	case strings.Contains(prompt, "password"):
	default:
		return 1 // Never approve SSH host keys or arbitrary questions.
	}
	if _, e = io.WriteString(c, kind); e != nil {
		return 1
	}
	b, e := io.ReadAll(io.LimitReader(c, 65536))
	if e != nil || len(b) == 0 {
		return 1
	}
	fmt.Println(string(b))
	return 0
}

type authPrompt struct {
	ctx   context.Context
	hint  string
	reply chan string
}

func askSocket(ctx context.Context, title string, prompts chan<- authPrompt) (string, func(), error) {
	base := "/tmp"
	if runtime.GOOS == "windows" {
		base = os.TempDir()
	}
	dir, e := os.MkdirTemp(base, "quack-auth-")
	if e != nil {
		return "", nil, e
	}
	path := filepath.Join(dir, "ask")
	ln, e := net.Listen("unix", path)
	if e != nil {
		os.Remove(dir)
		return "", nil, e
	}
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		for {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			func() {
				defer c.Close()
				c.SetReadDeadline(time.Now().Add(2 * time.Second))
				var kind [32]byte
				n, e := c.Read(kind[:])
				if e != nil {
					return
				}
				p := authPrompt{ctx, title + " · " + string(kind[:n]), make(chan string, 1)}
				select {
				case prompts <- p:
				case <-ctx.Done():
					return
				}
				select {
				case value := <-p.reply:
					io.WriteString(c, value)
				case <-ctx.Done():
				}
			}()
		}
	}()
	return path, func() { cancel(); ln.Close(); os.RemoveAll(dir) }, nil
}

func (a *app) pollCredentials() {
	u := &a.syncUI
	if p := a.picker; p != nil && p.auth != nil {
		if p.auth.ctx.Err() != nil {
			a.finishCommands(false)
		}
		return
	}
	if a.picker != nil || a.dialog != "" || a.settings != nil {
		return
	}
	select {
	case p := <-u.prompts:
		if p.ctx.Err() != nil {
			return
		}
		a.showPicker(&commandPalette{focus: a.focus, hint: p.hint, title: choice(iconKey, p.hint, nil), auth: &p, submit: func(v string) { p.reply <- v }})
	default:
	}
}
func transferError(ctx context.Context, remote string, output []byte) error {
	if ctx.Err() != nil {
		return errors.New(remote + " · transfer interrupted · fetch to verify")
	}
	msg := strings.ToLower(string(output))
	// Remote messages can contain credentials and terminal escape sequences.
	reason := "connection failed · check address, network and credentials"
	switch {
	case strings.Contains(msg, "non-fast-forward") || strings.Contains(msg, "fetch first") || strings.Contains(msg, "stale info"):
		reason = "remote branch changed · Fetch and compare before pushing"
	case strings.Contains(msg, "(already exists)"):
		reason = "another tag with this name is already there"
	case strings.Contains(msg, "host key"):
		reason = "verify the SSH host key in a terminal"
	case strings.Contains(msg, "authentication") || strings.Contains(msg, "permission denied") || strings.Contains(msg, "username"):
		reason = "sign-in needed · check Git credentials or SSH agent"
	case strings.Contains(msg, "rejected") || strings.Contains(msg, "denied"):
		reason = "server rejected the update · check permissions and branch protection"
	}
	return errors.New(remote + " · " + reason)
}

// Parse just the numeric progress of known Git phases. Keep diagnostics
// bounded and never send arbitrary remote output to the window.
type transferLog struct {
	remote   string
	progress chan<- string
	tail     []byte
}

func (l *transferLog) Write(p []byte) (int, error) {
	l.tail = append(l.tail, p...)
	if len(l.tail) > 8192 {
		l.tail = l.tail[len(l.tail)-8192:]
	}
	if l.progress != nil {
		for _, phase := range []string{"Receiving objects", "Writing objects", "Resolving deltas", "Compressing objects", "Counting objects"} {
			pos := bytes.LastIndex(p, []byte(phase+":"))
			if pos < 0 {
				continue
			}
			number, _, ok := strings.Cut(string(p[pos+len(phase)+1:]), "%")
			if !ok {
				continue
			}
			n, e := strconv.Atoi(strings.TrimSpace(number))
			if e != nil || n < 0 || n > 100 {
				continue
			}
			select {
			case l.progress <- fmt.Sprintf("%d%% · %s · %s", n, phase, l.remote):
			default:
			}
			break
		}
	}
	return len(p), nil
}
func transfer(ctx context.Context, s syncSnapshot, remote string, prompts chan<- authPrompt, args ...string) (string, error) {
	return transferProgress(ctx, s, remote, prompts, nil, args...)
}
func transferProgress(ctx context.Context, s syncSnapshot, remote string, prompts chan<- authPrompt, progress chan<- string, args ...string) (string, error) {
	if remote == "" || strings.HasPrefix(remote, "-") {
		return "", errors.New("Select a remote")
	}
	target := []string{"remote", "get-url", "--all", "--", remote}
	if args[0] == "push" || args[0] == "ls-remote" {
		target = []string{"remote", "get-url", "--push", "--all", "--", remote}
	}
	address, e := gitRun(ctx, s.Root, "", target...)
	if e != nil || strings.Contains(address, "\n") {
		return "", errors.New("Select a single remote URL")
	}
	if e = checkRemoteURL(address); e != nil {
		return "", e
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := gitCommand(ctx, s.Root, append([]string{"-c", "protocol.ext.allow=never"}, args...)...)
	exe, e := os.Executable()
	if e != nil {
		return "", e
	}
	path := "-"
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if prompts != nil {
		host := remote
		if u, err := url.Parse(address); err == nil && u.Hostname() != "" {
			host += " · " + u.Hostname()
		} else if h, _, ok := strings.Cut(address, ":"); ok {
			_, h2, ok := strings.Cut(h, "@")
			if ok {
				host += " · " + h2
			}
		}
		var closeFn func()
		path, closeFn, e = askSocket(ctx, host, prompts)
		if e != nil {
			return "", e
		}
		defer closeFn()
	} else {
		env = append(env, "GCM_INTERACTIVE=never", "GIT_ASKPASS_REQUIRE=never")
	}
	cmd.Env = append(env, "QUACK_GIT_ASKPASS="+path, "GIT_ASKPASS="+exe, "SSH_ASKPASS="+exe, "SSH_ASKPASS_REQUIRE=force")
	// A stalled connection must not hold up Cancel or closing the window.
	cancelGitChildren(cmd)
	cmd.WaitDelay = time.Second
	log := &transferLog{remote: remote, progress: progress}
	cmd.Stderr = log
	out, e := cmd.Output()
	if e != nil {
		return "", transferError(ctx, remote, log.tail)
	}
	return string(out), nil
}

// A refused transfer must leave the running job's prompts and progress connected.
func (a *app) syncTransfer(s syncSnapshot, label string, prompts chan authPrompt, progress chan string, work func(context.Context) error, finish func(error)) {
	if a.syncChange(s, label, false, work, finish) {
		a.syncUI.prompts, a.syncUI.progress = prompts, progress
	}
}

func (a *app) fetchSync(s syncSnapshot, names []string, background bool, done func()) {
	u := &a.syncUI
	if len(names) == 0 {
		a.manageRemotes(s)
		return
	}
	var prompts chan authPrompt
	if !background {
		prompts = make(chan authPrompt, 1)
	}
	interval := time.Duration(clamp(a.prefs.FetchMinutes, 1, 120)) * time.Minute
	progress := make(chan string, 1)
	success := []string{}
	var failures []error
	a.syncTransfer(s, "Fetching "+strings.Join(names, ", "), prompts, progress, func(ctx context.Context) error {
		for _, r := range names {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if background {
				dir, err := syncHome(s.Common)
				if err != nil {
					return err
				}
				path := filepath.Join(dir, "fetch-"+sessionID(r))
				if st, e := os.Stat(path); e == nil && time.Since(st.ModTime()) < interval {
					continue
				}
			}
			_, err := transferProgress(ctx, s, r, prompts, progress, "fetch", "--progress", "--no-recurse-submodules", "--", r)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			success = append(success, r)
			if dir, e := syncHome(s.Common); e == nil {
				os.WriteFile(filepath.Join(dir, "fetch-"+sessionID(r)), nil, 0600)
			}
		}
		return errors.Join(failures...)
	}, func(err error) {
		u.auto = time.Now().Add(interval)
		if u.fetched == nil {
			u.fetched = map[string]time.Time{}
		}
		for _, r := range success {
			u.fetched[r] = time.Now()
		}
		if err != nil {
			if background {
				u.paused = true
			}
			if !background && len(names) > 1 && len(failures) > 0 {
				items := []menuAction{closeChoice()}
				for _, name := range success {
					items = append(items, choice(iconCheck, "Fetched "+name, nil))
				}
				for _, failure := range failures {
					items = append(items, choice(iconWarning, failure.Error(), nil).risky())
				}
				a.syncMenu(choice(iconDownload, "Fetch results", nil), items...)
			} else {
				a.notify(iconWarning, err.Error())
			}
			return
		}
		u.paused = false
		if !background {
			a.notify(iconCheck, "Fetched "+strings.Join(success, ", "))
		}
		if done != nil {
			done()
		}
	})
}
func (a *app) autoFetch(now time.Time) bool {
	u := &a.syncUI
	if !a.prefs.AutoFetch || u.paused || a.remote != nil || a.git.branch == "" {
		return false
	}
	if u.auto.IsZero() {
		u.auto = now.Add(time.Duration(clamp(a.prefs.FetchMinutes, 1, 120)) * time.Minute)
	}
	return a.focused && a.settings == nil && a.picker == nil && a.dialog == "" && !now.Before(u.auto)
}

func (a *app) fetchMenu(s syncSnapshot) {
	var items []menuAction
	for _, r := range s.Remotes {
		r := r
		v := choice(iconRemote, "Fetch "+r, func() { a.fetchSync(s, []string{r}, false, nil) })
		if last := a.syncUI.fetched[r]; !last.IsZero() {
			v.note = "just now"
			if age := historyAge(int64(time.Since(last).Seconds())); age != "now" {
				v.note = age + " ago"
			}
		}
		items = append(items, v)
	}
	all := choice(iconDownload, "Fetch All", func() { a.fetchSync(s, s.Remotes, false, nil) })
	a.syncMenu(choice(iconDownload, "Fetch", nil), append(items, all)...)
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// Git, links and the questions that the host asks before it signs in or sends
// a change. Runs in the reader, like handle.
func (c *extensionClient) handleService(m extbridge.Message) func(*app) {
	refuse := func(err error) func(*app) {
		c.reply(m.ID, nil, err)
		return nil
	}
	var q struct {
		extbridge.WriteRequest
		Title  string
		URL    string
		Remote string
		Ref    string
		Branch string
	}
	if len(m.Data) > 0 {
		if err := json.Unmarshal(m.Data, &q); err != nil {
			return refuse(extbridge.Errorf(extbridge.InvalidArgument, err.Error()))
		}
	}
	switch m.Method {
	case "git.status":
		return func(a *app) {
			root := a.root
			c.background(m.ID, func() (any, error) {
				ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
				defer cancel()
				return extensionGitStatus(ctx, root)
			})
		}
	case "ui.openExternal":
		u, err := url.Parse(q.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return refuse(extbridge.Errorf(extbridge.InvalidArgument, "Only https links can be opened"))
		}
		return func(a *app) {
			if r := c.running(a, m, q.Run); r != nil {
				now := time.Now()
				if now.Before(r.linkAt) { // a loop must not fill the desktop with windows
					c.reply(m.ID, nil, extbridge.Errorf(extbridge.Busy, "Open one link at a time"))
					return
				}
				r.linkAt = now.Add(extensionLinks)
				a.openExternal(u.String())
				c.reply(m.ID, nil, nil)
			}
		}
	case "git.checkout":
		if !strings.HasPrefix(q.Ref, "refs/") || strings.ContainsAny(q.Ref, ":*+ \n") || q.Branch == "" || strings.HasPrefix(q.Branch, "-") || strings.HasPrefix(q.Remote, "-") {
			return refuse(extbridge.Errorf(extbridge.InvalidArgument, "Pass a remote, a full ref such as refs/pull/1/head, and a branch name"))
		}
		return func(a *app) {
			if r := c.running(a, m, q.Run); r != nil {
				c.snapshotFor(a, r, m.ID, func(a *app, s syncSnapshot) { c.checkoutFor(a, r, m.ID, s, q.Remote, q.Ref, q.Branch) })
			}
		}
	case "git.reviewPush":
		return func(a *app) {
			r := c.running(a, m, q.Run)
			if r == nil {
				return
			}
			c.snapshotFor(a, r, m.ID, func(a *app, s syncSnapshot) {
				if s.Branch == "" || s.Operation != "" || a.gitBusy() {
					c.reply(m.ID, nil, extbridge.Errorf(extbridge.Busy, "Finish the current Git or file operation first"))
					return
				}
				c.reply(m.ID, nil, nil)
				a.pushCurrent(s)
			})
		}
	case extbridge.Secret:
		title := extensionText(q.Title, 100)
		return func(a *app) {
			if r := c.running(a, m, q.Run); r != nil {
				a.secretFor(c, r, m.ID, title)
			}
		}
	default:
		w := q.WriteRequest
		w.Name, w.Server, w.Summary = extensionText(w.Name, 100), extensionText(w.Server, 255), extensionText(w.Summary, 200)
		w.Method, w.Path = extensionText(w.Method, 10), extensionText(w.Path, 300)
		w.Fields = w.Fields[:min(len(w.Fields), 21)]
		for i, s := range w.Fields {
			w.Fields[i] = extensionText(s, 300)
		}
		return func(a *app) {
			if r := c.running(a, m, w.Run); r != nil {
				a.confirmFor(c, r, m.ID, w)
			}
		}
	}
}

// What the host shows is the request itself. Only the summary comes from the
// extension, so it is marked as such.
func (a *app) confirmFor(c *extensionClient, r *extensionRun, ask uint64, w extbridge.WriteRequest) {
	list := []menuAction{
		choice(iconClose, "Cancel", func() { c.answer(a, r, false) }),
		choice(iconUpload, "Send as "+w.Name, func() { c.answer(a, r, true) }),
	}
	info := func(heading, text string) {
		list = append(list, section(heading, choice(iconRight, text, func() { c.answer(a, r, false) }))...)
	}
	info("Request", w.Method+" "+w.Server+w.Path)
	for _, s := range w.Fields {
		info("Request", s)
	}
	if w.Summary != "" { // below what is certain
		info(r.ext.Name+" says", w.Summary)
	}
	a.askMenu(choice(iconWarning, "Send to "+w.Server+" as "+w.Name+"?", nil), list...)
	r.ask, r.picker = ask, a.picker
	a.picker.cancel = func() { c.answer(a, r, false) }
}

func (a *app) secretFor(c *extensionClient, r *extensionRun, ask uint64, title string) {
	p := &authPrompt{ctx: c.ctx, hint: title, reply: make(chan string, 1)}
	a.showPicker(&commandPalette{focus: a.focus, hint: title, title: choice(iconKey, title, nil), auth: p,
		submit: func(s string) { c.answer(a, r, s) }, cancel: func() { c.answer(a, r, nil) }})
	r.ask, r.picker = ask, a.picker
}

func (a *app) gitBusy() bool {
	u := &a.syncUI
	return u.busy != nil || u.peer != nil || u.recovery || a.gitJob != nil || a.saving != nil || a.moving != nil || a.copying != nil || a.trashing()
}

// The window's own snapshot is only up to date while it shows Git controls.
func (c *extensionClient) snapshotFor(a *app, r *extensionRun, id uint64, then func(*app, syncSnapshot)) {
	root := a.root
	select {
	case c.work <- struct{}{}:
	default:
		c.reply(id, nil, extbridge.Errorf(extbridge.Busy, "Too many calls are running"))
		return
	}
	go func() {
		defer func() { <-c.work }()
		ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
		defer cancel()
		s, err := syncRead(ctx, root, syncSnapshot{})
		if err != nil {
			c.reply(id, nil, extbridge.Errorf(extbridge.NotFound, "Git status is unavailable"))
			return
		}
		c.post(func(a *app) {
			if r.origin != a.extensionOrigin() || !a.undisturbed() {
				c.reply(id, nil, extbridge.Errorf(extbridge.UserMoved, "The user went on to something else"))
				return
			}
			then(a, s)
		})
	}()
}

// Fetch into a local branch, then switch like the branch menu does. That asks
// about drafts and refuses to lose changes.
func (c *extensionClient) checkoutFor(a *app, r *extensionRun, id uint64, s syncSnapshot, remote, ref, branch string) {
	u := &a.syncUI
	fail := func(code, text string) { c.reply(id, nil, extbridge.Errorf(code, text)) }
	if a.git.branch == "" {
		fail(extbridge.NotFound, "Git status is unavailable")
		return
	}
	if s.Operation != "" || a.gitBusy() {
		fail(extbridge.Busy, "Finish the current Git or file operation first")
		return
	}
	prompts := make(chan authPrompt, 1)
	u.prompts, u.progress = prompts, make(chan string, 1)
	progress, tip := u.progress, ""
	a.syncChange(s, "Fetching "+branch, false, func(ctx context.Context) (err error) {
		tip, err = fetchBranch(ctx, s, remote, ref, branch, prompts, progress)
		return err
	}, func(err error) {
		if err != nil {
			c.reply(id, nil, err)
			return
		}
		if r.origin != a.extensionOrigin() || !a.undisturbed() {
			fail(extbridge.UserMoved, "The user went on to something else")
			return
		}
		a.requestCheckout(checkoutRequest{head: a.git.head, branch: a.git.branch, id: tip, ref: historyRef{name: branch}})
		r.origin = a.extensionOrigin()
		c.reply(id, nil, nil)
	})
}

// Never moves a branch away from commits that only it has.
func fetchBranch(ctx context.Context, s syncSnapshot, remote, ref, branch string, prompts chan<- authPrompt, progress chan<- string) (string, error) {
	run := func(args ...string) (string, error) { return gitRun(ctx, s.Root, "", args...) }
	if _, err := run("check-ref-format", "refs/heads/"+branch); err != nil {
		return "", errors.New("Invalid branch name")
	}
	if branch == s.Branch {
		return "", errors.New("You are already on " + branch + ". Switch to another branch to update it")
	}
	if _, err := transferProgress(ctx, s, remote, prompts, progress, "fetch", "--progress", "--no-recurse-submodules", "--no-tags", "--", remote, ref); err != nil {
		return "", err
	}
	tip, err := run("rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", err
	}
	args := []string{"branch", "--no-track", "--", branch, tip}
	if old := s.Refs["refs/heads/"+branch]; old == tip {
		return tip, nil
	} else if old != "" {
		if _, err := run("merge-base", "--is-ancestor", old, tip); err != nil {
			return "", errors.New("Your branch " + branch + " has other commits. Rename or delete it, then try again")
		}
		args = []string{"branch", "--force", "--no-track", "--", branch, tip} // refuses if a worktree uses it
	}
	_, err = run(args...)
	return tip, err
}

func extensionGitStatus(ctx context.Context, root string) (*extbridge.GitStatus, error) {
	s, err := syncRead(ctx, root, syncSnapshot{})
	if err != nil {
		return nil, extbridge.Errorf(extbridge.NotFound, "This project has no Git repository")
	}
	out := &extbridge.GitStatus{Branch: s.Branch, Head: s.Head, Remotes: []extbridge.GitRemote{}}
	if s.Head != "" {
		out.Subject, _ = gitRun(ctx, root, "", "log", "-1", "--format=%s", "--no-show-signature", s.Head, "--")
	}
	if s.Push.ID != "" && s.Branch != "" {
		out.Pushed = &extbridge.GitPush{Remote: s.Push.Remote, Branch: s.Push.Branch, UpToDate: s.Push.ID == s.Head}
	}
	for _, name := range s.Remotes {
		for _, rec := range strings.Split(s.URLs, "\x00") {
			key, address, _ := strings.Cut(rec, "\n")
			if key == "remote."+name+".url" {
				if server, path := remoteAddress(address); server != "" {
					out.Remotes = append(out.Remotes, extbridge.GitRemote{Name: name, Server: server, Path: path})
				}
				break
			}
		}
	}
	return out, nil
}

// The server and path of a remote, without a user or password.
func remoteAddress(address string) (server, path string) {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		server, path = u.Hostname(), u.Path
		if u.Scheme == "https" && u.Port() != "" && u.Port() != "443" {
			server += ":" + u.Port()
		}
	} else if host, rest, ok := strings.Cut(address, ":"); ok && !strings.ContainsAny(host, `/\`) && len(host) > 1 {
		server, path = host[strings.LastIndexByte(host, '@')+1:], rest
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if path == "" {
		return "", ""
	}
	return strings.ToLower(server), path
}

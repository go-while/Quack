package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// A project whose remote has a pull request that no branch of it holds.
func pullFixture(t *testing.T) (a *app, c *extensionClient, git func(...string), push func(text string)) {
	t.Helper()
	root, git := syncFixture(t)
	a = manifestApp(t, viewExtension)
	a.closeProjectTabs(t)
	a.root = root
	prepareStatusPainter(a)
	a.strong = a.small
	a.git.gitStatus = readGitStatus(context.Background(), root, gitStatus{})
	a.allowTestExtension()
	t.Cleanup(a.git.stop)
	push = func(text string) {
		t.Helper()
		git("switch", "-q", "--detach")
		must(t, os.WriteFile(filepath.Join(root, "pull.txt"), []byte(text), 0o644))
		git("add", "pull.txt")
		git("commit", "-qm", "Pull "+text)
		git("push", "-q", "origin", "HEAD:refs/pull/7/head")
		git("switch", "-q", "-")
	}
	return a, connectExtension(a), git, push
}

func (a *app) closeProjectTabs(t *testing.T) {
	for _, v := range a.Tabs {
		if v.doc != nil {
			v.doc.close()
		}
	}
	a.Tabs, a.Active = nil, 0
}

var pull7 = extbridge.GitCheckout{Run: 1, Remote: "origin", Ref: "refs/pull/7/head", Branch: "pr/7"}

func pullCheckout(t *testing.T, a *app, c *extensionClient) string {
	t.Helper()
	a.git.gitStatus = readGitStatus(context.Background(), a.root, gitStatus{})
	a.focus = "tree"
	a.extensions.runs[1].origin = a.extensionOrigin()
	sendQuack(c, "git.checkout", pull7)
	waitExtensions(t, a, "the fetch", func() bool { return a.syncUI.busy != nil || len(c.out) > 0 })
	waitSync(t, a)
	if r := quackReply(t, a, c); r.Error != nil {
		return r.Error.Message
	}
	return ""
}

func TestExtensionCheckout(t *testing.T) {
	a, c, git, push := pullFixture(t)
	branch := func() string {
		t.Helper()
		waitGitAction(t, a)
		s, err := gitRun(context.Background(), a.root, "", "branch", "--show-current")
		must(t, err)
		return s
	}
	head := func(ref string) string {
		s, _ := gitRun(context.Background(), a.root, "", "rev-parse", "--verify", "-q", ref)
		return s
	}
	main := branch()
	push("one")
	if problem := pullCheckout(t, a, c); problem != "" || branch() != "pr/7" {
		t.Fatal(problem, branch(), a.notice)
	}
	if problem := pullCheckout(t, a, c); !strings.Contains(problem, "already on pr/7") {
		t.Fatal(problem)
	}

	// New commits move the branch forward, and it stays free of an upstream.
	first := head("pr/7")
	git("switch", "-q", main)
	git("switch", "-q", "-c", "next", "pr/7")
	push("two")
	git("switch", "-q", main)
	if problem := pullCheckout(t, a, c); problem != "" || branch() != "pr/7" || head("pr/7") == first || head("pr/7@{upstream}") != "" {
		t.Fatal(problem, branch(), a.notice)
	}

	// It never drops commits that only the branch has.
	git("commit", "-q", "--allow-empty", "-m", "Mine")
	mine := head("pr/7")
	git("switch", "-q", main)
	if problem := pullCheckout(t, a, c); !strings.Contains(problem, "has other commits") || branch() != main || head("pr/7") != mine {
		t.Fatal(problem, branch())
	}
	pull := pull7
	for _, bad := range []extbridge.GitCheckout{{Remote: "-x", Ref: pull.Ref, Branch: "x"}, {Remote: "origin", Ref: "main", Branch: "x"}, {Remote: "origin", Ref: "refs/a:refs/heads/b", Branch: "x"}, {Remote: "origin", Ref: "+refs/a", Branch: "x"}, {Remote: "origin", Ref: pull.Ref, Branch: "-x"}} {
		bad.Run = 1
		if m := askQuack(t, a, c, "git.checkout", bad); m.Error == nil || m.Error.Code != extbridge.InvalidArgument {
			t.Fatalf("%+v %+v", bad, m.Error)
		}
	}
}

func TestExtensionCheckoutKeepsDrafts(t *testing.T) {
	a, c, _, push := pullFixture(t)
	push("one")
	a.git.gitStatus = readGitStatus(context.Background(), a.root, gitStatus{})
	a.open("a")
	a.doc().typeText("draft ", true)
	a.editDone()
	before := a.doc().root
	if problem := pullCheckout(t, a, c); problem != "" || a.dialog != "switch" || a.gitJob != nil {
		t.Fatal(problem, a.dialog, a.notice)
	}
	press(a, "Escape", 0)
	if a.dialog != "" || a.checkout != nil || a.doc().root != before || !a.hasDrafts() || a.git.branch == "pr/7" {
		t.Fatal("the draft is gone")
	}
}

func TestExtensionCheckoutWhenUserMoved(t *testing.T) {
	a, c, _, push := pullFixture(t)
	push("one")
	a.git.gitStatus = readGitStatus(context.Background(), a.root, gitStatus{})
	a.extensions.runs[1].origin = a.extensionOrigin()
	sendQuack(c, "git.checkout", pull7)
	waitExtensions(t, a, "the fetch", func() bool { return a.syncUI.busy != nil })
	a.open("a") // while it fetches
	waitSync(t, a)
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.UserMoved || a.gitJob != nil {
		t.Fatalf("%+v", m)
	}
}

func TestExtensionReviewPush(t *testing.T) {
	a, c, git, _ := pullFixture(t)
	git("commit", "-q", "--allow-empty", "-m", "Mine")
	review := func() string {
		t.Helper()
		a.focus = "tree"
		a.extensions.runs[1].origin = a.extensionOrigin()
		if m := askQuack(t, a, c, "git.reviewPush", map[string]int{"run": 1}); m.Error != nil {
			t.Fatal(m.Error)
		}
		waitSync(t, a)
		if a.picker == nil {
			t.Fatal("no review", a.notice)
		}
		title := a.picker.title.label
		a.finishCommands(false)
		return title
	}
	if title := review(); !strings.Contains(title, "→") {
		t.Fatal(title)
	}
	git("switch", "-q", "-c", "new")
	if title := review(); !strings.HasPrefix(title, "Publish") {
		t.Fatal(title)
	}
}

func TestExtensionGitStatus(t *testing.T) {
	a, c, git, _ := pullFixture(t)
	git("remote", "add", "hub", "https://ada:secret@github.com/duck/pond.git")
	git("remote", "add", "ssh", "git@github.com:duck/lake.git")
	m := askQuack(t, a, c, "git.status", nil)
	var s extbridge.GitStatus
	must(t, json.Unmarshal(m.Data, &s))
	want := []extbridge.GitRemote{{Name: "hub", Server: "github.com", Path: "duck/pond"}, {Name: "ssh", Server: "github.com", Path: "duck/lake"}}
	if s.Subject != "root" || len(s.Head) != 40 || s.Pushed == nil || !s.Pushed.UpToDate || !slices.Equal(s.Remotes, want) || strings.Contains(string(m.Data), "secret") {
		t.Fatalf("%s", m.Data)
	}
	for address, want := range map[string]string{
		"ssh://git@git.example.org:2222/a/b.git": "git.example.org a/b", "https://git.example.org:8443/a/b/": "git.example.org:8443 a/b", "work:a/b/c.git": "work a/b/c",
		"/srv/git/x.git": " ", `C:\git\x`: " ", "../x": " ", "https://GitHub.com": " ",
	} {
		if server, path := remoteAddress(address); server+" "+path != want {
			t.Errorf("%s: %q %q", address, server, path)
		}
	}
	a.root = t.TempDir()
	if m := askQuack(t, a, c, "git.status", nil); m.Error == nil || m.Error.Code != extbridge.NotFound {
		t.Fatalf("%+v", m)
	}
}

func TestExtensionConfirmation(t *testing.T) {
	a := extensionApp(t)
	prepareStatusPainter(a)
	a.strong = a.small
	c := connectExtension(a)
	q := extbridge.WriteRequest{Run: 1, Name: "ada", Server: "api.example.com", Method: "POST", Path: "/items", Summary: "Add\nit", Fields: []string{"title: Nest"}}
	ask := func() {
		t.Helper()
		a.extensions.runs[1].origin = a.extensionOrigin()
		sendQuack(c, extbridge.Confirm, q)
		waitExtensions(t, a, "the question", func() bool { return a.picker != nil })
	}
	ask()
	names := strings.Join(menuNames(a), "|")
	if a.picker.title.label != "Send to api.example.com as ada?" || names != "Cancel|Send as ada||POST api.example.com/items|title: Nest||Add it" || a.picker.selected != 0 {
		t.Fatalf("%q %q %d", a.picker.title.label, names, a.picker.selected)
	}
	press(a, "Return", 0) // from the prompt before must not send anything
	if m := quackReply(t, a, c); string(m.Data) != "false" {
		t.Fatalf("%s", m.Data)
	}
	ask()
	press(a, "Escape", 0)
	if m := quackReply(t, a, c); string(m.Data) != "false" {
		t.Fatalf("%s", m.Data)
	}
	ask()
	pickMenu(t, a, "Send as ada")
	if m := quackReply(t, a, c); string(m.Data) != "true" {
		t.Fatalf("%s", m.Data)
	}

	// Nothing asks after the command, or once the user went on.
	a.open("b.txt")
	if m := askQuack(t, a, c, extbridge.Confirm, q); m.Error == nil || m.Error.Code != extbridge.UserMoved || a.picker != nil {
		t.Fatalf("%+v", m)
	}
	for _, link := range []string{"http://example.com", "file:///etc/passwd", "https://a:b@example.com", "javascript:x"} {
		if m := askQuack(t, a, c, "ui.openExternal", map[string]any{"run": 1, "url": link}); m.Error == nil || m.Error.Code != extbridge.InvalidArgument {
			t.Fatalf("%s %+v", link, m)
		}
	}
}

func TestExtensionSecret(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	cancelled := false
	a.syncUI.cancel = func() { cancelled = true } // of a fetch in the background
	ask := func() {
		t.Helper()
		a.extensions.runs[1].origin = a.extensionOrigin()
		sendQuack(c, extbridge.Secret, map[string]any{"run": 1, "title": "Token for example.com"})
		waitExtensions(t, a, "the question", func() bool { return a.picker != nil })
		if a.picker.auth == nil {
			t.Fatal("the token would be visible")
		}
	}
	ask()
	a.typed("abc")
	press(a, "Return", 0)
	if m := quackReply(t, a, c); string(m.Data) != `"abc"` {
		t.Fatalf("%s", m.Data)
	}
	ask()
	press(a, "Escape", 0)
	if m := quackReply(t, a, c); string(m.Data) != "null" && m.Data != nil || cancelled {
		t.Fatalf("%s %v", m.Data, cancelled)
	}
}

func TestExtensionFocusRefresh(t *testing.T) {
	a, c := openTestView(t)
	v := a.extensions.view
	answerQuack(t, a, c, extbridge.ListItems, testItems)
	later := time.Now().Add(2 * viewFocus)
	calls := func(now time.Time) int {
		a.focusView(now)
		a.pollView(now)
		n := len(c.out)
		for range n {
			<-c.out
		}
		return n
	}
	if calls(later) != 0 {
		t.Fatal("refreshed a view that doesn't want it")
	}
	view := v.ext.Views[v.id]
	view.RefreshOnFocus = true
	v.ext.Views[v.id] = view
	if calls(time.Now()) != 0 {
		t.Fatal("refreshed too soon")
	}
	a.gitView = &gitView{}
	if calls(later) != 0 {
		t.Fatal("refreshed a covered view")
	}
	a.gitView = nil
	if calls(later) != 1 {
		t.Fatal("did not refresh")
	}
	a.stopExtensions()
	a.focusView(later)
	if a.extensions.client != nil {
		t.Fatal("started the host")
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func replaceHelper(t *testing.T, old, new string) {
	t.Helper()
	if strings.Count(sshHelper, old) != 1 {
		t.Fatal("helper changed")
	}
	patchHelper(t, "")
	sshHelper = strings.Replace(sshHelper, old, new, 1)
}

// A project with an expanded folder and nothing but the main loop's tick to
// refresh it.
func liveFixture(t *testing.T) (root string, a *app, until func(string, func() bool)) {
	root, raw := sshFixture(t)
	must(t, os.Mkdir(filepath.Join(root, "src"), 0700))
	must(t, os.WriteFile(filepath.Join(root, "src/a.txt"), []byte("a\n"), 0600))
	a = scrollApp()
	a.prefs.Minimap = false
	a.session, a.w, a.h = sshOpen(t, raw), 900, 500
	a.Expanded["src"] = true
	return root, a, func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no "+what, a.notice, a.entries)
			}
			a.tick()
		}
	}
}

func (a *app) listed(name string) bool {
	return slices.ContainsFunc(a.entries, func(e entry) bool { return e.name == filepath.FromSlash(name) })
}

func TestSSHLiveRefresh(t *testing.T) {
	for _, mode := range []string{"inotify", "polling"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "polling" {
				replaceHelper(t, "poll = 2 ", "poll = 0.5 ")
				patchHelper(t, "import ctypes\nctypes.CDLL = None\n")
			} else if runtime.GOOS != "linux" {
				t.Skip("needs inotify")
			} else {
				replaceHelper(t, "poll = 2 ", "poll = 3600 ")
			}
			root, a, until := liveFixture(t)
			write := func(name, text string) {
				t.Helper()
				must(t, os.WriteFile(filepath.Join(root, name), []byte(text), 0600))
			}
			// A refresh that causes the next one would never settle.
			settle := func() {
				t.Helper()
				last := time.Now()
				until("end of refreshes", func() bool {
					if a.refreshing != nil || a.remote.watch.changed.Load() {
						last = time.Now()
					}
					return time.Since(last) > 1500*time.Millisecond
				})
			}
			text := strings.Repeat("line\n", 100)
			write("open.txt", text)
			write("big.log", strings.Repeat("x", liveReload+1))
			a.open("big.log")
			a.keepPreview()
			log := a.doc()
			a.open("open.txt")
			a.keepPreview()
			a.remote.startWatch()
			settle()

			a.doc().set(point(153))
			a.doc().row = 30
			write("open.txt", text+"theirs\n")
			until("new text", func() bool { return contents(a.doc().root) == text+"theirs\n" })
			if d := a.doc(); d.main() != point(153) || d.row != 30 {
				t.Fatal("moved the cursor", d.main(), d.row)
			}
			write("src/new.txt", "")
			until("new file", func() bool { return a.listed("src/new.txt") })

			// Nothing touches unsaved edits, and one notice is enough.
			a.typed("mine ")
			mine := contents(a.doc().root)
			write("open.txt", "theirs\n")
			until("notice", func() bool { return strings.HasPrefix(a.notice, "open.txt changed on the server") })
			a.notice = ""
			write("open.txt", "theirs again\n")
			write("more.txt", "")
			until("second file", func() bool { return a.listed("more.txt") })
			settle()
			if contents(a.doc().root) != mine || len(a.doc().conflict) != 0 || a.notice != "" {
				t.Fatal("disturbed unsaved edits", a.notice)
			}

			// A large file waits for the user.
			write("big.log", strings.Repeat("x", liveReload+2))
			until("notice", func() bool { return strings.HasPrefix(a.notice, "big.log changed on the server") })
			if a.Tabs[0].doc != log {
				t.Fatal("downloaded a large file")
			}

			a.open("src/a.txt")
			a.typed("mine ")
			if !a.saveFiles(false) {
				t.Fatal(a.notice)
			}
			until("save", func() bool { return a.saving == nil })
			settle()
			if a.activeName() != filepath.FromSlash("src/a.txt") || contents(a.doc().root) != "mine a\n" || a.current().dirty() {
				t.Fatal("lost a save", a.notice)
			}
			must(t, os.Remove(filepath.Join(root, "src/a.txt")))
			until("deletion", func() bool { return a.current().missing && !a.listed("src/a.txt") })
		})
	}
}

func TestSSHWatchReconnects(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "break")
	must(t, os.WriteFile(gate, nil, 0600))
	t.Setenv("QUACK_TEST_GATE", gate)
	replaceHelper(t, "def watch(q):\n", `def watch(q):
    if os.path.exists(os.environ["QUACK_TEST_GATE"]):
        os.remove(os.environ["QUACK_TEST_GATE"])
        os._exit(1)
`)
	old := watchRetry
	watchRetry = 10 * time.Millisecond
	t.Cleanup(func() { watchRetry = old })
	root, a, until := liveFixture(t)
	a.remote.startWatch()
	until("lost connection", func() bool {
		_, err := os.Stat(gate)
		return os.IsNotExist(err)
	})
	must(t, os.WriteFile(filepath.Join(root, "src/new.txt"), nil, 0600))
	until("new file", func() bool { return a.listed("src/new.txt") })
	if a.notice != "" {
		t.Fatal(a.notice)
	}
}

func TestSSHWatchEndsWithClient(t *testing.T) {
	root, raw := sshFixture(t)
	must(t, os.Mkdir(filepath.Join(root, "src"), 0700))
	r, err := parseSSH(raw)
	must(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := r.connect(ctx, false)
	must(t, err)
	// Both requests arrive together. The second one counts.
	var both bytes.Buffer
	for _, folders := range [][]string{nil, {"src"}} {
		must(t, json.NewEncoder(&both).Encode(sshRequest{Op: "watch", Root: root, Expanded: folders}))
	}
	_, err = c.in.Write(both.Bytes())
	must(t, err)
	if !c.watched() {
		t.Fatal("did not start")
	}
	must(t, os.WriteFile(filepath.Join(root, "src/new.txt"), nil, 0600))
	if !c.watched() {
		t.Fatal("missed the second request")
	}
	// Idle again, the helper must still notice that the client is gone.
	time.Sleep(time.Second)
	must(t, c.in.Close())
	begin := time.Now()
	must(t, c.cmd.Wait())
	if time.Since(begin) > 10*time.Second {
		t.Fatal("the helper stayed behind")
	}
}

func TestFollowLines(t *testing.T) {
	for _, c := range []struct{ old, new string }{ // the caret is at |
		{"a\n|b\n", "a\nb2\nb1\n|b\n"},
		{"\ta\n|\tb\n", "\ta\n\tnew\n|\tb\n"},       // looks like the added line
		{"x\ngone\n\ta|a\n", "x\n\ta|a\n"},          // lines above removed
		{"x\ngo|ne\ny\n", "x\n|y\n"},                // its line removed
		{"a\n1\n\n}|\n2\nb\n", "+a\n1\n\n}|\n2+\n"}, // between two changes
		{"a\nmid|dle\nb\n", "A\nnew\nmid|dle\nB\n"},
		{"a\nb|\n", "a\nb|\nc\n"},
		{"é|\n", "è|\n"},
		{"|", "new\n|"},
		{"a|b", "|"},
		{"start\nvalue\nval|ue\nfinish\n", "START\nvalue\nval|ue\nFINISH\n"}, // no line occurs once
		{"a(b, c|)\n", "a(bb, c|)\n"},
		{"a\n|", "a\nb|"},
	} {
		at := strings.Index(c.old, "|")
		old, now := strings.Replace(c.old, "|", "", 1), strings.Replace(c.new, "|", "", 1)
		if got := followLines(tiny(old), tiny(now))(at); got != strings.Index(c.new, "|") {
			t.Errorf("%q → %q: %d", c.old, c.new, got)
		}
	}
}

// The window waits for this, so many carets must not each compare the text.
func TestFollowManyCarets(t *testing.T) {
	const n = liveReload / 2
	for _, c := range []struct{ first, text, last string }{
		{"first\nanchor\n", strings.Repeat("xxx\n", n/3), "last\n"},
		{"first", strings.Repeat("x,", n), "last\n"},
		{"first\n", strings.Repeat("\n", 2*n), "last\n"},
	} {
		old, now := tiny(c.first+c.text+c.last), tiny("new "+c.first+c.text+c.last+"new\n")
		began := time.Now()
		follow := followLines(old, now)
		for i := 0; i < len(c.text); i += 32 {
			if at := len(c.first) + i; follow(at) != at+4 {
				t.Fatalf("%.12q: %d → %d", c.first+c.text, at, follow(at))
			}
		}
		took := time.Since(began)
		t.Logf("%.12q: %v", c.first+c.text, took)
		if took > 3*time.Second {
			t.Error("froze the window")
		}
	}
}

// Refresh as after a report, without depending on when it arrives.
func (a *app) refreshNow(until func(string, func() bool)) {
	a.startRefresh(true)
	until("refresh", func() bool { return a.refreshing == nil })
}

func TestSSHLiveReloadKeepsPlace(t *testing.T) {
	root, a, until := liveFixture(t)
	file := filepath.Join(root, "open.txt")
	lines := make([]string, 400)
	for i := range lines {
		lines[i] = "line " + strconv.Itoa(i) + "\n"
	}
	must(t, os.WriteFile(file, []byte(strings.Join(lines, "")), 0600))
	a.open("open.txt")
	d := a.doc()
	d.carets = nil
	for i := 50; i < 350; i++ {
		d.carets = append(d.carets, point(d.root.start(i)+2))
	}
	d.carets = append(d.carets, cursor{d.root.start(360), d.root.end(360)}, cursor{d.root.start(370), d.root.end(372)})
	d.row = 40.5
	a.prefs.KeyboardMode = vimMode
	a.syncKeyboard()
	a.keys.vim.mode = insert

	// Someone adds lines at the top and changes two places further down.
	lines[0] = "new\nnew\nnew\n" + lines[0]
	lines[371], lines[399] = "theirs\n", "last\n"
	must(t, os.WriteFile(file, []byte(strings.Join(lines, "")), 0600))
	a.drag = "input" // unlike "select", does not scroll here
	a.startRefresh(true)
	until("answer", func() bool { return len(a.refreshing.done) > 0 })
	a.tick()
	if a.doc() != d || a.refreshing == nil {
		t.Fatal("reloaded during a drag")
	}
	a.drag = ""
	until("refresh", func() bool { return a.refreshing == nil })
	if a.doc() == d || a.doc().row != 43.5 {
		t.Fatal("wrong view", a.doc().row)
	}

	a.typed("X")
	for i := 50; i < 350; i++ {
		lines[i] = "liXne " + strconv.Itoa(i) + "\n"
	}
	lines[360] = "X\n"
	lines[372] = "line 372X\n" // the selection held a line that changed
	if got := contents(a.doc().root); got != strings.Join(lines, "") {
		t.Fatalf("typed in the wrong place: %q", got)
	}
}

// A larger file is read page by page, and its line numbers are not complete
// right after loading.
func TestSSHLiveReloadLargerFiles(t *testing.T) {
	root, a, until := liveFixture(t)
	file := filepath.Join(root, "open.txt")
	for _, n := range []int{8000, 60000} { // 86 KB and 689 KB
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString("line " + strconv.Itoa(i) + "\n")
		}
		text, at := b.String(), n-1000
		must(t, os.WriteFile(file, []byte(text), 0600))
		if a.doc() == nil {
			a.open("open.txt")
		} else {
			a.refreshNow(until)
		}
		d := a.doc()
		if d.root.len() != len(text) || len(text) > liveReload {
			t.Fatal("wrong size", d.root.len())
		}
		d.set(point(strings.Index(text, "line "+strconv.Itoa(at)+"\n") + 2))
		d.row = position(at - 10)
		for added := 1; added <= 2; added++ {
			now := strings.Repeat("new\n", added) + text
			must(t, os.WriteFile(file, []byte(now), 0600))
			a.refreshNow(until)
			d := a.doc()
			want := strings.Index(now, "line "+strconv.Itoa(at)+"\n") + 2
			if d.main() != point(want) || d.row != position(at-10+added) {
				t.Fatal("wrong place", n, added, d.main(), want, d.row)
			}
		}
	}
}

func TestSSHLiveNotice(t *testing.T) {
	root, a, until := liveFixture(t)
	names := []string{"a.txt", "b.txt", "c.txt"}
	write := func(text string) {
		for _, name := range names {
			must(t, os.WriteFile(filepath.Join(root, name), []byte(text+name), 0600))
		}
	}
	write("text of ")
	for _, name := range names {
		a.open(name)
		a.typed("mine ")
	}
	write("new text of ")
	a.refreshNow(until)
	if a.notice != "a.txt and 2 more changed on the server · Ctrl+R to reload and recover edits" {
		t.Fatal(a.notice)
	}
}

func TestSSHLiveFailures(t *testing.T) {
	read, list := filepath.Join(t.TempDir(), "read"), filepath.Join(t.TempDir(), "list")
	t.Setenv("QUACK_TEST_READ", read)
	t.Setenv("QUACK_TEST_LIST", list)
	replaceHelper(t, "def handle(q):\n    op = q[\"Op\"]\n", `def handle(q):
    op = q["Op"]
    if os.path.exists(os.environ.get("QUACK_TEST_" + op.upper(), "")):
        raise OSError("broken " + op)
`)
	old := watchRetry
	watchRetry = 10 * time.Millisecond
	t.Cleanup(func() { watchRetry = old })
	root, a, until := liveFixture(t)
	file := filepath.Join(root, "open.txt")
	must(t, os.WriteFile(file, []byte("old"), 0600))
	a.open("open.txt")

	// A file that cannot be fetched is at least announced.
	must(t, os.WriteFile(read, nil, 0600))
	must(t, os.WriteFile(file, []byte("new text"), 0600))
	a.refreshNow(until)
	if a.notice != "open.txt changed on the server · Ctrl+R to reload" || contents(a.doc().root) != "old" {
		t.Fatal(a.notice, contents(a.doc().root))
	}
	a.notice = ""

	// Nothing else changes after a refresh that failed.
	a.remote.startWatch()
	until("first refresh", func() bool { return a.listed("open.txt") && a.refreshing == nil && !a.remote.watch.changed.Load() })
	must(t, os.WriteFile(list, nil, 0600))
	must(t, os.WriteFile(filepath.Join(root, "src/new.txt"), nil, 0600))
	until("failure", func() bool { return a.remote.watch.delay > watchRetry })
	must(t, os.Remove(list))
	until("new file", func() bool { return a.listed("src/new.txt") })
	if a.notice != "" {
		t.Fatal(a.notice)
	}
}

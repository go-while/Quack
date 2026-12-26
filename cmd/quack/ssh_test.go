package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSSHURLs(t *testing.T) {
	for _, raw := range []string{"ssh:dev@host:/work/dir/", "ssh://dev@host/work/dir", "ssh:dev@host/work/./dir"} {
		r, err := parseSSH(raw)
		must(t, err)
		if r.url != "ssh://dev@host/work/dir" || r.root != "/work/dir" || r.title != "dir · SSH · dev@host" {
			t.Fatal(r)
		}
	}
	r, err := parseSSH("ssh://[::1]:2200/space%20and%20%23")
	must(t, err)
	if r.root != "/space and #" || !strings.HasSuffix(strings.Join(r.args, " "), "-p 2200 -- ::1") ||
		r.fileURL("x?#") != "ssh://[::1]:2200/space%20and%20%23/x%3F%23" {
		t.Fatal(r)
	}
	for _, raw := range []string{
		"ssh:", "ssh:///tmp", "ssh://host", "ssh://host:0/tmp", "ssh://host:65536/tmp",
		"ssh://-oProxyCommand=x/tmp", "ssh://-user@host/tmp", "ssh://a;cmd@host/tmp",
		"ssh://dev:secret@host/tmp", "ssh://host/tmp?secret", "ssh://host/tmp#secret",
		"ssh://host/a%00b", "ssh://host/a%0Ab", "ssh://host/%FF", "ssh://host:bad/tmp",
	} {
		if _, err := parseSSH(raw); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(raw, err)
		}
	}
}

// Run the embedded helper against a real filesystem. The shim only replaces
// SSH transport, and executes the same remote shell command as OpenSSH.
func sshFixture(t *testing.T) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX host for the remote end")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("needs python3 for the remote end")
	}
	bin := t.TempDir()
	shim := "#!/bin/sh\nfor last; do :; done\nexec /bin/sh -c \"$last\"\n"
	must(t, os.WriteFile(filepath.Join(bin, "ssh"), []byte(shim), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "project ' $HOME #1")
	must(t, os.Mkdir(root, 0700))
	return root, (&url.URL{Scheme: "ssh", Host: "test.invalid", Path: root}).String()
}

func sshOpen(t *testing.T, raw string) *session {
	t.Helper()
	s, _, err := openProject(raw)
	must(t, err)
	t.Cleanup(func() {
		if s.lock != nil {
			s.close()
		}
	})
	return s
}

func TestSSHProject(t *testing.T) {
	root, raw := sshFixture(t)
	alpha := filepath.Join(root, "alpha.go")
	must(t, os.WriteFile(alpha, []byte("package main\n"), 0700))
	must(t, os.Mkdir(filepath.Join(root, "src"), 0700))
	must(t, os.WriteFile(filepath.Join(root, "src/b.txt"), []byte("π needle needle\n"), 0600))
	must(t, os.Symlink(root, filepath.Join(root, "link")))
	s := sshOpen(t, raw)
	a := &app{session: s}
	a.rebuild()
	if len(a.entries) != 2 || a.entries[0] != (entry{name: "src", dir: true}) || a.entries[1].name != "alpha.go" {
		t.Fatal(a.entries)
	}
	s.Expanded["src"] = true
	a.rebuild()
	if len(a.entries) != 3 || a.entries[1] != (entry{name: "src/b.txt", depth: 1}) {
		t.Fatal(a.entries)
	}
	for _, path := range []string{"link/alpha.go", "../alpha.go", "/alpha.go", ".git/config"} {
		if d, err := s.remote.load(path, false); err == nil {
			d.close()
			t.Fatal("opened unsafe path", path)
		}
	}
	s.Tabs = []*tab{{Name: "alpha.go"}, {Name: "src/b.txt"}}
	for _, tab := range s.Tabs {
		must(t, s.loadTab(tab))
	}
	d := s.doc()
	if !d.indent.Tabs || d.path != "alpha.go" || contents(d.root) != "package main\n" {
		t.Fatal(d.indent, d.path)
	}
	d.typeText("// saved\n", false)
	if !a.saveFiles(false) || !a.finishSave(true) || d.dirty() {
		t.Fatal(a.notice)
	}
	st, err := os.Stat(alpha)
	must(t, err)
	if st.Mode().Perm() != 0700 {
		t.Fatal(st.Mode())
	}
	d.set(point(0))
	d.typeText("// needle\n", false)
	out := make(chan result)
	go searchProject(context.Background(), raw, "needle", map[string]*tree{"alpha.go": d.root}, out, s.remote)
	var hits []result
	for v := range out {
		hits = append(hits, v)
	}
	if len(hits) != 3 || hits[0].path != "alpha.go" || hits[1].path != "src/b.txt" || hits[1].pos != 3 || hits[1].previewAt != 3 || hits[2].previewAt != 10 {
		t.Fatal(hits)
	}
	out = make(chan result)
	go quickSearch(context.Background(), raw, "sbt", out, s.remote)
	if v := <-out; v.path != "src/b.txt" {
		t.Fatal(v)
	}
	for range out {
		t.Error("extra result")
	}
	must(t, os.Remove(filepath.Join(root, "src/b.txt")))
	a.checkDisk()
	if !s.Tabs[1].missing || s.doc() != d {
		t.Fatal("tab refresh")
	}
	must(t, s.persist())
	s.close()
	s.lock = nil
	s = sshOpen(t, strings.Replace(raw, "ssh://test.invalid", "ssh:test.invalid:", 1)+"/")
	must(t, s.loadTab(s.current()))
	d = s.doc()
	if contents(d.root) != "// needle\n// saved\npackage main\n" || !d.dirty() {
		t.Fatal("missing draft", contents(d.root), d.dirty())
	}
	body, err := os.ReadFile(alpha)
	must(t, err)
	if string(body) != "// saved\npackage main\n" {
		t.Fatal("draft written without Save")
	}
	must(t, os.WriteFile(alpha, []byte("external\n"), 0600))
	if err := d.save(); err == nil || !strings.Contains(err.Error(), "changed") || !d.dirty() {
		t.Fatal("stale revision", err)
	}
	body, err = os.ReadFile(alpha)
	must(t, err)
	if string(body) != "external\n" {
		t.Fatal("external edit overwritten")
	}
}

func TestSSHCreateRenameAndBinary(t *testing.T) {
	root, raw := sshFixture(t)
	s := sshOpen(t, raw)
	for _, q := range []sshRequest{{Op: "newFolder", Name: "src"}, {Op: "newFile", Name: "src/empty"}} {
		_, err := s.remote.call(q, nil, nil)
		must(t, err)
		if _, err = s.remote.call(q, nil, nil); err == nil {
			t.Fatal("overwrote", q.Name)
		}
	}
	data := bytes.Repeat([]byte{0, '\n', 0xff, '{', '}'}, 90000)
	name := "src/data"
	must(t, os.WriteFile(filepath.Join(root, name), data, 0600))
	s.Tabs = []*tab{{Name: name}}
	must(t, s.loadTab(s.current()))
	d := s.doc()
	if !d.binary() || contents(d.root) != string(data) {
		t.Fatal("binary transfer")
	}
	if runtime.GOOS == "linux" {
		if err := s.rename(name, "empty"); err == nil {
			t.Fatal("rename replaced destination")
		}
		must(t, s.rename(name, "other"))
		must(t, s.rename("src", "dir"))
		name = "dir/other"
	}
	d.apply([]change{{0, 1, "X"}}, false)
	must(t, d.save())
	data[0] = 'X'
	got, err := os.ReadFile(filepath.Join(root, name))
	must(t, err)
	if !bytes.Equal(data, got) || d.dirty() {
		t.Fatal("binary save")
	}
	if _, err = s.stat("absent"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestSSHInterruptedSave(t *testing.T) {
	root, raw := sshFixture(t)
	file := filepath.Join(root, "safe")
	must(t, os.WriteFile(file, []byte("original"), 0600))
	s := sshOpen(t, raw)
	st, err := s.stat("safe")
	must(t, err)
	// Send only part of the promised payload, then disconnect.
	c := s.remote.conn
	q := sshRequest{Op: "save", Root: root, Name: "safe", Rev: st.(*sshFile).rev, Size: 100}
	must(t, json.NewEncoder(c.in).Encode(q))
	v, err := c.reply()
	must(t, err)
	must(t, v.problem())
	_, err = c.in.Write([]byte("partial"))
	must(t, err)
	c.close()
	s.remote.conn = nil
	entries, err := os.ReadDir(root)
	must(t, err)
	if len(entries) != 1 {
		t.Fatal("abandoned temporary file", entries)
	}
	d, err := s.remote.load("safe", false)
	must(t, err)
	defer d.close()
	if contents(d.root) != "original" {
		t.Fatal("interrupted upload replaced file")
	}
}

func TestSSHUnreadableFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read every folder")
	}
	root, raw := sshFixture(t)
	private := filepath.Join(root, "private")
	must(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0600))
	must(t, os.Mkdir(private, 0))
	t.Cleanup(func() { os.Chmod(private, 0700) })
	s := sshOpen(t, raw)
	a := &app{session: s}
	a.rebuild()
	a.openEntry(0)
	if !a.Expanded["private"] || len(a.entries) != 2 {
		t.Fatal(a.Expanded, a.entries)
	}
	must(t, a.persist())
	s.close()
	s.lock = nil
	if s = sshOpen(t, raw); !s.Expanded["private"] {
		t.Fatal("expanded folder was not restored")
	}
}

// Run Python code before the remote helper to imitate another system.
func patchHelper(t *testing.T, code string) {
	old := sshHelper
	sshHelper = code + old
	t.Cleanup(func() { sshHelper = old })
}

func TestSSHSaveWithoutAttributes(t *testing.T) {
	root, raw := sshFixture(t)
	patchHelper(t, "import errno, os\ndef listxattr(*_): raise OSError(errno.ENOTSUP, 'xattr')\nos.listxattr = listxattr\n")
	path := filepath.Join(root, "file")
	must(t, os.WriteFile(path, []byte("hello"), 0640))
	d, err := sshOpen(t, raw).remote.load("file", false)
	must(t, err)
	defer d.close()
	d.typeText("1", false)
	must(t, d.save())
	got, err := os.ReadFile(path)
	must(t, err)
	info, err := os.Stat(path)
	must(t, err)
	if string(got) != "1hello" || info.Mode().Perm() != 0640 {
		t.Fatalf("%q %v", got, info.Mode())
	}
}

// After a full disk, the helper must not read the rest of the upload as requests.
func TestSSHSaveFullDisk(t *testing.T) {
	root, raw := sshFixture(t)
	// Some filesystems, such as ZFS, ask for a buffer of this size.
	patchHelper(t, "import os, resource\nfdopen = os.fdopen\nos.fdopen = lambda fd, mode: fdopen(fd, mode, 1 << 17)\nresource.setrlimit(resource.RLIMIT_FSIZE, (1000000, 1000000))\n")
	path := filepath.Join(root, "file")
	// The write fails in the fifth chunk of 256 KiB. The request follows it
	// closely, since a helper that reads on would block on its many replies.
	text := strings.Repeat(strings.Repeat("x", 99)+"\n", 13110) + `{"Op":"newFolder","Root":".","Name":"made"}` + "\n"
	must(t, os.WriteFile(path, []byte(text), 0600))
	s := sshOpen(t, raw)
	d, err := s.remote.load("file", false)
	must(t, err)
	defer d.close()
	d.typeText("1", false)
	if d.save() == nil {
		t.Fatal("saved without space")
	}
	if s.remote.saves.conn != nil {
		t.Fatal("helper still reads the upload")
	}
	got, err := os.ReadFile(path)
	must(t, err)
	files, err := os.ReadDir(root)
	must(t, err)
	if string(got) != text || len(files) != 1 {
		t.Fatal("changed the project", len(got), files)
	}
}

func TestSSHWindowDuringSave(t *testing.T) {
	root, raw := sshFixture(t)
	gate := filepath.Join(t.TempDir(), "finish")
	t.Setenv("QUACK_TEST_GATE", gate)
	// Hold every save just before it is flushed.
	patchHelper(t, "import os, time\ndef fsync(fd):\n    while not os.path.exists(os.environ['QUACK_TEST_GATE']): time.sleep(0.01)\nos.fsync = fsync\n")
	for _, name := range []string{"saved.txt", "other.txt"} {
		must(t, os.WriteFile(filepath.Join(root, name), []byte("old\n"), 0600))
	}
	a := scrollApp()
	a.session = sshOpen(t, raw)
	a.rebuild()
	a.open("saved.txt")
	a.keepPreview()
	d := a.doc()
	d.typeText("new ", false)
	if !a.saveFiles(false) {
		t.Fatal("no save started")
	}
	finish := func() { must(t, os.WriteFile(gate, nil, 0600)) }
	defer finish()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if files, err := os.ReadDir(root); err == nil && len(files) == 3 {
			break
		}
		if time.Now().After(end) {
			finish()
			t.Fatal("upload did not start")
		}
	}
	used := make(chan struct{})
	go func() {
		defer close(used)
		a.checkDisk()
		a.rebuild()
		a.open("other.txt")
	}()
	select {
	case <-used:
	case <-time.After(10 * time.Second):
		finish()
		<-used
		a.finishSave(true)
		t.Fatal("window waited for the save")
	}
	if a.saving == nil || a.activeName() != "other.txt" || contents(a.doc().root) != "old\n" {
		t.Fatal("could not open a file during the save", a.activeName(), a.notice)
	}
	if len(a.entries) != 2 {
		t.Fatal("listed the temporary file", a.entries)
	}
	finish()
	if !a.finishSave(true) || d.dirty() {
		t.Fatal(a.notice)
	}
	got, err := os.ReadFile(filepath.Join(root, "saved.txt"))
	must(t, err)
	if string(got) != "new old\n" {
		t.Fatalf("%q", got)
	}
}

func TestSSHSaveAfterLostConnection(t *testing.T) {
	root, raw := sshFixture(t)
	path := filepath.Join(root, "file")
	must(t, os.WriteFile(path, []byte("old"), 0600))
	s := sshOpen(t, raw)
	d, err := s.remote.load("file", false)
	must(t, err)
	defer d.close()
	d.typeText("1", false)
	must(t, d.save())
	must(t, s.remote.saves.conn.in.Close())
	d.typeText("2", false)
	must(t, d.save())
	got, err := os.ReadFile(path)
	must(t, err)
	if string(got) != "12old" {
		t.Fatalf("%q", got)
	}
}

func TestSSHBoundedErrors(t *testing.T) {
	c := &sshConn{}
	data := bytes.Repeat([]byte("connection failed\n"), 4096)
	for i := 0; i < 10; i++ {
		n, err := c.stderr.Write(data)
		must(t, err)
		if n != len(data) || len(c.stderr) > 4096 {
			t.Fatal("stderr should be drained with bounded storage", n, len(c.stderr))
		}
	}
	if !errors.Is(c.failure(errSSHTooMuch), errSSHTooMuch) {
		t.Fatal("lost the reason for closing the connection")
	}
	if !strings.HasPrefix(c.failure(errors.New("EOF")).Error(), "SSH: connection failed") {
		t.Fatal("lost SSH diagnostic")
	}
}

// A hostile server can ignore the request and never stop answering.
func TestSSHEndlessSearch(t *testing.T) {
	old := sshSearchTotal
	sshSearchTotal = 1 << 20
	t.Cleanup(func() { sshSearchTotal = old })
	for name, chunk := range map[string]string{
		"line":    `b"x" * 4096`,
		"skipped": `b'{"Name":"../x"}\n' * 256`,
		"drafts":  `b'{"Name":"draft"}\n' * 256`,
	} {
		t.Run(name, func(t *testing.T) {
			_, raw := sshFixture(t)
			patchHelper(t, "import sys\nwhile True: sys.stdout.buffer.write("+chunk+")\n")
			r, err := parseSSH(raw)
			must(t, err)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			out := make(chan result, 8)
			go searchProject(ctx, raw, "needle", map[string]*tree{"draft": tiny("")}, out, r)
			var got []result
			for v := range out {
				got = append(got, v)
			}
			if len(got) != 1 || !strings.Contains(got[0].problem, "too much data") {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestSSHSearchRegexpError(t *testing.T) {
	_, raw := sshFixture(t)
	r := sshOpen(t, raw).remote
	// Go accepts duplicate group names, but Python rejects them.
	opts := matchOptions{Regexp: true}
	p, err := compilePattern(`(?P<dup>a)(?P<dup>b)`, opts)
	must(t, err)
	v, err := r.call(sshRequest{Op: "search", Query: p.python(), Options: &opts}, nil, nil)
	if err == nil || v.Error == "" {
		t.Fatal("expected a search error in the helper reply", v, err)
	}
}

// The longest path the server can open still fits when JSON escapes it.
func TestSSHSearchLongPath(t *testing.T) {
	root, raw := sshFixture(t)
	name := strings.Repeat(strings.Repeat("é", 120)+"/", 14) + "file"
	must(t, os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0700))
	must(t, os.WriteFile(filepath.Join(root, name), []byte("needle"+strings.Repeat("\xff", 200)), 0600))
	r, err := parseSSH(raw)
	must(t, err)
	var got []string
	must(t, r.search(context.Background(), "needle", func(v sshReply) bool {
		got = append(got, v.Name)
		return true
	}))
	if len(got) != 1 || got[0] != name {
		t.Fatalf("%q", got)
	}
}

func TestSSHEndlessReply(t *testing.T) {
	_, raw := sshFixture(t)
	patchHelper(t, "import sys\nwhile True: sys.stdout.buffer.write(b'x' * 65536)\n")
	r, err := parseSSH(raw)
	must(t, err)
	t.Cleanup(r.close)
	if _, err = r.list(nil); !errors.Is(err, errSSHTooMuch) {
		t.Fatal(err)
	}
	if r.conn != nil {
		t.Fatal("kept a connection with an unread reply")
	}
}

func waitForDownload(t *testing.T, a *app) {
	t.Helper()
	if !a.downloading() || a.dialog != "" {
		t.Fatal("download did not start", a.dialog, a.notice)
	}
	deadline := time.Now().Add(10 * time.Second)
	for a.downloading() {
		if time.Now().After(deadline) {
			t.Fatal("download timed out")
		}
		time.Sleep(time.Millisecond)
		a.pollDownloads()
	}
}

func largeFixture(t *testing.T) (string, *app) {
	t.Helper()
	root, raw := sshFixture(t)
	t.Setenv("TMPDIR", t.TempDir())
	old := askDownloadSize
	askDownloadSize = 8
	t.Cleanup(func() { askDownloadSize = old })
	must(t, os.WriteFile(filepath.Join(root, "big"), []byte("0123456789"), 0600))
	must(t, os.WriteFile(filepath.Join(root, "small"), []byte("12345678"), 0600))
	a := scrollApp()
	a.session, a.w, a.h = sshOpen(t, raw), 900, 500
	return filepath.Join(root, "big"), a
}

func wantDownloadDialog(t *testing.T, a *app, size int64) {
	t.Helper()
	if a.downloading() || a.dialog != "download" || a.download == nil || a.download.size != size || a.closeFocus != closeCancel {
		t.Fatal("expected a confirmation", a.dialog, a.download, a.notice)
	}
}

func TestSSHLargeDownload(t *testing.T) {
	path, a := largeFixture(t)
	a.open("small")
	if a.dialog != "" || a.doc() == nil {
		t.Fatal("asked about a small file", a.notice)
	}
	conn := a.remote.conn
	a.open("big")
	wantDownloadDialog(t, a, 10)
	a.key(event{key: "Escape"})
	if a.dialog != "" || a.activeName() != "small" || len(a.Tabs) != 1 {
		t.Fatal("cancel opened the file")
	}
	a.open("big")
	wantDownloadDialog(t, a, 10)
	a.key(event{key: "Tab"})
	a.key(event{key: "Return"})
	if a.activeName() != "big" || a.doc() != nil {
		t.Fatal("expected a tab waiting for its contents")
	}
	waitForDownload(t, a)
	if contents(a.doc().root) != "0123456789" || a.current().problem != "" {
		t.Fatal("download failed", a.current().problem)
	}
	if a.remote.conn != conn {
		t.Fatal("asking dropped the connection")
	}

	// A little growth is fine. A much larger file asks again, but only after
	// an explicit refresh, and keeps the open contents and draft until then.
	a.typed("\r") // the text event of the Return key that closed the dialog
	a.typed("draft ")
	if contents(a.doc().root) != "draft 0123456789" {
		t.Fatal("could not type", contents(a.doc().root))
	}
	must(t, os.WriteFile(path, []byte("0123456789abc"), 0600))
	a.checkDisk()
	if a.doc() == nil {
		t.Fatal("closed the old version while downloading")
	}
	waitForDownload(t, a)
	if d := a.doc(); contents(d.root) != "draft 0123456789abc" || len(d.conflict) != 0 {
		t.Fatalf("lost the draft: %q %+v", contents(d.root), d.conflict)
	}
	must(t, os.WriteFile(path, bytes.Repeat([]byte("x"), 30), 0600))
	a.checkDisk()
	if a.dialog != "" || a.downloading() || a.doc() == nil {
		t.Fatal("focus should not ask or download")
	}
	a.key(event{ctrl: true, key: "R"})
	wantDownloadDialog(t, a, 30)
	clickPart(a, closeSave)
	waitForDownload(t, a)
	if a.doc().disk.Size() != 30 {
		t.Fatal("refresh failed", a.current().problem)
	}

	// Consent survives a restart. Without it, the restored tab asks.
	for _, accepted := range []int64{30, 0} {
		tab := a.current()
		tab.doc.close()
		tab.doc, tab.Accepted = nil, accepted
		a.loadProject("")
		if accepted == 0 {
			wantDownloadDialog(t, a, 30)
			if a.focus != "dialog" {
				t.Fatal("lost dialog focus")
			}
			a.dialogAction(closeSave)
		}
		waitForDownload(t, a)
		if a.doc() == nil {
			t.Fatal("restored tab did not load", a.current().problem)
		}
	}
}

// A server that stops sending must not hold up the window or other files.
func TestSSHCancelDownload(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "stall")
	must(t, os.WriteFile(gate, nil, 0600))
	t.Setenv("QUACK_TEST_GATE", gate)
	old := sshHelper
	t.Cleanup(func() { sshHelper = old })
	send := `transfer(f, dst, before["Size"])`
	stall := `(dst.write(f.read(4)), dst.flush(), [__import__("time").sleep(0.01) for _ in iter(lambda: os.path.exists(os.environ["QUACK_TEST_GATE"]), False)], transfer(f, dst, before["Size"] - 4))`
	if strings.Count(sshHelper, send) != 1 {
		t.Fatal("helper changed")
	}
	sshHelper = strings.Replace(sshHelper, send, "("+send+") if before['Size'] <= 8 else "+stall, 1)
	_, a := largeFixture(t)
	start := func() *download {
		t.Helper()
		a.open("big")
		wantDownloadDialog(t, a, 10)
		a.dialogAction(closeSave)
		d := a.current().download
		if d == nil {
			t.Fatal("not downloading")
		}
		for i := 0; d.got.Load() < 4; i++ {
			if i > 5000 {
				t.Fatal("no progress")
			}
			time.Sleep(time.Millisecond)
		}
		return d
	}
	gone := func() {
		t.Helper()
		for i := 0; ; i++ {
			left, err := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "quack-ssh-*"))
			must(t, err)
			if len(left) == 0 {
				return
			}
			if i > 5000 {
				t.Fatal("left a partial download", left)
			}
			time.Sleep(time.Millisecond)
		}
	}

	d := start()
	if s := d.progress(); !strings.Contains(s, "4 B of 10 B") {
		t.Fatal(s)
	}
	// Other files still open, and the download keeps going behind them.
	a.open("small")
	if a.doc() == nil || !a.downloading() {
		t.Fatal("stalled download blocked another file", a.notice)
	}
	a.key(event{key: "Escape"})
	if !a.downloading() {
		t.Fatal("Escape stopped a download in another tab")
	}
	a.open("big")
	a.focus, a.quick = "search", true
	a.key(event{key: "Escape"})
	if !a.downloading() || a.quick {
		t.Fatal("Escape in Quick Open should only close it")
	}
	a.key(event{key: "Escape"})
	if a.downloading() || a.current().Accepted != 0 || !strings.Contains(a.current().problem, "cancelled") {
		t.Fatal("Escape did not cancel", a.current().problem)
	}
	gone()

	// Refresh asks again. Closing the tab stops the new download.
	a.key(event{ctrl: true, key: "R"})
	wantDownloadDialog(t, a, 10)
	a.dialogAction(closeSave)
	if !a.downloading() {
		t.Fatal("did not restart")
	}
	a.removeTab(a.Active, false)
	if a.downloading() || len(a.Tabs) != 1 {
		t.Fatal("closing the tab kept downloading")
	}
	gone()

	// Released, the same file finishes in the background without taking over.
	start()
	a.open("small")
	must(t, os.Remove(gate))
	waitForDownload(t, a)
	if a.activeName() != "small" {
		t.Fatal("finished download changed tabs")
	}
	a.open("big")
	if a.doc() == nil || contents(a.doc().root) != "0123456789" {
		t.Fatal("missing contents", a.notice)
	}

	// Closing the project ends a stalled download too.
	a.removeTab(a.Active, true)
	must(t, os.WriteFile(gate, nil, 0600))
	start()
	before := time.Now()
	a.session.close()
	a.session.lock = nil
	if time.Since(before) > 8*time.Second {
		t.Fatal("slow close")
	}
	gone()
}

// The announced size is a promise. Never store more, however much arrives.
func TestSSHDownloadOversend(t *testing.T) {
	_, a := largeFixture(t)
	patchHelper(t, `import sys
sys.stdout.buffer.write(b'{"Size":10}\n')
while True: sys.stdout.buffer.write(b'x' * 65536)
`)
	var got atomic.Int64
	f, err := a.remote.fetch(context.Background(), "big", 100, &got)
	if f != nil || !errors.Is(err, errSSHTooMuch) || got.Load() != 10 {
		t.Fatal(f, err, got.Load())
	}
	// The same server on the connection used for small files.
	r, err := parseSSH(a.remote.url)
	must(t, err)
	t.Cleanup(r.close)
	askDownloadSize = 100
	if d, err := r.load("big", false); d != nil || !errors.Is(err, errSSHTooMuch) || r.conn != nil {
		t.Fatal(d, err, r.conn)
	}
	left, err := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "quack-ssh-*"))
	must(t, err)
	if len(left) != 0 {
		t.Fatal("left a partial download", left)
	}
}

// Stall every request that reads a file or lists a folder while the gate exists.
func stallHelper(t *testing.T, ops string) string {
	t.Helper()
	gate := filepath.Join(t.TempDir(), "stall")
	t.Setenv("QUACK_TEST_GATE", gate)
	old := sshHelper
	t.Cleanup(func() { sshHelper = old })
	const start = "def handle(q):\n    op = q[\"Op\"]\n"
	if strings.Count(sshHelper, start) != 1 {
		t.Fatal("helper changed")
	}
	sshHelper = strings.Replace(sshHelper, start, start+"    import time\n    while op in ("+ops+") and os.path.exists(os.environ[\"QUACK_TEST_GATE\"]): time.sleep(0.01)\n", 1)
	return gate
}

func TestSSHWaitKeepsInput(t *testing.T) {
	gate := stallHelper(t, `"read", "stat", "list"`)
	_, a := largeFixture(t)
	a.rebuild() // use up the list from opening the project
	var events []event
	var stop chan os.Signal
	waits := 0
	a.remote.wait = func(done <-chan struct{}, cancel func()) {
		a.waitRemote(done, cancel, stop, func(ms int) (event, bool) {
			waits++
			if len(events) == 0 || events[0].key == "Escape" && !a.waiting {
				select {
				case <-done:
				case <-time.After(time.Millisecond):
				}
				return event{}, false
			}
			e := events[0]
			events = events[1:]
			return e, true
		})
	}

	// An answer that arrives in time leaves typing for the main loop.
	events = []event{{kind: evText, key: "x"}, {kind: evMouse, x: 1}, {kind: evMouse, x: 2}, {kind: evKey, key: "Return"}}
	must(t, os.WriteFile(gate, nil, 0600))
	time.AfterFunc(100*time.Millisecond, func() { os.Remove(gate) })
	a.open("small")
	if a.doc() == nil || a.waiting || waits == 0 {
		t.Fatal("file did not open", a.notice)
	}
	if len(a.queued) != 3 || a.queued[0].key != "x" || a.queued[1].x != 2 || a.queued[2].key != "Return" {
		t.Fatalf("lost input: %+v", a.queued)
	}
	if e, ok := a.nextEvent(0); !ok || e.key != "x" {
		t.Fatal("input was not replayed")
	}

	// A stalled server is given up once, for everything the action needs.
	must(t, os.WriteFile(gate, nil, 0600))
	events = []event{{kind: evText, key: "y"}, {kind: evKey, key: "Escape"}}
	d := a.doc()
	begin := time.Now()
	a.checkDisk()
	a.rebuild()
	if time.Since(begin) > 8*time.Second || a.waiting || a.doc() != d || len(a.queued) != 0 {
		t.Fatal("stalled refresh", time.Since(begin), a.queued)
	}
	if !strings.Contains(a.notice, "Stopped waiting") {
		t.Fatal(a.notice)
	}

	// The next action connects again. Closing the window also ends a wait.
	a.remote.stopped = false
	must(t, os.Remove(gate))
	a.checkDisk()
	if a.current().problem != "" || a.notice != "" {
		t.Fatal("did not recover", a.current().problem, a.notice)
	}
	for _, how := range []string{"button", "signal"} {
		must(t, os.WriteFile(gate, nil, 0600))
		a.quit, a.remote.stopped = false, false
		if how == "button" {
			events = []event{{kind: evQuit}}
		} else {
			stop = make(chan os.Signal, 1)
			stop <- os.Interrupt
		}
		a.rebuild()
		if !a.quit {
			t.Fatal("could not close the window by", how)
		}
	}
}

func TestSSHBackgroundRefresh(t *testing.T) {
	gate := stallHelper(t, `"stats", "list"`)
	path, a := largeFixture(t)
	small := filepath.Join(filepath.Dir(path), "small")
	a.rebuild()
	a.open("small")
	finish := func() {
		t.Helper()
		for i := 0; a.refreshing != nil; i++ {
			if i > 10000 {
				t.Fatal("refresh timed out")
			}
			time.Sleep(time.Millisecond)
			a.pollRefresh()
		}
	}
	must(t, os.WriteFile(small, []byte("new"), 0600))
	must(t, os.WriteFile(filepath.Join(filepath.Dir(path), "added"), nil, 0600))
	must(t, os.WriteFile(gate, nil, 0600))
	a.refreshRemote()
	// The stalled refresh has its own connection.
	a.open("small")
	a.typed("edit ")
	if a.refreshing == nil {
		t.Fatal("refresh was not in the background")
	}
	must(t, os.Remove(gate))
	finish()
	if len(a.entries) != 3 || a.doc().disk.Size() != 3 || !a.current().dirty() && len(a.doc().conflict) == 0 {
		t.Fatal("stale after refresh", a.entries, contents(a.doc().root), a.notice)
	}

	// A save during the refresh is newer than its answer.
	a.doc().conflict = nil
	a.typed("z")
	must(t, os.WriteFile(gate, nil, 0600))
	a.refreshRemote()
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	d := a.doc()
	must(t, os.Remove(gate))
	finish()
	if a.doc() != d || d.dirty() || a.current().problem != "" {
		t.Fatal("refresh replaced a saved file")
	}

	// Closing does not wait for a stalled refresh.
	must(t, os.WriteFile(gate, nil, 0600))
	a.refreshRemote()
	begin := time.Now()
	a.stopRefresh()
	a.session.close()
	a.session.lock = nil
	if time.Since(begin) > 8*time.Second {
		t.Fatal("slow close")
	}
}

// The server stored the file, but the connection broke before it said so.
func TestSSHSaveReplyLost(t *testing.T) {
	root, raw := sshFixture(t)
	const line = "a line that is longer than the context of an edit\n"
	const reply = "        raise\n    send(**metadata(info(parent, base)))\n"
	path := filepath.Join(root, "notes")
	must(t, os.WriteFile(path, []byte("first\n"+line+"last\n"), 0600))
	if strings.Count(sshHelper, reply) != 1 {
		t.Fatal("helper changed")
	}
	old := sshHelper
	t.Cleanup(func() { sshHelper = old })
	sshHelper = strings.Replace(old, reply, "        raise\n    os._exit(1)\n", 1)
	a := scrollApp()
	a.session, a.w, a.h = sshOpen(t, raw), 900, 500
	a.open("notes")
	d := a.doc()
	d.apply([]change{{6, 6, line}, {d.root.len(), d.root.len(), "new\n"}}, false)
	want := contents(d.root)
	if !a.saveFiles(false) || a.finishSave(true) || !d.dirty() {
		t.Fatal("the save did not fail", a.notice)
	}
	body, err := os.ReadFile(path)
	must(t, err)
	if string(body) != want {
		t.Fatalf("stored %q", body)
	}
	a.checkTab(a.current(), true, a.stat)
	if got := contents(a.doc().root); a.doc() == d || got != want || a.doc().dirty() {
		t.Fatalf("got %q, conflicts %d, dirty %v", got, len(a.doc().conflict), a.doc().dirty())
	}
}

func TestSSHStopSave(t *testing.T) {
	gate := stallHelper(t, `"save",`)
	path, a := largeFixture(t)
	small := filepath.Join(filepath.Dir(path), "small")
	a.open("small")
	a.typed("draft ")
	must(t, os.WriteFile(gate, nil, 0600))
	if !a.saveFiles(false) {
		t.Fatal(a.notice)
	}
	escape := event{kind: evKey, key: "Escape"}
	a.key(escape)
	time.Sleep(20 * time.Millisecond)
	if a.finishSave(false) || a.saving == nil {
		t.Fatal("a quick Escape stopped the save")
	}
	a.saving.started = time.Now().Add(-slowSave)
	a.quit = true
	a.key(escape)
	if a.finishSave(true) || !strings.Contains(a.notice, "save stopped") || !a.current().dirty() {
		t.Fatal("save was not stopped", a.notice)
	}
	must(t, os.Remove(gate))
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal("could not save again", a.notice)
	}
	body, err := os.ReadFile(small)
	must(t, err)
	if string(body) != "draft 12345678" {
		t.Fatalf("%q", body)
	}
}

func TestSSHHostileText(t *testing.T) {
	v := sshReply{Error: "bad\n\x1b[31m\x00" + strings.Repeat("é", 1000)}
	if s := v.problem().Error(); len(s) > 400 || strings.ContainsAny(s, "\n\x1b\x00") || !strings.HasPrefix(s, "bad") {
		t.Fatalf("%q", s)
	}
	must(t, json.Unmarshal([]byte(`{"Rows":[{"Name":"a/b","Depth":99999999},{"Name":"../c"},{"Name":"d","Depth":-5}]}`), &v))
	if got := v.entries(); len(got) != 2 || got[0].depth != 1 || got[1].depth != 0 {
		t.Fatal(got)
	}
	_, raw := sshFixture(t)
	patchHelper(t, "import sys\nprint('{\"Rev\":\"' + 'x' * 100000 + '\"}', flush=True)\nsys.stdin.read()\n")
	r, err := parseSSH(raw)
	must(t, err)
	t.Cleanup(r.close)
	if _, err := r.call(sshRequest{Op: "stat", Name: "x"}, nil, nil); !errors.Is(err, errSSHTooMuch) {
		t.Fatal(err)
	}
}

func TestSSHHostileResults(t *testing.T) {
	_, raw := sshFixture(t)
	patchHelper(t, `import sys
def row(offset, length, at): print('{"Name":"f","Offset":%d,"Length":%d,"Line":-3,"PreviewAt":%d,"Preview":"%s"}' % (offset, length, at, "bmVlZGxl" * 1000))
for n in (9223372036854775807, -9223372036854775808, 1000000, 0): row(0, n, 3)
row(-5, 6, 0)
for at in (9223372036854775807, -9223372036854775808): row(9223372036854775807, 6, at)
print('{"Done":true}', flush=True)
sys.exit()
`)
	r, err := parseSSH(raw)
	must(t, err)
	out := make(chan result, 16)
	go searchProject(context.Background(), raw, "needle", nil, out, r)
	n := 0
	for v := range out {
		if v.problem != "" || v.length != 6 || len(v.preview) > 2*excerptWindow {
			t.Fatalf("%+v", v)
		}
		v.excerptParts()
		if (matchOptions{}).compile("needle").matches(tiny("a needle"), v.selection("needle")) {
			t.Fatal("matched outside the file")
		}
		n++
	}
	if n != 2 {
		t.Fatal("kept", n)
	}
}

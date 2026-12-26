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
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func fakeExtensionHost(mode string) {
	write := func(m extbridge.Message) {
		b, _ := extbridge.Encode(m)
		os.Stdout.Write(b)
	}
	switch mode {
	case "deaf": // never reads
		time.Sleep(20 * time.Second)
	case "silent":
		io.Copy(io.Discard, os.Stdin)
	case "spin":
		go io.Copy(io.Discard, os.Stdin)
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		}
	case "crash":
		extbridge.NewReader(os.Stdin).Next()
		fmt.Fprintln(os.Stderr, "quack-ext: it broke")
		os.Exit(1)
	case "garbage":
		fmt.Println("this is not a message")
		time.Sleep(20 * time.Second)
	case "views": // refreshes and pages without an end, and never the rows asked for
		go io.Copy(io.Discard, os.Stdin)
		page := extbridge.Page{Run: 1, Title: "Page", Text: strings.Repeat(strings.Repeat("word ", 30)+"\n", 1500)}
		for i := uint64(1); ; i++ {
			for method, data := range map[string]any{"ui.showPage": page, "views.refresh": extbridge.Run{View: "list"}, "ui.setStatus": extbridge.Status{Text: fmt.Sprint(i)}} {
				write(extbridge.Message{ID: i, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(data)})
			}
		}
	case "services": // questions and Git calls without an end
		go io.Copy(io.Discard, os.Stdin)
		request := extbridge.WriteRequest{Run: 1, Name: "ada", Server: "example.com", Method: "POST", Path: "/x", Fields: slices.Repeat([]string{strings.Repeat("x", 400)}, 100)}
		for i := uint64(1); ; i++ {
			for method, data := range map[string]any{extbridge.Confirm: request, extbridge.Secret: extbridge.Run{}, "git.status": nil, "git.checkout": extbridge.GitCheckout{Run: 1, Remote: "origin", Ref: "refs/x", Branch: "x"}} {
				write(extbridge.Message{ID: i, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(data)})
			}
		}
	case "flood":
		go io.Copy(io.Discard, os.Stdin)
		for i := uint64(1); ; i++ {
			write(extbridge.Message{ID: i, Kind: extbridge.Call, Extension: "test.ext", Method: "ui.notify", Data: extbridge.Data(extbridge.Notice{Text: strings.Repeat("x", 100)})})
		}
	}
}

const testExtension = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts",
	"commands":{"go":{"title":"Go"}},"permissions":{"documents":"edit"}}`

func extensionApp(t testing.TB) *app { return manifestApp(t, testExtension) }

func manifestApp(t testing.TB, manifest string) *app {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := configFile("extensions/test")
	must(t, err)
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "quack.json"), []byte(manifest), 0o600))
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo 🦆 x\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(root, "b.txt"), []byte("other\n"), 0o600))
	s, err := openSession(root)
	must(t, err)
	a := scrollApp()
	a.session = s
	a.git.next = time.Time{}
	a.w, a.h, a.scale = 960, 700, 1
	t.Cleanup(func() { a.stopExtensions(); s.close() })
	a.open("a.txt")
	if a.doc() == nil {
		t.Fatal("no document", a.notice)
	}
	a.scanExtensions()
	waitExtensions(t, a, "the scan", func() bool { return a.extensions.scanning == nil })
	if len(a.extensions.installed) == 0 {
		t.Fatal("no extension", a.notice)
	}
	return a
}

func waitExtensions(t testing.TB, a *app, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !done(); {
		if time.Now().After(end) {
			t.Fatal("waited too long for ", what)
		}
		a.pollExtensions(time.Now())
		time.Sleep(time.Millisecond)
	}
}

func (a *app) allowTestExtension() {
	c := a.extensions.commands[0]
	a.Extensions = map[string]string{c.ext.ID: c.ext.Permissions.Digest()}
}

func TestExtensionNeverBlocks(t *testing.T) {
	real := extensionHost
	defer func() { extensionHost = real }()
	for _, mode := range []string{"missing", "stuck start", "deaf", "silent", "spin", "crash", "garbage", "flood", "views", "services"} {
		t.Run(mode, func(t *testing.T) {
			extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
				switch mode {
				case "missing":
					return nil, errors.New("no host")
				case "stuck start":
					<-ctx.Done()
					return nil, ctx.Err()
				}
				cmd := exec.CommandContext(ctx, os.Args[0])
				cmd.Env = append(os.Environ(), "QUACK_FAKE_EXT="+mode)
				return cmd, nil
			}
			// An overloaded machine can pause any step, even without a host. A
			// wait for the host would come back every time.
			for attempt := 1; ; attempt++ {
				slowest, at := workBesideHost(t)
				t.Log("slowest", slowest, "on line", at)
				if slowest <= 150*time.Millisecond {
					return
				}
				if attempt == 3 {
					t.Fatal("the window waited", slowest, "on line", at)
				}
			}
		})
	}
}

// Type, save and switch tabs while extensions are asked for something.
func workBesideHost(t *testing.T) (slowest time.Duration, at int) {
	a := manifestApp(t, viewExtension)
	prepareStatusPainter(a)
	a.files, a.italic, a.code = a.small, a.small, a.small
	a.allowTestExtension()
	step := func(f func()) {
		start := time.Now()
		f()
		if d := time.Since(start); d > slowest {
			slowest = d
			_, _, at, _ = runtime.Caller(1)
		}
	}
	d := a.doc()
	for i := range 100 {
		if i%20 == 5 {
			step(func() { a.runCommand(viewCommand(a)) })
		}
		if i%10 == 0 {
			step(func() { a.runCommand(a.extensions.commands[0].command) })
		}
		step(func() { d.typeText("x", true); a.editDone() })
		step(func() { a.pollExtensions(time.Now()) })
		step(a.sidebar)
		time.Sleep(2 * time.Millisecond)
	}
	// More messages than the queue and the pipe hold.
	for range 5000 {
		step(func() { a.extensionEvent("change", "a.txt") })
	}
	step(func() { a.open("b.txt") })
	step(func() { a.open("a.txt") })
	step(func() { a.saveFiles(false) })
	if a.saving == nil {
		t.Fatal("no save")
	}
	<-a.saving.done
	a.finishSave(false) // syncs the session to the disk, with or without extensions
	if b, err := os.ReadFile(filepath.Join(a.root, "a.txt")); err != nil || strings.Count(string(b), "x") != 101 {
		t.Fatalf("saved %q, %v", b, err)
	}
	step(a.stopExtensions)
	return slowest, at
}

// What a keystroke and the poll after it take on the UI thread.
func BenchmarkExtensionTyping(b *testing.B) {
	for _, mode := range []string{"none", "flood", "views"} {
		b.Run(mode, func(b *testing.B) {
			a := extensionApp(b)
			if mode != "none" {
				real := extensionHost
				extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
					cmd := exec.CommandContext(ctx, os.Args[0])
					cmd.Env = append(os.Environ(), "QUACK_FAKE_EXT="+mode)
					return cmd, nil
				}
				defer func() { extensionHost = real }()
				a.allowTestExtension()
				a.runCommand(a.extensions.commands[0].command)
				waitExtensions(b, a, "the flood", func() bool {
					return a.extensions.notice != "" || a.notice == strings.Repeat("x", 100) || len(a.extensions.status) > 0
				})
			}
			a.closePage()
			d := a.doc()
			var times []time.Duration
			for b.Loop() {
				start := time.Now()
				d.typeText("x", true)
				a.editDone()
				a.pollExtensions(time.Now())
				times = append(times, time.Since(start))
				b.StopTimer()
				time.Sleep(4 * time.Millisecond)
				b.StartTimer()
			}
			slices.Sort(times)
			b.ReportMetric(float64(times[len(times)/2].Microseconds()), "p50-µs")
			b.ReportMetric(float64(times[len(times)*99/100].Microseconds()), "p99-µs")
		})
	}
}

func TestExtensionStartsOnlyOnUse(t *testing.T) {
	real := extensionHost
	defer func() { extensionHost = real }()
	var started atomic.Int32
	extensionHost = func(context.Context) (*exec.Cmd, error) { started.Add(1); return nil, errors.New("no host") }
	a := extensionApp(t)
	a.doc().typeText("x", true)
	a.editDone()
	a.open("b.txt")
	a.saveFiles(true)
	<-a.saving.done
	a.finishSave(false)
	a.openCommands()
	if !slices.ContainsFunc(a.picker.all, func(c command) bool { return c.name == "Test: Go" }) {
		t.Fatal("not in the palette")
	}
	a.finishCommands(false)
	a.pollExtensions(time.Now())
	if a.extensions.client != nil || started.Load() != 0 || a.extensionWait() != 30000 {
		t.Fatal("started without use")
	}
	// The first use asks, and closing the question doesn't start it.
	a.runCommand(a.extensions.commands[0].command)
	if a.picker == nil || a.extensions.client != nil {
		t.Fatal("no question")
	}
	a.finishCommands(false)
	if a.extensions.client != nil || len(a.Extensions) != 0 {
		t.Fatal("started without approval")
	}
	a.runCommand(a.extensions.commands[0].command)
	a.picker.choose(1)
	a.picker = nil
	if a.Extensions["test.ext"] == "" {
		t.Fatal("approval not stored")
	}
	waitExtensions(t, a, "the failed start", func() bool { return a.extensions.client == nil })
	if started.Load() != 1 || !strings.Contains(a.notice, "no host") {
		t.Fatal(started.Load(), a.notice)
	}
	// Wanting more needs another approval.
	a.extensions.commands[0].ext.Permissions.Hosts = []string{"example.com"}
	a.runCommand(a.extensions.commands[0].command)
	if a.picker == nil {
		t.Fatal("new permission without a question")
	}
}

func TestExtensionCrashesDisableIt(t *testing.T) {
	real := extensionHost
	defer func() { extensionHost = real }()
	extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
		cmd := exec.CommandContext(ctx, os.Args[0])
		cmd.Env = append(os.Environ(), "QUACK_FAKE_EXT=crash")
		return cmd, nil
	}
	a := extensionApp(t)
	a.allowTestExtension()
	for range extensionCrashes {
		a.runCommand(a.extensions.commands[0].command)
		waitExtensions(t, a, "the crash", func() bool { return a.extensions.client == nil })
		if !strings.Contains(a.notice, "it broke") {
			t.Fatal(a.notice)
		}
	}
	a.runCommand(a.extensions.commands[0].command)
	if a.extensions.client != nil || !strings.Contains(a.notice, "too often") {
		t.Fatal("still starts", a.notice)
	}
}

// A client without a process. The test plays the host.
func connectExtension(a *app) *extensionClient {
	c := newExtensionClient()
	a.extensions.client = c
	a.extensions.runs = map[uint64]*extensionRun{1: {ext: a.extensions.installed[0], name: "Test: Go", origin: a.extensionOrigin()}}
	a.extensions.loads = make(map[uint64]viewLoad)
	return c
}

func askQuack(t *testing.T, a *app, c *extensionClient, method string, data any) extbridge.Message {
	t.Helper()
	sendQuack(c, method, data)
	return quackReply(t, a, c)
}

func sendQuack(c *extensionClient, method string, data any) {
	if f := c.handle(extbridge.Message{ID: 7, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(data)}); f != nil {
		c.post(f)
	}
}

func quackReply(t *testing.T, a *app, c *extensionClient) (m extbridge.Message) {
	t.Helper()
	waitExtensions(t, a, "a reply", func() bool {
		for {
			select {
			case m = <-c.out:
				if m.Kind == extbridge.Reply {
					return true
				}
			default:
				return false
			}
		}
	})
	return m
}

func TestExtensionEditsDocument(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	d := a.doc()
	d.set(point(len("one\ntwo 🦆")))
	var active extbridge.Document
	must(t, json.Unmarshal(askQuack(t, a, c, "documents.active", nil).Data, &active))
	if active.Path != "a.txt" || active.Selection.Start != (extbridge.Position{Line: 1, Character: 6}) {
		t.Fatalf("%+v", active)
	}
	var text extbridge.DocumentText
	must(t, json.Unmarshal(askQuack(t, a, c, "documents.read", extbridge.ReadDocument{Path: "a.txt"}).Data, &text))
	if text.Revision != active.Revision || text.Text != contents(d.root) {
		t.Fatalf("%+v", text)
	}
	at := func(line, from, to int) extbridge.Range {
		return extbridge.Range{Start: extbridge.Position{Line: line, Character: from}, End: extbridge.Position{Line: line, Character: to}}
	}
	edit := extbridge.EditDocument{Path: "a.txt", Revision: text.Revision, Edits: []extbridge.Edit{{Range: at(1, 4, 6), Text: "duck"}, {Range: at(0, 0, 0), Text: "zero\n"}}}
	r := askQuack(t, a, c, "documents.edit", edit)
	if r.Error != nil || contents(d.root) != "zero\none\ntwo duck x\n" {
		t.Fatal(r.Error, contents(d.root))
	}
	if got := d.main().Head; got != len("zero\none\ntwo duck") {
		t.Fatal("moved the caret to", got)
	}
	if r = askQuack(t, a, c, "documents.edit", edit); r.Error == nil || r.Error.Code != extbridge.StaleDocument {
		t.Fatal("edited an old revision", r.Error)
	}
	d.history(false)
	if contents(d.root) != text.Text {
		t.Fatal("not one undo step", contents(d.root))
	}

	// The user types while the edit is on its way.
	must(t, json.Unmarshal(askQuack(t, a, c, "documents.read", extbridge.ReadDocument{Path: "a.txt"}).Data, &text))
	edit.Revision = text.Revision
	sendQuack(c, "documents.edit", edit)
	c.take()(a)
	d.typeText("!", true)
	want := contents(d.root)
	if r = quackReply(t, a, c); r.Error == nil || r.Error.Code != extbridge.StaleDocument || contents(d.root) != want {
		t.Fatal("overwrote typing", r.Error)
	}
	must(t, json.Unmarshal(askQuack(t, a, c, "documents.read", extbridge.ReadDocument{Path: "a.txt"}).Data, &text))
	for _, bad := range [][]extbridge.Edit{{{Range: at(9, 0, 0)}}, {{Range: at(1, 5, 5)}}, {{Range: at(0, 2, 1)}}, {{Range: at(0, 0, 2)}, {Range: at(0, 1, 3)}}} {
		if r = askQuack(t, a, c, "documents.edit", extbridge.EditDocument{Path: "a.txt", Revision: text.Revision, Edits: bad}); r.Error == nil || r.Error.Code != extbridge.InvalidArgument {
			t.Fatal("accepted", bad, r.Error)
		}
	}
	if r = askQuack(t, a, c, "documents.read", extbridge.ReadDocument{Path: "b.txt"}); r.Error == nil || r.Error.Code != extbridge.NotFound {
		t.Fatal(r.Error)
	}
}

func TestExtensionTakesFocusOnlyInPlace(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	pick := map[string]any{"run": 1, "title": "Which?", "items": []extbridge.PickItem{{Label: "A"}, {Label: "B\nb"}}}
	sendQuack(c, "ui.pick", pick)
	a.pollExtensions(time.Now())
	if a.picker == nil || a.picker.menu[1].label != "B b" {
		t.Fatal("no picker")
	}
	a.picker.selected = 1
	a.finishCommands(true)
	if r := quackReply(t, a, c); string(r.Data) != "1" {
		t.Fatal(string(r.Data), r.Error)
	}
	sendQuack(c, "ui.prompt", map[string]any{"run": 1, "title": "Name", "value": "x"})
	a.pollExtensions(time.Now())
	a.finishCommands(false)
	if r := quackReply(t, a, c); r.Data != nil || r.Error != nil {
		t.Fatal("closing is no answer", string(r.Data), r.Error)
	}
	// Another menu replaces the picker without closing it.
	sendQuack(c, "ui.pick", pick)
	a.pollExtensions(time.Now())
	a.openCommands()
	if r := quackReply(t, a, c); r.Data != nil {
		t.Fatal(string(r.Data))
	}
	if r := askQuack(t, a, c, "ui.pick", pick); r.Error == nil || r.Error.Code != extbridge.UserMoved {
		t.Fatal("replaced the palette", r.Error)
	}
	a.finishCommands(false)
	a.extensions.runs[1].origin = a.extensionOrigin()
	if r := askQuack(t, a, c, "project.open", map[string]any{"run": 1, "path": "b.txt"}); r.Error != nil || a.activeName() != "b.txt" {
		t.Fatal(r.Error, a.activeName())
	}
	for path, code := range map[string]string{"none.txt": extbridge.NotFound, "../x": extbridge.InvalidArgument} {
		if r := askQuack(t, a, c, "project.open", map[string]any{"run": 1, "path": path}); r.Error == nil || r.Error.Code != code {
			t.Fatal(path, r.Error)
		}
	}
	a.doc().typeText("x", true)
	for method, data := range map[string]any{"ui.pick": pick, "project.open": map[string]any{"run": 1, "path": "a.txt"}} {
		if r := askQuack(t, a, c, method, data); r.Error == nil || r.Error.Code != extbridge.UserMoved || a.picker != nil || a.activeName() != "b.txt" {
			t.Fatal(method, "took the focus while typing", r.Error)
		}
	}
	if r := askQuack(t, a, c, "ui.pick", map[string]any{"run": 9, "items": []extbridge.PickItem{{Label: "A"}}}); r.Error == nil || r.Error.Code != extbridge.Cancelled {
		t.Fatal("picker without a command", r.Error)
	}
}

func TestExtensionBudget(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	ran := 0
	for range 100 {
		c.post(func(*app) { ran++; time.Sleep(300 * time.Microsecond) })
	}
	a.pollExtensions(time.Now())
	if ran == 0 || ran > 5 || a.extensionWait() != 1 {
		t.Fatal("ran", ran, "wait", a.extensionWait())
	}
}

func TestExtensionEvents(t *testing.T) {
	a := extensionApp(t)
	c := connectExtension(a)
	event := func() string {
		select {
		case m := <-c.out:
			return m.Method + string(m.Data)
		default:
			return ""
		}
	}
	now := time.Now()
	a.pollExtensions(now)
	for i := range 5 {
		a.doc().typeText("x", true)
		a.pollExtensions(now.Add(time.Duration(i) * 100 * time.Millisecond))
	}
	if s := event(); s != "" {
		t.Fatal("told while typing", s)
	}
	a.pollExtensions(now.Add(time.Second))
	a.pollExtensions(now.Add(2 * time.Second))
	if s := event(); s != `change{"path":"a.txt"}` {
		t.Fatal(s)
	}
	if s := event(); s != "" {
		t.Fatal("told twice", s)
	}
	a.saveFiles(false)
	<-a.saving.done
	a.finishSave(false)
	if s := event(); s != `save{"path":"a.txt"}` {
		t.Fatal(s)
	}
	a.open("b.txt")
	a.pollExtensions(now)
	if s := event(); s != `activate{"path":"b.txt"}` {
		t.Fatal(s)
	}
}

// Set QUACK_EXT to a built quack-ext to try the template with a real host.
func TestExtensionHost(t *testing.T) {
	bin := os.Getenv("QUACK_EXT")
	if bin == "" {
		t.Skip("set QUACK_EXT to the path of quack-ext")
	}
	real := extensionHost
	defer func() { extensionHost = real }()
	extensionHost = func(ctx context.Context) (*exec.Cmd, error) { return exec.CommandContext(ctx, bin, "serve"), nil }
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a := extensionApp(t)
	dir := filepath.Join(t.TempDir(), "words")
	if b, err := exec.Command(bin, "new", dir).CombinedOutput(); err != nil {
		t.Fatal(string(b))
	}
	a.addExtensionFolder(dir)
	waitExtensions(t, a, "the folder", func() bool { return a.extensions.scanning == nil })
	i := slices.IndexFunc(a.extensions.commands, func(c extensionCommand) bool { return c.name == "words: Count Words" })
	if i < 0 {
		t.Fatal(a.notice)
	}
	c := a.extensions.commands[i]
	a.Extensions = map[string]string{c.ext.ID: c.ext.Permissions.Digest()}
	for _, kind := range []string{"first run", "second run"} {
		a.notice = ""
		start := time.Now()
		a.runCommand(c.command)
		waitExtensions(t, a, "the answer", func() bool { return strings.Contains(a.notice, "words in") || strings.HasPrefix(a.notice, "words ·") })
		if a.notice != "4 words in a.txt" {
			t.Fatal(a.notice)
		}
		t.Log(kind, time.Since(start))
		waitExtensions(t, a, "the end", func() bool { return len(a.extensions.runs) == 0 && time.Now().After(a.extensions.noticeAt) })
	}
}

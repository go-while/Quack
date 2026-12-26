//go:build !windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const execExtension = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts","commands":{"go":{"title":"Go"}},
	"permissions":{"programs":{"check":["./check.sh","a b"],"slow":["./slow.sh"],"missing":["no-such-program"]},"customPrograms":{"build":"Build command"}}}`

func execApp(t *testing.T) (*app, *extensionClient) {
	a := manifestApp(t, execExtension)
	prepareStatusPainter(a)
	a.allowTestExtension()
	t.Cleanup(a.extensions.programs.end)
	return a, connectExtension(a)
}

func script(t *testing.T, a *app, name, text string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(a.root, name), []byte("#!/bin/sh\n"+text), 0o755))
}

func execResult(t *testing.T, m extbridge.Message) (r extbridge.ExecResult) {
	t.Helper()
	if m.Error != nil {
		t.Fatal(m.Error)
	}
	must(t, json.Unmarshal(m.Data, &r))
	return r
}

func TestExtensionExec(t *testing.T) {
	a, c := execApp(t)
	exec := func(name string) extbridge.Message {
		return askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: name})
	}
	script(t, a, "check.sh", `printf '\033[31m%s\033[0m\r\n' "$1"; pwd >&2; read x && echo input; exit 3`)
	root, err := filepath.EvalSymlinks(a.root)
	must(t, err)
	if r := execResult(t, exec("check")); r.Code != 3 || r.Output != "a b\n"+root+"\n" || r.Truncated {
		t.Fatalf("%+v", r)
	}
	for name, code := range map[string]string{"missing": extbridge.NotFound, "other": extbridge.PermissionDenied} {
		if m := exec(name); m.Error == nil || m.Error.Code != code {
			t.Fatal(name, m.Error)
		}
	}
	// Typing doesn't stop it.
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "check"})
	a.doc().typeText("x", true)
	execResult(t, quackReply(t, a, c))
	script(t, a, "check.sh", "head -c 2000000 /dev/zero | tr '\\0' x")
	if r := execResult(t, exec("check")); !r.Truncated || len(r.Output) != extbridge.MaxOutput || r.Code != 0 {
		t.Fatal(r.Truncated, len(r.Output), r.Code)
	}
}

func TestExtensionExecWaitsForSave(t *testing.T) {
	a, c := execApp(t)
	script(t, a, "check.sh", "cat a.txt")
	d := a.doc()
	d.set(point(0))
	d.typeText("new ", true)
	if !a.saveFiles(false) {
		t.Fatal("not saving")
	}
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "check"})
	a.pollExtensions(time.Now())
	time.Sleep(50 * time.Millisecond)
	select {
	case m := <-c.out:
		t.Fatalf("did not wait %+v", m)
	default:
	}
	a.finishSave(true)
	if r := execResult(t, quackReply(t, a, c)); !strings.HasPrefix(r.Output, "new one") {
		t.Fatalf("%+v", r)
	}
	// A failed save stops the program, which would see the old text.
	d.typeText("more ", true)
	must(t, os.WriteFile(filepath.Join(a.root, "a.txt"), []byte("somebody else's"), 0o600))
	a.saveFiles(false)
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "check"})
	a.pollExtensions(time.Now())
	a.finishSave(true)
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.Failed {
		t.Fatal("ran on old text", string(m.Data))
	}
}

// Each way to stop a program also stops what it has started.
func TestExtensionExecStops(t *testing.T) {
	for name, stop := range map[string]func(*app, *extensionClient){
		"call":    func(a *app, c *extensionClient) { c.handle(extbridge.Message{ID: 7, Kind: extbridge.Cancel})(a) },
		"palette": func(a *app, _ *extensionClient) { a.runExtensionCommand(command{id: cancelExtensions}) },
		"finish":  func(a *app, _ *extensionClient) { a.finishExtension(1, nil) },
		"host":    func(_ *app, c *extensionClient) { c.stop() },
		"quit":    func(a *app, _ *extensionClient) { a.extensions.programs.end() },
	} {
		t.Run(name, func(t *testing.T) {
			a, c := execApp(t)
			script(t, a, "slow.sh", "trap '' TERM\n(trap '' TERM; sleep 30) &\necho $! > child\necho $$ > parent\nwait\nsleep 30\n")
			sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow"})
			pids := startedPrograms(t, a)
			start := time.Now()
			stop(a, c)
			if d := time.Since(start); name != "quit" && d > 50*time.Millisecond || d > time.Second {
				t.Error("waited", d)
			}
			for _, pid := range pids {
				for end := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil && !zombie(pid); {
					if time.Now().After(end) {
						t.Fatal("still runs")
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
		})
	}
}

func startedPrograms(t *testing.T, a *app) (pids []int) {
	t.Helper()
	waitExtensions(t, a, "the program", func() bool {
		pids = nil
		for _, name := range []string{"child", "parent"} {
			b, _ := os.ReadFile(filepath.Join(a.root, name))
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				pids = append(pids, pid)
			}
		}
		return len(pids) == 2
	})
	return pids
}

func zombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return err == nil && strings.Contains(string(b), ") Z ")
}

func TestExtensionExecLimits(t *testing.T) {
	a, c := execApp(t)
	limit := programLimit
	defer func() { programLimit = limit }()
	programLimit = 100 * time.Millisecond
	script(t, a, "slow.sh", "sleep 30")
	if m := askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow"}); m.Error == nil || m.Error.Code != extbridge.Failed || !strings.Contains(m.Error.Message, "100ms") {
		t.Fatal(m.Error)
	}
	programLimit = limit
	// A child that stays behind ends with the program.
	script(t, a, "slow.sh", "sleep 30 &\necho $! > child; echo $$ > parent; echo done; exit 0")
	r := execResult(t, askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow"}))
	if pids := startedPrograms(t, a); r.Output != "done\n" || syscall.Kill(pids[0], 0) == nil && !zombie(pids[0]) {
		time.Sleep(50 * time.Millisecond)
		if syscall.Kill(pids[0], 0) == nil && !zombie(pids[0]) {
			t.Fatal("left a child behind", r)
		}
	}
	// Running it again ends the earlier one first.
	script(t, a, "slow.sh", "[ -e once ] && exit 5\ntouch once\nsleep 30")
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow"})
	waitExtensions(t, a, "the program", func() bool { _, err := os.Stat(filepath.Join(a.root, "once")); return err == nil })
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow"})
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.Cancelled {
		t.Fatal(m.Error)
	}
	if r := execResult(t, quackReply(t, a, c)); r.Code != 5 {
		t.Fatalf("%+v", r)
	}
}

func TestExtensionTypedCommand(t *testing.T) {
	a, c := execApp(t)
	script(t, a, "mine.sh", `echo "$1"`)
	ask := func() { sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "build"}); c.take()(a) }
	submit := func(line string) { a.picker.field.set(line); a.finishCommands(true) }
	choose := func(label string) {
		t.Helper()
		for i, m := range a.picker.matches {
			n, _ := strconv.Atoi(m.key)
			if strings.HasPrefix(a.picker.menu[n].label, label) {
				a.picker.selected = i
				a.finishCommands(true)
				return
			}
		}
		t.Fatal("no choice ", label)
	}
	ask()
	submit("./mine.sh && rm x")
	if a.picker == nil || a.picker.submit == nil || a.picker.field.text != "./mine.sh && rm x" || a.notice == "" {
		t.Fatal("did not ask again")
	}
	submit("./mine.sh 'a b'")
	if a.picker == nil || len(a.Programs) != 0 || len(a.extensions.programs.pick(nil)) != 0 {
		t.Fatal("did not ask before running")
	}
	choose("Run it")
	if r := execResult(t, quackReply(t, a, c)); r.Output != "a b\n" {
		t.Fatalf("%+v", r)
	}
	// Later runs don't ask, and only the user changes it.
	ask()
	if a.picker != nil {
		t.Fatal("asked again")
	}
	execResult(t, quackReply(t, a, c))
	a.changePrograms()
	choose("./mine.sh")
	submit("./mine.sh c")
	choose("Use it")
	ask()
	if r := execResult(t, quackReply(t, a, c)); r.Output != "c\n" {
		t.Fatalf("%+v", r)
	}
	a.changePrograms()
	choose("Forget")
	// Closing either question runs nothing.
	ask()
	a.finishCommands(false)
	if m := quackReply(t, a, c); m.Error != nil || len(m.Data) > 0 {
		t.Fatalf("%+v", m)
	}
	ask()
	submit("./mine.sh c")
	choose("Cancel")
	if m := quackReply(t, a, c); m.Error != nil || len(m.Data) > 0 || len(a.Programs) != 0 {
		t.Fatalf("%+v", m)
	}
}

func TestExtensionProblems(t *testing.T) {
	a, c := execApp(t)
	publish := func(list ...extbridge.Problem) {
		t.Helper()
		if m := askQuack(t, a, c, "ui.setProblems", extbridge.SetProblems{Problems: list}); m.Error != nil {
			t.Fatal(m.Error)
		}
	}
	a.prefs.EnableLSP, a.TrustLSP = true, true
	p := &a.session.problems
	server := lspbridge.Diagnostic{Severity: lspbridge.Error, Message: "Same"}
	p.update(&lspbridge.ProjectReport{Group: "go", Files: map[string][]lspbridge.Diagnostic{"b.txt": {server}}})
	at := extbridge.Position{Line: 1, Character: 4}
	publish(extbridge.Problem{Path: "./b.txt", Severity: "error", Message: "Same"}, extbridge.Problem{Path: filepath.Join(a.root, "b.txt"), Position: at, Severity: "warning", Message: "Mine", Code: "X1"},
		extbridge.Problem{Path: "/usr/include/x.h", Severity: "error", Message: "Outside"})
	if !a.ProblemsPanel || p.errors != 2 || p.warnings != 1 || len(p.shown) != 2 || len(p.files["b.txt"]) != 1 {
		t.Fatalf("%+v", p)
	}
	// They stay without a language server, whose own problems go.
	a.TrustLSP = false
	rows := a.problemRows()
	if a.problemsHeight() == 0 || p.errors != 2 || p.shown["b.txt"][0].Source != "Test" {
		t.Fatalf("%+v", p.shown)
	}
	for i, r := range rows {
		if r.item != nil && r.item.Message == "Mine" {
			a.openProblem(i)
		}
	}
	if a.activeName() != "b.txt" {
		t.Fatal("did not go there")
	}
	a.TrustLSP = true
	publish()
	if a.problemRows(); p.errors != 1 || !a.ProblemsPanel {
		t.Fatal("changed what the server says", p.errors)
	}
	publish(extbridge.Problem{Path: "a.txt", Severity: "error", Message: "x"})
	p.update(&lspbridge.ProjectReport{Group: "go", Files: map[string][]lspbridge.Diagnostic{"b.txt": nil}})
	if len(p.shown) != 1 {
		t.Fatal(p.shown)
	}
	publish()
	if a.ProblemsPanel {
		t.Fatal("an empty panel stays")
	}
	run := a.extensions.runs[1]
	delete(a.extensions.runs, 1)
	publish(extbridge.Problem{Path: "a.txt", Severity: "error", Message: "x"})
	if a.ProblemsPanel || len(p.shown) != 1 {
		t.Fatal("opened the panel in the background")
	}
	a.extensions.runs[1] = run
	a.doc().typeText("x", true)
	publish(extbridge.Problem{Path: "a.txt", Severity: "error", Message: "x"})
	if !a.ProblemsPanel {
		t.Fatal("typing kept the panel closed")
	}
	publish()
	a.ProblemsPanel = true // from the last session, before servers answer
	a.extensionsFound()
	if !a.ProblemsPanel {
		t.Fatal("a scan closes the panel")
	}
}

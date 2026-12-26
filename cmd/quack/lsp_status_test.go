package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func statusUnderlined(a *app, b box) bool {
	return slices.ContainsFunc(a.list, func(q quad) bool {
		return q.color == a.blue && int(q.x) == b.x+7 && int(q.y) == b.y+b.h-3 && int(q.w) == b.w-14 && int(q.h) == 2
	})
}

func TestStatusUnderlines(t *testing.T) {
	a := keyApp(t, regularMode, "hello")
	a.w, a.h = 1000, 400
	a.git.branch = "main"
	press(a, "Z", alt)
	prepareStatusPainter(a)
	for _, view := range []string{"files", "history", "changes"} {
		a.list = nil
		a.history, a.gitView = nil, nil
		switch view {
		case "history":
			a.history = &gitHistory{}
		case "changes":
			a.gitView = &gitView{}
		}
		a.drawStatus()
		if !statusUnderlined(a, a.status.wrap) || statusUnderlined(a, a.status.branch) != (view == "history") || statusUnderlined(a, a.status.git) != (view == "changes") {
			t.Fatal(view, a.status)
		}
	}
}

func TestServerIndicator(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := keyApp(t, regularMode, "package main")
	a.w, a.h, a.focused = 1000, 400, true
	a.git.branch = "main"
	prepareStatusPainter(a)
	a.drawStatus()
	button := a.status.language
	if button.w != a.width(&a.small, "Go")+20 || a.lsp != nil {
		t.Fatal("expected only the language label with LSP off")
	}
	click := func(b box) {
		for _, kind := range []int{evDown, evUp} {
			a.mouse(event{kind: kind, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
		}
	}
	click(button)
	if a.status.menu != statusLanguage || a.serverLayout().state != "Off" || a.settings != nil {
		t.Fatal("language should open its own panel even when off")
	}
	click(a.serverLayout().buttons[serverToggle])
	if !a.prefs.EnableLSP || a.status.menu != statusLanguage || a.lsp != nil {
		t.Fatal("switch should enable the regular diagnostics lifecycle")
	}
	defer a.stopLSP()
	now := time.Now()
	a.tickDiagnostics(now)
	c := a.lsp
	a.drawStatus()
	if a.status.language != button || a.serverLayout().color != a.gold {
		t.Fatal("startup changed label geometry or lost its pending color")
	}
	c.replies = make(chan lspbridge.Reply, 1)
	c.receive(strings.NewReader(`{"Server":{"Group":"go","Name":"gopls","State":"starting"}}
{"Hover":"symbol"}
{"Server":{"Group":"go","Name":"gopls","State":"running","Path":"/go/bin/gopls","PID":734}}`))
	if r := <-c.replies; r.Hover != "symbol" {
		t.Fatal("server event displaced a reply", r)
	}
	a.paint = false
	a.tickDiagnostics(now)
	if !a.paint || a.currentServer().Name != "gopls" {
		t.Fatal("server change did not invalidate the UI")
	}
	if l := a.serverLayout(); l.title != "gopls" || !strings.Contains(l.state, "734") || !slices.Equal(l.lines, []string{"/go/bin/gopls"}) || l.action != "" {
		t.Fatal("missing process details", l)
	}
	press(a, "Escape", 0)
	for _, w := range []int{1000, 540} {
		a.w, a.list = w, nil
		a.drawStatus()
		s := a.status
		if s.language.w != button.w || !statusUnderlined(a, s.language) || s.indent.x+s.indent.w > s.wrap.x || s.wrap.x+s.wrap.w > s.language.x || s.language.x+s.language.w > s.keyboard.x {
			t.Fatal(w, s)
		}
	}
	a.current().Name = "demo.py"
	a.drawStatus()
	if a.currentServer() != nil || a.serverLayout().title == "gopls" {
		t.Fatal("showed a Go server for Python")
	}
	a.current().Name = "a.go"
	c.helperError(lspbridge.Request{Name: "a.go"}, context.DeadlineExceeded)
	a.tickDiagnostics(now)
	a.list = nil
	a.drawStatus()
	b := a.status.language
	if !a.canRetryServer() || statusUnderlined(a, b) || !strings.Contains(a.currentServer().Reason, "90 seconds") {
		t.Fatal("missing failure reason or retry", a.currentServer())
	}
	click(b)
	l := a.serverLayout()
	if a.lsp != c || l.action != "Retry" || l.color != a.red || !strings.Contains(strings.Join(l.lines, " "), "90 seconds") {
		t.Fatal("click should explain the failure before retrying", l)
	}
	click(l.buttons[serverRetry])
	a.tickDiagnostics(now)
	if a.lsp == c || c.ctx.Err() == nil || a.lsp.diagnostics.due.IsZero() {
		t.Fatal("retry did not schedule a fresh sync")
	}
	press(a, "Tab", 0)
	press(a, "Space", 0)
	p, err := loadPreferences()
	must(t, err)
	if p.EnableLSP || a.lsp != nil || a.status.menu != statusLanguage {
		t.Fatal("turning off LSP should stop the server, save and keep the panel open")
	}
	click(box{100, 100, 20, 20})
	if a.status.menu != 0 || a.drag != "" {
		t.Fatal("outside click should only dismiss the panel")
	}
	checkText(t, a, "package main")
}

func TestServerDisconnect(t *testing.T) {
	a := scrollApp()
	c := a.languageClient()
	defer a.stopLSP()
	c.latest.Store(&lspbridge.ServerStatus{Group: "go", Name: "gopls", State: lspbridge.Running})
	c.helperClosed()
	failure := c.latest.Load()
	if failure.State != lspbridge.Failed || failure.Reason == "" {
		t.Fatal(failure)
	}
	idle := &lspbridge.ServerStatus{Group: "go", Name: "gopls", State: lspbridge.Idle}
	c.latest.Store(idle)
	c.helperClosed()
	if c.latest.Load() != idle {
		t.Fatal("normal idle exit appeared as a crash")
	}
}

func TestServerPopupFitsMinimumWindow(t *testing.T) {
	a := keyApp(t, regularMode, "package main")
	a.w, a.h, a.prefs.EnableLSP, a.TrustLSP = 540, 300, true, true
	prepareStatusPainter(a)
	c := a.languageClient()
	defer a.stopLSP()
	c.status = &lspbridge.ServerStatus{
		Group: "go", Name: "gopls", State: lspbridge.Failed,
		Path:   strings.Repeat("/long/path", 40) + "/gopls",
		Reason: "Cannot start. " + strings.Repeat("Long error message. ", 100),
	}
	a.drawStatus()
	l := a.serverLayout()
	b := l.panel
	if b.x < 0 || b.y < 0 || b.x+b.w > a.w || b.y+b.h > a.contentBottom() || !strings.Contains(strings.Join(l.lines, " "), "Cannot start.") {
		t.Fatal("panel lost its reason or extends outside the window", l)
	}
	for _, line := range l.lines {
		if a.width(&a.small, line) > b.w-32 {
			t.Fatal("overflowing server detail", line)
		}
	}
	c.status = &lspbridge.ServerStatus{Group: "go", Name: "gopls", State: lspbridge.Idle}
	if idle := a.serverLayout(); idle.action != "Start" || idle.buttons[serverToggle] != l.buttons[serverToggle] {
		t.Fatal("idle state moved the switch or lost the start action", idle)
	}
}

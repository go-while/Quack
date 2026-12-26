package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEmptyEditorStableWhenGitStatusArrives(t *testing.T) {
	a := scrollApp()
	a.Tabs = nil
	a.w, a.h, a.scale = 1190, 790, 1
	a.palette = &themes[0]
	a.full()
	// Seed the cached masks so the real empty-editor layout can run without GL.
	a.logos[iconProjectDuck][0] = box{w: projectDuckSize, h: projectDuckSize}
	a.disks[4] = box{w: 8, h: 8}
	glyphs := make(map[rune]glyph)
	for r := ' '; r <= '~'; r++ {
		glyphs[r] = glyph{at: box{w: 7, h: 12}, advance: 7}
	}
	a.ui.glyphs, a.small.glyphs, a.strong.glyphs = glyphs, glyphs, glyphs
	a.codeView()
	first := a.list
	a.list = nil
	a.git.branch = "main"
	a.codeView()
	if len(first) == 0 || !slices.Equal(first, a.list) {
		t.Fatal("empty editor shifted when the Git status bar appeared")
	}
}

func TestRecentProjects(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	if w := newWelcome(); len(w.projects) != 0 || w.message != "" {
		t.Fatal(w)
	}
	if _, err := os.Stat(filepath.Join(state, "quack")); !os.IsNotExist(err) {
		t.Fatal("welcome should not create a project session")
	}
	project := func(i int) string { return filepath.Join(state, fmt.Sprintf("Project %d", i)) }
	for i := 0; i < 32; i++ {
		must(t, rememberProject(project(i)))
	}
	must(t, rememberProject("ssh:dev@host:/work/app/"))
	must(t, rememberProject(project(5)))
	must(t, rememberProject("ssh://dev@host/work/app"))
	for _, bad := range []string{"", "relative", "ssh://dev:secret@host/app", "ssh://-option/app"} {
		if rememberProject(bad) == nil {
			t.Fatal("accepted invalid project", bad)
		}
	}
	list, err := loadRecent()
	must(t, err)
	if len(list) != 30 || list[0] != (recentProject{root: "ssh://dev@host/work/app", name: "app", remote: true}) {
		t.Fatal(list)
	}
	for i, n := range []int{5, 31, 30, 29} {
		if list[i+1].root != project(n) || list[i+1].remote {
			t.Fatal(i, list)
		}
	}
	if list[28].root != project(4) || list[29].root != project(3) {
		t.Fatal("wrong oldest projects", list[28:])
	}
	index := filepath.Join(state, "quack", "recent.json")
	info, err := os.Stat(index)
	must(t, err)
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatal(info.Mode())
	}
	must(t, os.WriteFile(index, []byte("["), 0600))
	if w := newWelcome(); w.message == "" {
		t.Error("corrupt index went unnoticed")
	}
	must(t, rememberProject(project(1)))
	if w := newWelcome(); len(w.projects) != 1 || w.projects[0].root != project(1) {
		t.Fatal(w)
	}
}

func TestWelcomeOpenFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	file := filepath.Join(root, "example.go")
	must(t, os.WriteFile(file, []byte("package main"), 0600))
	s, name, err := openProject(file)
	must(t, err)
	if s.root != root || name != "example.go" {
		t.Fatal(s.root, name)
	}
	if result := openWelcomeFolder(ctx, root); result.err == nil || result.session != nil {
		t.Fatal("reopened locked folder")
	}
	s.close()
	if result := openWelcomeFolder(ctx, ""); result != (projectResult{}) {
		t.Fatal("picker cancellation should do nothing", result)
	}
	for _, path := range []string{".", file, filepath.Join(root, "missing")} {
		if result := openWelcomeFolder(ctx, path); result.err == nil || result.session != nil {
			t.Fatal("expected to stay on welcome", path)
		}
	}
	result := openWelcomeFolder(ctx, root)
	must(t, result.err)
	defer result.session.close()
	if result.session.title() != filepath.Base(root) {
		t.Fatal(result.session.title())
	}
}

func TestWelcomeSSH(t *testing.T) {
	root, raw := sshFixture(t)
	must(t, rememberProject(raw))
	a := &app{welcome: newWelcome()}
	a.chooseProject(context.Background(), firstRecent)
	result := <-a.welcome.pending
	must(t, result.err)
	defer result.session.close()
	if result.session.remote == nil || result.session.remote.root != root || result.session.root != raw {
		t.Fatal("lost SSH destination")
	}
}

func TestWelcomeWithoutRecentProjects(t *testing.T) {
	a := scrollApp()
	for _, size := range [][2]int{{540, 300}, {860, 620}, {1191, 790}} {
		a.w, a.h = size[0], size[1]
		a.welcome = &welcomeScreen{}
		l := a.welcomeLayout()
		if l.list != (box{}) || l.divider != (box{}) || l.limit != 0 {
			t.Fatal("empty history reserved space for Recent", l)
		}
		for id, b := range map[int]box{welcomeFolder: l.button, welcomeRemote: l.remote} {
			if b.x+b.w/2 != a.w/2 || l.hit(a.w/2, b.y+b.h/2, 0) != id {
				t.Fatal("centered button and click target disagree", size, b)
			}
		}
		a.welcome.projects = []recentProject{{name: "example"}}
		l = a.welcomeLayout()
		if l.button.x+l.button.w >= l.divider.x || l.hit(l.list.x+1, l.list.y+1, 1) != firstRecent {
			t.Fatal("first project should restore the two-column layout", l)
		}
	}
}

func TestWelcomeRecentScroll(t *testing.T) {
	a := scrollApp()
	a.w, a.h = 860, 620
	a.welcome = &welcomeScreen{projects: make([]recentProject, 5)}
	if l := a.welcomeLayout(); l.limit != 0 || l.list.h != 5*recentHeight {
		t.Fatal("five projects should fit without scrolling", l)
	}
	a.welcome.projects = make([]recentProject, 30)
	for _, size := range [][2]int{{1440, 8}, {1080, 8}, {790, 6}, {620, 5}} {
		a.h = size[0]
		rows := size[1]
		l := a.welcomeLayout()
		if l.list.h != rows*recentHeight || l.limit != (30-rows)*recentHeight || l.hit(l.list.x, l.list.y+l.list.h, 30) != 0 {
			t.Fatal("unexpected number of visible or clickable rows", size, l)
		}
	}
	a.welcome.selected = firstRecent + 4
	a.welcomeEvent(event{kind: evKey, key: "Down"})
	if !a.scrolling() || a.welcomeLayout().offset != 0 {
		t.Fatal("expected keyboard reveal to animate")
	}
	a.animateScroll(a.wheel.input.Add(time.Second))
	if l := a.welcomeLayout(); l.offset != recentHeight || a.welcome.selected != firstRecent+5 {
		t.Fatal("keyboard did not reveal the sixth project", l)
	}
	a.welcomeEvent(event{kind: evWheel, dy: -100})
	a.animateScroll(a.wheel.input.Add(time.Second))
	l := a.welcomeLayout()
	if l.offset != l.limit || l.hit(l.list.x, l.list.y+l.list.h-1, 30) != firstRecent+29 {
		t.Fatal("last project unreachable", l)
	}
}

func TestRecentScrollbar(t *testing.T) {
	a := scrollApp()
	a.w, a.h, a.win = 860, 620, &window{}
	a.welcome = &welcomeScreen{projects: make([]recentProject, 12)}
	l := a.welcomeLayout()
	x := l.track.x + l.track.w/2
	send := func(kind, x, y int) {
		t.Helper()
		if id := a.welcomeEvent(event{kind: kind, button: 1, x: x, y: y}); id != 0 {
			t.Fatal("scrollbar activated a project", id)
		}
	}
	y := l.track.y + l.track.h - scrollArrowH/2
	send(evDown, x, y)
	send(evUp, x, y)
	start := a.arrow.start
	a.animateArrow(start.Add(arrowSlide / 2))
	if a.welcomeLayout().offset != recentHeight/2 {
		t.Fatal("recent project click did not animate")
	}
	a.animateArrow(start.Add(arrowSlide))
	if a.welcomeLayout().offset != recentHeight || a.drag != "" {
		t.Fatal("expected to scroll one recent project")
	}
	send(evDown, x, y)
	start = a.arrow.start
	a.animateArrow(start.Add(arrowDelay + 75*time.Millisecond))
	held := a.welcomeLayout().offset
	a.welcomeEvent(event{kind: evWindow, button: focusLost})
	a.animateArrow(start.Add(time.Second))
	if held <= 2*recentHeight || a.welcomeLayout().offset != held {
		t.Fatal("recent project hold or focus loss failed")
	}
	top, h := l.recent.thumb()
	send(evDown, x, top+h/2)
	send(evMouse, l.list.x+40, y)
	send(evUp, l.list.x+40, y)
	if !a.scrolling() || a.welcomeLayout().offset != held {
		t.Fatal("recent project drag should animate from the held position")
	}
	a.animateScroll(a.wheel.input.Add(time.Second))
	if a.welcomeLayout().offset != l.limit || a.drag != "" {
		t.Fatal("failed to drag to the last project")
	}
}

func TestWelcomeControls(t *testing.T) {
	a := scrollApp()
	a.w, a.h = 860, 620
	a.welcome = &welcomeScreen{projects: make([]recentProject, 10)}
	for _, style := range []frameStyle{systemFrame, macFrame, customFrame} {
		a.win = &window{style: style, layoutScale: 1}
		a.strip = a.welcomeBar()
		for id, area := range a.strip.buttons {
			if (area.w > 0) != (style == customFrame && barButton(id) >= minimizeButton) {
				t.Fatal(style, id, area)
			}
		}
		if (a.strip.drag.x > 0) != (style == macFrame) || !a.strip.drag.has(400, 18) {
			t.Fatal(style, a.strip.drag)
		}
	}
	l := a.welcomeLayout()
	if l.limit != 5*recentHeight || l.button.x+l.button.w >= l.divider.x || l.list.x <= l.divider.x {
		t.Fatal(l)
	}
	click := func(b box, dy int) int {
		e := event{kind: evDown, button: 1, x: b.x + 8, y: b.y + 8}
		a.welcomeEvent(e)
		e.kind, e.y = evUp, e.y+dy
		return a.welcomeEvent(e)
	}
	if click(l.button, 0) != welcomeFolder || click(l.remote, 0) != welcomeRemote ||
		click(l.list, 0) != firstRecent || click(l.list, recentHeight) != 0 {
		t.Fatal("unexpected project on mouse release")
	}
	a.w, a.h = 540, 300
	a.welcomeEvent(event{kind: evKey, key: "Up"})
	a.animateScroll(a.wheel.input.Add(time.Second))
	l = a.welcomeLayout()
	if l.limit <= 0 || l.offset != l.limit || a.welcomeEvent(event{kind: evKey, key: "Return"}) != firstRecent+9 {
		t.Fatal("keyboard did not reveal final project", l)
	}
	a.welcomeEvent(event{kind: evWheel, dy: 20})
	a.animateScroll(a.wheel.input.Add(time.Second))
	if a.welcomeLayout().offset != 0 || click(l.list, 0) != firstRecent {
		t.Fatal("first project unreachable")
	}
	if a.welcomeEvent(event{kind: evKey, ctrl: true, key: "O"}) != welcomeFolder {
		t.Error("Open folder shortcut")
	}
	a.welcome.pending = make(chan projectResult, 1)
	if click(l.list, 0) != 0 {
		t.Fatal("opened twice")
	}
	click(a.strip.buttons[closeButton], 0)
	if !a.quit {
		t.Fatal("close button ignored")
	}
}

func TestWelcomeRemoteDialog(t *testing.T) {
	a := scrollApp()
	a.w, a.h = 540, 300
	a.welcome = &welcomeScreen{}
	ctx := context.Background()
	key := func(k string) int { return a.welcomeEvent(event{kind: evKey, key: k}) }
	key("Tab")
	key("Tab")
	if id := key("Return"); id != welcomeRemote {
		t.Fatal("Open remote is not below Open folder")
	}
	a.chooseProject(ctx, welcomeRemote)
	if a.form() != &a.field || !a.disabledPart(connectRemote) {
		t.Fatal("remote dialog needs an initially focused field")
	}
	for _, invalid := range []string{t.TempDir(), "ssh://dev:secret@host/app", "ssh://host"} {
		a.welcomeEvent(event{kind: evKey, ctrl: true, key: "A"})
		a.welcomeEvent(event{kind: evText, key: invalid})
		a.chooseProject(ctx, key("Return"))
		if a.welcome.pending != nil || a.welcome.message == "" || a.field.text != invalid || a.form() != &a.field {
			t.Fatal("invalid address should stay editable")
		}
	}
	key("Escape")
	if a.quit || a.dialog != "" || a.field.text != "" || a.welcome.message != "" {
		t.Fatal("Escape should dismiss only the dialog and clear the address")
	}
}

func TestOpenRemoteAndSearch(t *testing.T) {
	root, raw := sshFixture(t)
	a := scrollApp()
	a.w, a.h = 860, 620
	a.welcome = newWelcome()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.chooseProject(ctx, welcomeRemote)
	a.welcomeEvent(event{kind: evText, key: " " + raw + " "})
	b := a.dialogLayout().parts[connectRemote]
	e := event{kind: evDown, x: b.x + 4, y: b.y + 4, button: 1}
	a.welcomeEvent(e)
	e.kind = evUp
	if id := a.welcomeEvent(e); id != welcomeRemote {
		t.Fatal("Open did not submit the URL")
	}
	a.chooseProject(ctx, welcomeRemote)
	if a.welcome.pending == nil || !a.disabledPart(connectRemote) {
		t.Fatal("expected a single pending connection")
	}
	result := <-a.welcome.pending
	must(t, result.err)
	defer result.session.close()
	if result.session.remote.root != root {
		t.Fatal("wrong remote folder")
	}
	a.session = a.finishWelcomeOpen(result)
	if a.session == nil || a.dialog != "" || a.field.text != "" {
		t.Fatal("connection should clear the dialog")
	}
	a.loadProject("")
	a.typed("needle")
	if a.search.text != "needle" || a.startSearch.IsZero() {
		t.Fatal("typing after connecting should search the project")
	}
}

func TestFolderSearchAutofocus(t *testing.T) {
	a := previewApp(t)
	a.loadProject("a.go")
	if a.focus != "code" || a.doc() == nil {
		t.Fatal("explicit file should focus the editor")
	}
	a.loadProject("")
	a.typed("needle")
	if a.search.text != "needle" || a.quick || a.doc().dirty() {
		t.Fatal("opening a folder should focus project search even with restored tabs")
	}
	a.key(event{key: "Escape"})
	if a.focus != "code" {
		t.Fatal("Escape did not return focus to the editor")
	}
}

func TestDesktopFolderPicker(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("uses a native modal dialog")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(bin, "missing"))
	t.Setenv("XDG_CURRENT_DESKTOP", "GNOME")
	w := &window{}
	ctx := context.Background()
	if _, err := w.pickFolder(ctx); err == nil {
		t.Fatal("missing helpers and desktop portal")
	}
	must(t, os.WriteFile(filepath.Join(bin, "zenity"), []byte("#!/bin/sh\necho warning >&2\nexit 1\n"), 0700))
	must(t, os.WriteFile(filepath.Join(bin, "kdialog"), []byte("#!/bin/sh\necho '/tmp/My Folder'\n"), 0700))
	if name, err := w.pickFolder(ctx); name != "" || err != nil {
		t.Fatal("cancel", name, err)
	}
	t.Setenv("XDG_CURRENT_DESKTOP", "KDE")
	if name, err := w.pickFolder(ctx); name != "/tmp/My Folder" || err != nil {
		t.Fatal(name, err)
	}
}

func TestRecentRemoteKeepsHost(t *testing.T) {
	a := scrollApp()
	a.small.glyphs = make(map[rune]glyph)
	for _, r := range "sh:/devbox.example.com/home/me/work/projects/quack…" {
		a.small.glyphs[r] = glyph{advance: 7}
	}
	item := recentProject{root: "ssh://devbox.example.com/home/me/work/projects/quack", remote: true}
	if got := a.recentPath(item, 1000); got != "devbox.example.com:/home/me/work/projects/quack" {
		t.Fatal(got)
	}
	if got := a.recentPath(item, 230); !strings.HasPrefix(got, "devbox.example.com:/…") || !strings.HasSuffix(got, "/quack") {
		t.Fatal(got)
	}
}

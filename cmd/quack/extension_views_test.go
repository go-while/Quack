package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const viewExtension = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts",
	"commands":{"go":{"title":"Go"}},"views":{"list":{"title":"Things"}},"permissions":{"documents":"edit"}}`

func viewCommand(a *app) command {
	i := slices.IndexFunc(a.extensions.commands, func(c extensionCommand) bool { return c.view })
	return a.extensions.commands[i].command
}

// The next call that Quack made, answered with data.
func answerQuack(t *testing.T, a *app, c *extensionClient, method string, data any) extbridge.Run {
	t.Helper()
	select {
	case m := <-c.out:
		var q extbridge.Run
		must(t, json.Unmarshal(m.Data, &q))
		if m.Kind != extbridge.Call || m.Method != method {
			t.Fatalf("expected %s, got %+v", method, m)
		}
		if data != nil {
			c.post(c.handle(extbridge.Message{ID: m.ID, Kind: extbridge.Reply, Data: extbridge.Data(data)}))
			a.pollExtensions(time.Now())
		}
		return q
	default:
		t.Fatal("Quack made no call for ", method)
	}
	return extbridge.Run{}
}

func openTestView(t *testing.T) (*app, *extensionClient) {
	a := manifestApp(t, viewExtension)
	prepareStatusPainter(a)
	a.files, a.italic, a.code, a.strong = a.small, a.small, a.small, a.small
	a.allowTestExtension()
	c := connectExtension(a)
	a.runCommand(viewCommand(a))
	if !a.viewShown() || a.focus != extensionFocus || a.extensions.view.rows[0].note != "Loading…" {
		t.Fatal("no view")
	}
	return a, c
}

var testItems = []extbridge.Item{
	{ID: "a", Label: "Folder", Icon: "folder", Expandable: true},
	{ID: "b", Label: "Leaf\nx", Note: "2 days", Icon: "dot", Color: "green", Menu: []extbridge.ItemAction{{ID: "copy", Label: "Copy"}}},
}

func viewLabels(v *extensionView) (list []string) {
	for _, r := range v.rows {
		if r.node == nil {
			list = append(list, strings.Repeat(" ", r.depth)+r.note)
		} else {
			list = append(list, strings.Repeat(" ", r.depth)+r.node.Label)
		}
	}
	return list
}

func TestExtensionView(t *testing.T) {
	a, c := openTestView(t)
	v := a.extensions.view
	want := func(list ...string) {
		t.Helper()
		if got := viewLabels(v); !slices.Equal(got, list) {
			t.Fatalf("%q, expected %q", got, list)
		}
		a.sidebar()
	}
	key := func(k string) { a.key(event{kind: evKey, key: k}) }
	if q := answerQuack(t, a, c, extbridge.ListItems, testItems); q.View != "list" || q.Item != "" || q.Root != a.root {
		t.Fatalf("%+v", q)
	}
	want("Folder", "Leaf x")
	key("Right")
	want("Folder", " Loading…", "Leaf x")
	if q := answerQuack(t, a, c, extbridge.ListItems, []extbridge.Item{{ID: "a/1", Label: "One"}}); q.Item != "a" {
		t.Fatalf("%+v", q)
	}
	want("Folder", " One", "Leaf x")
	key("Down")
	key("Left")
	if v.selected != "a" {
		t.Fatal("not at the parent", v.selected)
	}
	key("End")

	// Opening runs open. Another item cancels it.
	key("Return")
	first := v.opening
	if q := answerQuack(t, a, c, extbridge.OpenItem, nil); q.Item != "b" || a.extensions.runs[first] == nil {
		t.Fatalf("%+v", q)
	}
	key("Up")
	key("Return")
	if m := <-c.out; m.Kind != extbridge.Cancel || m.ID != first || a.extensions.runs[first] != nil {
		t.Fatalf("%+v", m)
	}
	answerQuack(t, a, c, extbridge.OpenItem, nil)

	// The menu of a row, with the mouse.
	l := a.viewLayout()
	a.mouse(event{kind: evDown, button: 3, x: 50, y: l.list.origin() + 2*l.list.stride + 5, clicks: 1})
	if a.treeMenu == nil || len(a.treeMenu.actions) != 1 || v.selected != "b" {
		t.Fatal("no menu")
	}
	a.treeMenu.actions[0].run()
	a.treeMenu = nil
	if q := answerQuack(t, a, c, extbridge.RunAction, nil); q.Item != "b" || q.Action != "copy" {
		t.Fatalf("%+v", q)
	}

	// A refresh keeps the rows until the new ones are there, then the
	// expanded and selected items.
	for range 50 {
		sendQuack(c, "views.refresh", extbridge.Run{View: "list"})
	}
	a.pollExtensions(time.Now())
	if v.refreshAt.IsZero() || a.extensionWait() > 250 {
		t.Fatal("no refresh", a.extensionWait())
	}
	a.pollExtensions(time.Now().Add(time.Second))
	want("Folder", " One", "Leaf x")
	asked := 0
	var id uint64
	for len(c.out) > 0 {
		if m := <-c.out; m.Method == extbridge.ListItems {
			asked, id = asked+1, m.ID
		}
	}
	if asked != 1 {
		t.Fatal("asked", asked, "times")
	}
	c.post(c.handle(extbridge.Message{ID: id, Kind: extbridge.Reply, Data: extbridge.Data([]extbridge.Item{{ID: "new", Label: "New"}, testItems[0], testItems[1]})}))
	a.pollExtensions(time.Now())
	want("New", "Folder", " One", "Leaf x")
	if v.selected != "b" || v.at != 3 {
		t.Fatal("lost the selection", v.selected, v.at)
	}
	answerQuack(t, a, c, extbridge.ListItems, []extbridge.Item{})
	want("New", "Folder", " Nothing here", "Leaf x")

	// Too many or broken items show an error, and the rows stay.
	key("Home")
	a.refreshView(v)
	answerQuack(t, a, c, extbridge.ListItems, []extbridge.Item{{ID: "x"}, {ID: "x"}})
	if !v.rows[0].bad || len(v.rows) != 5 {
		t.Fatal(viewLabels(v))
	}

	// Git Changes and search cover it. Typing doesn't reach the file.
	text := contents(a.doc().root)
	a.typed("z")
	key("Backspace")
	key("Delete")
	if contents(a.doc().root) != text {
		t.Fatal("edited the file behind")
	}
	a.focus = "search"
	a.search.set("one")
	if a.viewShown() {
		t.Fatal("covers the results")
	}
	a.clearSearch()
	if !a.viewShown() {
		t.Fatal("did not come back")
	}
	a.focus = "tree"
	key("Escape")
	if a.extensions.view != nil || a.focus != "tree" {
		t.Fatal("still open", a.focus)
	}
	a.sidebar()
}

func TestExtensionViewWithoutHost(t *testing.T) {
	a, c := openTestView(t)
	v := a.extensions.view
	a.extensionsStopped(c, "it broke")
	if !v.rows[0].bad || a.extensions.crashes["test.ext"] != 1 {
		t.Fatal(viewLabels(v), a.extensions.crashes)
	}
	c = connectExtension(a)
	a.key(event{kind: evKey, key: "Return"})
	answerQuack(t, a, c, extbridge.ListItems, testItems)
	if len(v.rows) != 2 || v.rows[0].bad {
		t.Fatal(viewLabels(v))
	}
	// Taking the permission back closes it.
	a.disallowExtension(a.extensions.installed[0])
	if a.extensions.view != nil || a.extensions.client != nil {
		t.Fatal("still there")
	}
}

func TestExtensionPage(t *testing.T) {
	a, c := openTestView(t)
	answerQuack(t, a, c, extbridge.ListItems, testItems)
	a.extensions.runs[1].origin = a.extensionOrigin()
	var b strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&b, "Line %d with a few more words\n", i)
	}
	text := "Title link\n" + b.String()
	page := extbridge.Page{Run: 1, Title: "First", Text: text, Runs: []lspbridge.HoverRun{{Start: 0, End: 6, Style: lspbridge.Heading}, {Start: 6, End: 10, URL: "https://example.com/"}}}
	d := a.doc()
	if r := askQuack(t, a, c, "ui.showPage", page); r.Error != nil || a.page() == nil {
		t.Fatal(r.Error)
	}
	if a.doc() != nil || a.fileTabSelected() || a.focus != extensionFocus {
		t.Fatal("the file is still in front", a.focus)
	}
	p := a.page()
	a.codeView()
	if p.card.lines == nil || p.card.lines[0].cells[7].link != "https://example.com/" || a.extensionWait() != 1 {
		t.Fatal("not measured")
	}
	// It goes on between frames, without holding any of them up.
	slowest := time.Duration(0)
	for p.measuring() {
		a.paint = false
		start := time.Now()
		a.pollPage()
		slowest = max(slowest, time.Since(start))
	}
	if len(p.card.lines) != 3001 || slowest > 20*time.Millisecond {
		t.Fatal(len(p.card.lines), slowest)
	}
	for i, line := range p.card.lines[1:] {
		if got := text[line.start:line.cells[len(line.cells)-1].end]; got != fmt.Sprintf("Line %d with a few more words", i) {
			t.Fatal(i, got)
		}
	}
	a.focus = "code"
	a.key(event{kind: evKey, key: "End"})
	p.card.row = 2000
	a.w -= 100
	a.stopScroll()
	p.card.row = 2000
	a.codeView()
	for p.measuring() {
		a.paint = false
		a.pollPage()
	}
	if p.card.row < 1990 || p.card.row > 2010 {
		t.Fatal("resizing lost the place", p.card.row)
	}
	// A newer version of the page keeps the place too.
	a.extensions.runs[1].origin = a.extensionOrigin()
	if r := askQuack(t, a, c, "ui.showPage", page); r.Error != nil || a.page() == p {
		t.Fatal(r.Error)
	}
	p = a.page()
	a.codeView()
	for p.measuring() {
		a.paint = false
		a.pollPage()
	}
	if p.card.row < 1990 || p.card.row > 2010 {
		t.Fatal("the new version lost the place", p.card.row)
	}
	a.mouse(event{kind: evWheel, x: a.Width + 100, y: 300, dy: 3})
	a.typed("z")
	a.key(event{kind: evKey, key: "Backspace"})
	a.key(event{kind: evKey, key: "S", ctrl: true})
	if a.saving != nil || contents(d.root) != "one\ntwo 🦆 x\n" {
		t.Fatal("keys reach the file")
	}
	a.key(event{kind: evKey, key: "W", ctrl: true})
	if a.page() != nil || a.doc() != d || len(a.Tabs) != 1 {
		t.Fatal("not closed")
	}
	show := func() {
		a.extensions.runs[1].origin = a.extensionOrigin()
		if r := askQuack(t, a, c, "ui.showPage", page); r.Error != nil || a.page() == nil {
			t.Fatal(r.Error)
		}
		a.codeView()
	}
	show()
	x := a.revisionClose()
	a.mouse(event{kind: evDown, button: 1, x: x.x + 5, y: x.y + 5, clicks: 1})
	if a.page() != nil {
		t.Fatal("the button did not close it")
	}
	a.mouse(event{kind: evUp, button: 1, x: x.x + 5, y: x.y + 5})
	// So does opening the file that it covers, in any way.
	for i, open := range []func(){
		func() { a.open("a.txt") },
		func() { a.openLocation("a.txt:2:1") },
		func() { a.key(event{kind: evKey, key: "1", ctrl: true}) },
		func() { a.shortcutAction(event{kind: evKey, key: "P", ctrl: true}); a.openMode("a.txt", true) },
	} {
		show()
		open()
		if a.page() != nil || a.doc() != d {
			t.Fatal("still covers the file", i)
		}
	}
	a.clearSearch()
	show()
	a.open("b.txt")
	if a.page() != nil || a.activeName() != "b.txt" {
		t.Fatal("covers the opened file")
	}
	// The user has moved on, so it stays away.
	if r := askQuack(t, a, c, "ui.showPage", page); r.Error == nil || r.Error.Code != extbridge.UserMoved || a.page() != nil {
		t.Fatal(r.Error)
	}
}

func TestExtensionPageCheck(t *testing.T) {
	long := strings.Repeat("🦆", 5000) // a line without spaces
	for _, text := range []string{"", "a", "\n\n\n", long, "x\n" + long + "\ny", strings.Repeat("a b\n", 1000), strings.Repeat("word ", 3000)} {
		p, err := newExtensionPage(extbridge.Page{Text: text})
		must(t, err)
		var all strings.Builder
		for _, b := range p.blocks {
			if b.start != all.Len() || len(b.text) > 2*pageBlockSize || b.text == "" {
				t.Fatal("bad block", b.start, len(b.text))
			}
			all.WriteString(b.text)
		}
		if all.String() != p.card.text {
			t.Fatal("lost text")
		}
	}
	for _, q := range []extbridge.Page{
		{Text: "abc", Runs: []lspbridge.HoverRun{{Start: 0, End: 4}}},
		{Text: "abc", Runs: []lspbridge.HoverRun{{Start: 2, End: 3}, {Start: 0, End: 1}}},
		{Text: "🦆", Runs: []lspbridge.HoverRun{{Start: 0, End: 1}}},
		{Text: "\xff"},
		{Text: "a", Runs: []lspbridge.HoverRun{{Start: -1, End: 1}}},
		{Text: strings.Repeat("x", 2*extbridge.MaxPage+1)},
	} {
		if _, err := newExtensionPage(q); err == nil {
			t.Fatalf("accepted %v", q.Runs)
		}
	}
	p, err := newExtensionPage(extbridge.Page{Text: strings.Repeat("a b\n", 1000), Runs: []lspbridge.HoverRun{{Start: 100, End: 3900, URL: "u"}}})
	must(t, err)
	covered := 0
	for _, b := range p.blocks {
		for _, r := range b.runs {
			if r.Start < 0 || r.End > len(b.text) {
				t.Fatal(r)
			}
			covered += r.End - r.Start
		}
	}
	if covered != 3800 {
		t.Fatal(covered)
	}
}

func TestExtensionStatus(t *testing.T) {
	a := manifestApp(t, viewExtension)
	prepareStatusPainter(a)
	a.allowTestExtension()
	c := connectExtension(a)
	a.w = 1200
	a.drawStatus()
	language := a.status.language
	askQuack(t, a, c, "ui.setStatus", extbridge.Status{Text: "3 reviews", Command: "go"})
	a.drawStatus()
	v := a.status.extensions[0]
	if v.w == 0 || v.x+v.w > language.x || a.status.language != language || a.status.path.w == 0 {
		t.Fatalf("%+v", v)
	}
	a.mouse(event{kind: evDown, button: 1, x: v.x + 3, y: v.y + 5, clicks: 1})
	if m := <-c.out; m.Method != extbridge.RunCommand {
		t.Fatalf("%+v", m)
	}
	a.w = 700
	if a.drawStatus(); a.status.extensions[0].w != 0 {
		t.Fatal("no room for it")
	}
	a.w = 1200
	askQuack(t, a, c, "ui.setStatus", extbridge.Status{Text: strings.Repeat("🦆", 90)})
	if s := a.extensions.status; len(s) != 1 || len([]rune(s[0].Text)) > 41 {
		t.Fatal(s)
	}
	a.stopExtensions()
	if len(a.extensions.status) != 0 {
		t.Fatal("stays without a host")
	}
}

func TestExtensionShortcuts(t *testing.T) {
	a := manifestApp(t, viewExtension)
	prepareStatusPainter(a)
	must(t, a.saveShortcuts(func(saved map[string]string) { saved["Gone: Command"] = "Ctrl+Alt+J" }))
	m := a.keymap()
	i := slices.IndexFunc(m.commands, func(c command) bool { return c.name == "Test: Go" })
	if i < len(shortcutCommands) || m.commands[i+1].name != "Test: Show Things" {
		t.Fatal("not in the list", i)
	}
	must(t, a.setShortcut(i, "Ctrl+Alt+G"))
	if got := a.commandShortcut(a.extensions.commands[0].command); !strings.Contains(got, "G") {
		t.Fatalf("shows %q", got)
	}
	a.allowTestExtension()
	c := connectExtension(a)
	a.focus = "code"
	a.key(event{kind: evKey, key: "G", ctrl: true, alt: true})
	if m := <-c.out; m.Method != extbridge.RunCommand {
		t.Fatalf("%+v", m)
	}
	// A missing extension keeps its key.
	dir, _ := configFile("extensions/test")
	must(t, os.Rename(dir, dir+".off"))
	must(t, os.Rename(dir+".off", filepath.Join(t.TempDir(), "off")))
	a.scanExtensions()
	waitExtensions(t, a, "the scan", func() bool { return a.extensions.scanning == nil })
	if len(a.keymap().commands) != len(shortcutCommands) {
		t.Fatal("still listed")
	}
	must(t, a.setShortcut(0, "Ctrl+Alt+K"))
	var saved map[string]string
	must(t, readConfig(shortcutsFile, &saved))
	if saved["Test: Go"] != "Ctrl+Alt+G" || saved["Gone: Command"] != "Ctrl+Alt+J" {
		t.Fatal(saved)
	}
}

func TestExtensionSettings(t *testing.T) {
	a := manifestApp(t, viewExtension)
	prepareStatusPainter(a)
	a.files, a.strong, a.heading = a.small, a.small, a.small
	a.tabMask = box{w: 112, h: 3 * (a.barHeight() - tabTop)}
	dir := filepath.Join(t.TempDir(), "other")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "quack.json"), []byte(strings.ReplaceAll(viewExtension, "test.ext", "test.other")), 0o600))
	a.addExtensionFolder(dir)
	waitExtensions(t, a, "the folder", func() bool { return a.extensions.scanning == nil })
	if len(a.extensions.installed) != 2 || len(a.extensions.problems) != 2 { // both commands have taken names
		t.Fatal(len(a.extensions.installed), a.extensions.problems)
	}
	a.runCommand(command{id: manageExtensions})
	if a.settings == nil || a.settings.group != extensionsSettings {
		t.Fatal("not in Settings")
	}
	draw := func() {
		a.settings.controls = nil
		a.extensionSettings(settingsColumn{x: 100, y: 100, w: 760, columns: 2})
	}
	draw()
	press := func(id setting) {
		t.Helper()
		i := slices.IndexFunc(a.settings.controls, func(c settingControl) bool { return c.id == id })
		if i < 0 {
			t.Fatal("no control", id)
		}
		b := a.settings.controls[i]
		defer draw()
		for _, kind := range []int{evDown, evUp} {
			a.settingsMouse(event{kind: kind, button: 1, x: b.x + 5, y: b.y + 5, clicks: 1})
		}
	}
	press(firstInstalled + permissionsControl)
	if a.settings == nil || a.picker == nil || !slices.ContainsFunc(a.picker.menu, func(m menuAction) bool { return m.label == a.extensions.installed[0].Permissions.Describe()[0] }) {
		t.Fatal("the permissions are not shown")
	}
	a.key(event{key: "Return"})
	if a.picker != nil || a.Extensions["test.ext"] != "" {
		t.Fatal("looking at the permissions must change nothing")
	}

	i := slices.IndexFunc(a.settings.controls, func(c settingControl) bool { return c.id == firstInstalled })
	b := a.settings.controls[i]
	for _, kind := range []int{evDown, evUp} {
		a.settingsMouse(event{kind: kind, button: 1, x: b.x + 5, y: b.y + 5, clicks: 1})
	}
	if a.Extensions["test.ext"] != "" || a.picker == nil || a.settings == nil {
		t.Fatal("allowed without the list of permissions, or left Settings")
	}
	pickMenu(t, a, "Allow ")
	if a.Extensions["test.ext"] == "" || a.settings == nil || a.settings.group != extensionsSettings {
		t.Fatal("not allowed")
	}
	draw()
	press(firstInstalled)
	if a.Extensions["test.ext"] != "" {
		t.Fatal("still allowed")
	}
	press(firstInstalled + extensionControls + removeControl)
	waitExtensions(t, a, "the removal", func() bool { return a.extensions.scanning == nil })
	if len(a.extensions.installed) != 1 || a.settings == nil {
		t.Fatal("still loaded")
	}
	if _, err := os.Stat(filepath.Join(dir, "quack.json")); err != nil {
		t.Fatal("unloading must keep the folder", err)
	}
	draw()
}

func TestWorldExtensionView(t *testing.T) {
	a, c := openTestView(t)
	answerQuack(t, a, c, extbridge.ListItems, testItems)
	v := a.extensions.view
	v.expanded["a"] = true
	a.selectView(v, 1)
	b, err := json.Marshal(a.captureWorld())
	must(t, err)
	w := new(world)
	must(t, json.Unmarshal(b, w))
	open := func() *app {
		b := manifestApp(t, viewExtension)
		prepareStatusPainter(b)
		b.files = b.small
		b.allowTestExtension()
		scan := b.extensions.extensionScan
		b.extensions.extensionScan = extensionScan{}
		connectExtensionLater := make(chan extensionScan, 1)
		b.extensions.scanning = connectExtensionLater
		b.restoreWorld(w)
		if !b.viewShown() || b.focus != extensionFocus || b.extensions.view.title != "Things" {
			t.Fatal("no place for it", b.focus)
		}
		b.sidebar()
		connectExtensionLater <- scan
		return b
	}
	n := open()
	now := time.Now()
	n.extensions.input = now
	n.pollExtensions(now)
	if n.extensions.client != nil || n.extensions.view.ext == nil || n.extensionWait() > 1100 {
		t.Fatal("loads at once", n.extensionWait())
	}
	c = newExtensionClient()
	n.extensions.client, n.extensions.runs, n.extensions.loads = c, map[uint64]*extensionRun{}, map[uint64]viewLoad{}
	n.extensions.input = now.Add(time.Second) // still typing
	n.pollExtensions(now.Add(1500 * time.Millisecond))
	if len(c.out) != 0 {
		t.Fatal("loads while the user types")
	}
	n.pollExtensions(now.Add(2100 * time.Millisecond))
	answerQuack(t, n, c, extbridge.ListItems, testItems)
	if q := answerQuack(t, n, c, extbridge.ListItems, []extbridge.Item{{ID: "a/1", Label: "One"}}); q.Item != "a" || n.extensions.view.at != 2 {
		t.Fatal(q, n.extensions.view.at)
	}

	// Without the approval it goes away.
	n = open()
	n.Extensions = nil
	n.pollExtensions(time.Now())
	if n.extensions.view != nil || n.focus == extensionFocus {
		t.Fatal("still there")
	}
}

func TestExtensionFolderPicker(t *testing.T) {
	a := manifestApp(t, viewExtension)
	real := pickExtensionFolder
	defer func() { pickExtensionFolder = real }()
	dir := filepath.Join(t.TempDir(), "other")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "quack.json"), []byte(strings.ReplaceAll(viewExtension, "test.ext", "test.other")), 0o600))
	a.manageExtensions()
	calls := 0
	choose := func(name string, err error) {
		t.Helper()
		calls = 0
		pickExtensionFolder = func(*app, context.Context) (string, error) { calls++; return name, err }
		a.changeExtensionSetting(loadFolderSetting)
		a.changeExtensionSetting(loadFolderSetting) // a second click opens no other one
		waitExtensions(t, a, "the picker", func() bool { return a.extensions.chosen == nil && a.extensions.scanning == nil })
		if calls != 1 || a.settings == nil {
			t.Fatal(calls, "left Settings")
		}
	}
	choose("", nil) // cancelled
	if len(a.extensions.installed) != 1 || a.picker != nil {
		t.Fatal("a cancelled picker did something")
	}
	choose(dir, nil)
	if a.extensions.byID("test.other") == nil || a.picker != nil {
		t.Fatal("not loaded", a.notice)
	}

	// Without a picker, type the path on top of Settings.
	choose("", errors.New("no portal"))
	if a.picker == nil {
		t.Fatal("no way to enter it")
	}
	a.typed("/x")
	if a.picker.field.text != "/x" {
		t.Fatal(a.picker.field.text)
	}
	press(a, "Escape", 0)
	if a.picker != nil || a.settings == nil {
		t.Fatal("Escape must only close the prompt")
	}

	// Closing the window closes an open picker.
	pickExtensionFolder = func(_ *app, ctx context.Context) (string, error) { <-ctx.Done(); return "", ctx.Err() }
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		a.chooseExtensionFolder()
		a.stopChoosing()
	}
}

// Settings shows all of the text of an extension, at any width.
func TestExtensionTextWraps(t *testing.T) {
	a := manifestApp(t, viewExtension)
	prepareStatusPainter(a)
	a.strong = a.small
	v := a.extensions.installed[0]
	v.Description = strings.Repeat("Many words about this extension. ", 40) + strings.Repeat("x", 300) + " end"
	v.source.URL = "https://example.com/x.git"
	for _, w := range []int{800, 640, 500, 300} {
		c := settingsColumn{w: w, columns: 1}
		row := a.extensionRow(v, c)
		all := strings.ReplaceAll(strings.Join(row.notes, ""), " ", "")
		if !strings.Contains(all, strings.ReplaceAll(v.Description, " ", "")) || strings.Contains(all, "…") {
			t.Fatal(w, "cut", row.notes)
		}
		for _, line := range row.notes {
			if a.width(&a.small, line) > row.width {
				t.Fatal(w, "too wide", line)
			}
		}
		if row.about == "" {
			t.Fatal(w, "the version is not beside a short name")
		}
		// The page has room for every line.
		if h := a.extensionsHeight(c); h < c.extensionsTop()+row.top+(len(row.name)+len(row.notes))*extensionLine+toggleH {
			t.Fatal(w, "the page is too short", h)
		}
	}
	v.Name = strings.Repeat("W", 60)
	c := settingsColumn{w: 300, columns: 1}
	for ; a.extensionRow(v, c).about != ""; v.Name += "W" {
	}
	if row := a.extensionRow(v, c); !strings.HasPrefix(row.notes[0], v.Version) {
		t.Fatal("the version is lost beside a long name", row)
	}
}

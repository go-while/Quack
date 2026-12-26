package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const editorExtension = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts",
	"commands":{"go":{"title":"Go","shortcut":"Ctrl+Alt+G"},"more":{"title":"More","shortcut":"Ctrl+S"},"two":{"title":"Two","shortcut":"Ctrl+Alt+Y 2"}},
	"permissions":{"documents":"read","commands":["save","undo","selectAll","toggleWordWrap","find","nextGitChange"]}}`

func editorApp(t *testing.T) (*app, *extensionClient, func(string, any) extbridge.Message) {
	a := manifestApp(t, editorExtension)
	prepareStatusPainter(a)
	a.allowTestExtension()
	c := connectExtension(a)
	a.extensions.runs[1] = &extensionRun{ext: a.extensions.installed[0], name: "Test: Go", origin: a.extensionOrigin()}
	return a, c, func(method string, q any) extbridge.Message { return askQuack(t, a, c, method, q) }
}

func TestExtensionCommandNames(t *testing.T) {
	for id, name := range extbridge.QuackCommands {
		if !slices.ContainsFunc(shortcutCommands, func(c command) bool { return c.name == name }) {
			t.Error(id, "has no command", name)
		}
	}
}

func TestExtensionRunsCommand(t *testing.T) {
	a, _, ask := editorApp(t)
	run := func(id string) *extbridge.Error {
		return ask("quack.run", extbridge.RunQuack{Run: 1, Command: id}).Error
	}
	d := a.doc()
	if err := run("selectAll"); err != nil || d.main() != (cursor{0, d.root.len()}) {
		t.Fatal(err, d.main())
	}
	d.typeText("x", true)
	a.extensions.runs[1].origin = a.extensionOrigin()
	if err := run("undo"); err != nil || contents(d.root) != "one\ntwo 🦆 x\n" {
		t.Fatal(err, contents(d.root))
	}
	// The sidebar keeps the focus.
	a.focus = "tree"
	a.extensions.runs[1].origin = a.extensionOrigin()
	if err := run("toggleWordWrap"); err != nil || a.focus != "tree" {
		t.Fatal(err, a.focus)
	}
	for _, id := range []string{"redo", "quit"} {
		if err := run(id); err == nil {
			t.Fatal("ran", id)
		}
	}
	if err := run("find"); err != nil || a.dialog == "" {
		t.Fatal(err, "no field")
	}
	if err := run("undo"); err == nil || err.Code != extbridge.UserMoved {
		t.Fatal("ran behind a field", err)
	}
	a.dialog, a.focus = "", "code"
	d.typeText("y", true)
	if err := run("save"); err == nil || err.Code != extbridge.UserMoved {
		t.Fatal("ran after typing", err)
	}
}

func TestExtensionSelects(t *testing.T) {
	a, c, ask := editorApp(t)
	d := a.doc()
	at := func(line, from, to int) extbridge.Range {
		return extbridge.Range{Start: extbridge.Position{Line: line, Character: from}, End: extbridge.Position{Line: line, Character: to}}
	}
	want := []extbridge.Range{at(1, 4, 6), at(0, 0, 3), at(1, 7, 7)}
	if m := ask("documents.select", extbridge.Select{Run: 1, Selections: want}); m.Error != nil {
		t.Fatal(m.Error)
	}
	if len(d.carets) != 3 || d.main() != (cursor{8, 12}) || a.focus != "code" {
		t.Fatal(d.carets)
	}
	var active extbridge.Document
	must(t, json.Unmarshal(ask("documents.active", nil).Data, &active))
	if active.Selection != want[0] || len(active.Selections) != 3 || active.Selections[0] != want[0] {
		t.Fatalf("%+v", active)
	}
	for _, bad := range [][]extbridge.Range{nil, {at(9, 0, 0)}, {at(0, 2, 1)}, {at(0, 0, 2), at(0, 1, 3)}, {at(1, 5, 5)}, make([]extbridge.Range, 1001)} {
		if m := ask("documents.select", extbridge.Select{Run: 1, Selections: bad}); m.Error == nil || len(d.carets) != 3 {
			t.Fatal("selected", len(bad))
		}
	}
	// The user types while the call is on its way.
	sendQuack(c, "documents.select", extbridge.Select{Run: 1, Selections: want[:1]})
	c.take()(a)
	d.set(point(0))
	d.typeText("!", true)
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.UserMoved || d.main() != point(1) {
		t.Fatal("moved the caret of the user", m.Error)
	}
}

func TestExtensionSuggestsShortcut(t *testing.T) {
	a, _, _ := editorApp(t)
	delete(a.extensions.runs, 1)
	bound := func(name string) []string {
		m := a.keymap()
		return m.bound[slices.IndexFunc(m.commands, func(c command) bool { return c.name == name })]
	}
	if got := bound("Test: Go"); !slices.Equal(got, []string{"Ctrl+Alt+G"}) {
		t.Fatal(got)
	}
	if got := bound("Test: Two"); !slices.Equal(got, []string{"Ctrl+Alt+Y 2"}) {
		t.Fatal(got)
	}
	if bound("Test: More") != nil || !slices.Contains(bound("Save File"), "Ctrl+S") {
		t.Fatal("took a key of Quack")
	}
	index := func(name string) int {
		return slices.IndexFunc(a.keymap().commands, func(c command) bool { return c.name == name })
	}
	must(t, a.setShortcut(index("Save File"), "Ctrl+Alt+G"))
	if bound("Test: Go") != nil || bound("Test: More") != nil {
		t.Fatal("took a key of the user, or one that Quack has by default")
	}
	must(t, a.resetShortcut(index("Save File")))
	must(t, a.setShortcut(index("Test: Go"), ""))
	if bound("Test: Go") != nil {
		t.Fatal("came back after the user removed it")
	}
	must(t, a.resetShortcut(index("Test: Go")))
	if len(bound("Test: Go")) != 1 {
		t.Fatal("no suggestion after a reset")
	}
}

// Two extensions with the same key: the first one has it.
func TestExtensionShortcutClash(t *testing.T) {
	a, _, _ := editorApp(t)
	dir := filepath.Join(t.TempDir(), "other")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "quack.json"), []byte(strings.NewReplacer("test.ext", "test.other", `"Test"`, `"Other"`).Replace(editorExtension)), 0o600))
	a.addExtensionFolder(dir)
	waitExtensions(t, a, "the folder", func() bool { return a.extensions.scanning == nil })
	m := a.keymap()
	if i, ok := m.keys["Ctrl+Alt+G"]; !ok || m.commands[i].name != "Test: Go" {
		t.Fatal("the key moved")
	}
}

func TestExtensionShortcutKey(t *testing.T) {
	a := manifestApp(t, editorExtension)
	prepareStatusPainter(a)
	a.focus = "code"
	a.key(event{kind: evKey, key: "G", ctrl: true, alt: true})
	if a.picker == nil || !strings.Contains(a.picker.title.label, "Allow Test") {
		t.Fatal("the shortcut did nothing", a.notice)
	}
}

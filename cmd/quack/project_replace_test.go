package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func replaceApp(t *testing.T, files map[string]string) *app {
	t.Helper()
	a := previewApp(t)
	prepareStatusPainter(a)
	a.files, a.ui, a.h = a.small, a.small, 600
	for name, text := range files {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(a.root, name)), 0700))
		must(t, os.WriteFile(filepath.Join(a.root, name), []byte(text), 0600))
	}
	a.rebuild()
	a.focus = "code"
	return a
}

func projectText(t *testing.T, a *app, name string) string {
	t.Helper()
	for _, v := range a.Tabs {
		if v.Name == name && v.doc != nil {
			return contents(v.doc.root)
		}
	}
	b, err := os.ReadFile(filepath.Join(a.root, name))
	must(t, err)
	return string(b)
}

func TestProjectReplace(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "old old\n", "sub/b.go": "an old\r\nline\r\n", "c.go": "none\n"})
	a.open("a.go")
	a.doc().set(cursor{0, 3})
	press(a, "H", ctrl|shift)
	if !a.replacingProject() || a.search.text != "old" || a.focus != replaceFocus {
		t.Fatal("shortcut", a.search.text, a.focus)
	}
	typeKeys(a, "new")
	press(a, "Tab", 0)
	if a.focus != "search" {
		t.Fatal("Tab", a.focus)
	}
	press(a, "Tab", 0)
	press(a, "Return", 0)
	if a.picker != nil {
		t.Fatal("replaced before the search finished")
	}
	settleWorld(t, a)
	if a.matchCount != 3 {
		t.Fatal("matches", a.matchCount)
	}
	press(a, "Return", 0)
	if a.picker == nil || !strings.Contains(a.picker.all[0].name, "3 matches in 2 files") {
		t.Fatal("no confirmation", a.notice)
	}
	press(a, "Escape", 0)
	if projectText(t, a, "a.go") != "old old\n" {
		t.Fatal("canceled replacement changed a file")
	}

	_, button := a.replaceRow()
	clickAt(a, button.x+5, button.y+5)
	press(a, "Return", 0)
	if projectText(t, a, "a.go") != "new new\n" || projectText(t, a, filepath.Join("sub", "b.go")) != "an new\r\nline\r\n" {
		t.Fatal("wrong text", a.notice, projectText(t, a, "a.go"))
	}
	if b, err := os.ReadFile(filepath.Join(a.root, "a.go")); err != nil || string(b) != "old old\n" {
		t.Fatal("wrote to disk", string(b), err)
	}
	if len(a.Tabs) != 2 || !a.Tabs[0].dirty() || !a.Tabs[1].dirty() || a.activeName() != "a.go" {
		t.Fatal("expected two drafts", len(a.Tabs), a.activeName())
	}
	settleWorld(t, a)
	if a.matchCount != 0 {
		t.Fatal("results not refreshed", a.matchCount)
	}
	a.focus = "code"
	press(a, "Z", ctrl)
	if projectText(t, a, "a.go") != "old old\n" {
		t.Fatal("not a single undo step")
	}
	a.focus = replaceFocus
	press(a, "Escape", 0)
	if a.replacingProject() || a.searchOpen() || a.focus != "code" {
		t.Fatal("Escape")
	}
}

func startReplace(t *testing.T, a *app, query, text string) {
	t.Helper()
	a.openProjectReplace()
	a.search.set(query)
	a.projectReplace.field.set(text)
	a.focus = replaceFocus
	a.scheduleSearch()
	settleWorld(t, a)
	press(a, "Return", 0)
}

func TestProjectReplaceRegexp(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "x get(1, 2) get(3, 4)\r\n"})
	a.options.Regexp = true
	startReplace(t, a, `get\((?P<first>\d), (\d)\)`, "$2-${first}$$")
	press(a, "Return", 0)
	// No tab was open.
	if got := projectText(t, a, "a.go"); got != "x 2-1$ 4-3$\r\n" || a.doc() == nil {
		t.Fatalf("got %q %s", got, a.notice)
	}

	a = replaceApp(t, map[string]string{"a.go": "cost\n"})
	startReplace(t, a, "cost", "$1")
	press(a, "Return", 0)
	if got := projectText(t, a, "a.go"); got != "$1\n" {
		t.Fatalf("literal text expanded to %q", got)
	}
}

func TestProjectReplaceChanged(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "old\n", "b.go": "old\n"})
	startReplace(t, a, "old", "new")
	must(t, os.WriteFile(filepath.Join(a.root, "b.go"), []byte("x old\n"), 0600))
	press(a, "Return", 0)
	if len(a.Tabs) != 0 || projectText(t, a, "a.go") != "old\n" || !strings.Contains(a.notice, "Nothing replaced") {
		t.Fatal("partial replacement", len(a.Tabs), a.notice)
	}
}

func TestProjectReplaceSkipsReadOnly(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "old\n", "b.go": "old\n"})
	a.open("a.go")
	a.doc().readOnly = true
	startReplace(t, a, "old", "")
	if !strings.Contains(a.picker.all[0].name, "Delete 2 matches") {
		t.Fatal(a.picker.all[0].name)
	}
	press(a, "Return", 0)
	if projectText(t, a, "a.go") != "old\n" || projectText(t, a, "b.go") != "\n" || !strings.Contains(a.notice, "Skipped 1 file") {
		t.Fatal(a.notice)
	}
}

func TestProjectReplaceLimit(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": strings.Repeat("old\n", maxResults+1)})
	startReplace(t, a, "old", "new")
	if a.picker != nil || !strings.Contains(a.notice, "Too many") {
		t.Fatal("incomplete results replaced", a.notice)
	}
}

func TestReplaceShortcuts(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "one two\n"})
	a.open("a.go")
	a.doc().set(cursor{0, 7})
	press(a, "R", ctrl|alt)
	if a.dialog != "replace" || !a.finder.selection {
		t.Fatal("Replace in Selection", a.dialog)
	}
	press(a, "Escape", 0)
	press(a, "H", ctrl)
	a.field.set("two")
	press(a, "H", ctrl|shift)
	if a.findOpen() || !a.replacingProject() || a.search.text != "two" {
		t.Fatal("from Find", a.dialog, a.search.text)
	}
	press(a, "F", ctrl|shift)
	if a.replacingProject() || a.focus != "search" || a.search.text != "two" {
		t.Fatal("Find in Project keeps the replacement")
	}
}

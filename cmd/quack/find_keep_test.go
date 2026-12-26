package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHideFindOnBlur(t *testing.T) {
	for _, mode := range []string{"find", "replace"} {
		a := keyApp(t, regularMode, "abc abc")
		a.h = 600
		a.prompt(mode)
		a.field.set("abc")
		clickAt(a, a.codeX()+5, a.barHeight()+100)
		if a.findOpen() || a.focus != "code" || a.lastFind != "abc" {
			t.Fatal("Find should close by default", a.dialog, a.focus)
		}
	}
}

func TestKeepFindOnBlur(t *testing.T) {
	for _, h := range []int{300, 600} { // floating and below the code
		for _, mode := range []string{"find", "replace"} {
			a := keyApp(t, regularMode, "abc abc")
			prepareStatusPainter(a)
			a.files = a.small
			a.h, a.prefs.KeepFind = h, true
			must(t, os.WriteFile(filepath.Join(a.root, "b.go"), []byte("abc"), 0600))
			a.prompt(mode)
			a.field.set("abc")
			a.replacement.set("xyz")
			click := func() { clickAt(a, a.codeX()+5, a.editorBottom()-a.findBarHeight()-10) }
			visible := func(focus string) {
				t.Helper()
				a.syncFind()
				if a.findMode() != mode || a.focus != focus || a.field.text != "abc" || a.replacement.text != "xyz" {
					t.Fatal("wrong Find", h, mode, a.findMode(), a.focus, a.field.text, a.replacement.text)
				}
			}
			click()
			visible("code")

			// Keys edit the code.
			a.doc().set(point(0))
			typeKeys(a, "q")
			checkText(t, a, "qabc abc")
			visible("code")

			// Its buttons and Find Next work without taking the focus.
			clickPart(a, nextMatch)
			if c := a.doc().main(); c != (cursor{1, 4}) {
				t.Fatal("next match", c)
			}
			press(a, "F3", 0)
			if c := a.doc().main(); c != (cursor{5, 8}) {
				t.Fatal("F3", c)
			}
			visible("code")

			// The shortcut returns to the query, and another dialog to the panel.
			a.doc().set(point(0))
			press(a, map[string]string{"find": "F", "replace": "H"}[mode], ctrl)
			visible("dialog")
			click()
			press(a, "G", ctrl)
			if a.findOpen() || a.dialog != "goto" {
				t.Fatal("Find covers Go to Line")
			}
			press(a, "Escape", 0)
			visible("code")

			a.open("b.go")
			visible("code")
			a.switchTab(0)
			visible("code")
			a.doc().readOnly = true
			if a.findMode() != "find" {
				t.Fatal("Replace in a read-only file")
			}
			a.doc().readOnly = false

			clickPart(a, queryField)
			visible("dialog")
			click()
			clickPart(a, dismissPanel)
			a.syncFind()
			if a.findOpen() || a.focus != "code" {
				t.Fatal("X did not close Find")
			}

			a.prompt(mode)
			press(a, "Escape", 0)
			a.syncFind()
			if a.findOpen() {
				t.Fatal("Escape did not close Find")
			}

			// Escape in the code closes it too.
			a.prompt(mode)
			click()
			press(a, "Escape", 0)
			if a.findOpen() || a.kept != nil {
				t.Fatal("Escape in the code did not close Find")
			}

			// Turning the setting back on hides a panel without the focus.
			a.prompt(mode)
			click()
			a.prefs.KeepFind = false
			a.syncFind()
			if a.findOpen() {
				t.Fatal("setting ignored")
			}
		}
	}
}

func TestKeepFindProfiles(t *testing.T) {
	a := keyApp(t, vimMode, "abc abc")
	a.h, a.prefs.KeepFind = 600, true
	typeKeys(a, "/abc")
	press(a, "Return", 0)
	a.syncFind()
	if !a.findOpen() || a.focus != "code" || a.doc().main() != point(4) {
		t.Fatal("Vim search", a.focus, a.doc().main())
	}
	typeKeys(a, "n")
	if a.doc().main() != point(0) {
		t.Fatal("n", a.doc().main())
	}
	typeKeys(a, "x")
	checkText(t, a, "bc abc")
	typeKeys(a, "i")
	press(a, "Escape", 0)
	if !a.findOpen() {
		t.Fatal("leaving Insert mode closed Find")
	}
	press(a, "Escape", 0)
	if a.findOpen() {
		t.Fatal("Escape in Normal mode did not close Find")
	}

	a = keyApp(t, emacsMode, "abc abc")
	a.h, a.prefs.KeepFind = 600, true
	press(a, "S", ctrl)
	typeKeys(a, "abc")
	press(a, "G", ctrl)
	a.syncFind()
	if a.findOpen() {
		t.Fatal("canceled Emacs search stayed open")
	}
}

func TestKeepFindSetting(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if defaults().KeepFind {
		t.Fatal("Find should hide by default")
	}
	a := scrollApp()
	a.settings = &settingsPage{}
	a.changeSetting(hideFindOnBlur)
	p, err := loadPreferences()
	must(t, err)
	if !p.KeepFind || !a.prefs.KeepFind {
		t.Fatal("setting not saved")
	}
}

func TestKeepFindSelection(t *testing.T) {
	// Blurring Replace All in Selection closes it instead of leaving selection mode stuck.
	a := keyApp(t, regularMode, "a a a a")
	a.h, a.prefs.KeepFind = 600, true
	a.doc().set(cursor{5, 2})
	press(a, "R", ctrl|alt)
	a.typed("a")
	clickAt(a, a.codeX()+5, a.barHeight()+100)
	a.syncFind()
	if a.findOpen() || a.finder.selection || a.kept != nil {
		t.Fatal("blurred selection replace stayed open", a.dialog, a.finder.selection, a.kept)
	}

	// Completing Replace All in Selection closes it instead of reopening whole-file Replace.
	a.doc().set(cursor{5, 2})
	press(a, "R", ctrl|alt)
	a.typed("a")
	press(a, "Tab", 0)
	a.typed("b")
	clickPart(a, replaceEvery)
	a.syncFind()
	if contents(a.doc().root) != "a b b a" {
		t.Fatal("replacement failed", contents(a.doc().root))
	}
	if a.findOpen() || a.finder.selection || a.kept != nil {
		t.Fatal("completed selection replace stayed open", a.dialog, a.finder.selection, a.kept)
	}

	// Focus moving to another control closes selection replace without stealing focus.
	a.doc().set(cursor{5, 2})
	press(a, "R", ctrl|alt)
	a.focus = "commands"
	a.syncFind()
	if a.findOpen() || a.finder.selection || a.kept != nil || a.focus != "commands" {
		t.Fatal("palette focus left selection replace open", a.dialog, a.finder.selection, a.kept, a.focus)
	}
	// A kept panel before Ctrl+Alt+R does not return after selection replace finishes.
	a.focus = "code"
	a.prompt("replace")
	a.field.set("b")
	a.replacement.set("c")
	clickAt(a, a.codeX()+5, a.barHeight()+100)
	a.doc().set(cursor{5, 2})
	press(a, "R", ctrl|alt)
	a.typed("b")
	press(a, "Tab", 0)
	a.typed("d")
	clickPart(a, replaceEvery)
	a.syncFind()
	if a.findOpen() || a.finder.selection || a.kept != nil {
		t.Fatal("prior kept panel returned", a.dialog, a.finder.selection, a.kept)
	}
}

func TestFindClosesAfterPaletteCommand(t *testing.T) {
	for _, mode := range []string{"find", "replace", "selection"} {
		a := keyApp(t, regularMode, "abc abc")
		a.h = 600
		if mode == "selection" {
			a.doc().set(cursor{0, 3})
			press(a, "R", ctrl|alt)
		} else {
			a.prompt(mode)
		}
		a.openCommands()
		a.picker.field.set("Toggle Word Wrap")
		a.filterCommands()
		a.finishCommands(true)
		// Next key must not panic with nil a.form().
		press(a, "Left", 0)
		if a.findOpen() || a.finder.selection || a.focus != "code" {
			t.Fatal(mode, "dialog stayed open after palette command", a.dialog, a.finder.selection, a.focus)
		}
	}
	// Cancelling the palette after syncFind closed a transient dialog does not restore focus to "dialog".
	a := keyApp(t, regularMode, "abc")
	a.h = 600
	a.prompt("find")
	a.openCommands()
	a.syncFind()
	a.finishCommands(false)
	if a.focus != "code" {
		t.Fatal("focus restored to closed dialog", a.focus)
	}
}

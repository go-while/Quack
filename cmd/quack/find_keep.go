package main

// With KeepFind set, Find stays visible after it loses the focus. The dialog is
// then empty, so that keys and clicks reach everything else as usual. Other
// dialogs share its input field and hide it until they close.
type keptFind struct {
	mode               string // find or replace
	query, replacement string
	hex                bool
}

// Whether Find owns the keyboard, unlike findOpen, which is also true
// while it only stays visible.
func (a *app) findFocused() bool { return a.dialog == "find" || a.dialog == "replace" }

// The visible form of Find, or empty.
func (a *app) findMode() string {
	if a.findFocused() {
		return a.dialog
	}
	k := a.kept
	if k == nil || a.dialog != "" || a.naming != nil || a.session == nil {
		return ""
	}
	d := a.doc()
	if d == nil {
		return ""
	}
	if d.binary() || d.readOnly {
		return "find" // Replace returns with the next editable file
	}
	return k.mode
}

func (a *app) findOpen() bool { return a.findMode() != "" }

// Remember an open Find before anything can hide it, and bring its text back
// after another dialog used the field.
func (a *app) syncFind() {
	if a.findFocused() && (!a.prefs.KeepFind || a.finder.selection) {
		if !a.prefs.KeepFind {
			a.kept = nil
		}
		if a.focus != "dialog" && a.focus != "replacement" && a.focus != "search" {
			a.recordFind()
			a.kept = nil
			a.finder.selection = false
			a.finder.summary = findSummary{}
			a.dialog = ""
		}
		return
	}
	if !a.prefs.KeepFind {
		a.kept = nil
		return
	}
	if a.findFocused() {
		a.keepFind()
		if a.focus != "dialog" && a.focus != "replacement" && a.focus != "search" {
			a.dialog = ""
		}
		return
	}
	if !a.findOpen() {
		return
	}
	k := a.kept
	if a.field.text != k.query {
		a.field.restore(k.query)
	}
	if a.replacement.text != k.replacement {
		a.replacement.restore(k.replacement)
	}
	a.finder.hex = k.hex && a.doc().binary()
	if a.findMode() == "find" {
		a.finder.selection = false
	}
}

func (a *app) keepFind() {
	a.kept = &keptFind{a.dialog, a.field.text, a.replacement.text, a.finder.hex}
}

// Leave Find without closing it when the settings ask for that.
func (a *app) blurFind() {
	if !a.findFocused() {
		return
	}
	if !a.prefs.KeepFind || a.finder.selection {
		a.dialogAction(dismissPanel)
		return
	}
	a.keepFind()
	a.recordFind()
	a.dialogPressed = noPart
	a.dialog, a.focus, a.paint = "", "code", true
}

// Find Next repeats this query later.
func (a *app) recordFind() {
	if q := a.findQuery(); q != "" {
		a.lastFind, a.lastHex = q, a.finder.hex
	}
}

// Return to a Find that stayed visible with its text, unless there is
// a selection to look for.
func (a *app) promptFind(mode string) {
	a.syncFind()
	k := a.kept
	if a.findFocused() || !a.findOpen() {
		k = nil
	}
	a.prompt(mode)
	if k == nil || !a.findFocused() {
		return
	}
	a.replacement.restore(k.replacement)
	if a.field.text == "" && !k.hex {
		a.field.set(k.query)
	}
	a.field.selectAll()
}

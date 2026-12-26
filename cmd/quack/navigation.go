package main

import (
	"path/filepath"
	"strings"
)

// History retains no document trees, source handles or discarded edits.
type location struct {
	name     string
	caret    cursor
	row, col position
}
type locations []location
type navigation struct {
	previous              string
	back, forward, closed locations
	lastEdit              location
}

func (l *locations) push(p location) {
	if p.name == "" {
		return
	}
	s := *l
	if n := len(s); n > 0 && s[n-1].name == p.name && s[n-1].caret == p.caret {
		s[n-1] = p
		return
	}
	if len(s) == 64 {
		s = s[:copy(s, s[1:])]
	}
	*l = append(s, p)
}

func (l *locations) pop() location {
	n := len(*l) - 1
	p := (*l)[n]
	(*l)[n] = location{}
	*l = (*l)[:n]
	return p
}

func (nav *navigation) rename(old, next string) {
	if withinEntry(nav.previous, old) {
		nav.previous = next + nav.previous[len(old):]
	}
	if withinEntry(nav.lastEdit.name, old) {
		nav.lastEdit.name = next + nav.lastEdit.name[len(old):]
	}
	for _, list := range []locations{nav.back, nav.forward, nav.closed} {
		for i, p := range list {
			if p.name == old || strings.HasPrefix(p.name, old+string(filepath.Separator)) {
				list[i].name = next + p.name[len(old):]
			}
		}
	}
}

func (t *tab) location() location {
	if t == nil || t.merges() {
		return location{}
	}
	if d := t.doc; d != nil {
		return location{t.Name, d.main(), d.row, d.col}
	}
	p := location{name: t.Name, row: t.Row, col: t.Col}
	if len(t.Carets) > 0 {
		p.caret = t.Carets[len(t.Carets)-1]
	}
	return p
}

func (a *app) location() location { return a.current().location() }

func (a *app) remember(from location) {
	to := a.location()
	if from.name != "" && (from.name != to.name || from.caret != to.caret) {
		a.nav.back.push(from)
		a.nav.forward = nil
	}
}

func (a *app) switchTab(i int) {
	if i >= 0 && i < len(a.Tabs) {
		if i == a.Active && a.showingKept() && a.inspection() != nil {
			a.focus = "code" // the commit beside it stays open
			return
		}
		if i == a.Active && a.mergeTabOpen() {
			a.focus = "code"
			return
		}
		defer a.remember(a.location())
		a.activate(i)
	}
}

func (a *app) restoreLocation(p location, permanent bool) bool {
	a.openMode(p.name, !permanent)
	if a.showingKept() {
		return a.activeName() == p.name
	}
	d := a.doc()
	if d == nil || a.activeName() != p.name {
		return false
	}
	if permanent {
		a.keepPreview()
	}
	// The disk version may have changed since this position was saved.
	d.rememberSelection()
	d.set(cursor{d.boundary(p.caret.Anchor), d.boundary(p.caret.Head)})
	a.scrollViewport(p.row, p.col)
	a.reveal()
	return true
}

func (a *app) travel(forward bool) {
	from, to := &a.nav.back, &a.nav.forward
	if forward {
		from, to = to, from
	}
	current := a.location()
	for len(*from) > 0 {
		p := from.pop()
		if p.name == current.name && p.caret == current.caret {
			continue
		}
		if a.restoreLocation(p, false) {
			to.push(current)
			return
		}
	}
}

func (a *app) reopenTab() {
	defer a.remember(a.location())
	for len(a.nav.closed) > 0 {
		p := a.nav.closed.pop()
		if a.restoreLocation(p, true) {
			return
		}
	}
	a.message("No closed tabs to reopen")
}

func (a *app) revealFile() {
	a.revealEntry(a.activeName())
}

func (a *app) revealEntry(name string) {
	a.closeHistory()
	a.closeExtensionView()
	a.clearSearch()
	if v := a.gitView; v != nil {
		if a.git.paths[name].kind > gitIgnored || a.git.folders[name] != gitClean {
			e := a.gitEntry(name)
			e.dir = a.git.folders[name] != gitClean
			a.revealGit(e)
			a.focus = "tree"
			return
		}
		a.closeGitView()
	}
	for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
		a.Expanded[dir] = true
	}
	a.rebuild()
	a.selectEntry(name)
}

func (a *app) selectEntry(name string) bool {
	for i, e := range a.entries {
		if e.name == name {
			a.treeSelect = i
			a.revealTreeRow(i)
			a.focus = "tree"
			return true
		}
	}
	return false
}

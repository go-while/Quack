package main

import (
	"slices"
	"strings"
)

type emacsState struct {
	mark, prefix bool
	ring         []register
	yank         []cursor
	index        int
	search       *incrementalSearch
}

func (a *app) emacsKey(e *event) bool {
	k := &a.keys
	m, f := &k.emacs, k.focus
	d := f.doc
	if e.ctrl && !e.shift && e.key == "G" {
		k.cancelPending()
		if m.search != nil {
			a.finishIncremental(false)
			return true
		}
		if d != nil {
			for i, c := range d.carets {
				d.carets[i] = point(c.Head)
			}
			a.reveal()
			return true
		}
		if f.area == "welcome" {
			return true
		}
		*e = event{kind: e.kind, key: "Escape"}
		return false
	}
	if m.search != nil {
		switch {
		case e.key == "Escape", e.key == "Return", e.key == "Keypad Enter":
			a.finishIncremental(e.key != "Escape")
			return true
		case e.ctrl && (e.key == "S" || e.key == "R"):
			m.search.reverse = e.key == "R"
			if a.field.text == "" && !a.lastHex {
				a.field.set(a.lastFind)
				a.field.anchor = a.field.at
			}
			a.refineSearch(true)
			return true
		}
	}
	if m.prefix {
		m.prefix = false
		k.skipText = e.key
		switch {
		case e.ctrl && e.key == "S":
			a.saveFiles(false)
		case e.ctrl && e.key == "C":
			a.quit = true
		case e.ctrl && e.key == "F":
			a.shortcutAction(event{ctrl: true, key: "P"})
		case e.key == "K":
			a.removeTab(a.Active, false)
		case e.key == "B":
			a.openCommands()
		case e.key == "O":
			if a.focus == "code" {
				a.focus = "tree"
			} else {
				a.focus = "code"
			}
		case e.key == "H" && d != nil:
			d.set(cursor{0, d.root.len()})
			m.mark = true
			a.reveal()
		case e.key == "U":
			a.keyUndo(false)
		case e.key == "S":
			a.saveFiles(true)
		default:
			if e.key != "Escape" {
				a.message("Unknown Ctrl+X command")
			}
		}
		return true
	}
	if !e.ctrl && !e.alt {
		if e.key == "Escape" {
			m.mark = false
		}
		if m.mark && (e.key == "Left" || e.key == "Right" || e.key == "Up" || e.key == "Down") {
			e.shift = true
		}
		m.yank = nil
		return false
	}
	if !e.shift && e.alt && e.key == "X" && (f.area == "code" || f.area == "tree" || f.area == "graph" || f.area == "search") {
		a.openCommands()
		return true
	}
	if e.ctrl && !e.shift && e.key == "X" && (f.area == "code" || f.area == "tree" || f.area == "graph" || f.area == "search") {
		m.prefix = true
		return true
	}
	if e.ctrl && !e.alt && !e.shift && (e.key == "N" || e.key == "P") && d == nil {
		*e = event{kind: e.kind, key: map[string]string{"N": "Down", "P": "Up"}[e.key]}
		return false
	}
	if d == nil && f.field == nil {
		if e.ctrl && (e.key == "B" || e.key == "F") {
			*e = event{kind: e.kind, key: map[string]string{"B": "Left", "F": "Right"}[e.key]}
		}
		return false
	}
	if e.shift && !(e.key == "-" || e.alt && (e.key == "," || e.key == ".")) {
		return false
	}
	if !(e.alt && e.key == "Y") {
		m.yank = nil
	}
	if e.ctrl && !e.alt {
		switch e.key {
		case "S", "R":
			if d == nil {
				if f.area == "search" {
					*e = event{kind: e.kind, key: map[string]string{"S": "Down", "R": "Up"}[e.key]}
					return false
				}
				return true
			}
			a.prompt("find")
			a.field.set("")
			a.syncKeyboard()
			m.search = &incrementalSearch{from: a.location(), carets: slices.Clone(d.carets), reverse: e.key == "R", version: d.version}
			return true
		case "Space":
			m.mark = !m.mark
			if f.field != nil {
				f.field.anchor = f.field.at
			} else {
				for i, c := range d.carets {
					d.carets[i] = point(c.Head)
				}
				d.cursorView = cursorIndex{}
			}
			return true
		case "/", "-", "_":
			a.keyUndo(false)
			return true
		case "B", "F", "N", "P", "V":
			key := map[string]string{"B": "Left", "F": "Right", "N": "Down", "P": "Up", "V": "PageDown"}[e.key]
			if f.field != nil {
				f.field.key(event{key: key, shift: m.mark})
				return true
			}
			a.emacsMove(key, false)
			return true
		case "A", "E":
			if d.binary() {
				a.emacsMove(map[string]string{"A": "Home", "E": "End"}[e.key], false)
				return true
			}
			a.editTarget(func(d *document) {
				for i, c := range d.carets {
					row := d.root.prefix(c.Head).lines
					c.Head = d.root.start(row)
					if e.key == "E" {
						c.Head = d.root.end(row)
					}
					if !m.mark {
						c.Anchor = c.Head
					}
					d.carets[i] = c
				}
			})
			return true
		case "D", "H":
			m.mark = false
			if f.field != nil {
				*e = event{kind: e.kind, key: map[string]string{"D": "Delete", "H": "Backspace"}[e.key]}
				return false
			}
			if !d.binary() {
				a.editTarget(func(d *document) { d.erase(e.key == "H", false) })
			}
			return true
		case "K", "W":
			a.emacsKill(e.key, false)
			return true
		case "Y":
			a.emacsYank(false)
			return true
		case "X":
			return true // A field never cuts on a prefix.
		}
	}
	if e.alt && !e.ctrl {
		switch e.key {
		case "B", "F":
			if d.binary() {
				return true
			}
			a.editTarget(func(d *document) {
				for i, c := range d.carets {
					if e.key == "B" {
						c.Head = emacsWord(d.root, c.Head, true)
					} else {
						c.Head = emacsWord(d.root, c.Head, false)
					}
					if !m.mark {
						c.Anchor = c.Head
					}
					d.carets[i] = c
				}
			})
			return true
		case "W", "D", "Backspace":
			a.emacsKill(e.key, true)
			return true
		case "Y":
			a.emacsYank(true)
			return true
		case "V":
			if d != nil {
				a.emacsMove("PageUp", false)
			}
			return true
		case ",", ".", "<", ">":
			key := "Home"
			if e.key == "." || e.key == ">" {
				key = "End"
			}
			if d != nil {
				a.emacsMove(key, true)
			} else {
				f.field.key(event{key: key, shift: m.mark})
			}
			return true
		}
	}
	return false
}

func (a *app) emacsMove(key string, ctrl bool) {
	e := event{key: key, shift: a.keys.emacs.mark, ctrl: ctrl}
	d := a.doc()
	if !e.shift && !d.binary() {
		for i, c := range d.carets {
			d.carets[i] = point(c.Head)
		}
	}
	if d.binary() {
		a.navigateHex(e)
	} else {
		a.navigate(e)
	}
}

func emacsWord(t *tree, at int, back bool) int {
	if back {
		for at > 0 && t.kind(t.prev(at)) != 1 {
			at = t.prev(at)
		}
		for at > 0 && t.kind(t.prev(at)) == 1 {
			at = t.prev(at)
		}
	} else {
		for at < t.len() && t.kind(at) != 1 {
			at = t.next(at)
		}
		for at < t.len() && t.kind(at) == 1 {
			at = t.next(at)
		}
	}
	return at
}

func (m *emacsState) push(r register) {
	if len(r.pieces) != 0 {
		m.ring = append([]register{r}, m.ring[:min(15, len(m.ring))]...)
	}
}

func emacsRange(t *tree, c cursor, key string) cursor {
	switch key {
	case "K":
		end := t.end(t.prefix(c.Head).lines)
		if c.Head == end {
			end = t.next(end)
		}
		c = cursor{c.Head, end}
	case "Backspace", "D":
		c = cursor{c.Head, emacsWord(t, c.Head, key == "Backspace")}
	}
	return c
}

func (a *app) emacsKill(key string, meta bool) {
	m := &a.keys.emacs
	m.mark = false
	copyOnly := meta && key == "W"
	if a.keys.focus.doc.binary() {
		if copyOnly {
			m.push(a.copyBytes())
		}
		return
	}
	a.editTarget(func(d *document) {
		cs := slices.Clone(d.carets)
		any := false
		for i, c := range cs {
			cs[i] = emacsRange(d.root, c, key)
			any = any || !cs[i].empty()
		}
		if !any {
			return
		}
		r := a.capture(d, cs, copyOnly)
		if len(r.pieces) == 0 {
			return
		}
		m.push(r)
		if copyOnly {
			for i, c := range cs {
				d.carets[i] = point(c.Head)
			}
		} else {
			ops := make([]change, len(cs))
			for i, c := range cs {
				ops[i] = change{c.lo(), c.hi(), ""}
			}
			defer d.recordCommand(macroKills[key])()
			d.applyCarets(ops, false)
		}
	})
}

func (a *app) emacsYank(cycle bool) {
	m := &a.keys.emacs
	if a.keys.focus.doc.binary() {
		if !cycle && len(m.ring) > 0 && m.ring[0].binary != "" {
			a.overwriteBytes([]byte(m.ring[0].binary))
		}
		return
	}
	if len(m.ring) == 0 || cycle && m.yank == nil {
		return
	}
	m.mark = false
	a.editTarget(func(d *document) {
		cs := d.carets
		if cycle {
			m.index = (m.index + 1) % len(m.ring)
			cs = m.yank
		} else {
			m.index = 0
		}
		r := m.ring[m.index]
		if !a.put(d, r, cs, false) {
			return
		}
		r = r.withEOL(d.eol) // what put inserted
		m.yank = slices.Clone(d.carets)
		for i, c := range m.yank {
			s := r.pieces[0]
			if len(r.pieces) == len(cs) {
				s = r.pieces[i]
			} else if len(r.pieces) > 1 {
				s = strings.Join(r.pieces, d.eol)
			}
			if a.keys.focus.field != nil {
				s = singleLine.Replace(s)
			}
			if c.Head < len(s) || string(d.root.read(c.Head-len(s), c.Head)) != s {
				m.yank = nil
				return
			}
			m.yank[i].Anchor = c.Head - len(s)
		}
	})
}

type incrementalSearch struct {
	from              location
	carets            []cursor
	version           uint64
	query             string
	reverse           bool
	matched, accepted bool
}

func (a *app) refineSearch(repeat bool) {
	s, d := a.keys.emacs.search, a.doc()
	if s == nil || d == nil || d.version != s.version {
		return
	}
	a.cancelScan()
	s.query = a.field.text
	s.matched = false
	if s.query == "" {
		d.carets = slices.Clone(s.carets)
		a.scrollViewport(s.from.row, s.from.col)
		return
	}
	c := s.from.caret
	if repeat {
		c = d.main()
	}
	a.searchFrom(s.query, s.reverse, c, func(hit cursor) {
		s.matched = true
		if s.accepted {
			s.accept(a, hit)
		} else {
			d.set(hit)
		}
	})
}

func (a *app) finishIncremental(accept bool) {
	s, d := a.keys.emacs.search, a.doc()
	a.keys.emacs.search = nil
	if !accept {
		a.kept = nil
		a.cancelScan()
		if d != nil && d.version == s.version {
			d.carets = s.carets
			a.scrollViewport(s.from.row, s.from.col)
		}
	} else {
		a.rememberFind()
		s.accepted = true
		if d != nil && d.version == s.version && s.query != "" && a.scanning == nil {
			if s.matched {
				s.accept(a, d.main())
			} else {
				d.carets = s.carets
				a.scrollViewport(s.from.row, s.from.col)
			}
		}
	}
	a.dialog, a.focus = "", "code"
	a.notice = ""
}

// Leave point at the end of a forward match (the beginning for a
// backward search). Subsequent typing must not replace the match.
func (s *incrementalSearch) accept(a *app, hit cursor) {
	p := hit.hi()
	if s.reverse {
		p = hit.lo()
	}
	a.doc().set(point(p))
	a.remember(s.from)
	a.reveal()
}

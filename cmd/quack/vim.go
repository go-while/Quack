package main

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

type vimEditingMode int

const (
	normal vimEditingMode = iota
	insert
	visual
	visualLine
)

type vimChange struct {
	keys    string
	text    []string
	version uint64
	changed bool
}

type vimState struct {
	mode            vimEditingMode
	pending         string
	selection       []cursor // inclusive endpoints, unlike the editor's byte ranges
	reg             register
	inserting, last vimChange
	reverse         bool
}

func (a *app) vimKey(e *event) bool {
	k := &a.keys
	v, f := &k.vim, k.focus
	d := f.doc
	if e.ctrl && e.key == "[" {
		*e = event{kind: e.kind, key: "Escape"}
	}
	if e.key == "Escape" {
		if v.pending != "" {
			v.pending = ""
			return true
		}
		if v.mode == normal {
			if f.field != nil {
				return false
			}
			if a.findOpen() || a.changes.open != nil || a.comparison != nil || a.gitView != nil || a.history != nil {
				return false
			}
		}
		a.vimNormal()
		return true
	}
	// r, f, F, t and T take the next character as typed, not as a motion.
	waiting := v.pending != "" && strings.ContainsAny(v.pending[len(v.pending)-1:], "rfFtT")
	if e.ctrl || e.alt {
		if e.ctrl && !e.shift && !e.alt && v.mode != insert {
			switch e.key {
			case "R":
				v.mode, v.pending, v.selection = normal, "", nil
				a.keyUndo(true)
				return true
			case "F", "B", "D", "U":
				if waiting {
					v.pending = ""
					return true
				}
				if d == nil {
					return true
				}
				key := "PageDown"
				if e.key == "B" || e.key == "U" {
					key = "PageUp"
				}
				if d.binary() {
					a.navigateHex(event{key: key})
					return true
				}
				if e.key == "D" || e.key == "U" {
					motion := "j"
					if e.key == "U" {
						motion = "k"
					}
					a.vimText(strconv.Itoa(max(1, a.visibleRows()/2)) + motion)
				} else {
					a.navigate(event{key: key})
				}
				return true
			}
		}
		v.pending = ""
		return false
	}
	if v.mode == insert {
		if d != nil && !d.binary() {
			switch e.key {
			case "Return", "Keypad Enter":
				a.vimType("\n")
				return true
			case "Backspace":
				a.vimType("\b")
				return true
			case "Delete":
				a.vimType("\x7f")
				return true
			case "Tab":
				a.vimType("\t")
				return true
			case "Left", "Right", "Up", "Down", "Home", "End":
				v.inserting = vimChange{keys: "i"}
			}
		}
		return false
	}
	switch e.key {
	case "PageUp", "PageDown":
		if waiting {
			v.pending = ""
			return true
		}
	case "Left", "Right", "Up", "Down", "Home", "End", "Backspace", "Delete":
		if waiting {
			v.pending = ""
			return true
		}
		motion := map[string]string{"Left": "h", "Right": "l", "Up": "k", "Down": "j", "Home": "0", "End": "$", "Backspace": "h", "Delete": "x"}[e.key]
		a.vimText(motion)
		return true
	case "Return", "Keypad Enter", "Tab":
		if d != nil && !d.binary() {
			if e.key != "Tab" {
				if waiting {
					a.vimText("\n")
				} else {
					a.vimText("j")
				}
			}
			return true
		}
		return false
	}
	// Wait for SDL_EVENT_TEXT_INPUT for printable commands, especially shifted
	// punctuation on non-US layouts.
	return len(e.key) == 1 || e.key == "Space"
}

func (a *app) vimNormal() {
	v := &a.keys.vim
	wasInsert := v.mode == insert
	if wasInsert && v.inserting.changed {
		v.last = v.inserting
	}
	v.mode, v.pending, v.inserting = normal, "", vimChange{}
	a.editTarget(func(d *document) {
		for i, c := range d.carets {
			p := c.Head
			if d.binary() {
				p = d.hexOffset()
			} else {
				if i < len(v.selection) {
					p = v.selection[i].Head
				}
				if wasInsert && p > d.root.start(d.root.prefix(p).lines) {
					p = d.root.prev(p)
				}
				p = vimColumn(d.root, p)
			}
			d.carets[i] = point(p)
		}
		d.lastType = time.Time{}
	})
	v.selection = nil
}

// A change followed by Insert is one undo step, independent of typing
// speed. Only join consecutive edits on this exact document version.
func (a *app) vimType(text string) {
	d := a.keys.focus.doc
	ch := &a.keys.vim.inserting
	if ch.keys == "" {
		ch.keys = "i"
	}
	before := d.version
	d.joinUndo = ch.changed && ch.version == before
	d.lastType = time.Time{}
	switch text {
	case "\b", "\x7f":
		d.erase(text == "\b", false)
	case "\t":
		d.typeText(d.indent.unit(), false)
	default:
		d.typeText(text, false)
	}
	d.joinUndo = false
	if d.version != before {
		ch.changed, ch.version = true, d.version
		ch.text = append(ch.text, text)
		a.editDone()
	}
}

func (a *app) vimText(key string) {
	v, f := &a.keys.vim, a.keys.focus
	d := f.doc
	if d == nil && f.field == nil {
		return
	}
	keys := v.pending + key
	v.pending = ""
	if f.field != nil && (key == "j" || key == "k") && keys == key {
		e := event{key: "Down"}
		if key == "k" {
			e.key = "Up"
		}
		if a.welcome == nil {
			a.regularKey(e)
		}
		return
	}
	if d != nil && v.mode == normal && len(keys) == 1 {
		switch keys {
		case "%":
			if !d.binary() {
				a.jumpBracket(false)
			}
			return
		case ":":
			a.prompt("ex")
			return
		case "/", "?":
			v.reverse = keys == "?"
			a.prompt("find")
			a.field.set("")
			return
		case "n", "N":
			if a.lastFind != "" {
				a.searchFile(a.lastFind, v.reverse != (keys == "N"))
			}
			return
		}
	}
	if d.binary() {
		a.vimHex(key)
		return
	}
	if keys == "u" {
		v.mode, v.selection = normal, nil
		a.keyUndo(false)
		return
	}
	if keys == "." && d != nil && v.mode == normal {
		last := v.last
		if last.keys == "" {
			return
		}
		a.vimText(last.keys)
		if v.mode == insert {
			for _, s := range last.text {
				a.vimType(s)
			}
			a.vimNormal()
		}
		return
	}
	c, complete := parseVim(keys, v.mode >= visual)
	if !complete {
		if len(keys) < 16 {
			v.pending = keys
		}
		return
	}
	if keys == "v" || keys == "V" {
		if v.mode >= visual {
			a.vimNormal()
			return
		}
		v.mode = visual
		if keys == "V" {
			v.mode = visualLine
		}
		a.editTarget(func(d *document) {
			v.selection = slices.Clone(d.carets)
			v.showSelection(d)
		})
		return
	}
	if v.mode >= visual && (keys == "x" || keys == "s") {
		c.op = "d"
		if keys == "s" {
			c.op = "c"
		}
	}
	a.editTarget(func(d *document) {
		before := d.version
		d.lastType = time.Time{}
		switch {
		case c.op != "":
			if v.mode >= visual {
				// Replay a visual edit using its selected extent at each new cursor.
				t, cur := d.root, d.main()
				if v.mode == visualLine {
					first, last := t.touchedLines(cur)
					keys = strconv.Itoa(last-first+1) + c.op + c.op
				} else if cur.empty() {
					// An empty inner object has nothing to delete. Only replay the insertion.
					keys = ""
					if c.op == "c" {
						keys = "i"
					}
				} else {
					length := t.prefix(cur.hi()).chars - t.prefix(cur.lo()).chars
					keys = strconv.Itoa(length) + c.op + "l"
				}
			}
			a.vimOperator(d, c)
		case keys == "J" && f.field == nil:
			version := d.version
			if err := d.lineCommand(joinLines); err != nil {
				a.message(err.Error())
			}
			if v.mode >= visual && d.version != version {
				// The selection no longer fits the joined text.
				v.mode, v.selection = normal, nil
			}

		case keys == "i" || keys == "a" || keys == "I" || keys == "A" || v.mode < visual && (keys == "o" || keys == "O"):
			if f.field != nil && (keys == "o" || keys == "O") {
				return
			}
			v.beginInsert(d, keys)
		case c.motion == "x" || c.motion == "X" || c.motion == "s" || c.motion == "D" || c.motion == "C" || c.motion == "Y":
			c.op = "d"
			if c.motion == "s" || c.motion == "C" {
				c.op = "c"
			}
			if c.motion == "Y" {
				c.op = "y"
			}
			c.motion = map[string]string{"x": "l", "X": "h", "s": "l", "D": "$", "C": "$", "Y": "y"}[c.motion]
			a.vimOperator(d, c)
		case keys == "p" || keys == "P":
			if a.put(d, v.reg, d.carets, keys == "p") {
				for i, cur := range d.carets {
					p := d.root.prev(cur.Head)
					if v.reg.lines {
						p = firstNonBlank(d.root, d.root.prefix(p).lines)
					}
					d.carets[i] = point(p)
				}
				v.mode, v.selection = normal, nil
			}
		case v.mode >= visual && strings.HasPrefix(c.motion, "r"):
			n, err := v.replaceSelection(d, c.motion[1:])
			if err != nil {
				a.message(err.Error())
				return
			}
			keys = strconv.Itoa(n) + c.motion
		case strings.HasPrefix(c.motion, "r") && len(c.motion) > 1:
			text := strings.Repeat(c.motion[1:], c.count)
			if c.motion == "r\n" {
				// Any count of characters becomes a single line break.
				text = d.eol
			}
			ops := make([]change, len(d.carets))
			for i, cur := range d.carets {
				p := cur.Head
				end := d.root.end(d.root.prefix(p).lines)
				for n := 0; n < c.count; n++ {
					if p >= end {
						return
					}
					p = d.root.next(p)
				}
				ops[i] = change{cur.Head, p, text}
			}
			d.applyCarets(ops, false)
			if c.motion == "r\n" {
				break
			}
			for i, cur := range d.carets {
				d.carets[i] = point(d.root.prev(cur.Head))
			}
		case d == a.doc() && a.handlers == &wrappedEditor && (c.motion == "j" || c.motion == "k" || c.motion == "0" || c.motion == "$"):
			cs := d.carets
			if v.mode >= visual {
				if len(v.selection) != len(cs) {
					v.selection = slices.Clone(cs)
				}
				cs = v.selection
			}
			a.moveWrapped(cs, map[string]string{"j": "Down", "k": "Up", "0": "Home", "$": "End"}[c.motion], c.count, v.mode >= visual)
			if v.mode >= visual {
				v.showSelection(d)
			}
		default:
			v.move(d, c)
		}
		if f.field == nil {
			if v.mode == insert {
				v.inserting = vimChange{keys: keys, version: d.version, changed: d.version != before}
			} else if before != d.version {
				v.last = vimChange{keys: keys}
			}
		}
	})
}

func (v *vimState) beginInsert(d *document, key string) {
	if d.readOnly {
		return
	}
	v.mode, v.selection = insert, nil
	t := d.root
	var ops []change
	for i, c := range d.carets {
		p := c.Head
		row := t.prefix(p).lines
		switch key {
		case "a":
			p = min(t.next(p), t.end(row))
		case "A":
			p = t.end(row)
		case "I":
			p = firstNonBlank(t, row)
		case "o", "O":
			indent := string(t.read(t.start(row), min(firstNonBlank(t, row), t.start(row)+4096)))
			pos, s := t.end(row), d.eol+indent
			if key == "O" {
				pos, s = t.start(row), indent+d.eol
			}
			ops = append(ops, change{pos, pos, s})
			continue
		}
		d.carets[i] = point(p)
	}
	if len(ops) > 0 {
		d.applyCarets(ops, false)
		if key == "O" {
			for i, c := range d.carets {
				d.carets[i] = point(c.Head - len(d.eol))
			}
		}
	}
}

func (v *vimState) move(d *document, c vimCommand) {
	cs := d.carets
	if v.mode >= visual {
		if len(v.selection) != len(cs) {
			v.selection = slices.Clone(cs)
		}
		cs = v.selection
	}
	for i, cur := range cs {
		if v.mode >= visual && (c.motion == "o" || c.motion == "O") {
			// An empty inner object has only one end.
			if d.carets[i].empty() {
				continue
			}
			cs[i] = cursor{cur.Head, cur.Anchor}
		} else if v.mode >= visual && len(c.motion) == 2 && (c.motion[0] == 'i' || c.motion[0] == 'a') {
			if r, ok := c.textObject(d.root, cur.Head); ok {
				// An empty inner object has no inclusive last character.
				if r.empty() {
					cs[i], d.carets[i] = r, r
					continue
				}
				cs[i] = cursor{r.lo(), d.root.prev(r.hi())}
			}
		} else if p, ok := c.move(d, cur.Head); ok {
			if v.mode >= visual {
				cs[i].Head = p
			} else {
				cs[i] = point(p)
			}
		}
		if v.mode >= visual {
			d.carets[i] = v.visualRange(d.root, cs[i])
		}
	}
}

// Replace every selected character but the line ends and return to Normal
// mode. The result is the longest replacement, to repeat it from a cursor.
func (v *vimState) replaceSelection(d *document, text string) (int, error) {
	size, order := 0, make([]int, len(d.carets))
	for i, c := range d.carets {
		size += c.hi() - c.lo()
		order[i] = i
	}
	if size > 8<<20 {
		return 0, errors.New("Select up to 8 MiB to replace")
	}
	v.mode, v.selection = normal, nil
	if text == "\n" {
		text = d.eol
	}
	t := d.root
	slices.SortFunc(order, func(i, j int) int { return d.carets[i].lo() - d.carets[j].lo() })
	after := slices.Clone(d.carets)
	var ops []change
	longest, end, shift := 0, 0, 0
	for k, i := range order {
		// Selections can overlap. Stop at the next one, which goes on from there.
		lo := d.carets[i].lo()
		end = max(end, d.carets[i].hi())
		hi := end
		if k+1 < len(order) {
			hi = min(hi, d.carets[order[k+1]].lo())
		}
		after[i] = point(lo + shift)
		if lo == hi {
			continue
		}
		var b strings.Builder
		n := 0
		for p := lo; p < hi; {
			next := t.next(p)
			if t.at(next-1) == '\n' {
				b.Write(t.read(p, next))
			} else {
				b.WriteString(text)
				n++
			}
			p = next
		}
		ops = append(ops, change{lo, hi, b.String()})
		shift += b.Len() - (hi - lo)
		longest = max(longest, n)
	}
	if longest == 0 || d.readOnly {
		for i, c := range d.carets {
			d.carets[i] = point(c.lo())
		}
		return longest, nil
	}
	// A macro step holds literal text, which cannot stand for every selected
	// character. Leave the edit out of a recording, as before.
	capture := d.capture
	d.capture = nil
	d.apply(ops, false)
	d.capture = capture
	d.carets = uniqueCarets(after)
	return longest, nil
}

func (v *vimState) showSelection(d *document) {
	for i, c := range v.selection {
		d.carets[i] = v.visualRange(d.root, c)
	}
}

func (v *vimState) visualRange(t *tree, c cursor) cursor {
	lo, hi := c.lo(), t.next(c.hi())
	if v.mode == visualLine {
		lo, hi = t.start(t.prefix(c.lo()).lines), t.start(t.prefix(c.hi()).lines+1)
	}
	return oriented(c, lo, hi)
}

func (a *app) vimOperator(d *document, c vimCommand) {
	v := &a.keys.vim
	cs := slices.Clone(d.carets)
	line, name := v.mode == visualLine, ""
	if v.mode < visual {
		name = c.macroName()
		for i, cur := range cs {
			var ok bool
			cs[i], line, ok = c.span(d, cur.Head)
			if !ok {
				return
			}
		}
	}
	if c.op == "d" && !line && !slices.ContainsFunc(cs, func(c cursor) bool { return !c.empty() }) {
		v.mode, v.selection = normal, nil
		return
	}
	r := a.capture(d, cs, c.op == "y")
	if len(r.pieces) == 0 {
		return
	}
	r.lines = line
	v.reg, v.mode, v.selection = r, normal, nil
	if c.op == "y" {
		for i, cur := range cs {
			d.carets[i] = point(cur.lo())
		}
		return
	}
	if c.op == "c" {
		v.mode = insert
	}
	defer d.recordCommand(name)()
	d.vimErase(c, cs, line)
}

// Delete the ranges of a d or c command and place the carets.
func (d *document) vimErase(c vimCommand, cs []cursor, line bool) {
	t := d.root
	ops := make([]change, len(cs))
	for i, cur := range cs {
		lo, hi := cur.lo(), cur.hi()
		if line {
			if c.op == "c" && hi > lo && t.at(hi-1) == '\n' {
				hi = t.prev(hi)
			}
			if c.op == "d" && hi == t.len() && lo > 0 && (lo == hi || t.at(hi-1) != '\n') {
				lo = t.prev(lo)
			}
		}
		ops[i] = change{lo, hi, ""}
	}
	d.applyCarets(ops, false)
	if c.op == "c" {
		return
	}
	for i, cur := range d.carets {
		p := vimColumn(d.root, cur.Head)
		if line {
			p = firstNonBlank(d.root, d.root.prefix(p).lines)
		}
		d.carets[i] = point(p)
	}
}

func (a *app) vimHex(key string) {
	d, v := a.doc(), &a.keys.vim
	switch key {
	case "i", "a", "R":
		v.mode = insert
	case "v", "V":
		v.mode = visual
		d.selectBytes(d.hexOffset(), d.hexOffset())
	case "y":
		if r := a.copyBytes(); r.binary != "" {
			v.reg = r
		}
		a.vimNormal()
	case "p", "P":
		if v.reg.binary != "" {
			a.overwriteBytes([]byte(v.reg.binary))
		}
	case "u":
		a.keyUndo(false)
	case "h", "j", "k", "l", "0", "$", "G":
		a.navigateHex(event{key: map[string]string{"h": "Left", "j": "Down", "k": "Up", "l": "Right", "0": "Home", "$": "End", "G": "End"}[key], ctrl: key == "G", shift: v.mode == visual})
	}
}

func (a *app) exCommand() {
	cmd := strings.TrimSpace(strings.TrimPrefix(a.field.text, ":"))
	a.dialog, a.focus = "", "code"
	switch cmd {
	case "w", "write":
		a.saveFiles(false)
	case "wa", "wall":
		a.saveFiles(true)
	case "q", "quit":
		a.removeTab(a.Active, false)
	case "wq", "x":
		if t := a.current(); t != nil {
			if !t.dirty() {
				a.removeTab(a.Active, false)
			} else if t.Untitled {
				a.promptSaveAs(true)
			} else if a.saveFiles(false) {
				a.saving.closeAfter = t
			}
		}
	case "":
		return
	default:
		if n, err := strconv.Atoi(cmd); err == nil && n > 0 {
			a.gotoPosition(n, 1)
		} else {
			a.message("Unknown command: " + cmd)
		}
	}
}

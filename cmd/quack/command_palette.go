package main

import (
	"sort"
	"strconv"
	"strings"
)

type commandPalette struct {
	auth         *authPrompt
	submit       func(string)
	choose       func(int)
	cancel       func() // stops the read that fills the list
	field        input
	hint         string
	empty        string
	loadingSync  bool
	profile      string
	focus        string
	all, matches []command
	choiceIcons  map[string]symbol
	title        menuAction   // above the field
	menu         []menuAction // by the key of a choice
	wraps        []menuAction // the menu before its long lines wrap
	wrapped      [2]float64   // the width and scale they wrap at
	prompt       string       // in the empty field, instead of the hint
	brief        bool         // hides the empty field
	gitNames     []string
	selected     int
	row          position
	pressed      menuPress
	keyboard     bool
	compact      bool
}

// Leave out commands that can't work in this project or view.
func (a *app) offers(c command) bool {
	switch c.id {
	case toggleWordWrap, defaultWordWrap:
		return a.wrapPath() != ""
	case restoreHead, restoreIndex:
		return a.remote == nil && a.comparison == nil
	case nextChange, prevChange, toggleChange:
		return a.remote == nil || a.comparison != nil
	case copyOriginal, changedFiles, openFolder, nextChangedFile, prevChangedFile, toggleGitView:
		return a.remote == nil
	case resolveConflicts:
		return a.conflictsShown()
	case checkoutBranch, toggleGraph, searchCommits, mergeOther, rebaseOnto, rebaseEdit, amendCommit, undoLastCommit, stashWork, listStashes:
		return a.remote == nil && a.git.branch != ""
	case toggleSemantic:
		return a.prefs.EnableLSP
	}
	return true
}

func (a *app) openCommands() {
	p := &commandPalette{focus: a.focus, hint: "Type a command"}
	d := a.doc()
	for _, c := range commands {
		if a.offers(c) && c.available(d) && (c.key != "W" || a.current() != nil) {
			if c.id == existingKey && !d.binary() && (c.key == "C" || c.key == "X") {
				c.name += " Selection or Current Line"
			}
			if d.binary() && c.id == existingKey && c.key == "G" {
				c.name = "Go to Hex Offset or Percentage"
			} else if d.binary() && c.id == copyLocation {
				c.name = "Copy Binary Location"
			}
			p.all = append(p.all, c)
		}
	}
	if a.syncUI.editor != nil {
		p.all = append([]command{
			{"Merge: Use Current Version", "1", alt, mergeUseCurrent},
			{"Merge: Use Incoming Version", "2", alt, mergeUseIncoming},
			{"Merge: Use Both Versions", "3", alt, mergeUseBoth},
			{"Merge: Undo", "Z", ctrl, mergeUndo},
			{"Merge: Next Conflict", "F7", 0, mergeNext},
			{"Merge: Previous Conflict", "F7", shift, mergePrevious},
			{"Merge: Save Result", "S", ctrl, mergeSave},
			{"Merge: Mark Resolved", "Return", ctrl, mergeResolve},
		}, p.all...)
	}
	if c := (command{name: "Git: Resolve Conflicts", id: resolveConflicts}); a.offers(c) {
		p.all = append(p.all, c)
	}
	if a.offers(gitCommands[0]) {
		p.all = append(p.all, gitCommands...)
	}
	if a.prefs.EnableLSP {
		p.all = append(p.all, command{name: "Disable LSP", id: toggleLSP})
		label := "Enable Semantic Highlighting"
		if a.prefs.SemanticHighlighting {
			label = "Disable Semantic Highlighting"
		}
		p.all = append(p.all, command{name: label, id: toggleSemantic})
		if a.lspAvailable() {
			for _, action := range symbolActions {
				c := action.command
				c.name = "LSP: " + c.name
				p.all = append(p.all, c)
			}
		}
	} else {
		p.all = append(p.all, command{name: "Enable LSP", id: toggleLSP})
	}
	p.all = append(p.all, a.extensionPalette()...)
	if a.prefs.customKeys() {
		p.all = append(p.all, command{"Refresh Files", "R", ctrl, existingKey})
	}
	if len(a.usage.count) > 0 {
		sort.SliceStable(p.all, func(i, j int) bool { return max(1, a.usage.count[p.all[i]]) > max(1, a.usage.count[p.all[j]]) })
	}
	for i, t := range a.Tabs {
		n := strconv.Itoa(i + 1)
		p.all = append(p.all, command{"Switch to Tab " + n + " · " + t.label(), n, ctrl, tabNumber})
	}
	a.showPicker(p)
}

func (a *app) showPicker(p *commandPalette) {
	p.profile = a.prefs.KeyboardMode
	a.picker = p
	a.filterCommands()
	a.focus = "commands"
	a.paint = true
}

func (a *app) filterCommands() {
	// A pending scroll belongs to the old results, even if the new list
	// is long enough to contain its destination.
	a.stopScroll()
	a.arrow, a.drag = arrowMotion{}, ""
	p := a.picker
	p.keyboard = true
	q := strings.ToLower(strings.TrimSpace(p.field.text))
	p.selected, p.row, p.pressed = 0, 0, 0
	p.matches = p.matches[:0]
	if p.gitNames != nil {
		// Match like Quick Open. Limit results only after filtering the
		// sorted snapshot so a narrower query can reach every path.
		for _, name := range p.gitNames {
			if q == "" || subsequence(strings.ToLower(name), q) {
				p.matches = append(p.matches, command{name: name, id: pickGitFile})
				if len(p.matches) == maxResults {
					break
				}
			}
		}
		return
	}
	var exact, other, fuzzy []command
	keyQuery := strings.ReplaceAll(q, " ", "")
	byKey := strings.Contains(keyQuery, "+") || strings.HasPrefix(keyQuery, "f") || p.profile == vimMode && keyQuery != ""
	for _, c := range p.all {
		name := strings.ToLower(c.name)
		start := name
		if v := p.action(c); v != nil {
			start = strings.ToLower(v.name())
		}
		if byKey && c.key != "" && c.id != pickerChoice {
			shortcut := strings.ReplaceAll(strings.ToLower(a.commandShortcut(c)), " ", "")
			if shortcut == keyQuery {
				exact = append(exact, c)
				continue
			}
			if strings.HasPrefix(shortcut, keyQuery) {
				other = append(other, c)
				continue
			}
		}
		switch {
		case name == q || start == q:
			exact = append(exact, c)
		case strings.HasPrefix(name, q) || strings.HasPrefix(start, q):
			p.matches = append(p.matches, c)
		case strings.Contains(name, q):
			other = append(other, c)
		case subsequence(name, q):
			fuzzy = append(fuzzy, c)
		}
	}
	if len(exact) > 0 {
		p.matches = append(exact, p.matches...)
	}
	p.matches = append(p.matches, other...)
	p.matches = append(p.matches, fuzzy...)
	if q == "" {
		p.addHeadings()
	}
}

// Results are sorted by how well they match, so only the full menu has
// headings.
func (p *commandPalette) addHeadings() {
	var list []command
	group := ""
	for _, c := range p.matches {
		if v := p.action(c); v != nil && v.section != group {
			group = v.section
			if group != "" {
				list = append(list, command{key: c.key, id: pickerHeading})
			}
		}
		list = append(list, c)
	}
	if len(list) > len(p.matches) {
		p.matches = list
		p.selected = p.settle(0)
	}
}

// The menu action behind a row. A heading has the one below it.
func (p *commandPalette) action(c command) *menuAction {
	if p.menu == nil || c.id != pickerChoice && c.id != pickerHeading {
		return nil
	}
	i, _ := strconv.Atoi(c.key)
	return &p.menu[i]
}

func (p *commandPalette) heading(i int) bool {
	return i >= 0 && i < len(p.matches) && p.matches[i].id == pickerHeading
}

// Every heading has a row below it.
func (p *commandPalette) settle(i int) int {
	if p.heading(i) {
		i++
	}
	return i
}

// The position among the rows that can be chosen, and their number.
func (p *commandPalette) place() (at, count int) {
	for i := range p.matches {
		if v := p.action(p.matches[i]); !p.heading(i) && (v == nil || !v.rest) {
			count++
			if i <= p.selected {
				at++
			}
		}
	}
	return at, count
}

func (p *commandPalette) fieldHidden() bool {
	return p.brief && p.field.text == "" && p.profile != vimMode
}

func (a *app) finishCommands(run bool) {
	p, after := a.picker, "code"
	if a.settings != nil {
		after = p.focus // Settings stays open below
	}
	a.stopScroll()
	a.arrow = arrowMotion{}
	a.picker = nil
	a.drag = ""
	a.focus = p.focus
	if (a.focus == "dialog" || a.focus == "replacement") && a.dialog == "" {
		a.focus = "code"
	}
	a.paint = true
	if !run && p.auth != nil {
		p.auth.reply <- ""
		if a.syncUI.cancel != nil && p.cancel == nil { // Git asked, not an extension
			a.syncUI.cancel()
		}
	}
	if !run && p.cancel != nil {
		p.cancel()
	}
	if run && p.submit != nil {
		a.focus = after
		p.submit(p.field.text)
		return
	}
	if run && len(p.matches) > 0 {
		c := p.matches[p.selected]
		// Leaving the project remembers what had the focus.
		if c.id != newFile && c.id != newFolder && c.id != switchProject && (c.id != existingKey || c.key != "Q") {
			a.focus = after
		}
		if p.choose != nil {
			i, _ := strconv.Atoi(c.key)
			p.choose(i)
			return
		}
		a.usedCommand(c)
		a.runCommand(c)
	}
}

const (
	commandHeight = keyRow
	menuHeight    = keyRow
	menuTitle     = 38
	menuIcon      = 28 // center of the icons, from the edge of the panel
	menuText      = 48
	commandTrack  = scrollW + 5 // the scrollbar and its gap
)

type commandLayout struct {
	palette                   *commandPalette
	panel, field, list, track box
	scroll                    scrollList
}

func (a *app) commandLayout() commandLayout {
	p := a.picker
	y := a.barHeight() + min(28, a.h/24)
	extra := max(0, a.fieldLine()+8-34)
	stride, limit, top := commandHeight, 10, 10
	if p.title.label != "" {
		stride, limit, top = menuHeight, 24, menuTitle
	}
	head := top + 46 + extra // everything above the list
	if p.fieldHidden() {
		head = top + 8
	}
	rows := max(1, min(limit, (a.h-y-24-head)/stride, len(p.matches)))
	w := min(558, a.w-32)
	if p.compact {
		w = min(w, max(280, a.Width))
	}
	b := box{(a.w - w) / 2, y, w, head + 8 + rows*stride}
	l := commandLayout{
		palette: p,
		panel:   b,
		list:    box{b.x + 8, b.y + head, w - 16, rows * stride},
	}
	if !p.fieldHidden() {
		l.field = box{b.x + 36, b.y + top, w - 106, 32 + extra}
		if p.title.label != "" {
			// The field starts its text one pixel in.
			l.field.x, l.field.w = b.x+menuText-1, w-70-menuText+1
		}
	}
	l.scroll = scrollList{
		header: l.list.y, pos: &p.row, stride: stride, height: l.list.h,
		count: len(p.matches), motion: &a.wheel,
	}
	l.scroll.bound()
	if l.scroll.limit() > 0 {
		const outset = scrollArrowOutset
		l.track = box{l.list.x + l.list.w - scrollW, l.list.y - outset, scrollW, l.list.h + 2*outset}
		l.list.w -= commandTrack
	}
	return l
}

func (l commandLayout) scrollbar() scrollList {
	return l.scroll.withTrack(l.track)
}

func (l commandLayout) hit(x, y int) int {
	if l.list.has(x, y) && y >= l.scroll.origin() {
		if i := l.scroll.index(y); i < l.scroll.count && !l.palette.heading(i) {
			return i
		}
	}
	return -1
}

func (a *app) paletteKey(e event) {
	p := a.picker
	p.keyboard, p.pressed = true, 0
	switch e.key {
	case "Escape":
		a.finishCommands(false)
	case "Return", "Keypad Enter":
		if len(p.matches) > 0 || p.submit != nil && p.field.text != "" {
			a.finishCommands(true)
		}
	case "Up", "Down", "PageUp", "PageDown":
		if n := len(p.matches); n > 0 {
			a.stopWheel()
			s := a.commandLayout().scroll
			switch e.key {
			case "Up":
				p.selected = (p.selected + n - 1) % n
				if p.heading(p.selected) {
					p.selected = (p.selected + n - 1) % n
				}
			case "Down":
				p.selected = p.settle((p.selected + 1) % n)
			case "PageUp", "PageDown":
				page := e.pageDirection() * s.pageRows()
				p.selected = p.settle(clamp(p.selected+page, 0, n-1))
				a.scrollPage(s, page)
			}
			a.revealChoice(s)
		}
	default:
		before := p.field.text
		p.field.key(e)
		if before != p.field.text {
			a.filterCommands()
		}
	}
}

// Scroll to the selected row, along with the heading above it.
func (a *app) revealChoice(s scrollList) {
	p := a.picker
	if p.heading(p.selected - 1) {
		a.revealRow(s, p.selected-1, 0)
	}
	a.revealRow(s, p.selected, 0)
}

func (a *app) paletteMouse(e event) {
	p := a.picker
	l := a.commandLayout()
	i := l.hit(e.x, e.y)
	field := l.field.has(e.x, e.y)
	switch e.kind {
	case evWheel:
		if l.scroll.limit() > 0 {
			p.keyboard = false
			a.scroll(e)
		}
	case evMouse:
		icon := cursorArrow
		if field {
			icon = cursorText
		} else if i >= 0 && !e.settled {
			p.keyboard = false
			p.selected = i
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
	case evDown, evUp:
		if e.kind == evDown && !l.panel.has(e.x, e.y) {
			a.finishCommands(false)
			return
		}
		if p.pressed.clicked(e, i+1) {
			p.selected = i
			a.finishCommands(true)
		} else if e.kind == evDown && e.button == 1 {
			a.stopScroll()
			if l.track.has(e.x, e.y) {
				p.keyboard = false
				a.dragButton = e.button
				a.startDrag(l.scrollbar(), e.y, "commands")
			} else if field {
				p.keyboard = true
				a.clickInput(&p.field, l.field, e)
			} else if i >= 0 {
				p.keyboard = false
				p.selected = i
			}
		}
	}
	a.paint = true
}

func (c command) shortcut() string {
	if c.id == pickerChoice {
		return ""
	}
	if c.id == tabNumber && !isTabNumber(c.key) {
		return ""
	}
	s := ""
	if c.mod&ctrl != 0 {
		s += "Ctrl+"
	}
	if c.mod&alt != 0 {
		s += "Alt+"
	}
	if c.mod&shift != 0 {
		s += "Shift+"
	}
	if c.key == "Return" {
		return s + "Enter"
	}
	return s + c.key
}

func (a *app) emptyPickerMessage() string {
	p := a.picker
	switch {
	case p.loadingSync:
		if label := a.syncUI.visibleLabel(); label != "" {
			return label + "…"
		}
		return ""
	case p.empty != "":
		return p.empty
	case p.gitNames != nil:
		return "No matching files"
	case p.submit != nil && p.title.label != "":
		return "Enter to confirm · Esc to cancel"
	case p.submit != nil:
		return p.hint + " · Enter to confirm"
	case p.menu != nil:
		return "No matches"
	default:
		return "No matching commands"
	}
}

func (a *app) drawCommands() {
	a.wrapMenu()
	p := a.picker
	l := a.commandLayout()
	s := l.scroll
	if s.count > 0 {
		if p.keyboard {
			a.revealChoice(s)
		} else if i := l.hit(a.mx, a.my); a.drag == "" && i >= 0 {
			// A stationary pointer can cross rows as the list animates.
			p.selected = i
		} else {
			p.selected = p.settle(clamp(p.selected, s.index(l.list.y+s.stride/2), s.index(l.list.y+l.list.h-s.stride/2)))
		}
	}
	b := l.panel
	a.full()
	a.panel(b, 12)
	if p.title.label != "" {
		a.icon(p.title.icon, b.x+menuIcon, b.y+menuTitle/2, a.blue)
		a.drawAction(&a.ui, p.title, b.x+menuText, b.y+menuTitle/2, b.w-menuText-16, a.fg)
	}
	if !p.fieldHidden() {
		a.drawPaletteField(l)
	}
	n := len(p.matches)
	a.divider(b.x+12, l.list.y-7, b.w-24)
	if n == 0 {
		a.text(l.list.x+12, l.list.y+21, a.emptyPickerMessage(), a.dim)
		return
	}
	a.clip = l.list
	a.shiftY = s.shift(a.scale)
	for i := s.index(l.list.y - 1); i < n; i++ {
		r := box{l.list.x, s.origin() + i*s.stride, l.list.w, s.stride}
		if r.y > l.list.y+l.list.h {
			break
		}
		c := p.matches[i]
		if v := p.action(c); v != nil {
			if p.heading(i) {
				a.drawHeading(r, v.section)
			} else {
				a.drawChoice(r, *v, i)
			}
			continue
		}
		x := r.x + 12
		icon, ok := p.choiceIcons[c.name]
		if ok {
			x += 28
		}
		a.commandRow(r, x, c.name, a.commandShortcut(c), i == p.selected, p.keyboard, int(p.pressed) == i+1)
		if ok {
			a.icon(icon, r.x+22, r.y+r.h/2, a.fg)
		}
	}
	a.shiftY = scrollShift{}
	a.full()
	a.drawScrollbar(l.scrollbar(), l.track.x+l.track.w, a.drag == "commands" || l.track.has(a.mx, a.my))
}

func (a *app) drawPaletteField(l commandLayout) {
	p, b := a.picker, l.panel
	mid := l.field.y + l.field.h/2
	a.well(box{b.x + 10, l.field.y - 1, b.w - 20, l.field.h + 2}, 7, a.blue, true)
	icon, x, placeholder := iconRight, b.x+21, p.hint
	if p.title.label != "" {
		x, placeholder = b.x+menuIcon, p.prompt
		if p.submit == nil {
			icon = iconSearch
		}
	}
	a.icon(icon, x, mid, a.blue)
	if p.auth != nil {
		var f input
		f.set(strings.Repeat("*", len(p.field.text)))
		f.at = p.field.at
		f.anchor = p.field.anchor
		a.inputBox(&f, l.field, placeholder, true)
	} else {
		a.inputBox(&p.field, l.field, placeholder, true)
	}
	if p.submit != nil && p.title.label != "" {
		return // nothing to count
	}
	at, n := p.place()
	count := strconv.Itoa(n)
	if n > 0 {
		count = strconv.Itoa(at) + " / " + count
	}
	a.noteRight(b.x+b.w-18, mid+4, count, a.dim)
}

func (a *app) drawHeading(r box, name string) {
	mid := r.y + r.h/2 + 3
	x := a.note(r.x+12, mid+4, name, a.dim) + 8
	a.divider(x, mid, r.x+r.w-12-x)
}

// Icons, labels and notes line up in columns.
func (a *app) drawChoice(r box, v menuAction, i int) {
	p, mid := a.picker, r.y+r.h/2
	fg, glyph, accent, hint := a.fg, a.dim, a.blue, a.dim
	if v.danger {
		fg, glyph, accent = a.red, a.red, a.red
	}
	if v.icon == iconChecked {
		glyph = a.blue
	}
	if i == p.selected {
		a.menuHighlight(r, accent, p.keyboard, int(p.pressed) == i+1)
		glyph, hint = accent, accent
		v.refs, v.noteRefs = strongRefs(v.refs), strongRefs(v.noteRefs)
	}
	left := r.x - 8 // the edge of the panel
	if !v.rest {
		a.icon(v.icon, left+menuIcon, mid, glyph)
	}
	x, right := left+menuText, r.x+r.w-12
	if v.opens {
		a.icon(iconRight, right-3, mid, hint)
		right -= 16
	}
	if v.note != "" {
		note := a.fitAction(&a.small, menuAction{label: v.note, refs: v.noteRefs}, (right-x)/2)
		w := a.actionWidth(&a.small, note)
		a.drawAction(&a.small, note, right-w, mid, w, hint)
		right -= w + 10
	}
	a.drawAction(&a.ui, v, x, mid, right-x, fg)
}

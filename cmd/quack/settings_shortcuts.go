package main

import (
	"slices"
	"strconv"
	"strings"
)

// Three controls for each command, in the order of keymap.commands.
const (
	editShortcut setting = iota
	removeShortcut
	restoreShortcut
	shortcutParts
)

const (
	shortcutRow = 40
	recordingH  = 22 // the hint below a row that waits for keys
	rowButton   = 22 // as tall as the top of a key and its border
	noShortcut  = "Not set"
	modeH       = 50 // the keyboard mode and its gap
	filterGap   = 12
)

type shortcutPage struct {
	filter    input
	filterBox box
	filterTop int     // offset of the filter in the page
	listTop   int     // rows above this are behind the filter
	recording setting // the row that waits for keys
	strokes   []string
	hint      string // why the last stroke doesn't work
}

func (id setting) shortcut() (command int, part setting, ok bool) {
	id -= firstShortcut
	return int(id / shortcutParts), id % shortcutParts, id >= 0
}

func shortcutSetting(i int, part setting) setting {
	return firstShortcut + setting(i)*shortcutParts + part
}

// The filter, while it has the focus.
func (a *app) shortcutField() *input {
	if s := a.settings; s != nil && (s.group == shortcutSettings && s.focus == shortcutFilter || s.browsing() && s.focus == extensionFilter) && s.keys.recording == 0 {
		return &s.keys.filter
	}
	return nil
}

// Start filtering on the first letter, except where Vim uses it to move.
func (a *app) settingsText() (handled bool) {
	s := a.settings
	if s == nil {
		return false
	}
	if s.keys.recording != 0 {
		return true
	}
	if s.browsing() && s.focus == 0 && a.prefs.KeyboardMode != vimMode {
		s.focus = extensionFilter
	}
	if s.group == shortcutSettings && s.focus == 0 && a.prefs.KeyboardMode != vimMode {
		s.focus = shortcutFilter
	}
	return false
}

func (a *app) filterShortcuts() {
	s := a.settings
	a.stopScroll()
	// Keep the filter where it is and show the best matches below it.
	s.scroll = min(s.scroll, position(s.keys.filterTop))
	a.paint = true
}

// Match words in the name or the shortcut, so "tab", "ctrl+k" and "f3" work.
func (a *app) matchingShortcuts() []int {
	q := strings.ReplaceAll(strings.ToLower(a.settings.keys.filter.text), " + ", "+")
	words := strings.Fields(q)
	list := make([]int, 0, len(a.keymap().commands))
	for i, c := range a.keymap().commands {
		text := strings.ToLower(c.name + " " + strings.Join(a.shortcutsFor(i), " "))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			list = append(list, i)
		}
	}
	return list
}

// Returns whether the stroke belongs to the shortcut being recorded.
func (a *app) recordStroke(e event) bool {
	if a.settings == nil || a.settings.keys.recording == 0 {
		return false
	}
	k := &a.settings.keys
	plain := !e.ctrl && !e.alt && !e.shift
	a.paint = true
	switch {
	case modifierKey(e.key):
	case e.key == "Escape":
		a.stopRecording()
	case plain && (e.key == "Return" || e.key == "Keypad Enter") && len(k.strokes) > 0:
		i, _, _ := k.recording.shortcut()
		s := strings.Join(k.strokes, " ")
		a.stopRecording()
		a.shortcutSaved(a.setShortcut(i, s))
	case plain && len(k.strokes) == 0 && (e.key == "Delete" || e.key == "Backspace"):
		i, _, _ := k.recording.shortcut()
		a.changeShortcut(shortcutSetting(i, removeShortcut))
	case e.altGr:
		k.hint = "Alt Gr types characters. Use Ctrl or the left Alt."
	default:
		if len(k.strokes) == 2 {
			k.strokes = nil
		}
		if len(k.strokes) == 0 && !e.startsShortcut() {
			k.hint = "Start with Ctrl, Alt or a function key"
			return true
		}
		k.hint = ""
		k.strokes = append(k.strokes, e.stroke())
	}
	return true
}

func (a *app) stopRecording() {
	k := &a.settings.keys
	k.recording, k.strokes, k.hint = 0, nil, ""
}

func (a *app) shortcutSaved(err error) {
	s := a.settings
	s.problem = ""
	if err != nil {
		s.problem = "Could not save shortcuts · " + err.Error()
	}
	a.paint = true
}

func (a *app) changeShortcut(id setting) {
	i, part, _ := id.shortcut()
	switch part {
	case editShortcut:
		a.stopRecording()
		a.settings.focus, a.settings.keys.recording = id, id
		a.settings.keys.strokes = nil
		a.stopScroll()
	case removeShortcut:
		a.stopRecording()
		a.settings.focus = shortcutSetting(i, editShortcut)
		a.shortcutSaved(a.setShortcut(i, ""))
	case restoreShortcut:
		a.stopRecording()
		a.settings.focus = shortcutSetting(i, editShortcut)
		a.shortcutSaved(a.resetShortcut(i))
	}
}

// Ctrl+F returns to the filter, also in Vim and Emacs, which move with it.
func (a *app) findShortcut(e event) bool {
	s := a.settings
	if s == nil || s.group != shortcutSettings && !s.browsing() || s.open || a.shortcutField() != nil || e.stroke() != "Ctrl+F" {
		return false
	}
	s.focus = shortcutFilter
	if s.browsing() {
		s.focus = extensionFilter
	}
	s.keys.filter.selectAll()
	a.revealSetting(s.focus)
	a.paint = true
	return true
}

// Keys for the filter and the rows. The rest work as in the other groups.
func (a *app) shortcutKey(e event) bool {
	s := a.settings
	if s.group == extensionsSettings && s.discovery.detail != "" && e.key == "Escape" {
		a.showListing("")
		return true
	}
	if s.group != shortcutSettings && !(s.browsing() && s.focus == extensionFilter) {
		return false
	}
	focus := func(id setting) {
		s.focus = id
		a.revealSetting(id)
	}
	if s.focus == shortcutFilter || s.focus == extensionFilter {
		f := &s.keys.filter
		switch e.key {
		case "Tab", "PageUp", "PageDown":
			return false
		case "Escape":
			s.focus = 0 // keep the text and the matches
		case "Up":
		case "Down", "Return", "Keypad Enter":
			if s.browsing() {
				if rows := a.matchingListings(); len(rows) > 0 {
					focus(firstListing + 2*setting(rows[0]))
				}
			} else if rows := a.matchingShortcuts(); len(rows) > 0 {
				focus(shortcutSetting(rows[0], editShortcut))
			}
		default:
			before := f.text
			f.key(e)
			if f.text != before {
				a.filterShortcuts()
			}
		}
		return true
	}
	i, _, ok := s.focus.shortcut()
	if !ok || e.key != "Up" && e.key != "Down" {
		return false
	}
	rows := a.matchingShortcuts()
	at := slices.Index(rows, i)
	if e.key == "Up" {
		at--
	} else {
		at++
	}
	if at < 0 {
		focus(shortcutFilter)
	} else if at < len(rows) {
		focus(shortcutSetting(rows[at], editShortcut))
	}
	return true
}

func (c settingsColumn) presetRows() int {
	if c.w < 640 {
		return 2
	}
	return 1
}

func (a *app) filterHeight() int { return max(38, a.fieldLine()+10) }

func (c settingsColumn) filterTop() int { return modeH + 26 + c.presetRows()*46 + 6 }

func (a *app) shortcutsHeight(c settingsColumn) int {
	return c.filterTop() + a.filterHeight() + filterGap + max(1, len(a.matchingShortcuts()))*shortcutRow + recordingH
}

func (a *app) keyboardModeSetting(c settingsColumn) {
	gap := c.gap()
	a.label(&a.strong, c.x, c.y+24, "Keyboard mode", a.fg)
	bw := min(128, (c.w-128-2*gap)/3)
	for i, name := range keyboardModes {
		id := firstKeyboard + setting(i)
		b := box{c.x + c.w - 3*bw - 2*gap + i*(bw+gap), c.y, bw, 38}
		fg := a.actionFace(b, actionRadius, chosenAction(name == a.prefs.KeyboardMode), a.control(id, b), a.settings.pressed == id)
		a.iconLabel(b, keyboardModeIcons[name], name, fg)
	}
}

func (a *app) shortcutSettings(c settingsColumn) {
	s, gap := a.settings, c.gap()
	k := &s.keys
	page := c.y
	k.filterTop = s.top() + c.filterTop() - 8

	// The filter stays below the title bar while the rows scroll behind it.
	top := a.barHeight()
	field := box{c.x, page + c.filterTop(), c.w, a.filterHeight()}
	stuck := field.y < top+8
	k.listTop = 0
	if stuck {
		field.y = top + 8
		k.listTop = field.y + field.h + 8
	}
	k.filterBox = box{field.x + 36, field.y + 3, field.w - 100, field.h - 6}
	a.control(shortcutFilter, field)

	a.keyboardModeSetting(c)
	c.y += modeH
	a.label(&a.strong, c.x, c.y+14, "Preset", a.fg)
	note := "Your own changes stay on top of any preset."
	if a.prefs.customKeys() {
		note = "Your own changes come first, then " + a.prefs.KeyboardMode + ", then the preset."
	}
	a.note(c.x+66, c.y+14, a.fitName(&a.small, note, c.w-66), a.dim)
	c.y += 26
	perRow := (len(shortcutPresets) + c.presetRows() - 1) / c.presetRows()
	for i, name := range shortcutPresets {
		left := i % perRow * (c.w + gap) / perRow
		right := (i%perRow+1)*(c.w+gap)/perRow - gap
		b := box{c.x + left, c.y + i/perRow*46, right - left, 38}
		id := firstPreset + setting(i)
		a.actionButton(b, presetTitle(name), chosenAction(name == a.prefs.Shortcuts), a.control(id, b), s.pressed == id)
	}

	rows := a.matchingShortcuts()
	c.y = page + c.filterTop() + field.h + filterGap
	clip := a.clip
	if stuck {
		a.clip = box{0, k.listTop, a.w, a.h - k.listTop}
	}
	if len(rows) == 0 {
		a.text(c.x+2, c.y+24, "No matching commands", a.dim)
	}
	for _, i := range rows {
		a.shortcutRow(i, c)
		c.y += shortcutRow
		if k.recording == shortcutSetting(i, editShortcut) {
			c.y += recordingH
		}
	}
	a.clip = clip

	shift := a.shiftY
	if stuck {
		a.shiftY = scrollShift{}
	}
	focused := a.shortcutField() != nil && !s.open
	edge := a.border
	if focused {
		edge = a.blue
	}
	a.well(field, actionRadius, edge, focused)
	mid := field.y + field.h/2
	a.icon(iconSearch, field.x+19, mid, a.dim)
	a.inputBox(&k.filter, k.filterBox, "Filter by command or shortcut", focused)
	count := strconv.Itoa(len(rows))
	a.noteRight(field.x+field.w-14, mid+4, count, a.dim)
	a.shiftY = shift
}

// Names end where the keys begin, so each shortcut sits beside its command.
// Your own shortcuts have keys in the accent color.
func (a *app) shortcutRow(i int, c settingsColumn) {
	s := a.settings
	id := shortcutSetting(i, editShortcut)
	keys := c.x + c.w*44/100
	mid := c.y + shortcutRow/2 - 1
	visible := c.y <= a.h && c.y+shortcutRow+recordingH >= a.barHeight()
	name := a.fitName(&a.ui, a.keymap().commands[i].name, keys-c.x-18)
	drawName := func() { a.text(keys-18-a.width(&a.ui, name), mid+5, name, a.fg) }
	labels := a.shortcutsFor(i)
	_, custom := a.keymap().custom[a.keymap().commands[i].name]
	room := c.x + c.w - keys

	if s.keys.recording == id {
		if visible {
			drawName()
		}
		a.recordingKeys(i, keys, mid, room, len(labels) > 0, custom, visible)
		a.control(id, box{c.x, c.y, c.w, shortcutRow + recordingH})
		return
	}

	label := ""
	for _, next := range labels {
		if all := strings.TrimPrefix(label+orKeys+next, orKeys); label == "" || a.shortcutWidth(all) <= room {
			label = all // as many alternatives as fit
		}
	}
	width := min(room, a.shortcutWidth(label))
	if label == "" {
		width = a.keyWidth(noShortcut)
	}
	over := a.control(id, box{c.x, c.y, keys + width - c.x, shortcutRow})
	if !visible {
		return // still reachable with Tab
	}
	if s.focus == id && !s.open {
		a.focusRing(box{keys, mid - keyH/2 - 2, width, keyH + 8}, keyRadius+2)
	}
	drawName()
	if label == "" {
		fg := a.muted
		if custom {
			fg = a.blue
		} else if over {
			fg = a.fg
		}
		a.ghostKey(keys, mid, noShortcut, fg)
		return
	}
	tint := a.fg
	if custom {
		tint = a.blue
	}
	a.drawShortcut(keys, mid, room, label, tint, over, s.pressed == id)
}

// Show the keys as they are pressed, with an empty one for the next. Buttons
// to remove the shortcut or restore the preset's are only here.
func (a *app) recordingKeys(i, x, mid, room int, removable, custom, visible bool) {
	s := a.settings
	k := &s.keys
	label := strings.Join(k.strokes, " ")
	note, tint := "Press the keys, then Enter. Esc cancels.", a.dim
	if k.hint != "" {
		note, tint = k.hint, a.red
	} else if label != "" {
		note = "Enter to save, Esc to cancel"
		if list := a.keymap().conflicts(i, label); len(list) > 0 {
			note, tint = "Enter replaces "+a.keymap().commands[list[0]].name, a.gold
			if n := len(list) - 1; n > 0 {
				note += " and " + strconv.Itoa(n) + " more"
			}
		}
	}
	if visible {
		a.note(x, mid+32, a.fitName(&a.small, note, room), tint)
	}
	buttons := 0
	if removable {
		buttons += rowButton + 6
	}
	if custom {
		buttons += rowButton + 6
	}
	if label != "" {
		space := room - buttons - 6
		if len(k.strokes) < 2 {
			space -= strokeGap + a.keyWidth("…")
		}
		if visible {
			a.drawShortcut(x, mid, space, label, a.blue, false, false)
		}
		x += min(space, a.shortcutWidth(label))
	}
	if len(k.strokes) < 2 {
		if label != "" {
			x += strokeGap
		}
		if visible {
			a.ghostKey(x, mid, "…", a.blue)
		}
		x += a.keyWidth("…")
	}
	x += 12
	button := func(id setting, icon symbol, kind actionKind) {
		b := box{x, mid - rowButton/2, rowButton, rowButton}
		x += rowButton + 6
		if over := a.control(id, b); visible {
			a.rowButtonFace(b, icon, kind, over, s.pressed == id)
		}
	}
	if removable {
		button(shortcutSetting(i, removeShortcut), iconTrash, dangerAction)
	}
	if custom {
		button(shortcutSetting(i, restoreShortcut), iconReset, plainAction)
	}
}

// Quiet until the pointer reaches it.
func (a *app) rowButtonFace(b box, icon symbol, kind actionKind, over, pressed bool) {
	fg := a.dim
	if over {
		fg = a.actionFace(b, actionRadius, kind, true, pressed)
	} else {
		a.rounded(b, actionRadius, a.toolRest())
	}
	a.iconIn(b, icon, fg)
}

package main

import (
	"sort"
	"strings"
	"time"
)

const (
	regularMode = "Regular"
	vimMode     = "Vim"
	emacsMode   = "Emacs"
)

var keyboardModes = [...]string{regularMode, vimMode, emacsMode}

func (p preferences) customKeys() bool {
	return p.KeyboardMode == vimMode || p.KeyboardMode == emacsMode
}

// Pending keys belong to a single focused control. Registers, repeat and
// the kill ring survive switching tabs, but a half-entered command cannot.
type keyFocus struct {
	area, dialog, profile string
	field                 *input
	doc                   *document
}

type keyboard struct {
	focus    keyFocus
	vim      vimState
	emacs    emacsState
	skipText string
	stroke   string // the first of a two-stroke shortcut
}

func (k *keyboard) cancelPending() {
	k.vim.pending = ""
	k.vim.inserting = vimChange{}
	k.emacs.prefix = false
	k.emacs.mark = false
	k.emacs.yank = nil
	k.skipText = ""
}

func (k *keyboard) resetFocus() {
	k.cancelPending()
	k.focus = keyFocus{}
	k.vim.selection = nil
	k.vim.mode = normal
	k.emacs.search = nil
}

func (a *app) syncKeyboard() {
	k := &a.keys
	f := keyFocus{area: a.focus, dialog: a.dialog, profile: a.prefs.KeyboardMode}
	switch {
	case a.settings != nil && a.picker == nil:
		f.area, f.field = "settings", a.shortcutField()
	case a.treeMenu != nil || a.status.menu != 0:
		f.area = "menu"
	case a.confirming() || a.dialog == "conflict":
		f.area = "confirm"
	case a.welcome != nil && a.dialog == "":
		f.area = "welcome"
	case a.welcome != nil && a.welcome.pending != nil:
		f.area = "busy"
	case a.form() != nil:
		f.field = a.form()
	case a.focus == "code":
		f.doc = a.doc()
	}
	if k.focus == f {
		return
	}
	skip := k.skipText
	k.resetFocus()
	k.skipText = skip
	k.focus = f
	if f.field != nil {
		k.vim.mode = insert
	}
}

func (a *app) key(e event) {
	a.extensions.input = time.Now()
	a.bindEditor()
	a.syncFind()
	a.wrapWork = nil
	if a.picker != nil && a.picker.auth != nil {
		if !e.ctrl || e.key == "V" || e.key == "A" {
			a.paletteKey(e)
		}
		return
	}
	if a.recordStroke(e) || a.findShortcut(e) || a.menuShortcutKey(e) {
		return
	}
	pressed := e.key
	if e.alt || a.keys.stroke != "" {
		pressed = anyText
	}
	match, c := keyUnbound, command{}
	if _, ok := a.searchToggle(e); !ok {
		match, c = a.resolveKey(&e, a.prefs.customKeys())
	}
	if match != keyUnbound {
		// Set this last. The command can also skip the text of its usual key.
		defer func() { a.keys.skipText = pressed }()
	}
	// Vim users press Escape all the time. Only use it while the window
	// is waiting for Git.
	if e.key == "Escape" && a.canCancelGit() && (a.checkout != nil || a.quit || a.closeProject) {
		a.cancelGit()
		return
	}
	if a.checkout != nil && a.gitJob != nil {
		return
	}
	if a.activeHoverCard() != nil && modifierKey(e.key) || a.keepHover() && e.key == "C" && e.ctrl && !e.shift && !e.alt {
		return
	}
	if a.commitHint != nil {
		a.dismissCommitHint()
		if e.key == "Escape" {
			a.mx, a.my = -1, -1
			return
		}
	}
	if a.lsp != nil {
		visible := a.lsp.hover.card != nil
		a.dismissHover()
		if visible && e.key == "Escape" {
			return
		}
	}
	a.keys.skipText = ""
	if e.alt && !e.altGr && !e.ctrl && !e.shift && e.key == "Z" && a.session != nil && a.settings == nil && a.dialog == "" && a.picker == nil && a.wrapPath() != "" &&
		(match == keyBound || a.keymap().keys["Alt+Z"] == nativeCommands["Alt+Z"]) {
		a.keys.skipText = e.key
		a.runCommand(command{id: toggleWordWrap})
		return
	}
	if a.macros.replay != nil {
		if e.key == "Escape" {
			a.macros.replay = nil
			a.message("Replay stopped")
		}
		return
	}
	if a.stopSaveKey(e) || a.downloadKey(e) {
		return
	}
	if a.macros.recording != nil {
		defer a.captureMacro()()
	}
	if (e.key == "Tab" || e.key == "Escape") && a.focus == "code" && a.dialog == "" && !a.popupOpen() && a.session != nil && a.doc() != nil && a.doc().snippet != nil && a.snippetKey(e) {
		return
	}
	if id, ok := a.searchToggle(e); ok && match == keyUnbound {
		a.keys.skipText = e.key
		a.toggleSearch(id)
		return
	}
	if !a.prefs.customKeys() {
		a.runMapped(match, c, e)
		return
	}
	a.syncKeyboard()
	defer a.syncKeyboard()
	if match == keyUnbound {
		before := e
		if a.profileKey(&e) {
			return
		}
		if e == before {
			if match, c = a.resolveKey(&e, false); match != keyUnbound {
				defer func() { a.keys.skipText = pressed }()
			}
		}
	} else {
		a.arrow = arrowMotion{}
		a.stopWheel()
		a.keys.cancelPending()
	}
	a.runMapped(match, c, e)
	if a.keys.emacs.search != nil && a.field.text != a.keys.emacs.search.query {
		a.refineSearch(false)
	}
}

func (a *app) runMapped(match keyMatch, c command, e event) {
	switch match {
	case keyTaken:
	case keyRuns:
		a.suppressText = false
		a.runCommand(c)
	default:
		if m := a.merging(); match == keyBound && m != nil && !a.popupOrDialog() && a.focus == "code" && a.mergeKey(m, e) {
			return
		}
		a.regularKey(e)
	}
}

// Alt+C, Alt+W and Alt+R change how an open search matches.
func (a *app) searchToggle(e event) (commandID, bool) {
	if !e.alt || e.altGr || e.ctrl || e.shift || a.settings != nil || a.picker != nil || a.session == nil ||
		!(a.findFocused() && !a.doc().binary() || a.searchFocused() && !a.quick) {
		return 0, false
	}
	id, ok := map[string]commandID{"C": matchCase, "W": wholeWord, "R": regularExpression}[e.key]
	return id, ok && (id != regularExpression || !a.findFocused())
}

func skipsText(skip, s string) bool {
	return skip == anyText || skip != "" && strings.EqualFold(s, skip) || skip == "Space" && s == " "
}

// SDL can send the printable part of an Alt shortcut as a separate
// text event. Suppress only the matching character until the next key.
func (a *app) typed(s string) {
	if a.picker != nil && a.picker.auth != nil {
		a.picker.field.insert(s)
		return
	}
	if a.checkout != nil && a.gitJob != nil {
		return
	}
	a.syncFind()
	a.dismissCommitHint()
	if a.lsp != nil {
		a.dismissHover()
	}
	skip := a.keys.skipText
	a.keys.skipText = ""
	if skipsText(skip, s) || a.settingsText() {
		return
	}
	if a.macros.replay != nil {
		return
	}
	if a.macros.recording != nil {
		defer a.captureMacro()()
	}
	if a.prefs.customKeys() && a.profileText(s) {
		return
	}
	a.regularText(s)
	if a.keys.emacs.search != nil {
		a.refineSearch(false)
	}
}

// SDL delivers the character (including keyboard layout, case, and IME
// composition) separately from navigation keys and modifier shortcuts.
func (a *app) profileText(s string) bool {
	k := &a.keys

	a.syncKeyboard()
	defer a.syncKeyboard()
	f := k.focus
	if f.doc == nil && f.field == nil {
		return true
	}
	if f.profile == emacsMode {
		k.emacs.mark = false
		k.emacs.yank = nil
		return false
	}
	if k.vim.mode == insert {
		if f.doc == nil || f.doc.binary() {
			return false
		}
		a.vimType(s)
		return true
	}
	for i, r := range s {
		a.vimText(string(r))
		a.syncKeyboard()
		if k.focus != f || k.vim.mode == insert {
			if rest := s[i+len(string(r)):]; rest != "" {
				a.typed(rest)
			}
			break
		}
	}
	return true
}

func modifierKey(key string) bool {
	switch key {
	case "Left Shift", "Right Shift", "Left Ctrl", "Right Ctrl", "Left Alt", "Right Alt", "Left GUI", "Right GUI",
		"Left Command", "Right Command", "Left Option", "Right Option", "Left Windows", "Right Windows": // SDL's names on macOS and Windows
		return true
	}
	return false
}

func (a *app) profileKey(e *event) bool {
	k := &a.keys
	k.skipText = ""
	if modifierKey(e.key) {
		return true
	}
	a.arrow = arrowMotion{}
	if a.welcome == nil {
		a.stopWheel()
	}
	a.suppressText = false
	f := k.focus
	// Command keeps the native macOS shortcuts. AltGr is text input.
	if e.altGr {
		return true
	}
	if e.command && f.area != "confirm" {
		return false
	}
	if e.ctrl || e.key == "Escape" {
		a.hexHigh = 0
	}
	if a.scanning != nil && k.emacs.search == nil {
		a.cancelScan()
		if e.key == "Escape" {
			return true
		}
	}
	// Ensure the text attached to an Alt shortcut or a toggle cannot
	// appear in a field that the command itself just opened.
	if e.alt || e.ctrl || f.area == "confirm" || f.area == "menu" || f.area == "settings" && f.field == nil || f.area == "button" {
		k.skipText = e.key
	}
	if f.area == "confirm" && (e.alt || e.ctrl) {
		if f.profile == emacsMode && e.ctrl {
			switch e.key {
			case "N", "F":
				*e = event{kind: e.kind, key: "Right"}
			case "P", "B":
				*e = event{kind: e.kind, key: "Left"}
			case "G":
				*e = event{kind: e.kind, key: "Escape"}
			default:
				return true
			}
			return false
		}
		return true
	}
	if f.profile == emacsMode {
		if a.emacsKey(e) {
			return true
		}
	} else if f.doc != nil || f.field != nil {
		if a.vimKey(e) {
			return true
		}
	} else if !e.ctrl && !e.alt && !e.shift {
		switch e.key {
		case "J":
			e.key = "Down"
		case "K":
			e.key = "Up"
		case "H":
			e.key = "Left"
		case "L":
			e.key = "Right"
		}
	}
	return false
}

// Use the same motions and operators for one-line fields and files. Only
// fields get a temporary tree. The field retains its own history and filters.
func (a *app) editTarget(edit func(*document)) {
	f := a.keys.focus.field
	d := a.keys.focus.doc
	if f != nil {
		d = &document{root: (*tree)(nil).replace(0, 0, f.text), eol: "\n", carets: []cursor{{f.anchor, f.at}}}
	}
	if d == nil {
		return
	}
	version := d.version
	edit(d)
	if f != nil {
		if d.version != version {
			old := f.text
			f.replace(0, len(old), string(d.root.read(0, d.root.len())), false)
			a.fieldChanged(f, old)
		}
		c := d.main()
		f.anchor, f.at = min(c.Anchor, len(f.text)), min(c.Head, len(f.text))
		f.lastType = time.Time{}
	} else if d.version != version {
		a.editDone()
	} else {
		d.lastType = time.Time{}
		a.reveal()
	}
}

func (a *app) fieldChanged(f *input, before string) {
	if before == f.text {
		return
	}
	switch {
	case a.picker != nil:
		a.filterCommands()
	case a.settings != nil:
		a.filterShortcuts()
	case a.naming != nil:
		a.naming.problem = ""
	case a.welcome != nil:
		a.welcome.message = ""
	case a.history != nil && f == a.history.query:
		a.updateHistoryQuery()
	case f == &a.search:
		a.searchChanged(before)
	case a.keys.emacs.search != nil:
		a.refineSearch(false)
	default:
		a.finder.index = 0
	}
}

func (a *app) keyUndo(redo bool) {
	if f := a.keys.focus.field; f != nil {
		old := f.text
		f.history(redo)
		a.fieldChanged(f, old)
		return
	}
	a.editTarget(func(d *document) { d.history(redo) })
}

// Store pieces in cursor creation order. Joining them is only necessary for
// explicit external copies or when the number of cursors changes.
type register struct {
	pieces []string
	lines  bool
	binary string
	from   []cursor // the range each piece was taken from
}

// Retain the actual bytes for a later overwrite, even when the clipboard
// representation uses dots for non-printable ASCII.
func (a *app) copyBytes() register {
	d := a.doc()
	text, err := d.hexSelection()
	if err != nil {
		a.message(err.Error())
		return register{}
	}
	c := d.main()
	if c.empty() {
		c = cursor{d.hexOffset(), d.hexOffset() + 1}
	}
	if !copyText(text) {
		a.copyFailed("the text")
	}
	return register{pieces: []string{text}, binary: string(d.root.read(c.lo(), c.hi()))}
}

// Registers survive switching tabs, so convert pieces from a file with other
// line endings like a normal paste does.
func (r register) withEOL(eol string) register {
	pieces := make([]string, len(r.pieces))
	for i, s := range r.pieces {
		pieces[i] = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", eol)
	}
	r.pieces = pieces
	return r
}

func (a *app) capture(d *document, ranges []cursor, copyOut bool) register {
	var r register
	budget := 8 << 20
	for _, c := range ranges {
		budget -= c.hi() - c.lo()
		if budget < 0 {
			a.message("Select up to 8 MiB to copy")
			return register{}
		}
		r.pieces = append(r.pieces, string(d.root.read(c.lo(), c.hi())))
		r.from = append(r.from, cursor{c.lo(), c.hi()})
	}
	if d.src != nil && d.src.err() != nil {
		a.message(d.src.err().Error())
		return register{}
	}
	if copyOut {
		text := strings.Join(r.pieces, d.eol)
		if strings.ContainsRune(text, 0) || !copyText(text) {
			a.copyFailed("the text")
		}
	}
	return r
}

func (a *app) put(d *document, r register, at []cursor, after bool) bool {
	if len(r.pieces) == 0 {
		return false
	}
	r = r.withEOL(d.eol)
	parts := r.pieces
	if len(parts) != len(at) {
		parts = []string{strings.Join(parts, d.eol)}
	}
	ops := make([]change, len(at))
	budget := 32 << 20
	t := d.root
	for i, c := range at {
		s := parts[i%len(parts)]
		if a.keys.focus.field != nil {
			s = singleLine.Replace(s)
		}
		if r.lines && c.empty() && a.keys.focus.field == nil {
			row := t.prefix(c.Head).lines
			if after {
				row++
			}
			c = point(t.start(row))
			s = strings.TrimSuffix(s, d.eol)
			if row >= t.lines() {
				s = d.eol + s
			} else {
				s += d.eol
			}
		} else if after && c.empty() && c.Head < t.end(t.prefix(c.Head).lines) {
			c = point(t.next(c.Head))
		}
		budget -= len(s)
		if budget < 0 {
			a.message("Paste too large")
			return false
		}
		ops[i] = change{c.lo(), c.hi(), s}
	}
	if len(parts) == 1 {
		d.applyCarets(ops, false)
	} else {
		d.putPieces(ops, at, r.from)
	}
	return true
}

// Deleting neighbouring ranges leaves their cursors at one offset, where
// apply keeps a single change. Join those pieces in file order, since the
// cursors may have been added bottom up, and leave each cursor after its own.
func (d *document) putPieces(ops []change, at, from []cursor) {
	order := make([]int, len(ops))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		p, q := order[i], order[j]
		if ops[p].a != ops[q].a {
			return ops[p].a < ops[q].a
		}
		if at[p].lo() != at[q].lo() {
			return at[p].lo() < at[q].lo()
		}
		return from[p].Anchor < from[q].Anchor
	})
	joined := make([]change, 0, len(ops))
	carets := make([]cursor, len(ops))
	shift := 0
	for n := 0; n < len(order); {
		op := ops[order[n]]
		var text strings.Builder
		for first := n; n < len(order) && ops[order[n]].a == op.a; n++ {
			i := order[n]
			// Two cursors on one line both captured it. Put it back once.
			if n == first || from[i] != from[order[n-1]] {
				text.WriteString(ops[i].text)
			}
			op.b = max(op.b, ops[i].b)
			carets[i] = point(op.a + shift + text.Len())
		}
		op.text = text.String()
		shift += len(op.text) - (op.b - op.a)
		joined = append(joined, op)
	}
	n := len(joined)
	d.apply(joined, false)
	if !d.readOnly && len(d.carets) == n {
		d.carets = carets
	}
}

func (a *app) reloadHint() string {
	return "File changed on disk · " + a.refreshHint() + " to reload"
}

func (a *app) modeLabel() string {
	k := &a.keys
	if a.prefs.KeyboardMode == emacsMode {
		if k.emacs.prefix {
			return "Ctrl+X …"
		}
		if k.emacs.mark {
			return "EMACS · MARK"
		}
		return "EMACS"
	}
	mode := [...]string{"NORMAL", "INSERT", "VISUAL", "V-LINE"}[k.vim.mode]
	if k.vim.mode == insert && k.focus.doc.binary() {
		mode = "OVERWRITE"
	}
	if k.vim.pending != "" {
		mode += " " + k.vim.pending
	}
	return mode
}

// Empty entries are still available by name from the command palette.
var profileShortcuts = map[string]map[string]string{
	vimMode: {
		"Ctrl+S": ":w", "Ctrl+Shift+S": ":wa", "Ctrl+W": ":q", "Ctrl+F": "/", "Ctrl+R": "",
		"Ctrl+Z": "u", "Ctrl+Shift+Z": "Ctrl+R", "Ctrl+D": "", "Ctrl+U": "", "F3": "n", "Shift+F3": "N",
	},
	emacsMode: {
		"Ctrl+P": "Ctrl+X Ctrl+F", "Ctrl+F": "Ctrl+S", "Ctrl+S": "Ctrl+X Ctrl+S", "Ctrl+Shift+S": "Ctrl+X S",
		"Ctrl+W": "Ctrl+X K", "Ctrl+A": "Ctrl+X H", "Ctrl+Z": "Ctrl+/", "Ctrl+X": "", "Ctrl+V": "", "Ctrl+R": "",
		"Ctrl+D": "", "Ctrl+G": "", "Ctrl+H": "", "Ctrl+/": "",
	},
}

func profileShortcut(profile, key string) string {
	if label, ok := profileShortcuts[profile][key]; ok {
		return label
	}
	return key
}

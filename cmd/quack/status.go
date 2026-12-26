package main

import (
	"fmt"
	"strconv"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const statusHeight = 28

type statusBar struct {
	branch, branches, git, path, cursor, indent, format, wrap, language, keyboard, problems box
	copied                                                                                  bool
	extensions                                                                              [3]statusExtension
	menu, focus                                                                             int
	pressed                                                                                 menuPress
	root                                                                                    *tree
	bom                                                                                     bool
	info, encoding                                                                          string
}

func (a *app) contentBottom() int {
	if a.settings == nil && (a.doc() != nil || a.page() != nil || a.git.branch != "" || a.review != nil || a.syncUI.editor != nil) {
		return a.h - statusHeight
	}
	return a.h
}

func fileSize(n int) string {
	if n < 1024 {
		return strconv.Itoa(n) + " B"
	}
	value := float64(n) / 1024
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if value < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", value, unit)
		}
		value /= 1024
	}
	return ""
}

// Count characters from the index. Selecting an entire large file must
// never copy the selection or scan its contents on each frame.
func (d *document) cursorStatus() (string, string) {
	if d.binary() {
		c := d.main()
		detail := ""
		if n := c.hi() - c.lo(); n > 1 {
			detail = strconv.Itoa(n) + " bytes selected"
		}
		return fmt.Sprintf("Offset 0x%08X", d.hexOffset()), detail
	}
	t := d.root
	x, y := t.xy(d.main().Head, d.indent.size())
	pos := fmt.Sprintf("Ln %d, Col %d", y+1, x+1)
	var detail string
	if n := len(d.carets); n > 1 {
		detail = strconv.Itoa(n) + " cursors"
	}
	selected := 0
	if len(d.carets) >= 32 {
		selected = d.indexCursors().selected
	} else {
		for _, c := range d.carets {
			if !c.empty() {
				selected += t.prefix(c.hi()).chars - t.prefix(c.lo()).chars
			}
		}
	}
	if selected > 0 {
		if detail != "" {
			detail += "  ·  "
		}
		detail += strconv.Itoa(selected) + " selected"
	}
	return pos, detail
}

// Scrolling through distant pages must not pull the start of the file
// back into the page cache on every frame. Edits replace the root.
func (s *statusBar) fileInfo(d *document) {
	if s.root == d.root && s.bom == d.hasBOM() && s.encoding != "" {
		return
	}
	s.root, s.bom = d.root, d.hasBOM()
	if d.binary() {
		s.encoding = "Binary"
		s.info = fileSize(d.root.len())
		return
	}
	s.encoding = "UTF-8"
	size := d.root.len()
	if s.bom {
		size += len(utf8BOM)
	}
	if s.bom || d.root.at(0) == 0xef && d.root.at(1) == 0xbb && d.root.at(2) == 0xbf {
		s.encoding = "UTF-8 BOM"
	}
	lines := strconv.Itoa(d.root.lines()) + " lines"
	if d.root.lines() == 1 {
		lines = "1 line"
	}
	if d.src != nil && d.src.ready != nil {
		lines = "Indexing…"
	}
	s.info = fileSize(size) + "   ·   " + lines
}

// The face stops short of the bar's top border.
func statusFace(b box) box { return box{b.x + 2, b.y + 2, b.w - 4, b.h - 3} }

func (a *app) overStatus(b box) bool {
	return !a.popupOpen() && b.has(a.mx, a.my) && !a.confirming()
}

// Only the pointer fills a button. Anything switched on or open gets just a
// blue underline. Return the colors for a label and for the icon beside it.
func (a *app) drawStatusButton(b box, on bool) (label, glyph ink) {
	over := a.overStatus(b)
	if over {
		a.fillBox(statusFace(b), a.toolHover())
	}
	if on {
		a.statusUnderline(b, a.blue)
	}
	return a.fg, a.toolInk(over, false)
}

const (
	branchPicker   = "Checkout branch"
	encodingPicker = "File encoding"
	keyboardPicker = "Keyboard mode"
)

func (a *app) picking(hint string) bool { return a.picker != nil && a.picker.hint == hint }

// The caret beside the branch name opens the branch picker.
const branchCaret = 20

func (a *app) drawBranch(mid, space int) int {
	if a.git.branch == "" {
		return 6
	}
	count := strconv.Itoa(a.git.count)
	width := 36 + a.width(&a.small, count)
	x := 6
	// Keep both Git actions accessible even when the branch name won't fit.
	name, branchW := "", 30
	if space >= width+90+branchCaret {
		name = a.fitName(&a.small, a.git.branch, space-width-56-branchCaret)
		branchW = 36 + a.width(&a.small, name)
	}
	a.status.branch = box{x, mid - statusHeight/2, branchW, statusHeight}
	fg, glyph := a.drawStatusButton(a.status.branch, a.history != nil || a.graphPanelOpen())
	a.icon(iconBranch, x+14, mid, glyph)
	a.note(x+28, mid+4, name, fg)
	x += branchW
	a.status.branches = box{x, mid - statusHeight/2, branchCaret, statusHeight}
	_, glyph = a.drawStatusButton(a.status.branches, a.picking(branchPicker))
	a.icon(iconDown, x+branchCaret/2, mid, glyph)
	x += branchCaret
	a.status.git = box{x, mid - statusHeight/2, width, statusHeight}
	fg, glyph = a.drawStatusButton(a.status.git, a.gitView != nil)
	a.icon(iconGitDiff, x+14, mid, glyph)
	a.note(x+26, mid+4, count, fg)
	x += width + 7
	a.fill(x, mid-6, 1, 12, a.border)
	return x + 5
}

func (a *app) hoverStatusButton(b box) bool {
	return b.has(a.mx, a.my) && a.focused && a.status.pressed == 0 && a.drag == "" && !a.popupOpen() && a.dialog == ""
}

// The icon and label are as far apart as on a tab, with even padding.
const (
	statusFileIcon  = 10
	statusFileLabel = statusFileIcon + tabLabel - tabIcon
	statusFileRoom  = statusFileLabel + statusFileIcon
)

// A short name only makes room for the confirmation while it shows.
func (a *app) statusFileWidth(name string) int {
	w := a.width(&a.small, name)
	if a.status.copied {
		w = max(w, a.width(&a.small, "Copied"))
	}
	return w
}

// Count the lines added and removed by the comparison on screen.
func (a *app) lineChanges() (added, removed int) {
	hunks := []gitHunk(nil)
	if p := a.revision; p != nil {
		if p.old != nil && p.problem == "" {
			hunks = p.hunks
		}
	} else if a.review != nil {
		return a.review.added, a.review.removed
	} else if a.workBar() && a.changes.name == a.activeName() {
		hunks = a.changes.hunks
	}
	for i := range hunks {
		added += hunks[i].added
		removed += hunks[i].removed
	}
	return added, removed
}

// Label the counts, leaving out a side without changes.
func (a *app) lineChangeLabels() (added, removed string, width int) {
	n, m := a.lineChanges()
	if n > 0 {
		added = "+" + strconv.Itoa(n)
	}
	if m > 0 {
		removed = "-" + strconv.Itoa(m)
	}
	if n > 0 && m > 0 {
		added += " "
	}
	return added, removed, a.width(&a.small, added+removed)
}

func (a *app) drawLineChanges(x, y int) {
	added, removed, _ := a.lineChangeLabels()
	x = a.note(x, y, added, a.gitNew)
	a.note(x, y, removed, a.red)
}

// Name a file from a commit or the index like the open file, followed by
// how many lines changed.
func (a *app) drawStatusFile(x, right int, name string) {
	s, top := &a.status, a.contentBottom()
	mid := top + statusHeight/2
	_, _, changes := a.lineChangeLabels()
	if changes > 0 {
		changes += 14
		if right-x < changes+100 {
			changes = 0 // the path matters more
		}
	}
	if right-x < 34 {
		return
	}
	name = a.fitName(&a.small, name, max(0, right-x-changes-statusFileRoom-6))
	s.path = box{x, top, min(right-x-changes, a.statusFileWidth(name)+statusFileRoom), statusHeight}
	a.clip = box{0, top, right, statusHeight}
	a.drawStatusButton(s.path, false)
	if s.copied {
		a.icon(iconCheck, x+statusFileIcon+7, mid, a.blue)
		a.note(x+statusFileLabel, mid+4, "Copied", a.blue)
	} else {
		a.fileIcon(x+statusFileIcon, mid, a.comparedFile())
		a.note(x+statusFileLabel, mid+4, name, a.fg)
	}
	if changes > 0 {
		a.drawLineChanges(s.path.x+s.path.w+9, mid+4)
	}
	a.full()
}

func (a *app) drawStatus() {
	s, d := &a.status, a.doc()
	s.git, s.branch, s.branches, s.wrap, s.language, s.format, s.problems = box{}, box{}, box{}, box{}, box{}, box{}, box{}
	s.extensions = [3]statusExtension{}
	if d == nil && a.page() == nil && a.git.branch == "" && a.review == nil && a.syncUI.editor == nil {
		*s = statusBar{}
		return
	}
	top := a.contentBottom()
	mid := top + statusHeight/2
	a.fill(0, top, a.w, statusHeight, a.top)
	a.fill(0, top, a.w, 1, a.border)
	s.keyboard = box{a.w - 39, top, 32, statusHeight}
	_, glyph := a.drawStatusButton(s.keyboard, a.picking(keyboardPicker))
	a.icon(keyboardModeIcons[a.prefs.KeyboardMode], s.keyboard.x+s.keyboard.w/2, mid, glyph)
	right := s.keyboard.x
	if d != nil && a.prefs.customKeys() && a.focus == "code" {
		right -= a.modeBadge(right-3, mid, a.modeLabel(), a.blue) + 8
	}
	// Keep the language and keyboard together. Server transitions only
	// change the label's color, never the positions of adjacent controls.
	if d != nil && !d.binary() && a.comparedFile() == "" {
		kind, language := d.languageFor(a.activeName())
		if v := a.serverFor(a.activeName()); v != nil && kind == plainCode {
			language, _ = v.Language(a.activeName())
		}
		w := a.width(&a.small, language) + 20
		right -= w
		s.language = box{right, top, w, statusHeight}
		a.drawLanguage(s.language, language)
	}
	right -= 5
	a.fill(right, mid-6, 1, 12, a.border)
	right -= 5
	if name := a.wrapPath(); name != "" {
		right -= 32
		s.wrap = box{right, top, 32, statusHeight}
		a.drawWrapButton(s.wrap, name)
	}
	right = a.drawExtensionStatus(right)
	if d == nil || a.review != nil || a.inspection() != nil || a.showingKept() {
		*s = statusBar{extensions: s.extensions, pressed: s.pressed, keyboard: s.keyboard, wrap: s.wrap, copied: s.copied}
		x := a.drawBranch(mid, right-190)
		if p := a.page(); p != nil {
			a.note(x+10, mid+4, a.fitName(&a.small, p.card.over, right-x-20), a.blue)
		} else if a.review != nil && a.syncUI.editor == nil {
			a.drawStatusFile(x, right-10, a.review.item.name)
		} else if name := a.comparedFile(); name != "" {
			a.drawStatusFile(x, right-10, name)
		} else if a.git.dirty {
			a.note(x+10, mid+4, "Changes in project", a.gitChanged)
		} else {
			a.note(x+10, mid+4, "No changes in project", a.dim)
		}
		return
	}
	t := a.current()
	s.fileInfo(d)
	measure := func(text string) int { return a.width(&a.small, text) }
	pos, detail := d.cursorStatus()

	width := measure(pos) + 18
	minLeft := 116
	if a.git.branch != "" {
		minLeft += 124 + branchCaret
	}
	// Make room for the selection and file before optional format fields.
	indentW := measure("Spaces 8") + 16
	reserve := minLeft + width + indentW
	if detail != "" {
		reserve += measure(detail) + 12
	}
	errors, warnings := a.problemCounts()
	problems := errors + warnings
	problemsLabel, problemsW := plural(problems, "problem"), 0
	if problems > 0 {
		problemsW = measure(problemsLabel) + 38
		reserve += problemsW
	}
	// Give the path any room saved by compact controls. Otherwise the
	// branch shrinks each time another field fits as the window grows.
	saved := 0
	field := func(text string, button *box) {
		w := measure(text) + 16
		if right-w >= reserve {
			right -= w
			fg := a.dim
			if button != nil {
				*button = box{right, top, w, statusHeight}
				fg, _ = a.drawStatusButton(*button, a.picking(encodingPicker))
			}
			a.note(right+8, mid+4, text, fg)
		} else {
			saved += w
		}
	}
	if d.binary() {
		s.indent, s.menu = box{}, 0
		text := "Hex  ·  Overwrite"
		if d.asciiColumn {
			text = "ASCII  ·  Overwrite"
		} else if a.hexHigh != 0 {
			text = "Hex  ·  Second digit"
		}
		if a.prefs.KeyboardMode == vimMode && a.keys.vim.mode != insert {
			text = "Hex"
			if d.asciiColumn {
				text = "ASCII"
			}
		}
		right -= measure(text) + 20
		a.note(right+10, mid+4, text, a.blue)
	} else {
		if d.eol == "\r\n" {
			field("CRLF", nil)
		} else {
			field("LF", nil)
		}
		if d.readOnly {
			field(s.encoding, nil)
		} else {
			field(s.encoding, &s.format)
		}
		label := d.indent.kind() + " " + strconv.Itoa(d.indent.size())
		// The gap left by a shorter label goes back to the path.
		w := measure(label) + 16
		saved += indentW - w
		indentW = w
		right -= indentW
		s.indent = box{right, top, indentW, statusHeight}
		fg, _ := a.drawStatusButton(s.indent, s.menu == statusIndent)
		a.note(right+8, mid+4, label, fg)
	}
	// With a long position and a keyboard mode label, leave the Git
	// buttons clear even at the minimum window width.
	if a.git.branch != "" {
		if room := right - 94 - branchCaret - measure(strconv.Itoa(a.git.count)); room < width {
			pos = a.fitName(&a.small, pos, room-18)
			width = measure(pos) + 18
		}
	}
	right -= width
	s.cursor = box{right, top, width, statusHeight}
	fg, _ := a.drawStatusButton(s.cursor, a.dialog == "goto")
	a.note(right+10, mid+4, pos, fg)
	if problemsW > 0 {
		if right-problemsW <= minLeft {
			// Keep the count in reach on a narrow window.
			saved += problemsW
			problemsLabel = strconv.Itoa(problems)
			problemsW = measure(problemsLabel) + 38
			saved -= problemsW
		}
		right -= problemsW
		s.problems = box{right, top, problemsW, statusHeight}
		// Everything takes the color of the worst problem.
		severity := lspbridge.Warning
		if errors > 0 {
			severity = lspbridge.Error
		}
		fg := a.diagnosticColor(severity)
		a.drawStatusButton(s.problems, false)
		if a.problemsHeight() > 0 {
			a.statusUnderline(s.problems, fg)
		}
		a.badge(right+17, mid, 7, problemIcon(severity), fg)
		a.note(right+29, mid+4, problemsLabel, fg)
	}
	if detail != "" {
		w := measure(detail)
		if right-w > minLeft {
			right -= w + 10
			a.note(right, mid+4, detail, a.blue)
		} else {
			saved += w + 10
		}
	}
	right -= 10
	if a.lsp != nil {
		if c := a.lsp.hover.card; c != nil && c.over != "" {
			s.path = box{}
			a.note(14, mid+4, a.fitName(&a.small, c.over, right-20), a.blue)
			return
		}
	}
	mark := a.git.mark(t.Name)
	gitLabel, markWidth := "", 0
	if mark.kind != gitClean {
		gitLabel = mark.label()
		markWidth = measure(gitLabel) + 12
	}
	// Reserve a short path and keep a compact branch beside the change
	// count. Expand the Git file status only when it fits alongside both.
	const pathRoom, compactGit = 86, 144 + branchCaret
	room := right - pathRoom
	left := a.drawBranch(mid, min(room, max(compactGit, room-saved-markWidth)))
	if markWidth > 0 && right-left-markWidth < pathRoom {
		gitLabel = mark.kind.badge()
		markWidth = 0
		if gitLabel != "" {
			markWidth = measure(gitLabel) + 12
		}
	}
	if right-left < 34+markWidth {
		s.path = box{}
		return
	}
	space := right - left - markWidth
	info := s.info
	added, removed, _ := a.lineChangeLabels()
	changed := added+removed != ""
	if changed {
		info = added + removed // a comparison is about these
	}
	if space-measure(info) < 146 {
		info = ""
	}
	unsaved := 0 // room for the dot after the name
	if t.dirty() {
		unsaved = 14
	}
	name := a.fitName(&a.small, t.label(), max(0, space-measure(info)-statusFileRoom-8-unsaved))
	s.path = box{left, top, min(space, a.statusFileWidth(name)+unsaved+statusFileRoom), statusHeight}
	a.clip = box{0, top, right, statusHeight}
	a.drawStatusButton(s.path, false)
	if s.copied {
		a.icon(iconCheck, left+statusFileIcon+7, mid, a.blue)
		a.note(left+statusFileLabel, mid+4, "Copied", a.blue)
	} else {
		a.fileIcon(left+statusFileIcon, mid, t.Name)
		if space >= statusFileRoom+8+unsaved {
			end := a.note(left+statusFileLabel, mid+4, name, a.fg)
			if unsaved > 0 {
				a.icon(iconDot, end+9, mid, a.blue)
			}
		}
	}
	x := s.path.x + s.path.w
	if gitLabel != "" {
		a.note(x+5, mid+4, gitLabel, a.gitColor(mark.kind))
		x += markWidth
	}
	if info != "" && changed {
		a.drawLineChanges(x+9, mid+4)
	} else if info != "" {
		a.note(x+9, mid+4, info, a.dim)
	}
	a.full()
}

const (
	indentAuto     = 1
	indentSpaces   = 2
	indentTabs     = 3
	indentFirst    = 4
	indentLast     = indentFirst + maxTabSize - 1
	statusPath     = indentLast + 1
	statusCursor   = indentLast + 2
	statusIndent   = indentLast + 3
	statusGit      = indentLast + 4
	statusBranch   = indentLast + 5
	statusKeyboard = indentLast + 6
	statusWrap     = indentLast + 7
	statusLanguage = indentLast + 8
	statusFormat   = indentLast + 9
	statusBranches = indentLast + 10
	statusProblems = indentLast + 11
	statusExtended = indentLast + 12 // and the ones after it
)

type statusMenuLayout struct {
	panel   box
	buttons [indentLast + 1]box
}

func (a *app) statusLayout() statusMenuLayout {
	if a.status.menu == statusLanguage {
		return a.serverLayout().statusMenuLayout
	}
	return a.indentLayout()
}

func (a *app) statusPopup(anchor box, height int) box {
	const width = 288
	x := clamp(anchor.x+anchor.w/2-width/2, 10, a.w-width-10)
	return box{x, a.contentBottom() - height - 8, width, height}
}

func (a *app) indentLayout() statusMenuLayout {
	l := statusMenuLayout{panel: a.statusPopup(a.status.indent, 174)}
	x, y := l.panel.x, l.panel.y
	l.buttons[indentAuto] = box{x + 156, y + 9, 118, 28}
	l.buttons[indentSpaces] = box{x + 14, y + 47, 128, 34}
	l.buttons[indentTabs] = box{x + 146, y + 47, 128, 34}
	for i := 0; i < maxTabSize; i++ {
		l.buttons[indentFirst+i] = box{x + 14 + i*33, y + 126, 29, 32}
	}
	return l
}

func (l statusMenuLayout) hit(x, y int) int {
	for id, b := range l.buttons {
		if b.has(x, y) {
			return id
		}
	}
	return 0
}

func (a *app) drawIndentMenu() {
	l := a.indentLayout()
	p := l.panel
	a.panel(p, 10)
	a.text(p.x+16, p.y+28, "Indentation", a.fg)
	a.divider(p.x+16, p.y+92, p.w-32)
	a.note(p.x+16, p.y+113, "Tab size", a.dim)
	d := a.doc()
	hover := l.hit(a.mx, a.my)
	for i := indentAuto; i <= indentLast; i++ {
		b := l.buttons[i]
		var name string
		var active bool
		switch i {
		case indentAuto:
			_, custom := a.Indents[a.activeName()]
			name, active = "Auto-detect", !custom
		case indentSpaces:
			name, active = "Spaces", !d.indent.Tabs
		case indentTabs:
			name, active = "Tabs", d.indent.Tabs
		default:
			name, active = strconv.Itoa(i-indentFirst+1), d.indent.size() == i-indentFirst+1
		}
		over := hover == i
		pressed := over && int(a.status.pressed) == i
		if a.status.focus == i {
			a.focusRing(b, actionRadius)
		}
		fg := a.actionFace(b, actionRadius, chosenAction(active), over, pressed)
		cx, cy := b.x+b.w/2, b.y+b.h/2
		if i == indentAuto {
			if active {
				a.icon(iconCheck, b.x+18, cy, fg)
				cx += 9
			}
			a.noteCenter(cx, cy+4, name, fg)
		} else {
			a.text(cx-a.width(&a.ui, name)/2, cy+5, name, fg)
		}
	}
}

func (a *app) chooseIndent(id int) {
	if id == indentAuto {
		a.setIndent(nil)
		return
	}
	value := a.doc().indent
	switch id {
	case indentSpaces, indentTabs:
		value.Tabs = id == indentTabs
	default:
		value.Size = id - indentFirst + 1
	}
	a.setIndent(&value)
}

func (a *app) statusKey(e event) {
	s := &a.status
	s.pressed = 0
	switch e.key {
	case "Escape":
		s.menu = 0
	case "Left", "Up", "Right", "Down", "Tab":
		step := 1
		if e.key == "Left" || e.key == "Up" || e.key == "Tab" && e.shift {
			step = -1
		}
		if s.menu == statusLanguage {
			if (a.canRetryServer() || a.needsTrust()) && (s.focus == serverToggle || s.focus == 0 && step < 0) {
				s.focus = serverRetry
			} else {
				s.focus = serverToggle
			}
			break
		}
		if s.focus == 0 {
			s.focus = indentFirst + a.doc().indent.size() - 1
		}
		s.focus = (s.focus-1+step+indentLast)%indentLast + 1
	case "Return", "Keypad Enter", "Space":
		if s.menu == statusLanguage {
			a.chooseServerAction(s.focus)
			break
		}
		if s.focus != 0 {
			a.chooseIndent(s.focus)
		}
		if e.key != "Space" {
			s.menu = 0
		}
	default:
		if s.menu == statusIndent && len(e.key) == 1 && e.key[0] >= '1' && e.key[0] <= '8' {
			s.focus = indentFirst + int(e.key[0]-'1')
			a.chooseIndent(s.focus)
		}
	}
	a.paint = true
}

func (a *app) statusMouse(e event, wasY int) bool {
	s := &a.status
	if a.drag != "" || a.pressed != noButton || a.dialogPressed != noPart || a.confirming() || a.dialog == "conflict" || s.cursor.w == 0 && s.indent.w == 0 && s.wrap.w == 0 && s.keyboard.w == 0 && a.git.branch == "" {
		return false
	}
	x, y := e.x, e.y
	if e.kind == evMouse && !s.path.has(x, y) {
		s.copied = false
	}
	if s.menu == 0 && y < a.contentBottom() && s.pressed == 0 {
		if wasY >= a.contentBottom() {
			a.paint = true
		}
		return false
	}
	a.paint = true
	id := 0
	if s.menu != 0 {
		l := a.statusLayout()
		if e.kind == evDown && !l.panel.has(x, y) {
			s.menu, s.pressed = 0, 0
			return true
		}
		id = l.hit(x, y)
	} else {
		switch {
		case s.wrap.has(x, y):
			id = statusWrap
		case s.language.has(x, y):
			id = statusLanguage
		case s.keyboard.has(x, y):
			id = statusKeyboard
		case s.branch.has(x, y):
			id = statusBranch
		case s.branches.has(x, y):
			id = statusBranches
		case s.git.has(x, y):
			id = statusGit
		case s.problems.has(x, y):
			id = statusProblems
		case s.cursor.has(x, y):
			id = statusCursor
		case s.indent.has(x, y):
			id = statusIndent
		case s.format.has(x, y):
			id = statusFormat
		case s.path.has(x, y):
			id = statusPath
		default:
			for i, v := range s.extensions {
				if v.command != "" && v.has(x, y) {
					id = statusExtended + i
				}
			}
		}
	}
	if e.kind == evMouse {
		s.focus = 0
		icon := cursorArrow
		if id != 0 && a.dialog != "goto" {
			icon = cursorHand
		}
		if e.resizeCursor != 0 {
			icon = e.resizeCursor
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
	}
	// The bar acts on press. Popup controls wait for release.
	chosen := e.kind == evDown && e.button == 1 && id != 0
	if s.menu != 0 {
		chosen = s.pressed.clicked(e, id)
	}
	if chosen {
		a.stopScroll()
		switch id {
		case statusWrap:
			a.setWrap(a.wrapPath(), false)
		case statusGit, statusBranch, statusBranches, statusKeyboard, statusFormat:
			if a.findOpen() {
				a.dialogAction(dismissPanel)
			}
			switch id {
			case statusKeyboard:
				a.runCommand(command{id: pickKeyboardMode})
			case statusFormat:
				a.runCommand(command{id: pickEncoding})
			case statusBranch:
				a.toggleBranchPanel()
			case statusBranches:
				a.pickBranch()
			case statusGit:
				a.toggleGitView()
			}
		case statusIndent, statusLanguage:
			a.dialog, a.focus = "", "code"
			s.menu, s.focus = id, 0
		case statusProblems:
			a.toggleProblems()
		case statusCursor:
			a.prompt("goto")
		case statusPath:
			name := a.comparedFile()
			if name == "" {
				name = a.activeName()
			}
			if s.copied = copyText(name); !s.copied {
				a.copyFailed("path")
			}
		case statusExtended, statusExtended + 1, statusExtended + 2:
			v := s.extensions[id-statusExtended]
			for _, c := range a.extensions.commands {
				if c.ext == v.ext && c.id == v.command && !c.view {
					a.startExtension(c)
				}
			}
		default:
			if s.menu == statusLanguage {
				a.chooseServerAction(id)
			} else {
				a.chooseIndent(id)
			}
		}
	}
	return true
}

type statusExtension struct {
	box
	ext     *installedExtension
	command string
}

// Labels of running extensions take a quarter of a wide window at most.
func (a *app) drawExtensionStatus(right int) int {
	if a.w < 760 {
		return right
	}
	s, room := &a.status, a.w/4
	for i, v := range a.extensions.status[:min(len(a.extensions.status), len(s.extensions))] {
		w := a.width(&a.small, v.Text) + 20
		if w > room {
			break
		}
		room -= w
		right -= w
		b := box{right, a.contentBottom(), w, statusHeight}
		s.extensions[i] = statusExtension{b, v.ext, v.Command}
		if v.Command != "" {
			a.drawStatusButton(b, false)
		}
		a.note(right+10, b.y+statusHeight/2+4, v.Text, a.fg)
	}
	return right
}

func (a *app) drawWrapButton(b box, name string) {
	_, glyph := a.drawStatusButton(b, a.wrapEnabled(name))
	a.iconIn(b, iconWrap, glyph)
}

func (a *app) statusUnderline(b box, fg ink) {
	a.fill(b.x+7, b.y+b.h-3, b.w-14, 2, fg)
}

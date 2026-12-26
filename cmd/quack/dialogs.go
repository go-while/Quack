package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type dialogPart int

const (
	noPart dialogPart = iota
	queryField
	replaceField
	toggleReplace
	prevMatch
	nextMatch
	dismissPanel
	jumpLine
	replaceOne
	replaceEvery
	closeDiscard
	closeCancel
	closeSave
	moveToTrash
	connectRemote
	caseOption
	wordOption
	partCount
)

type dialogLayout struct {
	panel box
	parts [partCount]box
	count int // room for the match count at the end of the query
}

// Reserve space below the document when the controls and a useful query
// field can share a row. Short windows keep the movable compact panel.
func (a *app) findBarHeight() int {
	if !a.findOpen() || a.w-a.Width < 580 || a.editorBottom()-a.barHeight() < 380 || a.doc() == nil || a.doc().binary() {
		return 0
	}
	field := max(36, a.fieldLine()+8)
	h := field + 16
	if a.findMode() == "replace" {
		h += field + 6
	}
	return h
}

func (a *app) findBar(h, field int) dialogLayout {
	x, y := a.Width, a.editorBottom()-h
	l := dialogLayout{panel: box{x, y, a.w - x, h}}
	// Keep the count and actions near the query on wide displays.
	margin := max(0, (l.panel.w-920)/2)
	x += margin
	mid := y + 8 + field/2
	// The query and its two navigation buttons share the replacement
	// field's width. Keep the options aligned with the editing actions.
	button := 106
	l.count = 120
	if l.panel.w < 680 {
		button, l.count = 96, 96
	}
	second := a.w - margin - 49 - button
	first := second - 6 - button
	edge := first - 12
	start, end := x+44, edge-74
	l.parts[dismissPanel] = box{a.w - margin - 37, mid - 15, 28, 30}
	l.parts[caseOption] = box{first, mid - 14, button, 28}
	l.parts[wordOption] = box{second, mid - 14, button, 28}
	if a.finder.selection {
		start, end = x+94, edge
	} else {
		if a.doc().readOnly {
			start = x + 12
		} else {
			l.parts[toggleReplace] = box{x + 8, mid - 15, 28, 30}
		}
		l.parts[prevMatch] = box{end + 7, mid - 16, 32, 32}
		l.parts[nextMatch] = box{end + 42, mid - 16, 32, 32}
	}
	l.parts[queryField] = box{start, y + 8, end - start, field}
	if a.findMode() == "replace" {
		y += field + 14
		if !a.finder.selection {
			l.parts[replaceOne] = box{first, y + (field-34)/2, button, 34}
		}
		l.parts[replaceEvery] = box{second, y + (field-34)/2, button, 34}
		l.parts[replaceField] = box{start, y, edge - start, field}
	}
	return l
}

// Use the same rectangles for drawing, pointer feedback and clicks.
func (a *app) dialogLayout() dialogLayout {
	var l dialogLayout
	extra := max(0, a.fieldLine()+8-36)
	fieldH := 36 + extra
	if a.dialog == "ssh" {
		w, h := min(510, a.w-32), 194+extra
		x, y := (a.w-w)/2, (a.h-h)/2
		l.panel = box{x, y, w, h}
		l.parts[queryField] = box{x + 22, y + 60, w - 44, fieldH}
		l.parts[closeCancel] = box{x + w - 226, y + h - 57, 88, 36}
		l.parts[connectRemote] = box{x + w - 128, y + h - 57, 106, 36}
		return l
	}
	if a.dialog == "saveAs" {
		return a.saveAsLayout(fieldH)
	}
	if a.gotoOpen() {
		p := a.statusPopup(a.status.cursor, 94+extra)
		l.panel = p
		l.parts[dismissPanel] = box{p.x + p.w - 37, p.y + 7, 28, 28}
		l.parts[queryField] = box{p.x + 14, p.y + 44, p.w - 100, fieldH}
		l.parts[jumpLine] = box{p.x + p.w - 76, p.y + 44 + extra/2, 62, 36}
		return l
	}
	if a.confirming() {
		w, h := min(440, a.w-32), 160
		if a.dialog == "keepBranch" {
			w = min(514, a.w-24)
		}
		x, y := (a.w-w)/2, (a.h-h)/2
		l.panel = box{x, y, w, h}
		if a.dialog == "keepBranch" {
			l.parts[closeDiscard] = box{x + 15, y + 102, 134, 36}
			l.parts[closeCancel] = box{x + w - 303, y + 102, 78, 36}
			l.parts[closeSave] = box{x + w - 215, y + 102, 200, 36}
		} else if a.dialog == "switch" {
			l.parts[closeCancel] = box{x + w - 302, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 204, y + 102, 182, 36}
		} else if a.dialog == "stage" || a.dialog == "restoreRevision" || a.dialog == "download" {
			l.parts[closeCancel] = box{x + w - 260, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 162, y + 102, 140, 36}
		} else if a.dialog == "trash" {
			l.parts[closeCancel] = box{x + w - 260, y + 102, 88, 36}
			l.parts[moveToTrash] = box{x + w - 162, y + 102, 140, 36}
		} else {
			l.parts[closeDiscard] = box{x + 22, y + 102, 94, 36}
			l.parts[closeCancel] = box{x + w - 202, y + 102, 88, 36}
			l.parts[closeSave] = box{x + w - 106, y + 102, 84, 36}
		}
		return l
	}
	if h := a.findBarHeight(); h > 0 {
		return a.findBar(h, fieldH)
	}
	w := min(458, a.w-a.Width-26)
	h := 54 + extra
	if !a.doc().binary() {
		h += 30
	}
	if a.finder.selection {
		h += 44 + extra
	} else if a.findMode() == "replace" {
		h += 44 + extra
		if w < 396 {
			h += 42
		}
	}
	x, y := max(a.Width+10, a.editorRight()-w-8), a.barHeight()+12
	if a.findBottom {
		y = a.editorBottom() - h - 12
	}
	l.panel = box{x, y, w, h}
	if !a.doc().binary() {
		l.parts[caseOption] = box{x + 10, y + h - 33, 107, 26}
		l.parts[wordOption] = box{x + 123, y + h - 33, 113, 26}
	}
	if a.finder.selection {
		l.parts[dismissPanel] = box{x + w - 36, y + 12 + extra/2, 28, 30}
		l.parts[queryField] = box{x + 86, y + 9, w - 130, fieldH}
		l.parts[replaceField] = box{x + 10, y + 53 + extra, w - 128, fieldH}
		l.parts[replaceEvery] = box{x + w - 110, y + 54 + extra + extra/2, 100, 34}
		return l
	}
	l.parts[toggleReplace] = box{x + 6, y + 12 + extra/2, 28, 30}
	l.parts[queryField] = box{x + 38, y + 9, w - 151, fieldH}
	if d := a.doc(); d == nil || d.binary() || d.readOnly {
		l.parts[toggleReplace] = box{}
		l.parts[queryField] = box{x + 10, y + 9, w - 123, fieldH}
		if a.finder.hex {
			l.parts[queryField] = box{x + 44, y + 9, w - 157, fieldH}
		}
	}
	l.parts[prevMatch] = box{x + w - 106, y + 12 + extra/2, 30, 30}
	l.parts[nextMatch] = box{x + w - 75, y + 12 + extra/2, 30, 30}
	l.parts[dismissPanel] = box{x + w - 36, y + 12 + extra/2, 28, 30}
	if a.findMode() == "replace" {
		buttonY := y + 54 + extra + extra/2
		fieldW := w - 38 - 10 - 200
		if w < 396 {
			fieldW = w - 38 - 10
			buttonY = y + 96 + 2*extra
		}
		l.parts[replaceField] = box{x + 38, y + 53 + extra, fieldW, fieldH}
		l.parts[replaceOne] = box{x + w - 202, buttonY, 84, 34}
		l.parts[replaceEvery] = box{x + w - 112, buttonY, 102, 34}
	}
	return l
}

func (l *dialogLayout) hit(x, y int) dialogPart {
	for id, b := range l.parts {
		if b.has(x, y) {
			return dialogPart(id)
		}
	}
	return noPart
}

func (l *dialogLayout) textBox(id dialogPart) box {
	b := l.parts[id]
	pad := 10
	if id == queryField {
		b.w -= l.count
		if l.parts[toggleReplace].w > 0 && b.w >= 152 {
			pad = 32
		}
	}
	return box{b.x + pad, b.y + 2, b.w - pad - 9, b.h - 4}
}

func (a *app) gotoOpen() bool { return a.dialog == "goto" || a.dialog == "ex" || a.dialog == "saveAs" }
func (a *app) confirming() bool {
	return a.dialog == "restoreRevision" || a.dialog == "download" || a.dialog == "stage" || a.dialog == "close" || a.dialog == "trash" || a.dialog == "switch" || a.dialog == "keepBranch"
}

// Keep the panel in place unless it covers the hit. When the user enters
// the replacement field, reveal the preview without changing the selection.
func (a *app) uncoverMatch() {
	d := a.doc()
	if d == nil {
		return
	}
	hit := d.main()
	preview := false
	if a.focus == "replacement" {
		if f := a.matchSummary(); f.preview() {
			hit, preview = f.target, true
		}
	}
	if hit.empty() {
		return
	}
	s := a.editorList()
	var right, line int
	if d.binary() {
		right, line = a.codeRight(), d.hexOffset()/d.hexCols
	} else if a.handlers == &wrappedEditor {
		w := a.wrapGrid()
		at := hit.hi()
		row, ready := a.wrapPosition(w, at)
		if !ready {
			return
		}
		seg := w.segment(row, a.wrapSide())
		right, line = a.codeX()+(seg.indent+seg.cells(at))*a.cw, row
	} else {
		size := d.indent.size()
		x, y := d.root.xy(hit.hi(), size)
		columns := a.editorColumns()
		if preview {
			start, _ := d.root.xy(hit.lo(), size)
			directions := d.root.lineDirections(y, size)
			left, end := directions.edge(start), directions.edge(x)
			a.revealRange(columns, min(left, end)*a.cw, max(left, end)*a.cw, 1)
		}
		right, line = a.codeX()+x*a.cw-int(columns.destination()), a.viewRow(y)
	}
	if preview {
		a.revealRow(s, line, 2)
	}
	top := s.top() + s.pad + line*a.lh - int(s.destination())
	if h := a.findBarHeight(); h > 0 {
		// Expanding the bar can otherwise hide a preselected match.
		if top < s.top()+s.height+h && top+a.lh > s.top()+s.height {
			a.revealRow(s, line, 1)
		}
		return
	}
	b := a.dialogLayout().panel.inset(-6)
	if right > b.x && top < b.y+b.h && top+a.lh > b.y {
		a.findBottom = !a.findBottom
	}
}

func (a *app) dialogAction(id dialogPart) {
	a.dialogPressed = noPart
	a.paint = true
	if a.dialog == "restoreRevision" {
		a.confirmRevision(id == closeSave)
		return
	}
	if a.dialog == "switch" || a.dialog == "keepBranch" {
		a.confirmCheckout(id)
		return
	}
	if a.dialog == "download" {
		a.confirmDownload(id == closeSave)
		return
	}
	if a.dialog == "stage" {
		a.confirmStage(id == closeSave)
		return
	}
	if a.dialog == "trash" {
		if a.trashing() {
			return
		}
		switch id {
		case dismissPanel, closeCancel:
			a.trash, a.dialog, a.focus = nil, "", "tree"
		case moveToTrash:
			t := a.trash
			t.done = make(chan error, 1)
			go func(root string) { t.done <- t.move(root) }(a.root)
		}
		return
	}
	switch id {
	case caseOption:
		a.toggleSearch(matchCase)
	case wordOption:
		a.toggleSearch(wholeWord)
	case dismissPanel, closeCancel:
		if a.findOpen() {
			a.recordFind()
			a.kept = nil
			a.finder.selection, a.finder.hex = false, false
			a.finder.summary = findSummary{}
		}
		a.dialog, a.focus = "", "code"
	case jumpLine:
		if a.dialog == "saveAs" {
			a.finishSaveAs()
			return
		}
		if a.dialog == "ex" {
			a.exCommand()
			return
		}
		if target, ok := a.lineTarget(); ok {
			a.goTo(target, a.location())
			a.dialog, a.focus = "", "code"
		}
	case closeSave:
		a.dialog, a.focus = "", "code"
		if t := a.current(); t != nil && t.Untitled {
			a.promptSaveAs(true)
		} else if a.saveFiles(false) {
			a.saving.closeAfter = a.current()
		}
	case closeDiscard:
		a.removeTab(a.Active, true)
	case toggleReplace:
		if d := a.doc(); d == nil || d.binary() || d.readOnly {
			return
		}
		if a.findMode() == "replace" {
			a.dialog, a.focus = "find", "dialog"
		} else {
			a.dialog, a.focus = "replace", "replacement"
		}
		a.uncoverMatch()
	case prevMatch:
		if d := a.doc(); d != nil && !a.finder.selection && a.findQuery() != "" {
			a.rememberFind()
			a.searchFile(a.findQuery(), true)
		}
	case nextMatch, replaceOne, replaceEvery:
		a.find(id != nextMatch, id == replaceEvery)
	}
}

func (a *app) disabledPart(id dialogPart) bool {
	if a.dialog == "ssh" {
		return (id == queryField || id == connectRemote) && a.welcome.pending != nil || id == connectRemote && a.field.text == ""
	}
	if a.trashing() {
		return true
	}
	if id == jumpLine && a.dialog == "ex" {
		return false
	}
	if id == jumpLine && a.dialog == "saveAs" {
		return strings.TrimSpace(a.field.text) == ""
	}
	if id == jumpLine {
		_, ok := a.lineTarget()
		return !ok
	}
	switch id {
	case prevMatch, nextMatch, replaceOne, replaceEvery:
		return a.findQuery() == "" || a.matchSummary().noMatches
	}
	return false
}

func (a *app) dialogButton(id dialogPart, b box, label string) {
	disabled := a.disabledPart(id)
	over := !disabled && b.has(a.mx, a.my)
	kind := plainAction
	switch id {
	case caseOption, wordOption:
		a.dialogToggle(id, b, label, over)
		return
	case closeSave, jumpLine, replaceOne, connectRemote:
		kind = primaryAction
	case closeDiscard, moveToTrash:
		kind = dangerAction
	}
	if disabled {
		kind = disabledAction
	}
	if (a.confirming() || a.dialog == "ssh" && a.focus == "button") && a.closeFocus == id && id != closeSave && !disabled {
		a.focusRing(b, actionRadius)
	}
	a.actionButton(b, label, kind, over, over && a.dialogPressed == id)
}

// The same options and icons as project search.
func (a *app) dialogToggle(id dialogPart, b box, label string, over bool) {
	icon, on := iconMatchCase, !a.options.IgnoreCase
	if id == wordOption {
		icon, on = iconWholeWord, a.options.WholeWord
	}
	a.toolFace(b, over, on)
	fg := a.toolInk(over, on)
	w := a.width(&a.small, label)
	x, mid := b.x+(b.w-w)/2, b.y+b.h/2
	if w+30 <= b.w {
		x += 11
		a.icon(icon, x-13, mid, fg)
	}
	a.note(x, mid+4, label, fg)
}

func (a *app) dialogField(l dialogLayout, id dialogPart, placeholder string) {
	b := l.parts[id]
	f, focused := &a.field, a.focus == "dialog"
	if id == replaceField {
		f, focused = &a.replacement, a.focus == "replacement"
	}
	edge := a.thumb
	if focused {
		edge = a.blue
		if a.dialog == "saveAs" && a.saveAs.failed(f.text) || a.dialog == "goto" && f.text != "" && a.disabledPart(jumpLine) || a.findOpen() && a.finder.hex && f.text != "" && a.findQuery() == "" {
			edge = a.red
		}
	}
	a.well(b, 6, edge, focused)
	text := l.textBox(id)
	if text.x-b.x > 10 {
		a.icon(iconSearch, b.x+17, b.y+b.h/2, a.dim)
	}
	a.inputBox(f, text, placeholder, focused)
}

func (a *app) dialogIcon(id dialogPart, b box, icon symbol) {
	b = b.toolSquare()
	if a.disabledPart(id) {
		a.iconIn(b, icon, a.muted.opacity(155))
		return
	}
	over := b.has(a.mx, a.my)
	if icon == iconClose {
		a.closeButton(b, over)
		return
	}
	a.toolIcon(b, icon, over, false)
}

func (a *app) gotoPanel(l dialogLayout) {
	p, d := l.panel, a.doc()
	a.panel(p, 10)
	title, placeholder := "Go to line", "Line, line:column or %"
	close := l.parts[dismissPanel]
	hint, color := strconv.Itoa(d.root.lines())+" lines", a.dim
	switch {
	case a.dialog == "ex":
		title, placeholder, hint = "Vim command", ":", ":w   :q   :wq"
	case d.binary():
		title, placeholder, hint = "Go to offset", "Hex offset or %", "Hexadecimal"
		if a.field.text != "" && a.disabledPart(jumpLine) {
			hint, color = "Invalid offset", a.red
		}
	case a.field.text != "" && a.disabledPart(jumpLine):
		hint, color = "Invalid position", a.red
	case d.src.ready != nil:
		hint = "Indexing…"
	case d.root.lines() == 1:
		hint = "1 line"
	}
	a.panelHeading(p, close.x-8, title, hint, color)
	a.dialogIcon(dismissPanel, close, iconClose)
	a.dialogField(l, queryField, placeholder)
	a.dialogButton(jumpLine, l.parts[jumpLine], "Go")
}

func (a *app) findPanel(l dialogLayout) {
	docked := a.findBarHeight() > 0
	if docked {
		b := l.panel
		a.fill(b.x, b.y, b.w, b.h, a.top)
		a.fill(b.x, b.y, b.w, 1, a.border)
	} else {
		a.panel(l.panel, 10)
	}
	if l.parts[caseOption].w != 0 {
		a.dialogButton(caseOption, l.parts[caseOption], "Match case")
		a.dialogButton(wordOption, l.parts[wordOption], "Whole word")
		if !docked {
			label := a.matchSummary().label
			x := l.panel.x + l.panel.w - 14 - a.width(&a.ui, label)
			if b := l.parts[wordOption]; x > b.x+b.w+8 {
				a.text(x, b.y+b.h/2+5, label, a.dim)
			}
		}
	}
	hint := "Find in file"
	if a.finder.selection {
		a.note(l.parts[queryField].x-74, l.parts[queryField].y+l.parts[queryField].h/2+4, "Selection", a.blue)
		hint = "Find"
	} else if a.finder.hex {
		a.note(l.panel.x+11, l.parts[queryField].y+l.parts[queryField].h/2+4, "HEX", a.blue)
		hint = "41 00 FF"
	} else if a.doc().binary() {
		hint = "Find text in file"
	}
	a.dialogField(l, queryField, hint)
	if l.count > 0 {
		b := l.parts[queryField]
		summary := a.matchSummary()
		label := summary.label
		if a.width(&a.small, label) > l.count-14 {
			label = a.fitLabel(&a.small, summary.label, l.count-14, ellipsisEnd)
		}
		a.noteRight(b.x+b.w-12, b.y+b.h/2+4, label, a.dim)
	}
	toggle := iconRight
	if a.findMode() == "replace" {
		toggle = iconDown
		a.dialogField(l, replaceField, "Replace with")
		if !a.finder.selection {
			a.dialogButton(replaceOne, l.parts[replaceOne], a.replaceOneLabel())
		}
		a.dialogButton(replaceEvery, l.parts[replaceEvery], "Replace all")
	}
	a.fill(l.parts[dismissPanel].x-5, l.parts[dismissPanel].y+6, 1, 18, a.border)
	for i, icon := range []symbol{toggle, iconUp, iconDown, iconClose} {
		id := toggleReplace + dialogPart(i)
		if l.parts[id].w != 0 {
			a.dialogIcon(id, l.parts[id], icon)
		}
	}
}

// Preserve both ends of a long filename, including its extension.
func (p *painter) fitName(f *face, name string, width int) string {
	return p.fitLabel(f, name, width, ellipsisMiddle)
}

type ellipsisPosition int

const (
	ellipsisStart ellipsisPosition = iota
	ellipsisMiddle
	ellipsisEnd
)

func (p *painter) fitLabel(f *face, name string, width int, at ellipsisPosition) string {
	if p.width(f, name) <= width {
		return name
	}
	width = width*64 - p.exactWidth(f, "…")
	if width < 0 {
		return ""
	}
	left, right := 0, len(name)
	front := at != ellipsisStart
	for left < right {
		i := left
		if !front {
			i = right - previousUnit(name[left:right])
		}
		n, w := p.labelUnit(f, name[i:right])
		width -= w
		if width < 0 {
			break
		}
		if front {
			left += n
		} else {
			right = i
		}
		if at == ellipsisMiddle {
			front = !front
		}
	}
	return name[:left] + "…" + name[right:]
}

func (a *app) drawModal(l dialogLayout) {
	b := l.panel
	a.fill(0, 0, a.w, a.h, ink(0).opacity(102))
	a.panel(b, 13)
	if a.dialogTitle.Face == nil {
		a.dialogTitle = a.systemFonts.strongFace(a.px(18))
	}
}

func (a *app) drawConfirmation(l dialogLayout) {
	a.drawModal(l)
	b := l.panel
	prefix, suffix := "Save changes to “", "”?"
	name := filepath.Base(a.activeName())
	hint := "Closing without saving will discard your changes."
	id, accent := iconSave, a.blue
	if a.dialog == "restoreRevision" {
		prefix, suffix = "Restore “", "” to "+a.revision.commit.id[:7]+"?"
		hint = "Replace local edits and save this file. Undo is available."
		id, accent = iconRestore, a.gold
	}
	if a.dialog == "switch" {
		name = a.checkout.target()
		prefix = "Save and switch to “"
		hint = "Save all edited files in this window before switching."
	}
	if a.dialog == "keepBranch" {
		id, accent = iconBranch, a.gold
		prefix, name, suffix = "Keep commit ", a.checkout.head[:7], " on a new branch?"
		hint = "Switching now would leave this commit without a branch."
	}
	if a.dialog == "download" {
		id, accent = iconDown, a.gold
		prefix, name = "Download “", filepath.Base(a.download.name)
		hint = "This file is " + fileSize(int(a.download.size)) + ". It needs that much free disk space."
	}
	if a.dialog == "stage" {
		name = filepath.Base(a.pendingStage.item.name)
		hint = "Save the file and stage all its changes."
		if a.pendingStage.selection != nil {
			hint = "Save all edits and stage only the selected lines."
		}
	}
	if a.dialog == "trash" {
		id, accent = iconTrash, a.red
		prefix, suffix = "Move “", "” to Trash?"
		name = a.trash.name
		hint = "You can restore this file from the system Trash."
		if a.trash.info.IsDir() {
			hint = "The folder and all its contents will move to Trash."
		} else if a.trash.info.Mode()&os.ModeSymlink != 0 {
			hint = "Only the link will move. Its target stays in place."
		}
	}
	name = strings.ReplaceAll(name, "\n", " ")
	a.badge(b.x+36, b.y+33, 15, id, accent)
	name = a.fitName(&a.dialogTitle, name, b.w-84-a.width(&a.dialogTitle, prefix+suffix))
	a.label(&a.dialogTitle, b.x+61, b.y+39, prefix+name+suffix, a.fg)
	a.text(b.x+22, b.y+68, hint, a.dim)
	a.divider(b.x+20, b.y+85, b.w-40)
	a.dialogButton(closeCancel, l.parts[closeCancel], "Cancel")
	if a.dialog == "restoreRevision" {
		a.dialogButton(closeSave, l.parts[closeSave], "Restore and Save")
		return
	}
	if a.dialog == "switch" {
		a.dialogButton(closeSave, l.parts[closeSave], "Save All and Switch")
		return
	}
	if a.dialog == "keepBranch" {
		a.dialogButton(closeDiscard, l.parts[closeDiscard], "Switch Anyway")
		a.dialogButton(closeSave, l.parts[closeSave], "Create Branch and Switch")
		return
	}
	if a.dialog == "trash" {
		label := "Move to Trash"
		if a.trashing() {
			label = "Moving…"
		}
		a.dialogButton(moveToTrash, l.parts[moveToTrash], label)
		return
	}
	if a.dialog == "download" {
		a.dialogButton(closeSave, l.parts[closeSave], "Download")
		return
	}
	if a.dialog == "stage" {
		a.dialogButton(closeSave, l.parts[closeSave], "Save and Stage")
		return
	}
	a.dialogButton(closeDiscard, l.parts[closeDiscard], "Discard")
	a.dialogButton(closeSave, l.parts[closeSave], "Save")
}

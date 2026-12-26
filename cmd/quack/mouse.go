package main

import "time"

const splitGrab = 3

// Drag the sidebar's right edge to resize it.
func (a *app) onSplit(x int) bool { return abs(x-a.Width) <= splitGrab }

type selectionUnit uint8

const (
	dragChars selectionUnit = iota
	dragWords
	dragLines
)

// Keep both edges of the original token or line. Crossing it switches
// the fixed edge without dropping any of the initial selection.
func (start cursor) through(target cursor) cursor {
	if target.Anchor < start.Anchor {
		return cursor{start.Head, target.Anchor}
	}
	return cursor{start.Anchor, max(start.Head, target.Head)}
}

// Menu IDs start at one. Zero is the space between items.
type menuPress int

func (p *menuPress) clicked(e event, id int) bool {
	if e.button == 1 {
		switch e.kind {
		case evDown:
			*p = menuPress(id)
		case evUp:
			down := *p
			*p = 0
			return id != 0 && int(down) == id
		}
	}
	return false
}

func (a *app) sidebarTrack(s scrollList) box {
	if a.sidebarScrollbar(s).limit() == 0 {
		return box{}
	}
	return box{a.Width - scrollW, s.top(), scrollW - splitGrab, s.height}
}

// Anything that opens, toggles or navigates acts on press, like the file tree.
// These wait for release so moving off cancels them: they close, restore or
// leave the window. Retain the actual tab or hunk so a layout or document
// change in between cannot accidentally activate a different target.
type editorLink struct {
	restore     commandID
	close, open *tab
	hunk        *gitHunk
	start       editorRegion // the duck, the path or an action below them
}

func (a *app) releaseLink(x, y int) {
	link := a.link
	a.link = editorLink{}
	a.paint = true
	switch {
	case link.start != outsideEditor:
		if a.editorRegion(x, y) != link.start {
			if link.start == editorTip && a.tipMotion != nil && a.tipMotion.previous == nil {
				a.tipMotion = nil
			}
			return
		}
		switch link.start {
		case editorDuck:
			a.runCommand(command{id: switchProject})
		case editorRootPath:
			a.copyRoot()
		case editorOpenFile:
			a.shortcutAction(event{key: "P", ctrl: true})
		case editorSearchProject:
			a.shortcutAction(event{key: "F", ctrl: true, shift: true})
		case editorCommands:
			a.openCommands()
		case editorTip:
			a.nextTip(time.Now())
		}
	case link.close != nil:
		if b, ok := a.tabAt(x, y); ok && b.closeBox().has(x, y) && b.idx < len(a.Tabs) && a.Tabs[b.idx] == link.close {
			if link.close.Pinned {
				a.pinTab(link.close)
			} else {
				a.removeTab(b.idx, false)
			}
		}
	case link.open != nil:
		if a.current() == link.open && a.editorRegion(x, y) == editorHexOpen {
			a.openExternal(a.doc().path)
		}
	case link.hunk != nil:
		if h, _ := a.gutterHit(x, y); h == link.hunk && link.restore == a.restoreButton(x, y) {
			a.restoreChange(link.restore == restoreIndex)
		}
	}
}

type editorRegion uint8

// Whether a click does something while no file is open.
func (r editorRegion) starts() bool { return r >= editorDuck && r <= editorTip }

const (
	outsideEditor editorRegion = iota
	editorEmpty
	editorDuck
	editorRootPath
	editorOpenFile
	editorSearchProject
	editorCommands
	editorTip
	editorText
	editorMinimap
	editorScrollbar
	editorHexHeader
	editorHexOpen
)

func (a *app) editorRegion(x, y int) editorRegion {
	topBar := a.barHeight()
	switch {
	case x < a.Width || x >= a.w || y < topBar || y >= a.editorBottom()-a.findBarHeight():
		return outsideEditor
	case (a.revision != nil || a.workBar()) && y < topBar+revisionBar:
		return outsideEditor
	case a.doc() == nil:
		if a.current() == nil && !a.gitPreviewOpen() && !a.popupOpen() && a.dialog == "" {
			l := a.startLayout()
			if l.duck.has(x, y) {
				return editorDuck
			}
			if l.path.has(x, y) {
				return editorRootPath
			}
			if l.tip.has(x, y) {
				return editorTip
			}
			for i, v := range startActions {
				if l.actions[i].has(x, y) {
					return v.region
				}
			}
		}
		return editorEmpty
	case x >= a.w-a.mapWidth():
		return editorMinimap
	case x >= a.w-scrollW:
		return editorScrollbar
	case y < topBar+a.hexHeaderHeight() && a.doc().binary():
		if a.hexOpenBox().has(x, y) {
			return editorHexOpen
		}
		return editorHexHeader
	default:
		return editorText
	}
}

func (a *app) inGutter(x int) bool {
	if a.doc().binary() {
		return x < a.hexGrid().hex
	}
	return x < a.codeX()
}

func (a *app) plainAt(x, y int) int {
	d := a.doc()
	if d.binary() {
		grid := a.hexGrid()
		row := a.plainEditorList().index(y)
		return min(d.root.len()-1, row*grid.cols+grid.column(x))
	}
	line := min(a.plainSourceLine(a.plainEditorList().index(y)), d.root.lines()-1)
	col := max(0, x-a.codeX()+a.horizontal.pixels(a.columnPos(d), a.cw)+a.cw/2) / a.cw
	size := d.indent.size()
	return d.root.offset(line, d.root.lineDirections(line, size).edge(col), size)
}

// Unlike at, hit tests must ignore space below the file and virtual diff rows.
func (a *app) plainTextLineAt(x, y int) (line, top int, ok bool) {
	d := a.doc()
	if d == nil || d.binary() || x < a.codeX() || x >= a.codeRight() || a.editorRegion(x, y) != editorText {
		return 0, 0, false
	}
	s := a.plainEditorList()
	row := s.index(y)
	line = a.plainSourceLine(row)
	if y < s.origin() || line >= d.root.lines() || a.plainViewRow(line) != row {
		return 0, 0, false
	}
	return line, s.origin() + row*a.lh, true
}

// In the gutter the whole row targets the selection beside it. In the
// text pane only the painted columns and drag endpoints are hits.
func (a *app) plainSelectionAt(x, y int) cursor {
	if x <= a.Width+splitGrab {
		return cursor{}
	}
	left := a.codeX()
	line, _, ok := a.plainTextLineAt(max(x, left), y)
	if !ok {
		return cursor{}
	}
	d := a.doc()
	start, end := d.root.start(line), d.root.end(line)
	col := d.root.lineDirections(line, d.indent.size()).edge(a.columnAt(x))
	for _, c := range d.visibleCursors(start, end) {
		span := d.root.selectedCells(c, start, end, d.indent.size())
		if span.left < span.right && (x < left || col >= span.left && col <= span.right) {
			return c
		}
	}
	return cursor{}
}

func (a *app) startSpanDrag(unit selectionUnit, x, y int) {
	a.drag, a.dragUnit = "select", unit
	a.dragStart = a.dragSpan(a.editorList(), x, y)
	a.doc().set(a.dragStart)
}

func (a *app) plainDragSpan(s scrollList, x, y int) cursor {
	d := a.doc()
	t := d.root
	row := s.index(y)
	if d.binary() {
		start := min(row, s.count-1) * d.hexCols
		return cursor{start, min(start+d.hexCols, t.len())}
	}
	line := min(a.sourceLine(row), t.lines()-1)
	start := t.start(line)
	if a.dragUnit == dragLines {
		return cursor{start, t.start(line + 1)}
	}
	end := t.end(line)
	if start == end {
		return point(start)
	}
	// Target the painted character, even on the right half of a glyph
	// or inside a tab. A whitespace run stops at the line boundary.
	col := t.lineDirections(line, d.indent.size()).cell(a.columnAt(x - a.cw/2))
	at := t.prev(t.offset(line, col+1, d.indent.size()))
	return cursor{runStart(t, at, start), runEnd(t, at, end)}
}

// Outside the pane, keep the endpoint on the visible edge at the
// pointer's actual column. Distance beyond the edge sets scroll speed.
func (a *app) extendSelection(s scrollList) {
	d := a.doc()
	y := clamp(a.my, s.top(), s.top()+s.height-1)
	if a.dragUnit != dragChars {
		d.cursorView = cursorIndex{}
		d.carets[len(d.carets)-1] = a.dragStart.through(a.dragSpan(s, a.mx, y))
	} else if d.binary() {
		d.selectBytes(a.grab, a.at(a.mx, y))
	} else if a.block.active {
		a.rectangle(min(d.root.lines()-1, a.sourceLine(s.index(y))), a.sourceColumnAt(a.mx, y))
	} else {
		d.cursorView = cursorIndex{}
		d.carets[len(d.carets)-1].Head = a.at(a.mx, y)
	}
}

func (a *app) inputHit(f *input, x int) cursor {
	pos := 0
	x = (x + f.scroll.pixels(1)) * 64
	face := &a.files
	for pos < len(f.text) {
		n, w := a.labelUnit(face, f.text[pos:])
		if x < w/2 || a.dragUnit == dragWords && x < w {
			break
		}
		x -= w
		pos += n
	}
	if a.dragUnit == dragWords {
		if pos == len(f.text) {
			pos = f.prev(pos)
		}
		return cursor{runStart(f, pos, 0), runEnd(f, pos, f.len())}
	}
	return point(pos)
}

func (a *app) dragInput(f *input, x int) {
	c := a.inputHit(f, x-a.grab)
	if a.dragUnit == dragWords {
		c = a.dragStart.through(c)
		f.anchor = c.Anchor
	}
	f.at = c.Head
}

func (a *app) blurSearch() {
	if a.searchFocused() {
		a.focus = "code"
		if a.findFocused() {
			// A sidebar filter takes the focus without closing Find.
			a.focus = "dialog"
		}
		a.paint = true
	}
}

func (a *app) mouse(e event) {
	a.extensions.input = time.Now()
	a.bindEditor()
	a.syncFind()
	a.setSymbolModifier(e)
	if a.titleBarMouse(e) {
		return
	}
	if a.checkout != nil && a.gitJob != nil {
		return
	}
	if a.drag == "logo" || a.drag == "window" {
		a.logoMouse(e)
		return
	}
	a.arrow.input(e)
	if a.messageMouse(e) {
		return
	}
	if a.drag == "historyScroll" {
		switch e.kind {
		case evMouse:
			a.mx, a.my = e.x, e.y
			a.dragHistoryTrack(e.x)
			return
		case evUp:
			if e.button != a.dragButton {
				return
			}
			a.drag = ""
			a.paint = true
			e.kind = evMouse
		default:
			return
		}
	}
	// A scrollbar owns motion until its button is released. Skip hover
	// hit tests even when crossing a dialog, the split or a window edge.
	if a.drag != "" {
		if list := a.scrollTarget(a.drag); list.pos != nil {
			switch e.kind {
			case evMouse:
				a.mx, a.my = e.x, e.y
				a.dragList(list, e.y)
				a.paint = true
				return
			case evDown:
				return
			case evUp:
				if e.button != a.dragButton {
					return
				}
				a.drag = ""
				a.paint = true
				// Refresh the hover and cursor at the release position now.
				e.kind = evMouse
			}
		}
	}
	if a.treeMenu == nil && a.commitHint != nil && a.commitHintMouse(e) {
		return
	}
	if a.treeMenu == nil && a.lsp != nil && a.hoverMouse(e) {
		return
	}
	if e.kind == evDown {
		a.macros.replay = nil
	}
	if e.kind == evDown {
		a.keys.stroke = ""
	}
	if e.kind == evDown && a.prefs.customKeys() {
		a.keys.cancelPending()
		defer a.syncKeyboard()
	}
	if e.kind == evDown && a.scanning != nil && !(a.scanning.sidebar && a.clearBox().has(e.x, e.y)) {
		a.cancelScan()
	}
	topBar := a.barHeight()
	searchRow := a.searchRow()
	treeTop := searchRow.y + searchRow.h
	if e.kind == evDown && e.button == 1 && e.x < a.Width-splitGrab && !a.popupOpen() && !a.confirming() {
		if b := a.searchSteps(); b.has(e.x, e.y) {
			a.stepResult(e.x < b.x+b.w/2)
			return
		}
		if a.pressReplaceRow(e) {
			return
		}
		if a.searchFilters().has(e.x, e.y) {
			for _, f := range a.searchFilterButtons() {
				if f.has(e.x, e.y) {
					a.toggleSearch(f.id)
				}
			}
			if a.finder.selection {
				a.dialogAction(dismissPanel)
			}
			a.focus = "search"
			return
		}
		if e.y >= a.contentBottom()-a.searchFooterHeight() && e.y < a.contentBottom() {
			if a.sidebarResults() == &a.resultList {
				a.jump(a.resultSelect)
			}
			return
		}
	}
	if e.kind == evDown && (!searchRow.has(e.x, e.y) || e.x >= a.Width-splitGrab) {
		// Dismissing a popup can restore the previously focused search field.
		defer a.blurSearch()
	}
	// Keep selecting in the field that owns the press, even over menu rows.
	if a.drag == "input" {
		switch e.kind {
		case evMouse:
			if f := a.form(); f != nil {
				a.mx, a.my = e.x, e.y
				a.dragInput(f, e.x)
				if a.win != nil {
					a.win.pointer(cursorText)
				}
				a.paint = true
				return
			}
		case evUp:
			if e.button != 1 {
				return
			}
			a.paint = true
			// A release over a palette command must not change its selection.
			if a.picker != nil {
				a.drag = ""
				if a.win != nil && !a.commandLayout().field.has(e.x, e.y) {
					a.win.pointer(cursorArrow)
				}
				return
			}
			e.kind = evMouse
		case evWheel:
			return
		}
		a.drag = ""
	}
	if a.treeMenu != nil {
		a.treeMenuMouse(e)
		return
	}
	if a.naming != nil {
		a.namingMouse(e)
		return
	}
	if a.drag == "select" {
		switch e.kind {
		case evWheel:
			// Wheel coordinates can be stale during pointer capture.
			a.scroll(e)
			return
		case evDown, evUp:
			if e.button != a.dragButton {
				return
			}
		}
	}
	x, y := e.x, e.y
	wasX, wasY := a.mx, a.my
	a.mx, a.my, a.myOffsetPx = x, y, e.yOffsetPx
	if a.tabRow.drag != nil {
		switch {
		case e.kind == evMouse:
			a.moveTabDrag(time.Now())
		case e.kind == evUp && e.button == 1:
			a.endTabDrag(true)
		}
		return
	}
	if a.picker != nil {
		a.paletteMouse(e)
		return
	}
	if e.button == 1 && a.link != (editorLink{}) {
		if e.kind == evUp {
			a.releaseLink(x, y)
			return
		}
		if e.kind == evDown {
			a.link = editorLink{}
		}
	}
	if e.kind == evDown && a.settings == nil && a.gotoOpen() && !a.dialogLayout().panel.has(x, y) {
		a.dialogAction(dismissPanel)
		return
	}
	if a.settings == nil && a.statusMouse(e, wasY) {
		return
	}
	doubleClick := e.button == 1 && e.clicks == 2
	commit := ""
	if e.kind == evDown {
		a.hexHigh = 0
		a.dragButton = e.button
		a.dragUnit = dragChars
		quick := a.quickClick
		a.quickClick = ""
		commit, a.quickCommit = a.quickCommit, ""
		if a.logoArea().has(x, y) && !a.popupOpen() && !a.confirming() {
			switch e.button {
			case 1:
				a.pressTitleBar(e)
			case 2:
				a.drag, a.logoX, a.logoY = "logo", x, y
			case 3:
				a.treeMenu = &treeMenu{logo: true, x: x, y: y, selected: -1}
				a.paint = true
			}
			return
		}
		if a.settings == nil && x < a.Width-splitGrab && y < searchRow.y {
			return
		}
		// Quick Open hides its results on the first click. Don't send
		// the second click to the tree row that just appeared under it.
		if doubleClick && quick != "" && quick == a.activeName() && x < a.Width && y >= treeTop {
			a.keepPreview()
			return
		}
	}
	if a.settings == nil && (a.confirming() || a.gotoOpen() || a.findOpen()) && a.dialogMouse(e, wasX, wasY, a.dialogAction) {
		return
	}
	if a.settings == nil && a.dialog == "" && (a.pageMouse(e) || a.overviewMouse(e)) {
		return
	}
	if a.settings == nil && a.dialog == "" && a.gitView != nil && (a.commitMouse(e) || a.reviewMouse(e) || a.diffMouse(e)) {
		return
	}
	if e.kind == evWheel {
		if a.settings == nil && a.scrollRebase(e) {
			return
		}
		a.scroll(e)
		return
	}
	if a.settings != nil {
		a.settingsMouse(e)
		return
	}
	if e.kind == evUp {
		// The edge can stop short of the pointer. Clear its highlight.
		a.paint = a.paint || a.drag == "split" || a.drag == "corner" || a.drag == "problemSplit" || a.drag == "mergeSplit"
		a.drag = ""
		if e.button == 1 && a.pressed != noButton {
			a.releaseButton(x, y)
		}
		return
	}
	d := a.doc()
	if e.kind == evMouse {
		a.refreshSymbolLink()
		icon := cursorArrow
		replaceField, replaceAll := a.replaceRow()
		hit, virtual := a.gutterHit(x, y)
		region := a.editorRegion(x, y)
		mergeIcon, overMerge := a.mergePointer(x, y)
		rebaseIcon, overRebase := a.rebasePointer(x, y)
		if a.prefs.EnableLSP && region == editorText && a.drag == "" && !e.settled {
			a.scheduleHover(x, y)
		}
		switch {
		case a.drag == "select":
			if region != editorText || !a.inGutter(x) {
				icon = cursorText
			}
		case a.drag == "" && e.resizeCursor != 0:
			icon = e.resizeCursor
		case a.drag == "corner" || a.drag == "" && a.onSplitCorner(x, y):
			icon = cursorMove
		case a.drag == "split" || a.onSplit(x):
			icon = cursorWE
		case a.drag == "graphSplit" || a.drag == "problemSplit" || a.drag == "" && (a.graphHandle().has(x, y) || a.problemsHandle().has(x, y)):
			icon = cursorNS
		case a.graphSearchButton().has(x, y), a.syncGear().has(x, y), a.overSyncButton(x, y), a.overInspectorHeading(x, y), a.overFileSteps(x, y), a.overFilesLabel(x, y):
			icon = cursorHand
		case a.problemsClose().has(x, y), a.problemAt(x, y) >= 0:
			icon = cursorHand
		case a.drag == "" && (a.graphBar().has(x, y) || a.problemsHeader().has(x, y)):
			icon = cursorArrow // only the edge above a bar shows the resize pointer
		case a.overConflicts(x, y):
			icon = cursorHand
		case a.overView(x, y):
			icon = cursorHand
		case overRebase:
			icon = rebaseIcon
		case overMerge:
			icon = mergeIcon
		case a.strip.drag.has(x, y):
			icon = cursorArrow
		case a.clearBox().has(x, y):
			icon = cursorHand
		case searchRow.has(x, y) || replaceField.has(x, y):
			icon = cursorText
		case replaceAll.has(x, y):
			icon = cursorHand
		case region == editorMinimap || region == editorScrollbar || x < a.Width && a.sidebarTrack(a.sidebarAt(y).scrollList).has(x, y):
			icon = cursorArrow
		case a.fieldButtonAt(x, y) != noField:
			icon = cursorHand
		case a.overMessage(x, y), a.overByline(x, y):
			icon = cursorText
		case a.historyAt(x, y) >= 0:
			icon = cursorHand
		case !a.linkedSymbol.empty() || region.starts() || a.blameAt(x, y).id != "" || hit != nil || region == editorHexOpen || a.revisionHover(x, y) || a.overHeadingButton(x, y):
			icon = cursorHand
		case virtual:
			icon = cursorArrow
		case region == editorText && !a.inGutter(x):
			icon = cursorText
		case y < topBar && a.strip.hit(x, y) != noButton:
			icon = cursorHand
		case y < topBar:
			if _, ok := a.tabAt(x, y); ok || tabContains(a.guest, x, y) || a.overOverviewTab(x, y) {
				icon = cursorHand
			}
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
		switch a.drag {
		case "split":
			a.resizeSidebar(x)
		case "corner":
			a.resizeSidebar(x)
			a.resizeGraphPanel(a.contentBottom() - y + a.grab)
		case "graphSplit":
			a.resizeGraphPanel(a.contentBottom() - y + a.grab)
		case "problemSplit":
			a.resizeProblems(a.contentBottom() - y + a.grab)
		case "mergeSplit":
			a.resizeMerge(y - a.grab - topBar)
		case "rebaseRow", "rebaseText":
			a.dragRebase(e)
		case "select":
			if d != nil {
				a.extendSelection(a.editorList())
			}
		case "":
			// A single motion event can cross the entire tree or minimap.
			// Skip repainting only when both endpoints share a region.
			if region != outsideEditor && region == a.editorRegion(wasX, wasY) && a.syncUI.editor == nil {
				a.paint = a.paint || a.onSplit(x) != a.onSplit(wasX) || a.onSplitCorner(x, y) != a.onSplitCorner(wasX, wasY) ||
					a.problemsHandle().has(x, y) != a.problemsHandle().has(wasX, wasY)
				if len(a.blame.hits) > 0 && a.blameAt(x, y) != a.blameAt(wasX, wasY) {
					a.paint = true
				}
				if a.revision != nil {
					a.paint = a.revisionHover(x, y) || a.revisionHover(wasX, wasY) || a.paint
				}
				if len(a.changes.hunks) > 0 {
					prior, _ := a.gutterHit(wasX, wasY)
					a.paint = a.paint || prior != hit
				}
				return
			}
		}
		a.paint = true
		return
	}
	if e.kind != evDown {
		return
	}
	// Hit-test against the frame under the pointer before clearing bounce.
	// Start any new track motion only after cancelling the old one.
	var afterHit func()
	defer func() {
		a.stopScroll()
		if afterHit != nil {
			afterHit()
		}
	}()
	a.paint = true
	button := a.strip.hit(x, y)
	if button >= settingsButton {
		if e.button == 1 && button == settingsButton {
			afterHit = a.toggleSettings
		} else if e.button == 1 && button == newTabButton {
			afterHit = a.newUntitled
		} else if e.button == 1 {
			a.pressed = button
		}
		return
	}
	if a.dialog != "" {
		if a.confirming() || a.dialog == "conflict" {
			return
		}
		if a.findFocused() {
			a.blurFind()
		} else {
			a.dialogAction(dismissPanel)
		}
	}
	if e.button == 1 && a.onSplitCorner(x, y) {
		if doubleClick {
			a.SidebarShare, a.GraphShare = defaultSidebarShare, defaultGraphShare
			a.fitSidebar()
		} else {
			a.drag, a.grab = "corner", y-a.graphBar().y
		}
		return
	}
	if a.onSplit(x) {
		if doubleClick {
			full := a.maxSidebarWidth()
			if a.Width >= full {
				a.SidebarShare = defaultSidebarShare
				a.fitSidebar()
			} else {
				a.resizeSidebar(full)
			}
		} else {
			a.drag = "split"
		}
		return
	}
	if after, ok := a.problemsPress(e, doubleClick); ok {
		afterHit = after
		return
	}
	if x < a.Width {
		// The first click of a double-click can put the panel under the pointer.
		a.graphMoved = a.graphMoved && e.clicks > 1
		again := e.button == 1 && a.graphMoved
		// The commit can cover the list after the first click.
		if doubleClick && commit != "" && (again || a.commits() == nil) {
			a.keepCommit(commit)
			return
		}
		if e.button == 1 && !again && a.graphHandle().has(x, y) {
			a.pressGraphHandle(y, doubleClick)
			return
		}
		if a.pressRebase(e) || a.pressView(e) || a.pressConflicts(e) {
			return
		}
		if a.syncGear().has(x, y) {
			if e.button == 1 && !again {
				a.pressSyncGear()
			}
			return
		}
		if e.button == 1 && a.syncBar(x, y, true) {
			return
		}
		if searchRow.has(x, y) {
			if e.button != 1 {
				return
			}
			if f := a.historyField(); f != nil {
				a.focus = "historyQuery"
				if a.clearBox().has(x, y) {
					a.clearHistorySearch()
					return
				}
				a.clickInput(f, a.searchBox(), e)
				return
			}
			if a.clearBox().has(x, y) {
				a.clearSearch()
				return
			}
			a.focus = "search"
			a.clickInput(&a.search, a.searchBox(), e)
			return
		}
		if a.graphBar().has(x, y) {
			if e.button == 1 && !again && a.graphSearchButton().has(x, y) {
				a.openHistorySearch()
			} else if e.button == 1 && !again {
				a.pressGraphHandle(y, doubleClick)
			}
			return
		}
		p := a.sidebarAt(y)
		s := p.scrollList
		if h := a.commits(); h != nil && s.pos == &h.row && e.button == 1 && y >= s.top()+s.height {
			afterHit = func() { a.pressHistoryTrack(s, x, y) }
			return
		}
		if p.first > 0 && y >= s.header && y < s.top() {
			if e.button == 1 && !a.wantsResults() {
				a.openEntry(p.first - 1)
			}
			return
		}
		if a.sidebarTrack(s).has(x, y) {
			if s.limit() > 0 {
				a.searchBar.hold = false
			}
			afterHit = func() { a.startDrag(s, y, p.scrollMode()) }
			return
		}
		if v := a.inspection(); v != nil && p.first != graphRows && !a.wantsResults() && y >= s.header && y < s.top()+s.height {
			a.inspectorPress(e, s, v)
			return
		}
		if y >= s.top()+s.height || y < s.top()-s.visualOffset() {
			return
		}
		i := s.index(y)
		if a.wantsResults() {
			if i >= len(a.results) {
				return
			}
			afterHit = func() {
				path, quick := a.results[i].path, a.quick
				a.jump(i)
				if a.activeName() == path {
					if doubleClick {
						a.keepPreview()
					} else if quick && e.button == 1 {
						a.quickClick = path
					}
				}
			}
			return
		}
		if a.history != nil || p.first == graphRows {
			if again && p.first == graphRows {
				return
			}
			if e.button == 1 && a.historyAt(x, y) >= 0 {
				hit := a.historyTarget(i, x)
				afterHit = func() {
					h := a.commits()
					if h == nil || i >= len(h.rows) {
						return
					}
					id := h.rows[i].id
					if doubleClick && id == commit {
						a.keepCommit(id)
						return
					}
					a.chooseHistory(i, hit.ref, hit.hash)
					a.quickCommit = id
				}
			} else if e.button == 3 && a.historyAt(x, y) >= 0 {
				a.historyMenu(e, i, a.historyTarget(i, x))
			}
			return
		}
		if p.first > 0 {
			if y < s.origin() || i >= s.count {
				return
			}
			i += p.first
		}
		if e.button == 3 {
			m := &treeMenu{x: x, y: y, selected: -1, fileTree: a.gitView == nil, remote: a.remote != nil}
			if y >= s.origin() && i < len(a.entries) {
				m.item = a.entries[i]
				m.fileHistory = m.fileTree && a.git.branch != "" && !m.remote && !m.item.dir && m.item.name != ""
				if a.gitView != nil {
					if m.item.name == "" || m.item.staged && m.item.dir {
						return
					}
					if !m.item.dir && (m.item.staged || a.git.paths[m.item.name].kind != gitConflict) {
						a.gitMenu(e, m.item, nil, "")
						return
					}
				}
			}
			a.treeMenu = m
			return
		}
		if i >= len(a.entries) {
			return
		}
		item := a.entries[i]
		if e.button == 1 && a.canStageRow(item) && a.stageBox(s, i-p.first).has(x, y) {
			// The row moves away at once. Don't stage whatever replaces it.
			if !doubleClick {
				a.startStage(&stageRequest{status: a.git.gitStatus, item: item})
			}
			return
		}
		a.openEntry(i)
		if doubleClick && !item.dir && !item.staged && a.review == nil && a.activeName() == item.name {
			a.keepPreview()
		} else if a.gitView != nil {
			a.focus = "tree"
		}
		return
	}
	if y < topBar {
		if tabContains(a.guest, x, y) {
			a.guestPress(e)
			return
		}
		if _, ok := a.tabAt(x, y); !ok && a.overOverviewTab(x, y) {
			a.overviewPress(e)
			return
		}
		if e.button == 3 && button == noButton {
			a.openTabMenu(x, y)
			return
		}
		if area, ok := a.tabAt(x, y); ok && area.idx < len(a.Tabs) {
			if e.button == 2 {
				a.removeTab(area.idx, false)
			} else if e.button == 1 && area.closeBox().has(x, y) {
				a.link.close = a.Tabs[area.idx]
			} else {
				a.switchTab(area.idx)
				if doubleClick {
					a.keepPreview()
				}
				if e.button == 1 && len(a.Tabs) > 1 {
					a.tabRow.drag = &tabDrag{press: x, grab: x - area.x}
				}
			}
			return
		}
		if e.button == 1 {
			a.pressed = button
		}
		return
	}
	region := a.editorRegion(x, y)
	if e.button == 1 && region.starts() {
		a.link.start = region
		if region == editorTip {
			a.pressTip(time.Now())
		}
		return
	}
	if e.button == 1 && region == editorText {
		if hit := a.blameAt(x, y); hit.id != "" {
			afterHit = func() { a.openAttribution(hit) }
			return
		}
	}
	if a.workBar() && y < topBar+revisionBar && x >= a.Width {
		if view, ok := a.diffViewAt(x, y); ok && view != gutterView && e.button == 1 {
			a.closeHunk()
			a.setDiffView(view)
		}
		if e.button == 1 && a.revisionClose().has(x, y) {
			a.closeGitView()
		}
		return
	}
	if p := a.revision; p != nil && p.old != nil && (region == editorText || y < topBar+revisionBar && x >= a.Width) {
		if steps := a.revisionSteps(p); e.button == 1 && steps.has(x, y) {
			afterHit = func() { a.stepRevision(x < steps.x+steps.w/2) }
			return
		}
		if a.revisionPress(e) {
			return
		}
		d = a.doc()
	}
	if d == nil {
		return
	}
	// In history, revisionPress owns pane focus. Scrolling the shared
	// minimap must also leave keyboard navigation in the sidebar intact.
	if a.revision == nil {
		a.focus = "code"
	}
	switch region {
	case editorHexOpen:
		if e.button == 1 && e.clicks <= 1 {
			a.link.open = a.current()
		}
		return
	case editorScrollbar:
		afterHit = func() { a.startDrag(a.editorList(), y, "scroll") }
		return
	case editorMinimap:
		if e.button == 1 {
			afterHit = func() { a.startDrag(a.editorList(), y, "minimap") }
		}
		return
	case outsideEditor, editorHexHeader:
		return
	}
	if h, handled := a.gutterPress(e); handled {
		if e.button == 1 && h != nil {
			if id := a.restoreButton(x, y); id != 0 {
				a.link.hunk, a.link.restore = h, id
			} else if a.comparison != nil && a.changes.open == h && x >= a.codeRight()-30 {
				afterHit = a.endComparison
			} else {
				afterHit = func() { a.toggleHunk(h) }
			}
		}
		return
	}
	a.target, d.pending = nil, -1
	if doubleClick && !d.readOnly {
		a.keepPreview()
	}
	if d.binary() {
		if e.button != 1 {
			return
		}
		pos := a.at(x, y)
		grid := a.hexGrid()
		d.asciiColumn = x >= grid.ascii-a.cw
		if x < grid.hex-a.cw || e.clicks >= 3 {
			a.startSpanDrag(dragLines, x, y)
			return
		}
		a.grab = pos
		if e.shift {
			a.grab = d.hexAnchor()
			d.selectBytes(a.grab, pos)
		} else {
			d.set(point(pos))
		}
		a.drag = "select"
		return
	}
	if e.button == 3 {
		a.openEditorMenu(x, y)
		return
	}
	if e.button == 1 && a.symbolHeld {
		if token := a.symbolLinkAt(x, y); !token.empty() {
			d.rememberSelection()
			d.set(point(token.lo()))
			a.block = boxSelection{}
			// A cached local match can start scrolling immediately.
			afterHit = func() { a.followSymbol(token) }
			return
		}
	}
	pos := a.at(x, y)
	d.rememberSelection()
	d.cursorView = cursorIndex{}
	a.block = boxSelection{}
	if e.alt && e.shift && e.button == 1 {
		row, col := d.root.prefix(pos).lines, a.sourceColumnAt(x, y)
		a.block = boxSelection{true, row, col, -1, -1}
		a.rectangle(row, col)
		a.drag = "select"
		return
	}
	if e.clicks >= 3 || x < a.codeX()-8 {
		a.startSpanDrag(dragLines, x, y)
		return
	}
	if e.clicks == 2 {
		a.startSpanDrag(dragWords, x, y)
		return
	}
	if e.alt {
		for i, c := range d.carets {
			if c.Head == pos {
				if len(d.carets) > 1 {
					d.carets = append(d.carets[:i], d.carets[i+1:]...)
				}
				return
			}
		}
		d.carets = append(d.carets, point(pos))
	} else if e.shift {
		d.carets[len(d.carets)-1].Head = pos
	} else {
		d.set(point(pos))
	}
	if e.clicks == 1 {
		a.drag = "select"
	}
}
func (a *app) dialogMouse(e event, oldX, oldY int, action func(dialogPart)) bool {
	l := a.dialogLayout()
	inside := l.panel.has(e.x, e.y)
	modal := a.confirming() || a.dialog == "ssh"
	id := l.hit(e.x, e.y)
	if a.disabledPart(id) {
		id = noPart
	}
	switch e.kind {
	case evWheel:
		return modal || inside
	case evMouse:
		if l.panel.has(oldX, oldY) || inside || a.dialogPressed != noPart {
			a.paint = true
		}
		if inside || a.gotoOpen() || modal && e.y >= a.barHeight() {
			icon := cursorArrow
			if id == queryField || id == replaceField {
				icon = cursorText
			} else if id != noPart {
				icon = cursorHand
			}
			if a.win != nil {
				a.win.pointer(icon)
			}
			return true
		}
	case evDown:
		if !inside {
			return modal && a.strip.hit(e.x, e.y) < minimizeButton
		}
		if e.button != 1 {
			return true
		}
		a.stopScroll()
		a.paint = true
		if id == queryField || id == replaceField {
			if a.dialog == "" {
				a.dialog = a.findMode()
			}
			if id == replaceField {
				a.focus = "replacement"
				a.uncoverMatch()
			} else {
				a.focus = "dialog"
			}
			a.clickInput(a.form(), l.textBox(id), e)
		} else {
			a.dialogPressed = id
		}
		return true
	case evUp:
		if e.button == 1 && a.dialogPressed != noPart {
			pressed := a.dialogPressed
			a.dialogPressed = noPart
			a.paint = true
			if id == pressed {
				action(id)
			}
			return true
		}
	}
	return false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

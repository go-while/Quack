package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	minSidebarWidth     = 150
	defaultSidebarShare = .27 // of the window
	oldSidebarWidth     = 260 // the default when projects saved it in pixels
)

// Follow the window at the chosen share. Limits only affect the width on
// screen, so a small window doesn't change the share for a larger one.
func (a *app) fitSidebar() {
	if a.SidebarShare <= 0 || a.SidebarShare >= 1 {
		a.SidebarShare = defaultSidebarShare
		if a.Width != oldSidebarWidth && a.w > 0 {
			a.SidebarShare = min(.9, float64(a.Width)/float64(a.w))
		}
	}
	a.Width = clamp(int(math.Round(a.SidebarShare*float64(a.w))), minSidebarWidth, a.maxSidebarWidth())
}

func (a *app) resizeSidebar(width int) {
	a.Width = clamp(width, minSidebarWidth, a.maxSidebarWidth())
	a.SidebarShare = float64(a.Width) / float64(max(1, a.w))
}

func (a *app) maxSidebarWidth() int {
	return max(minSidebarWidth, a.w-300)
}

// Field lines follow the UI font, independent of document zoom and leading.
func (a *app) fieldLine() int {
	if a.painter == nil {
		return int(math.Ceil(a.prefs.InterfaceSize)) + 6
	}
	return max(a.fileLine, int(math.Ceil(a.prefs.InterfaceSize))+6)
}

func (a *app) barHeight() int {
	return max(bar, a.fieldLine()+tabTop+4)
}

func (a *app) caretFocused() bool {
	return a.focused && a.treeMenu == nil && a.status.menu == 0
}

func (a *app) inputBox(f *input, r box, placeholder string, focused bool) {
	old := a.clip
	if focused && a.prefs.KeyboardMode == vimMode && r.w >= 92 {
		mode := a.modeLabel()
		if r.w < 146 {
			mode = mode[:1]
		}
		r.w -= a.modeBadge(r.x+r.w, r.y+r.h/2, mode, a.blue) + 5
	}
	a.clip = r
	font := &a.files
	mid := r.y + r.h/2
	y, h := mid+a.fileBaseline, min(r.h, a.fieldLine())
	top := mid - h/2
	x := r.x + 1
	if len(f.text) == 0 {
		left := x
		if focused {
			left += 3
		}
		a.label(font, left, y, placeholder, a.muted)
	}
	at := a.width(font, f.text[:f.at])
	// Only the focused field can move its caret. Hit testing uses the
	// same intermediate offset as the text being drawn.
	if focused {
		width := at + a.width(font, f.text[f.at:]) + 6
		s := scrollList{pos: &f.scroll, stride: 1, height: r.w, count: width, motion: &a.fieldMotion}
		a.revealRange(s, max(0, at-2), at+6, 0)
	}
	x -= f.scroll.pixels(1)
	if focused && f.at != f.anchor {
		anchor := a.width(font, f.text[:f.anchor])
		a.rounded(box{x + min(at, anchor), top, abs(at - anchor), h}, h/6, a.selection)
	}
	a.label(font, x, y, f.text, a.fg)
	if focused && a.caretFocused() {
		a.caretLine(x+at, top, h)
	}
	a.clip = old
}

func (a *app) fileIcon(x, y int, name string) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	c := a.dim
	switch ext {
	case "go":
		c = a.teal
	case "tsx", "ts", "mts", "cts":
		ext = "ts"
		c = a.blue
	case "js", "jsx", "mjs", "cjs", "json":
		ext = "js"
		c = a.gold
	case "css", "rs", "py", "sh":
		c = a.purple
	case "html", "cpp", "c", "h":
		c = a.red
	case "md":
		c = a.green
	}
	if len(ext) > 2 || len(ext) == 0 {
		a.icon(iconFile, x+7, y, c)
	} else {
		a.note(x, y+4, strings.ToUpper(ext), c)
	}
}
func (a *app) drawSearch() {
	row := a.searchRow()
	if f := a.historyField(); f != nil {
		a.drawHistorySearch(row, f)
		return
	}
	mid := row.y + row.h/2
	field := a.searchBox()
	ph, short, icon, tint := "Search project", "Search", iconSearch, a.dim
	if folder := a.options.Folder; folder != "" {
		slash := string(filepath.Separator)
		ph = "Search " + folder + slash
		if a.width(&a.files, ph)+3 > field.w {
			ph = "Search " + filepath.Base(folder) + slash
		}
	}
	if a.quick {
		ph, short, icon, tint = "Quick open", "Open", iconQuickOpen, a.blue
		if a.quickCompare {
			ph, short = "Compare with file", "Compare"
		}
	}
	showIcon := a.showSearchIcon()
	if showIcon {
		a.icon(icon, row.x+18, mid, tint)
	}
	if scope := a.quickScope(); scope != "" {
		a.note(row.x+34, mid+4, scope, a.blue)
		a.fill(field.x-8, mid-9, 1, 18, a.border)
	}
	if a.search.text == "" && a.width(&a.files, ph)+3 > field.w {
		ph = short
		if a.width(&a.files, ph)+3 > field.w {
			ph = ""
			if !showIcon && a.focus != "search" {
				a.icon(icon, row.x+18, mid, tint)
			}
		}
	}
	a.inputBox(&a.search, field, ph, a.focus == "search")
	if a.searchOpen() {
		if over := a.hoverSearchClear(); !over && a.searchRunning() && a.spinnerFrame > 0 {
			a.drawSearchSpinner(a.Width-18, mid)
		} else {
			a.drawSearchClear(mid, over)
		}
	}
	a.fill(0, row.y+row.h-1, a.Width, 1, a.border)
	if a.focus == "search" {
		a.fill(row.x, row.y+row.h-2, row.w, 2, a.blue)
	}
}

func (a *app) drawSearchClear(mid int, over bool) {
	a.closeButton(box{a.Width - 30, mid - 12, 24, 24}, over)
}

func (a *app) sidebar() {
	p, staged := a.sidebarPanes()
	a.fill(0, 0, a.Width, a.h, a.pane)
	a.fill(0, 0, a.Width, p.header, a.top)
	if a.frameStyle() == macFrame {
		a.fill(0, a.barHeight()-1, a.Width, 1, a.border)
	}
	a.drawSearch()
	if a.rebaseShown() {
		a.drawRebase()
	} else if a.viewShown() {
		a.drawView()
	} else if a.history != nil && a.sidebarResults() == nil {
		a.drawHistory(p.scrollList)
	} else {
		a.drawSidebarPane(p)
	}
	if staged.pos != nil {
		a.drawSidebarPane(staged)
		a.drawCommit()
	}
	a.drawConflicts()
	a.drawGraphPanel()
	a.syncBar(0, 0, false)
	a.drawSearchOptions()
	start := a.searchRow().y
	a.fill(a.Width-1, start, 1, a.h-start, a.border)
}

// Highlight a resize handle above everything in the window except popups.
// Draw this after the parts that a loading file keeps from the last frame.
func (a *app) drawHandles() {
	corner := a.drag == "corner" || a.drag == "" && a.onSplitCorner(a.mx, a.my) && !a.popupOpen() && !a.confirming()
	if b := a.graphBar(); b.h > 0 && (corner || a.drag == "graphSplit" || a.overSidebar(a.graphHandle())) {
		a.fill(b.x, b.y, b.w, 2, a.blue)
	}
	if b := a.problemsPanel(); b.h > 0 && (a.drag == "problemSplit" || a.overTool(a.problemsHandle())) {
		a.fill(b.x, b.y, b.w, 2, a.blue)
	}
	if corner || a.drag == "split" || a.drag == "" && a.onSplit(a.mx) && !a.popupOpen() && !a.confirming() {
		start := a.searchRow().y
		a.fill(a.Width-2, start, 2, a.contentBottom()-start, a.blue)
	}
}

func (a *app) drawGitHeader(p sidebarPane, hover bool) {
	e := a.entries[p.first-1]
	title, count, color, icon := "Unstaged", a.git.workCount, a.gitChanged, iconPencil
	if e.staged {
		title, count, color, icon = "Staged", len(a.git.staged), a.gitNew, iconCheck
	}
	a.clip = box{0, p.header, a.Width - 1, p.inset}
	bg := a.top
	if hover && a.clip.has(a.mx, a.my) {
		bg = bg.mix(a.fg, 14)
	}
	a.fill(0, p.header, a.Width, p.inset, bg)
	if e.staged {
		a.fill(0, p.header, a.Width, 1, a.thumb)
	}
	if a.focus == "tree" && a.treeSelect == p.first-1 {
		a.fill(0, p.header, 2, p.inset, a.blue)
	}
	mid := p.header + p.inset/2
	font := &a.small
	n := strconv.Itoa(count)
	x, right := 34, a.Width-30-a.width(font, n)
	// Give the label and count priority on narrow sidebars.
	if x+a.width(font, title)+6 <= right {
		a.icon(icon, 19, mid, a.dim)
	} else {
		x = 12
	}
	end := a.label(font, x, mid+4, title, a.fg)
	a.label(font, min(end+12, right), mid+4, n, color)
	a.icon(foldIcon(a.expanded(e)), a.Width-17, mid, a.dim)
}

func (a *app) treeColors(e entry, kind gitKind) (label, marker ink) {
	marker = a.gitColor(kind)
	if kind == gitIgnored || !e.dir && kind != gitClean || kind == gitUntracked && a.git.untrackedDir(e.name) {
		return marker, marker
	}
	return a.fg, marker
}

// A picker owns the pointer over the entire sidebar, including scrollbars
// and the file list inside a Git commit.
func (a *app) sidebarHover() bool {
	return a.mx >= 0 && a.mx < a.Width-splitGrab && a.drag == "" && !a.popupOpen() && !a.confirming()
}

func (a *app) overSidebar(b box) bool { return a.sidebarHover() && b.has(a.mx, a.my) }

// The edge of the branch panel reaches over the rows above it.
func (a *app) rowHover() bool { return a.sidebarHover() && !a.graphHandle().has(a.mx, a.my) }

func (a *app) drawSidebarPane(p sidebarPane) {
	s := p.scrollList
	topBar := s.top()
	s.bound()
	if a.naming != nil {
		a.revealRow(s, a.naming.row, 0)
	}
	track := a.sidebarTrack(s)
	hover := a.rowHover()
	onTrack := hover && track.has(a.mx, a.my)
	onRows := hover && !onTrack
	if p.first > 0 {
		a.drawGitHeader(p, onRows)
	}
	a.clip = box{0, topBar, a.Width - 1, s.height}
	if track.w > 0 {
		a.clip.w = track.x
	}
	view := a.sidebarResults()
	searching := view != nil
	maxLine := 0
	if searching {
		maxLine = view.maxLine()
	}
	a.shiftY = s.shift(a.scale)
	origin := s.origin()
	entryH := s.stride
	for i := s.index(topBar - 1); i < s.count; i++ {
		y, height := origin+s.rowTop(i), s.rowHeight(i)
		if y > topBar+s.height {
			break
		}
		mid := y + entryH/2
		baseline := mid + a.fileBaseline
		idx := p.first + i
		if n := a.naming; n != nil {
			if i == n.row {
				a.drawNaming()
				continue
			}
			if i > n.row && a.dialog != "rename" {
				idx--
			}
		}
		over := onRows && a.my >= max(topBar, y) && a.my < min(topBar+s.height, y+height)
		selected := false
		switch {
		case searching:
			selected = i == view.resultSelect
		case a.treeMenu != nil:
			selected = a.entries[idx] == a.treeMenu.item
		case a.trash != nil:
			selected = a.entries[idx].name == a.trash.name
		case a.focus == "tree":
			selected = idx == a.treeSelect
		case a.review != nil:
			selected = a.entries[idx] == a.review.item
		case a.naming == nil:
			selected = !a.entries[idx].staged && a.entries[idx].name != "" && a.entries[idx].name == a.activeName()
		}
		if selected {
			a.fill(0, y, a.Width, height, a.active)
			a.fill(0, y, 2, height, a.blue)
		} else if over {
			a.fill(0, y, a.Width, height, a.hover)
		} else if searching && view.results[i].group {
			a.fill(0, y, a.Width, entryH, a.pane.mix(a.fg, 13))
		}
		if searching {
			a.drawSearchResult(view, i, mid, maxLine, height > entryH)
		} else {
			e := a.entries[idx]
			x := 12 + e.depth*16
			if p.first > 0 {
				x -= 16 // The section heading is outside the tree.
			}
			if e.dir {
				icon := iconRight
				if a.expanded(e) {
					icon = iconDown
				}
				a.icon(icon, x+7, mid, a.dim)
			} else {
				a.fileIcon(x, mid, e.name)
			}
			kind := a.git.mark(e.name).kind
			if a.gitView != nil {
				if e.dir {
					kind = gitClean
				} else if e.staged {
					kind = a.git.staged[e.name].kind
				} else {
					kind = a.git.paths[e.name].work
				}
			} else if e.dir {
				kind = max(kind, a.git.folders[e.name])
			}
			color, marker := a.treeColors(e, kind)
			clip := a.clip
			name := filepath.Base(e.name)
			if kind > gitIgnored {
				// Reserve the right gutter for the marker, even on long names.
				cx := a.Width - 21
				if e.dir {
					a.icon(iconDot, cx, mid, marker)
				} else {
					badge := kind.badge()
					a.noteCenter(cx, mid+4, badge, marker)
				}
				a.clip.w = cx - 11
				if a.canStageRow(e) {
					// In a narrow sidebar the name comes first, except under
					// the pointer or on the selected row.
					if b := a.stageBox(s, i); selected || over || b.x-2-x-24 >= 40 {
						a.drawStageButton(b, e, selected || over)
						a.clip.w = b.x - 2
					}
				}
				name = a.fitName(&a.files, name, a.clip.w-x-24)
			}
			end := a.label(&a.files, x+24, baseline, name, color)
			if !e.dir && kind == gitDeleted {
				a.fill(x+24, mid, end-x-24, 1, color)
			}
			a.clip = clip
		}
	}
	a.shiftY = scrollShift{}
	if s.count == 0 && p.first == 0 {
		label := "Empty folder"
		if searching {
			label = "No matches"
		}
		mid := topBar + treePad + entryH/2
		a.label(&a.files, 15, mid+a.fileBaseline, a.fitName(&a.files, label, a.Width-24), a.dim)
	}
	a.clip.w = a.Width - 1
	a.drawScrollbar(a.sidebarScrollbar(s), a.Width, a.drag == p.scrollMode() || onTrack)
	if searching && view.searchInfo != "" {
		top := topBar + s.height
		bottom := a.contentBottom() - a.searchFooterHeight()
		a.clip = box{0, top, a.Width, bottom - top}
		mid := (bottom + top) / 2
		a.fill(0, top, a.Width, a.contentBottom()-top, a.top)
		a.label(&a.files, 12, mid+a.fileBaseline, a.fitName(&a.files, view.searchInfo, a.Width-24), a.gold)
	}
	a.full()
}

// Report unsaved edits to files. Unnamed tabs stay in the session until
// the user picks a name, so nothing else waits for them.
func (a *app) hasDrafts() bool {
	for _, t := range a.Tabs {
		if !t.Untitled && t.dirty() {
			return true
		}
	}
	return false
}

// Keep the document usable. A loaded tab gets a brief notice. A session
// tab without a buffer shows the original path until it can be opened.
func (a *app) missingFilePanel(t *tab, bottom int) {
	topBar := a.barHeight()
	hint := "Restore the file, then run Refresh Files."
	if s := a.shortcutLabel("Ctrl+R"); s != "" {
		hint = "Restore the file, then press " + s + "."
	}
	w := a.width(&a.small, hint) + 56
	b := box{a.w - w - 12, bottom - 72, w, 60}
	if t.doc == nil {
		b.w = min(a.w-a.Width-24, max(w, a.width(&a.ui, t.Name)+56))
		b.h += 26
		b.x = a.Width + (a.w-a.Width-b.w)/2
		b.y = topBar + (bottom-topBar-b.h)/2
	}
	a.panel(b, 9)
	a.badge(b.x+20, b.y+20, 12, iconFile, a.red)
	a.text(b.x+39, b.y+25, missingFileTitle, a.red)
	if t.doc == nil {
		a.text(b.x+39, b.y+49, a.fitName(&a.ui, t.Name, b.w-54), a.fg)
	}
	a.note(b.x+39, b.y+b.h-15, hint, a.fg)
}

func (a *app) overlay() {
	if a.confirming() {
		a.drawConfirmation(a.dialogLayout())
		return
	}
	if a.findOpen() {
		a.findPanel(a.dialogLayout())
	} else if a.dialog == "saveAs" {
		a.saveAsPanel(a.dialogLayout())
	} else if a.gotoOpen() {
		a.gotoPanel(a.dialogLayout())
	} else if a.dialog == "conflict" {
		a.conflictPanel()
	}
	a.drawNotice()
}

func (a *app) conflictPanel() {
	d := a.doc()
	if d == nil || len(d.conflict) == 0 {
		return
	}
	w := min(a.w-16, 625)
	r := box{a.w - w - 8, a.barHeight() + 7, w, 82}
	a.panel(r, 10)
	a.clip = r
	a.badge(r.x+24, r.y+23, 12, iconWarning, a.gold)
	title := fmt.Sprintf("Unresolved edit at byte %d   %.64q", d.conflict[0].At, d.conflict[0].Add)
	a.text(r.x+46, r.y+28, a.fitName(&a.ui, title, r.w-60), a.fg)
	a.divider(r.x+14, r.y+42, r.w-28)
	action := "Insert"
	if d.binary() {
		action = "Overwrite"
	}
	x := r.x + 14
	for _, item := range []struct{ key, label string }{
		{"C", "Copy"}, {"I", action + " at cursor"}, {"D", "Discard"}, {"Esc", "Cancel"},
	} {
		keys := a.shortcutWidth(item.key)
		a.drawShortcut(x, r.y+60, keys, item.key, a.blue, false, false)
		x += keys
		x = a.note(x+7, r.y+65, item.label, a.fg) + 18
	}
	a.full()
}

func (a *app) drawNotice() {
	topBar := a.barHeight()
	t := a.current()
	s, id := a.notice, a.noticeIcon
	if a.naming != nil && a.naming.problem != "" {
		s, id = a.naming.problem, iconWarning
	}
	if a.waiting {
		s, id = "Waiting for the server…  Esc to cancel", iconClock
	}
	if s == "" && a.macros.recording != nil {
		s, id = "Recording macro", iconClock
	}
	if s == "" && a.macros.replay != nil {
		s, id = "Replaying macro · Esc to stop", iconClock
	}
	if s == "" && a.scanning != nil && !a.scanning.sidebar && a.scanning.labelAt.IsZero() {
		s, id = "Searching…  Esc to cancel", iconClock
	}
	if s == "" && a.saving != nil && a.saving.labelAt.IsZero() {
		s, id = "Saving…", iconClock
		if a.saving.slow {
			s += "  Esc to stop"
		}
	}
	if s == "" && a.checkout != nil && a.gitJob != nil && a.checkoutLabelAt.IsZero() {
		s, id = "Switching to "+a.checkout.target()+"…", iconClock
		if a.canCancelGit() {
			s += "  Esc to cancel"
		}
	}
	if s == "" && (a.quit || a.closeProject) && a.canCancelGit() {
		s, id = "Waiting for Git…  Esc to cancel", iconClock
	}
	if s == "" && a.moving != nil {
		s, id = "Renaming folder…", iconClock
	}
	if s == "" && a.copying != nil {
		s, id = "Copying…", iconClock
	}
	if t != nil && s == "" {
		if t.download != nil && a.hold.at.IsZero() {
			s, id = t.download.progress(), iconClock
		} else if t.problem != "" && !t.missing {
			s, id = t.problem, iconWarning
		} else if t.doc != nil && len(t.doc.conflict) > 0 {
			s, id = "Unresolved edits   Ctrl+Shift+R", iconWarning
		} else if t.doc != nil && t.doc.src.ready != nil && a.hold.at.IsZero() {
			s, id = "Indexing…", iconClock
		}
	}
	if s == "" {
		return
	}
	bottom := a.editorBottom()
	if a.gotoOpen() && a.dialog != "saveAs" || a.findOpen() && a.findBottom {
		bottom = a.dialogLayout().panel.y
	}
	if a.status.menu != 0 {
		bottom = min(bottom, a.statusLayout().panel.y)
	}
	if s == missingFileTitle {
		if t != nil && t.missing && t.doc != nil {
			a.missingFilePanel(t, bottom)
		}
		return
	}
	// If there is no document to draw, show its load error in the
	// empty editor instead of duplicating it in a corner notification.
	center := t != nil && t.doc == nil && (s == t.problem || t.download != nil && a.notice == "" && !a.waiting)
	space := a.w
	if center {
		space -= a.Width
	}
	s = a.fitName(&a.ui, s, space-84)
	w := a.width(&a.ui, s) + 58
	b := box{a.w - w - 12, max(topBar, bottom-54), w, 42}
	if center {
		b.x, b.y = a.Width+(space-w)/2, topBar+(bottom-topBar-b.h)/2
	}
	a.noticePanel(b, s, id)
}

// Settings covers the editor, so leave out messages about the open file.
func (a *app) drawSettingsNotice() {
	s, id := a.notice, a.noticeIcon
	if s == "" && a.extensions.stopFetch != nil {
		s, id = "Downloading the extension…", iconClock
	}
	if s == "" || s == missingFileTitle {
		return
	}
	s = a.fitName(&a.ui, s, a.w-84)
	w := a.width(&a.ui, s) + 58
	a.noticePanel(box{a.w - w - 12, max(a.barHeight(), a.h-54), w, 42}, s, id)
}

func (a *app) noticePanel(b box, s string, id symbol) {
	accent := a.blue
	switch id {
	case iconCheck:
		accent = a.green
	case iconWarning:
		accent = a.red
	}
	a.panel(b, 11)
	a.badge(b.x+21, b.y+21, 12, id, accent)
	a.text(b.x+42, b.y+26, s, a.fg)
}

// The welcome animation has its own buffer. Keep the controls, project
// names and glyphs on the GPU until an input or a resize changes them.
func (a *app) replayFrame() {
	if a.welcome != nil && a.win.pondProgram != 0 {
		a.drawPond(a.welcomeLayout())
	}
	a.win.drawBatch(a.blink.fade)
	a.win.present()
}

func (a *app) render() {
	chrome, held := a.heldChrome(), a.heldEditor()
	a.hasCaret, a.splitFrame = false, false
	a.loading.shown = false
	a.avatars.frame++
	a.inputArea = box{}
	a.win.layoutTitleBar(a.barHeight())
	a.w, a.h = a.win.size()
	if a.scale != a.win.pixelScale {
		a.fonts()
	}
	a.fitSidebar()
	a.bindEditor()
	a.syncFind()
	a.full()
	if a.welcome == nil || a.win.pondProgram == 0 {
		a.fill(0, 0, a.w, a.h, a.bg)
	}
	if a.welcome != nil {
		a.drawWelcome()
	} else if a.settings != nil {
		a.settingsView()
		a.drawSettingsNotice()
		if a.picker != nil {
			a.drawCommands()
		}
	} else {
		a.drawChrome(chrome)
		a.drawEditor(held)
		a.drawHandles()
		a.overlay()
		a.drawButtonHint()
		if a.lsp != nil {
			a.drawHover()
		}
		switch a.status.menu {
		case statusIndent:
			a.drawIndentMenu()
		case statusLanguage:
			a.drawServerMenu()
		}
		if a.picker != nil {
			a.drawCommands()
		}
	}
	if a.treeMenu != nil {
		a.drawTreeMenu()
	}
	if a.splitFrame || a.welcome != nil || a.settings != nil {
		a.hold.end = 0
	}
	a.flush(true)
	a.win.setTextArea(a.inputArea)
	if !a.hasCaret {
		a.blink = caretBlink{}
	}
	a.win.present()
	if d := a.doc(); d != nil && d.src != nil && d.src.ready != nil && !d.src.indexStarted {
		d.src.indexResults()
	}
	if !a.opened.IsZero() && a.trace {
		fmt.Fprintf(traceOut, "open %s %s\n", a.activeName(), time.Since(a.opened))
	}
	a.opened = time.Time{}
	a.paint = false
}

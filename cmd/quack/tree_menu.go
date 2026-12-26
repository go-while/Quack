package main

import "slices"

// The file tree, editor, tabs and title bar duck share an anchored menu.
type treeMenu struct {
	git          *stageRequest
	preview      *revisionPreview
	gitOnly      bool
	discard      bool
	blame        bool
	fileTree     bool
	fileHistory  bool
	actions      []menuAction
	links        []menuAction // additional commands for a web URL in a document
	gitLabel     string
	logo         bool
	tab          *tab // nil on empty tab bar space
	tabs         []tabMenuAction
	doc          *document
	symbolOffset int // -1 when the editor menu has no symbol actions
	version      uint64
	item         entry // An empty path denotes blank space below the tree.
	x, y         int
	selected     int
	keyboard     bool
	remote       bool
	pressed      menuPress
}

func (a *app) showRevisionMenu(e event, actions ...menuAction) {
	if len(actions) > 0 {
		a.treeMenu = &treeMenu{x: e.x, y: e.y, selected: -1, actions: actions}
		a.paint = true
	}
}

type treeAction struct {
	mode, label string
	icon        symbol
}

var treeActions = []treeAction{
	{"newFile", "New File", iconNewFile},
	{"newFolder", "New Folder", iconNewFolder},
	{"rename", "Rename", iconRename},
	{"copyPath", "Copy Path", iconClipboard},
	{"duplicate", "Duplicate", iconDuplicate},
	{"delete", "Delete", iconTrash},
}

// treeItems lists the file tree actions for the clicked item. Search and
// history follow the creation actions, Delete always comes last.
func (m *treeMenu) treeItems() []treeAction {
	items := slices.Clone(treeActions[:2])
	if m.item.name != "" {
		if m.item.dir {
			items = append(items, treeAction{"search", "Search in Folder", iconSearch})
		} else if m.fileHistory {
			items = append(items, treeAction{"fileHistory", "Git History", iconBranch})
		}
		for _, action := range treeActions[2:] {
			// Duplicate and Delete require a local filesystem.
			if action.mode != "delete" && (action.mode != "duplicate" || !m.remote) {
				items = append(items, action)
			}
		}
	}
	if m.fileTree {
		items = append(items, treeAction{"collapseAll", "Collapse All", iconCollapseAll})
	}
	if m.item.name != "" && !m.remote {
		items = append(items, treeActions[len(treeActions)-1])
	}
	return items
}

var logoActions = [...]treeAction{
	{"switchProject", switchProjectLabel, iconFolder},
	{"newWindow", "New Window", iconRestore},
}

type editorAction struct {
	command
	method string
	icon   symbol
}

var clipboardActions = [...]editorAction{
	{command{"Copy", "C", ctrl, existingKey}, "", iconDuplicate},
	{command{"Cut", "X", ctrl, existingKey}, "", iconCut},
	{command{"Paste", "V", ctrl, existingKey}, "", iconClipboard},
}

func editorMenuAction(i int) editorAction {
	if i < len(clipboardActions) {
		return clipboardActions[i]
	}
	return symbolActions[i-len(clipboardActions)]
}

func (a *app) openEditorMenu(x, y int) {
	d := a.doc()
	m := &treeMenu{x: x, y: y, selected: -1, doc: d, version: d.version, symbolOffset: -1}
	selection := a.selectionAt(x, y)
	at := a.at(x, y)
	if !d.binary() && x >= a.codeX() && x < a.codeRight() {
		if link := documentLink(d.root, at); link != "" {
			m.links = a.webLinkActions(link)
		}
	}
	if a.lspAvailable() && len(m.links) == 0 {
		if token, _, hit := a.symbolAt(x, y); hit {
			m.symbolOffset = token.lo()
		} else if !selection.empty() {
			if token := selectedSymbol(d.root, selection, at); !token.empty() {
				m.symbolOffset = token.lo()
			}
		}
	}
	// Paste at the clicked insertion point, independently of the LSP target.
	if selection.empty() {
		d.rememberSelection()
		d.set(point(at))
		a.block = boxSelection{}
	}
	m.blame = !d.readOnly && !d.binary() && a.git.branch != "" && a.remote == nil
	a.stageEditorMenu(m)
	a.treeMenu = m
}

func (m *treeMenu) gitOffset() int {
	switch {
	case m.git == nil:
		return 0
	case m.discard:
		return 2
	}
	return 1
}
func (m *treeMenu) count() int {
	if m.gitOnly {
		return m.gitOffset()
	}
	if m.blame {
		return m.standardCount() + m.gitOffset() + 2
	}
	return m.standardCount() + m.gitOffset()
}
func (m *treeMenu) standardCount() int {
	if m.actions != nil {
		return len(m.actions)
	}
	if m.tabs != nil {
		return len(m.tabs)
	}
	if m.logo {
		return len(logoActions)
	}
	if m.doc != nil {
		if m.doc.readOnly {
			return len(m.links) + 1
		}
		if m.symbolOffset >= 0 {
			return len(clipboardActions) + len(symbolActions)
		}
		return len(m.links) + len(clipboardActions)
	}
	return len(m.treeItems())
}
func (m *treeMenu) action(i int) treeAction {
	if m.actions != nil {
		return treeAction{"revision", m.actions[i].label, m.actions[i].icon}
	}
	if m.git != nil && i == 0 {
		return m.git.action(m.gitLabel)
	}
	if m.discard && i == 1 {
		return treeAction{"discard", "Discard Changes", iconUndo}
	}
	i -= m.gitOffset()
	if m.tabs != nil {
		return m.tabs[i].treeAction
	}
	if m.logo {
		return logoActions[i]
	}
	if m.doc != nil {
		if m.blame && i >= m.standardCount() {
			if i == m.standardCount() {
				return treeAction{"lineBlame", "Toggle Current Line Blame", iconBranch}
			}
			return treeAction{"fileBlame", "Toggle File Blame", iconBranch}
		}
		if i < len(m.links) {
			return treeAction{"webLink", m.links[i].label, m.links[i].icon}
		}
		action := editorMenuAction(i - len(m.links))
		return treeAction{action.method, action.name, action.icon}
	}
	return m.treeItems()[i]
}

func (m *treeMenu) disabled(i int) bool {
	return m.tabs != nil && m.tabs[i].disabled
}

type treeMenuLayout struct {
	panel box
	rows  []box
}

// Prefer below and to the right. Flip each axis independently when the
// menu fits on the other side of the pointer.
func menuOrigin(at, size, start, end int) int {
	const gap = 2
	if at+gap+size > end && at-gap-size >= start {
		return at - gap - size
	}
	return clamp(at+gap, start, end-size)
}

func (a *app) treeMenuLayout() treeMenuLayout {
	topBar := a.barHeight()
	m := a.treeMenu
	gaps := 12
	for i := 0; i < m.count(); i++ {
		if m.divider(i) {
			gaps += 9
		}
	}
	rowH := min(keyRow, (a.h-topBar-gaps-6)/m.count())
	h := m.count()*rowH + gaps
	width := 200
	if m.blame || len(m.links) > 0 || m.actions != nil || m.tabs != nil || m.doc != nil && m.symbolOffset >= 0 {
		width = 288
	}
	// Grow to show every label and shortcut in full. Only the window limits it.
	for i := 0; i < m.count(); i++ {
		row := 58 + a.width(&a.ui, m.action(i).label)
		if m.actions != nil {
			row += m.actions[i].badges()
			if m.actions[i].opens {
				row += 16
			}
		}
		if key := a.menuShortcut(i); key != "" {
			row += a.shortcutWidth(key) + 8
		}
		width = max(width, row)
	}
	width = min(width, a.w-12)
	b := box{menuOrigin(m.x, width, 6, a.w-6), menuOrigin(m.y, h, topBar, a.h-6), width, h}
	l := treeMenuLayout{panel: b, rows: make([]box, m.count())}
	y := b.y + 6
	for i := 0; i < m.count(); i++ {
		if m.divider(i) {
			y += 9
		}
		l.rows[i] = box{b.x + 6, y, b.w - 12, rowH}
		y += rowH
	}
	return l
}

func (m *treeMenu) divider(i int) bool {
	if n := m.gitOffset(); n > 0 {
		if i <= n {
			return i == n
		}
		i -= n
	}
	if m.tabs != nil {
		return i > 0 && (m.tabs[i].mode == "closeTab" || m.tabs[i].mode == "reopenTab")
	}
	if m.doc != nil {
		return len(m.links) > 0 && i == len(m.links) || m.blame && i == m.standardCount() || m.symbolOffset >= 0 && (i == len(clipboardActions) || i == m.standardCount()-1)
	}
	if m.actions != nil {
		return i > 0 && m.actions[i].section != m.actions[i-1].section
	}
	mode := m.action(i + m.gitOffset()).mode
	return i == 2 || mode == "delete" || mode == "collapseAll"
}

func (a *app) menuShortcut(i int) string {
	m, mode := a.treeMenu, a.treeMenu.action(i).mode
	var key string
	if m.tabs != nil {
		key = m.tabs[i].shortcut
	} else if m.doc != nil && i >= m.gitOffset()+len(m.links) && i-m.gitOffset() < m.standardCount() {
		key = editorMenuAction(i - m.gitOffset() - len(m.links)).shortcut()
	} else if mode == "rename" {
		key = "F2"
	}
	return a.shortcutLabel(key)
}

func (a *app) drawTreeMenu() {
	m, l := a.treeMenu, a.treeMenuLayout()
	a.full()
	a.panel(l.panel, 10)
	for i, r := range l.rows {
		if r.w == 0 {
			break
		}
		action := m.action(i)
		fg, glyph, accent, tint := a.fg, a.dim, a.blue, a.fg
		if action.mode == "delete" || m.actions != nil && m.actions[i].danger {
			fg, glyph, accent = a.red, a.red, a.red
		}
		if m.disabled(i) {
			fg, glyph, tint = a.muted, a.muted, a.muted
		} else if i == m.selected {
			a.menuHighlight(r, accent, m.keyboard, int(m.pressed) == i+1)
			glyph = accent
		}
		if m.divider(i) {
			a.divider(r.x+6, r.y-5, r.w-12)
		}
		width := r.w - 46
		if key := a.menuShortcut(i); key != "" {
			width -= a.shortcutAtRight(r.x+r.w-9, r.y+r.h/2, width*2/3, key, tint, i == m.selected, int(m.pressed) == i+1) + 8
		}
		a.icon(action.icon, r.x+18, r.y+r.h/2, glyph)
		v := menuAction{label: action.label}
		if m.actions != nil {
			v = m.actions[i]
			if v.opens {
				a.icon(iconRight, r.x+r.w-14, r.y+r.h/2, glyph)
				width -= 16
			}
		}
		a.drawAction(&a.ui, v, r.x+37, r.y+r.h/2, width, fg)
	}
}

func (a *app) chooseTreeAction(i int) {
	m := a.treeMenu
	a.treeMenu, a.paint = nil, true
	if i < 0 || i >= m.count() || m.disabled(i) {
		return
	}
	if m.actions != nil {
		m.actions[i].run()
		return
	}
	if m.git != nil && i == 0 {
		if m.preview != nil && !a.liveComparison(m.preview) || m.doc != nil && (m.doc != a.doc() || m.doc.version != m.version) {
			a.message(errChangeMoved.Error())
			return
		}
		a.startStage(m.git)
		return
	}
	if m.discard && i == 1 {
		a.discardChanges(m.item)
		return
	}
	if m.tabs != nil {
		a.chooseTabAction(m.tab, m.tabs[i].mode)
		return
	}
	if m.doc != nil {
		if a.doc() != m.doc || m.doc.version != m.version {
			return
		}
		if m.blame && i-m.gitOffset() >= m.standardCount() {
			id := toggleLineBlame
			if i-m.gitOffset() > m.standardCount() {
				id = toggleFileBlame
			}
			a.runCommand(command{id: id})
			return
		}
		if j := i - m.gitOffset(); j < len(m.links) {
			m.links[j].run()
			return
		}
		action := editorMenuAction(i - m.gitOffset() - len(m.links))
		if action.id == existingKey {
			a.runCommand(action.command)
		} else {
			a.askLSPAt(action.id, m.symbolOffset)
		}
		return
	}
	switch mode := m.action(i).mode; mode {
	case "fileHistory":
		a.clearSearch()
		a.closeGitView()
		a.focus = "tree"
		a.loadHistory(m.item.name)
	case "switchProject":
		a.runCommand(command{id: switchProject})
	case "newWindow":
		a.runCommand(command{id: openNewWindow})
	case "copyPath":
		a.copyEntryPath(m.item.name)
	case "collapseAll":
		a.collapseTree()
	case "search":
		a.clearSearch()
		a.closeGitView()
		a.setSearchFolder(m.item.name)
		a.focus = "search"
	case "delete":
		a.promptTrash(m.item)
	default:
		item := m.item
		if item.name == "" && a.options.Folder != "" {
			item = entry{name: a.options.Folder, dir: true}
		}
		a.beginNaming(mode, item)
	}
}

// Run an item of an open tab or editor menu with the shortcut shown there.
func (a *app) menuShortcutKey(e event) bool {
	m := a.treeMenu
	if m == nil || e.altGr {
		return false
	}
	first, count := 0, len(m.tabs)
	if m.tabs == nil && m.doc != nil {
		first, count = m.gitOffset(), len(clipboardActions)
	}
	for i := first; i < first+count; i++ {
		if a.menuShortcut(i) == e.stroke() && (m.tabs == nil || !m.tabs[i].disabled) {
			m.keyboard, m.pressed = true, 0
			a.chooseTreeAction(i)
			return true
		}
	}
	return false
}

func (a *app) treeMenuKey(e event) {
	m := a.treeMenu
	m.keyboard, m.pressed = true, 0
	switch e.key {
	case "Escape":
		a.treeMenu = nil
	case "Up", "Down":
		step := 1
		if e.key == "Up" {
			step = -1
			m.selected = max(0, m.selected)
		}
		from := m.selected
		m.selected = -1
		for i := 0; i < m.count(); i++ {
			from = (from + step + m.count()) % m.count()
			if !m.disabled(from) {
				m.selected = from
				break
			}
		}
	case "Return", "Keypad Enter":
		if m.selected >= 0 {
			a.chooseTreeAction(m.selected)
		}
	case "F2":
		if m.item.name != "" {
			i := m.count() - 1
			for i >= 0 && m.action(i).mode != "rename" {
				i--
			}
			a.chooseTreeAction(i)
		} else if m.doc != nil && m.symbolOffset >= 0 {
			a.chooseTreeAction(m.standardCount() + m.gitOffset() - 1)
		}
	}
	a.paint = true
}

func (a *app) treeMenuMouse(e event) {
	a.mx, a.my = e.x, e.y
	l := a.treeMenuLayout()
	// In a small window the symbol menu can cover the click on both axes.
	// Keep that point outside for both hover and dismissal.
	inside := l.panel.has(e.x, e.y) && (e.x != a.treeMenu.x || e.y != a.treeMenu.y)
	hit := -1
	if inside {
		for i, r := range l.rows {
			if r.has(e.x, e.y) && !a.treeMenu.disabled(i) {
				hit = i
				break
			}
		}
	}
	switch e.kind {
	case evMouse:
		if a.win != nil {
			a.win.pointer(cursorArrow)
		}
		if a.treeMenu.selected != hit || a.treeMenu.keyboard {
			a.treeMenu.keyboard = false
			a.treeMenu.selected, a.paint = hit, true
		}
	case evDown, evUp:
		a.paint = true
		if e.kind == evDown && !inside {
			a.treeMenu = nil
		} else if a.treeMenu.pressed.clicked(e, hit+1) {
			a.chooseTreeAction(hit)
		}
	}
}

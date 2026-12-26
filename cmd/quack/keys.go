package main

import (
	"strconv"
	"strings"
	"time"
)

func (a *app) form() *input {
	if f := a.shortcutField(); f != nil {
		return f
	}
	switch a.focus {
	case "historyQuery":
		return a.historyField()
	case "commit":
		return &a.commit.input
	case rebaseMessage:
		if a.rebaseShown() && a.rebase.text != nil {
			return &a.rebase.field.input
		}
	case "search":
		return &a.search
	case "replacement":
		return &a.replacement
	case replaceFocus:
		return &a.projectReplace.field
	case "dialog":
		return &a.field
	case "commands":
		if a.picker != nil {
			return &a.picker.field
		}
	}
	return nil
}

// The focused pane can be empty, for example after closing the last tab
// or leaving the search. No caret or selected row is visible then.
func (a *app) unfocused() bool {
	switch a.focus {
	case "code":
		return a.doc() == nil
	case "tree":
		if h := a.history; h != nil {
			return h.inspect == nil && h.selected < 0
		}
		return a.treeSelect < 0 || a.treeSelect >= len(a.entries)
	case "graph":
		h := a.commits()
		return h == nil || h.selected < 0
	}
	return false
}

func (a *app) sidebarFocused() bool { return a.focus == "tree" || a.focus == "graph" }

// Focus whichever search the sidebar is showing.
func (a *app) focusSearch() {
	f := a.historyField()
	if f != nil {
		a.focus = "historyQuery"
	} else {
		a.focus, f = "search", &a.search
	}
	f.selectAll()
}

func (a *app) regularText(s string) {
	if a.scanning != nil {
		a.cancelScan()
	}
	if a.treeMenu != nil {
		return
	}
	if a.naming != nil {
		a.naming.problem = ""
		a.field.insert(s)
		return
	}
	if p := a.picker; p != nil {
		p.field.insert(s)
		a.filterCommands()
		return
	}
	if f := a.shortcutField(); f != nil {
		f.insert(s)
		a.filterShortcuts()
		return
	}
	if a.settings != nil || a.status.menu != 0 {
		return
	}
	if a.suppressText {
		a.suppressText = false
		return
	}
	if a.confirming() || a.dialog == "conflict" {
		return
	}
	if f := a.form(); f != nil {
		before := f.text
		f.insert(s)
		if a.focus == "dialog" {
			a.finder.index = 0
		}
		if a.focus == "historyQuery" {
			a.fieldChanged(f, before)
		} else if a.focus == "search" {
			a.searchChanged(before)
		}
		return
	}
	if a.focus == "code" {
		d := a.doc()
		if d == nil || d.readOnly {
			return
		}
		if d.binary() {
			a.typeBytes(s)
		} else {
			a.editor().typeText(a, d, s)
		}
	}
}
func (a *app) find(replace, all bool) {
	d := a.doc()
	q := a.findQuery()
	if d == nil || q == "" || replace && d.binary() {
		return
	}
	a.rememberFind()
	if a.finder.selection && !all {
		return
	}
	if replace {
		if all {
			a.replaceMatches(q)
			return
		}
		c := d.main()
		if a.textMatcher(q).matches(d.root, c) {
			// Other selections may not match the query.
			d.apply([]change{{c.lo(), c.hi(), a.replacement.text}}, false)
			a.editDone()
		}
	}
	a.searchFile(q, false)
}

func (a *app) querySelection() string {
	d := a.doc()
	if d == nil {
		return ""
	}
	c := d.main()
	if c.hi()-c.lo() >= 256 {
		return ""
	}
	s := string(d.root.read(c.lo(), c.hi()))
	if strings.ContainsAny(s, "\r\n") || d.binary() && !printableASCII(s) {
		return ""
	}
	return s
}
func (a *app) prompt(mode string) {
	a.finder.hex, a.finder.selection, a.finder.index, a.finder.pending = false, false, 0, ""
	a.closeHunk()
	d := a.doc()
	if d == nil || (d.binary() || d.readOnly) && mode == "replace" {
		return
	}
	s := ""
	if mode == "goto" {
		if d.binary() {
			s = "0x" + strconv.FormatInt(int64(d.hexOffset()), 16)
		} else {
			s = strconv.Itoa(d.root.prefix(d.main().Head).lines + 1)
		}
	}
	if mode == "find" || mode == "replace" {
		s = a.querySelection()
	}
	a.field.set(s)
	a.replacement.set("")
	a.focus = "dialog"
	a.dialog = mode
	if a.findOpen() {
		// Leave the byte headings and first row visible while typing.
		a.findBottom = d.binary()
		a.uncoverMatch()
	}
}
func (a *app) modalKey(e event) bool {
	if a.dialog == "" {
		return false
	}
	if e.key == "Escape" {
		a.dialogPressed = noPart
		a.drag = ""
		a.dialogAction(dismissPanel)
		return true
	}
	if a.findOpen() && a.focus == "dialog" && (e.key == "Up" || e.key == "Down") {
		a.recallFind(e.key == "Up")
		return true
	}
	if a.findOpen() && e.key == "F3" {
		if e.shift {
			a.dialogAction(prevMatch)
		} else {
			a.dialogAction(nextMatch)
		}
		return true
	}
	if a.confirming() {
		switch e.key {
		case "S":
			if a.dialog == "stage" || a.dialog == "close" || a.dialog == "switch" {
				a.dialogAction(closeSave)
			}
		case "Return", "Keypad Enter", "Space":
			a.dialogAction(a.closeFocus)
		case "Tab", "Left", "Right", "Up", "Down":
			if a.dialog == "download" || a.dialog == "stage" || a.dialog == "switch" || a.dialog == "restoreRevision" {
				if a.closeFocus == closeSave {
					a.closeFocus = closeCancel
				} else {
					a.closeFocus = closeSave
				}
				return true
			}
			if a.dialog == "trash" {
				if a.closeFocus == closeCancel {
					a.closeFocus = moveToTrash
				} else {
					a.closeFocus = closeCancel
				}
				return true
			}
			step := dialogPart(1)
			if e.key == "Left" || e.key == "Up" || e.key == "Tab" && e.shift {
				step = -1
			}
			a.closeFocus = closeDiscard + (a.closeFocus-closeDiscard+step+3)%3
		case "D":
			if a.dialog == "close" && !e.ctrl && !e.alt && !e.command {
				a.dialogAction(closeDiscard)
			}
		}
		return true
	}
	if a.findOpen() && e.ctrl && e.shift && !e.alt && e.key == "H" {
		a.openProjectReplace()
		return true
	}
	if a.findOpen() && e.ctrl && e.alt && e.key == "R" {
		if !a.finder.selection {
			a.runCommand(command{id: replaceSelection})
		}
		return true
	}
	if a.findOpen() && e.ctrl && (e.key == "H" || e.key == "F") {
		if a.finder.selection || a.doc().readOnly && e.key == "H" {
			return true
		}
		if a.doc().binary() && e.key == "F" {
			a.finder.hex = e.alt
			a.finder.index = 0
		}
		a.focus = "dialog"
		if e.key == "H" && !a.doc().binary() {
			a.dialog = "replace"
			a.uncoverMatch()
		}
		a.field.selectAll()
		return true
	}
	if a.dialog == "conflict" {
		d := a.doc()
		if d == nil || len(d.conflict) == 0 {
			a.dialog = ""
			a.focus = "code"
			return true
		}
		item := d.conflict[0]
		switch e.key {
		case "C":
			text := string(item.Add)
			if d.binary() {
				text = hexText(item.Add)
			}
			a.copyWithNotice(text, "Edit copied", "the edit")
		case "I", "D":
			if e.ctrl || e.alt || e.command {
				return true
			}
			if e.key == "I" && d.binary() {
				if !a.overwriteBytes(item.Add) {
					return true
				}
			} else if e.key == "I" {
				d.typeText(string(item.Add), false)
			}
			d.conflict = d.conflict[1:]
			a.dialog = ""
			a.focus = "code"
			if e.key == "I" {
				a.editDone()
			} else {
				a.scheduleSearch()
			}
			a.store()
		}
		return true
	}
	if e.key == "Tab" && a.dialog == "replace" {
		a.form().lastType = time.Time{}
		if a.focus == "replacement" {
			a.focus = "dialog"
		} else {
			a.focus = "replacement"
			a.uncoverMatch()
		}
		return true
	}
	if e.key == "Return" || e.key == "Keypad Enter" {
		switch a.dialog {
		case "goto", "ex", "saveAs":
			a.dialogAction(jumpLine)
		case "find", "replace":
			if a.prefs.KeyboardMode == vimMode && a.dialog == "find" && !a.finder.selection {
				q := a.findQuery()
				a.rememberFind()
				a.dialog, a.focus = "", "code"
				if q != "" {
					a.searchFile(q, a.keys.vim.reverse != e.shift)
				}
				return true
			}
			switch {
			case a.finder.selection && a.focus == "dialog" && !e.ctrl:
				a.focus = "replacement"
			case (a.finder.selection || e.ctrl) && a.dialog == "replace":
				a.dialogAction(replaceEvery)
			case e.shift:
				a.dialogAction(prevMatch)
			case a.focus == "replacement":
				a.dialogAction(replaceOne)
			default:
				a.dialogAction(nextMatch)
			}
		}
		return true
	}
	before := a.field.text
	a.form().key(e)
	if a.field.text != before {
		a.finder.index = 0
	}
	return true
}

func (e event) pageDirection() int {
	switch e.key {
	case "PageUp":
		return -1
	case "PageDown":
		return 1
	}
	return 0
}

func (a *app) plainNavigate(e event) {
	d := a.doc()
	if d.capture != nil {
		d.capture.steps = append(d.capture.steps, macroStep{Kind: "navigate", Key: e.key, Ctrl: e.ctrl, Shift: e.shift})
	}
	d.rememberSelection()
	t := d.root
	var page int
	if dir := e.pageDirection(); dir != 0 {
		page = dir * a.editorList().pageStep()
	}
	for i, c := range d.carets {
		at := c.Head
		switch e.key {
		case "Left":
			if !c.empty() && !e.shift && !e.ctrl {
				at = c.lo()
			} else if e.ctrl {
				at = wordLeft(t, at)
			} else {
				at = t.prev(at)
			}
		case "Right":
			if !c.empty() && !e.shift && !e.ctrl {
				at = c.hi()
			} else if e.ctrl {
				at = wordRight(t, at)
			} else {
				at = t.next(at)
			}
		case "Home":
			if e.ctrl {
				at = 0
			} else {
				start := t.start(t.prefix(at).lines)
				at = start
				for (t.at(at) == ' ' || t.at(at) == '\t') && at < start+4096 {
					at++
				}
				if at == c.Head {
					at = start
				}
			}
		case "End":
			if e.ctrl {
				at = t.len()
			} else if at < t.len() {
				// Split Selection already put every caret at a line end.
				// Avoid looking up both the row and its start for each one.
				if ch := t.at(at); ch == '\n' {
					if t.at(at-1) == '\r' {
						at--
					}
				} else if ch != '\r' || t.at(at+1) != '\n' {
					at = t.end(t.prefix(at).lines)
				}
			}
		case "Up", "Down":
			x, y := t.xy(at, d.indent.size())
			step := 1
			if e.key == "Up" {
				step = -1
			}
			at = t.offset(clamp(y+step, 0, t.lines()-1), x, d.indent.size())
		case "PageUp", "PageDown":
			x, y := t.xy(at, d.indent.size())
			row := a.viewRow(y)
			line := a.sourceLine(row + page)
			at = t.offset(clamp(line, 0, t.lines()-1), x, d.indent.size())
		}
		if d.src != nil && d.src.ready != nil && at >= initialPages*pageSize {
			d.pending = at
		} else {
			d.pending = -1
		}
		d.carets[i].Head = at
		if !e.shift {
			d.carets[i].Anchor = at
		}
	}
	a.reveal()
}
func (a *app) regularKey(e event) {
	a.arrow = arrowMotion{}
	if a.scanning != nil {
		a.cancelScan()
		if e.key == "Escape" {
			return
		}
	}
	a.link = editorLink{}
	if a.drag == "input" {
		a.drag = ""
	}
	if a.treeMenu != nil {
		a.treeMenuKey(e)
		return
	}
	if a.naming != nil {
		a.namingKey(e)
		return
	}
	if a.picker != nil {
		a.paletteKey(e)
		return
	}
	if e.ctrl || e.key == "Escape" || e.key == "F2" {
		a.hexHigh = 0
	}
	if a.status.menu != 0 {
		if !e.ctrl && !e.alt {
			a.statusKey(e)
			return
		}
		a.status.menu = 0
	}
	if a.tabRow.drag != nil {
		a.endTabDrag(false)
		if e.key == "Escape" {
			return
		}
	}
	a.stopWheel()
	a.suppressText = a.confirming() || a.dialog == "conflict"
	k := e.key
	if e.ctrl && k == "," && !a.confirming() {
		if a.settings != nil && a.picker != nil {
			a.finishCommands(false)
		}
		a.toggleSettings()
		return
	}
	if a.settings != nil && a.picker != nil {
		a.paletteKey(e)
		return
	}
	if a.settings != nil {
		a.settingsKey(e)
		return
	}
	if a.modalKey(e) || a.rebaseKey(e) || a.viewKey(e) || a.pageKey(e) || a.historyFieldKey(e) || a.commitKey(e) || a.reviewKey(e) || a.overviewKey(e) || a.commandKey(e) {
		return
	}
	a.shortcutAction(e)
}

// Palette commands refer to their original action, independent of the
// physical keys currently assigned to it.
func (a *app) shortcutAction(e event) {
	k, d := e.key, a.doc()
	if e.ctrl && k == "," {
		a.toggleSettings()
		return
	}
	if e.ctrl {
		switch k {
		case "Q":
			a.quit = true
			return
		case "S":
			if c := a.syncUI.editor; c != nil && !e.shift {
				a.finishMergeEdit(c, 4)
				return
			}
			// Loading, empty and non-text previews also own the editor.
			if !e.shift && (d != nil && d.readOnly || d == nil && (a.gitPreviewOpen() || a.showingKept())) {
				if a.page() != nil {
					a.message("Read-only page")
				} else {
					a.message("Read-only revision")
				}
				return
			}
			a.saveFiles(e.shift)
			return
		case "W":
			if a.gitPreviewOpen() {
				a.closePreview()
			} else if a.current() == nil {
				a.quit = true
			} else {
				a.removeTab(a.Active, false)
			}
			return
		case "P", "F":
			if k == "F" && !e.shift {
				a.promptFind("find")
				return
			}
			a.quickCompare = false
			a.quick = k == "P"
			a.projectReplace.open = false
			a.setSearchFolder("")
			query := a.search.text
			if !a.quick && a.focus == "code" {
				if selected := a.querySelection(); selected != "" {
					query = selected
				}
			}
			if query == a.search.text {
				a.search.selectAll()
			} else {
				a.search.set(query)
			}
			a.focus = "search"
			a.scheduleSearch()
			return
		case "H":
			a.promptFind("replace")
			return
		case "G":
			a.prompt("goto")
			return
		case "R":
			if e.shift && d != nil && len(d.conflict) > 0 {
				a.prompt("conflict")
			} else {
				a.checkDisk()
				a.rebuild()
				a.scheduleSearch()
				if t := a.current(); t != nil {
					a.wantDownload(t, true)
				}
			}
			return
		case "Tab":
			if n := len(a.Tabs); n > 0 {
				step := 1
				if e.shift {
					step = -1
				}
				a.switchTab((a.Active + n + step) % n)
			}
			return
		case "=", "+", "-", "0":
			z := a.Font + 1
			if k == "-" {
				z = a.Font - 1
			}
			if k == "0" {
				z = a.prefs.FontSize
			}
			a.Font = fontSize(z)
			a.fonts()
			a.reveal()
			return
		}
	}
	if k == "Escape" {
		a.target = nil
		if a.comparison != nil {
			a.endComparison()
			return
		}
		if a.changes.open != nil {
			a.closeHunk()
			return
		}
		if a.focus == "code" && a.findOpen() {
			a.dialogAction(dismissPanel)
			return
		}
		if a.searchOpen() || a.projectReplace.open || a.searchFocused() {
			a.clearSearch()
			return
		}
		a.focus = "code"
		if a.history != nil {
			a.exitHistory()
			return
		}
		if a.gitView != nil {
			a.closeGitView()
			return
		}
		if d != nil {
			if d.binary() {
				d.set(point(d.hexOffset()))
			} else {
				d.rememberSelection()
				d.set(point(d.main().Head))
			}
		}
		return
	}
	if k == "Tab" && !e.alt && a.sidebarFocused() && a.graphPanelOpen() {
		if a.focus == "tree" {
			a.focus = "graph"
		} else {
			a.focus = "tree"
		}
		a.paint = true
		return
	}
	if k == "Tab" && !e.alt && !e.shift && a.unfocused() {
		a.focusSearch()
		return
	}
	if a.history != nil && a.focus == "tree" || a.focus == "graph" {
		a.historyKey(e)
		return
	}
	if k == "F2" && !e.ctrl {
		if a.revision != nil && (d == nil || d.readOnly) {
			return
		}
		name := a.activeName()
		if a.focus == "tree" && a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
			item := a.entries[a.treeSelect]
			if item.staged || item.name == "" {
				return
			}
			name = item.name
		}
		a.rename(name)
		return
	}
	if a.projectReplaceKey(e) {
		return
	}
	if a.searchFocused() {
		switch k {
		case "Down", "Up":
			delta := 1
			if k == "Up" {
				delta = -1
			}
			i := a.resultSelect
			for range a.results {
				i = (i + delta + len(a.results)) % len(a.results)
				if !a.results[i].group {
					a.resultSelect = i
					a.revealRow(a.sidebarList(), i, 1)
					break
				}
			}
		case "Return", "Keypad Enter":
			a.jump(a.resultSelect)
		default:
			old := a.search.text
			a.search.key(e)
			if old != a.search.text {
				a.searchChanged(old)
			}
		}
		return
	}
	if a.focus == "tree" {
		if len(a.entries) == 0 {
			return
		}
		i := clamp(a.treeSelect, 0, len(a.entries)-1)
		switch k {
		case "Down", "Up":
			if a.gitView != nil {
				a.browseChanges(k == "Up", true)
				return
			}
			if k == "Down" {
				i = min(i+1, len(a.entries)-1)
			} else {
				i = max(0, i-1)
			}
		case "Return", "Keypad Enter":
			if a.gitView != nil {
				if a.treeSelect < 0 {
					a.browseChanges(false, true)
					i = a.treeSelect
				}
				if i >= 0 && a.review != nil && a.entries[i] == a.review.item {
					a.focus = a.reviewFocus()
					return
				}
				if i >= 0 && !a.entries[i].dir && !a.entries[i].staged && a.review == nil && a.entries[i].name == a.activeName() && a.doc() != nil {
					a.focus = "code"
					return
				}
			}
			a.openEntry(i)
			return
		case "Right", "Left":
			if a.entries[i].dir && a.expanded(a.entries[i]) == (k == "Left") {
				a.openEntry(i)
			}
			return
		default:
			return
		}
		a.treeSelect = i
		a.revealRow(a.sidebarList(), i, 0)
		return
	}
	if d == nil {
		return
	}
	if k == "Left" || k == "Right" || k == "Up" || k == "Down" || k == "PageUp" || k == "PageDown" || k == "Home" || k == "End" {
		if d.binary() {
			a.hexHigh = 0
			a.navigateHex(e)
		} else {
			a.navigate(e)
		}
		return
	}
	if d.readOnly && !(e.ctrl && (k == "C" || k == "A" || k == "D")) {
		return
	}
	if d.binary() {
		switch {
		case e.ctrl && k == "A":
			d.set(cursor{0, d.root.len()})
		case e.ctrl && (k == "Z" || k == "Y"):
			version := d.version
			d.history(e.shift || k == "Y")
			if version != d.version {
				a.editDone()
			}
		case e.ctrl && k == "V":
			a.typeBytes(clipboard())
		case e.ctrl && k == "C":
			if text, err := d.hexSelection(); err != nil {
				a.notify(iconWarning, err.Error())
			} else if !copyText(text) {
				a.copyFailed("the text")
			}
		case k == "Tab":
			a.hexHigh = 0
			d.asciiColumn = !d.asciiColumn
		case k == "Backspace":
			if a.hexHigh != 0 {
				a.hexHigh = 0
			} else {
				a.navigateHex(event{key: "Left"})
			}
		}
		return
	}
	version := d.version
	if e.ctrl {
		switch k {
		case "A":
			d.rememberSelection()
			a.target = nil
			d.set(cursor{0, d.root.len()})
		case "Z", "Y":
			d.history(e.shift || k == "Y")
		case "C", "X":
			if err := d.copyOrCut(k == "X", copyText); err != nil {
				a.notify(iconWarning, err.Error())
			}
		case "V":
			if err := d.paste(clipboard(), e.shift); err != nil {
				a.notify(iconWarning, err.Error())
			}
		case "D":
			a.selectOccurrence(false)
		case "/":
			if err := d.lineEdit(false, true); err != nil {
				a.message(err.Error())
			}
		case "Backspace", "Delete":
			d.erase(k == "Backspace", true)
		}
	} else {
		switch k {
		case "Return", "Keypad Enter":
			d.typeText("\n", true)
		case "Tab":
			d.lineEdit(e.shift, false)
		case "Backspace", "Delete":
			d.erase(k == "Backspace", false)
		}
	}
	if d.version != version {
		a.editDone()
	}
}

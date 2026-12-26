package main

import (
	"strings"
	"time"
)

const (
	logoWidth       = 50
	fullSearchWidth = 210
)

type frameStyle uint8

const (
	systemFrame frameStyle = iota // SDL fallback with separate system decorations
	customFrame
	macFrame // AppKit controls over the left side of the tab row
)

func (a *app) frameStyle() frameStyle {
	if a.painter == nil || a.win == nil {
		return systemFrame
	}
	return a.win.style
}

func (a *app) logoArea() box {
	x := 0
	if a.frameStyle() == macFrame {
		x = a.w - logoWidth
	}
	return box{x, 0, logoWidth, a.barHeight()}
}

func (a *app) drawLogo() {
	b := a.logoArea()
	duck, divider := iconDuck, b.w-1
	if a.frameStyle() == macFrame {
		duck, divider = iconMacDuck, b.x
	}
	a.logo(duck, b.x+b.w/2, b.h/2)
	a.fill(divider, 11, 1, b.h-22, a.border)
}

func (a *app) titleInset() int {
	if a.frameStyle() == macFrame {
		// Native controls use points even when QUACK_SCALE changes.
		return a.win.layoutScale.logical(90)
	}
	return logoWidth
}

func (a *app) backBox() box {
	w := 155
	if a.settings.tabs.narrow {
		w = 46
	}
	return box{a.titleInset(), 0, w, a.barHeight()}
}

func (a *app) searchRow() box {
	if a.frameStyle() == macFrame {
		return box{0, a.barHeight(), a.Width, max(36, a.fieldLine()+6)}
	}
	return box{logoWidth, 0, a.Width - logoWidth, a.barHeight()}
}

func (a *app) showSearchIcon() bool {
	return a.frameStyle() == macFrame || a.Width >= fullSearchWidth
}

// Keep room for the query on narrow sidebars. Mouse selection and
// drawing must use the same text origin, including inputBox's inset.
func (a *app) searchBox() box {
	row := a.searchRow()
	left := row.x + 34
	if !a.showSearchIcon() {
		left = row.x + 11
	} else if scope := a.quickScope(); scope != "" {
		left = row.x + 50 + a.width(&a.small, scope)
	}
	right := a.Width - 10
	if a.searchOpen() || a.historyField() != nil {
		right = a.Width - 32
	}
	return box{left, row.y, right - left, row.h}
}

// Name what Quick Open filters when it isn't files.
func (a *app) quickScope() string {
	switch {
	case !a.quick || !a.showSearchIcon():
		return ""
	case a.quickCompare:
		return "Compare"
	case strings.HasPrefix(a.search.text, "@"):
		return "Symbols"
	}
	return ""
}

// searchOpen also covers a chosen folder before anything is typed.
func (a *app) searchOpen() bool { return a.searchMode() || a.options.Folder != "" }

func (a *app) clearBox() box {
	if !a.searchOpen() && a.historyField() == nil {
		return box{}
	}
	row := a.searchRow()
	return box{a.Width - 32, row.y, 32 - splitGrab, row.h}
}

// While a popup owns clicks, the controls behind it should not highlight.
func (a *app) popupOpen() bool {
	if a.settings != nil {
		return a.settings.open || a.treeMenu != nil || a.picker != nil
	}
	return a.treeMenu != nil || a.picker != nil || a.status.menu != 0 || a.naming != nil || a.gotoOpen()
}

// Handle logo drags ourselves so SDL also delivers right and middle clicks.
func (a *app) setDragArea(area box) {
	var side, arrow box
	if a.frameStyle() == macFrame && a.settings == nil {
		left := a.titleInset()
		side = box{left, 0, max(0, a.Width-left-splitGrab), area.h}
	}
	if a.popupOpen() {
		area, side = box{}, box{}
	}
	if a.settings != nil && a.pageScroll().limit() > 0 {
		// Keep the Settings arrow clickable inside the diagonal grip.
		// The outer three pixels still resize the window.
		arrow = box{a.w - scrollW, a.h - scrollArrowH, scrollW - 3, scrollArrowH - 3}
	}
	a.win.setFrameAreas(area, side, arrow)
}

// Take left presses in the empty parts of the title bar, where the platform
// doesn't. Dragging moves the window, a double click maximizes or restores it.
func (a *app) titleBarMouse(e event) bool {
	if a.drag == "window" && (e.kind == evMouse || e.kind == evUp) {
		a.logoMouse(e)
		return true
	}
	if e.kind != evDown || e.button != 1 || a.drag != "" || a.win == nil ||
		!a.win.dragAreas[0].has(e.x, e.y) && !a.win.dragAreas[1].has(e.x, e.y) {
		return false
	}
	a.dismissCommitHint()
	a.dismissHover()
	a.blurSearch()
	a.pressTitleBar(e)
	return true
}

func (a *app) pressTitleBar(e event) {
	if e.clicks > 0 && e.clicks%2 == 0 {
		a.win.toggleMaximize()
		return
	}
	a.drag, a.dragButton, a.logoX, a.logoY = "window", e.button, e.x, e.y
}

func (a *app) logoMouse(e event) {
	distance := max(abs(e.x-a.logoX), abs(e.y-a.logoY))
	switch e.kind {
	case evMouse:
		if a.drag == "logo" {
			if distance >= 4 {
				a.drag = ""
			}
			return
		}
		if distance > 0 && a.win.moveWithPointer(a.logoX, a.logoY) {
			// The window manager takes the release as well.
			a.drag = ""
		}
	case evUp:
		if e.button != a.dragButton {
			return
		}
		if a.drag == "logo" && distance < 4 && a.logoArea().has(e.x, e.y) && !a.popupOpen() && !a.confirming() {
			a.runCommand(command{id: openNewWindow})
		}
		a.drag = ""
	}
}

type barButton int

const (
	noButton barButton = iota
	saveButton
	saveAllButton
	settingsButton
	newTabButton // follows the last tab
	minimizeButton
	maximizeButton
	closeButton
	buttonCount
)

type barLayout struct {
	buttons [buttonCount]box
	drag    box
}

// Lay out actions from the right. Keep a grip even when the tabs overflow.
func layoutBar(width, sidebar, bar int, dirty bool, style frameStyle) (barLayout, int) {
	var b barLayout
	end := width
	add := func(id barButton, w int) {
		end -= w
		b.buttons[id] = box{end, 0, w, bar}
	}
	size := clamp((width-sidebar-188)/4, 28, 40)
	if style == macFrame {
		end -= logoWidth
	} else if style == customFrame {
		add(closeButton, size)
		add(maximizeButton, size)
		add(minimizeButton, size)
	}
	add(settingsButton, size)
	if dirty {
		add(saveAllButton, size)
		add(saveButton, size)
	}
	grip := 0
	if style != systemFrame {
		grip = min(44, max(24, end-sidebar-96))
	}
	b.drag = box{end - grip, 0, grip, bar}
	return b, max(0, end-sidebar-grip)
}

const newTabWidth = 32

// Offer Save alone when only the unnamed tab in view has edits.
func (b *barLayout) dropSaveAll() int {
	all := b.buttons[saveAllButton]
	b.buttons[saveButton], b.buttons[saveAllButton] = all, box{}
	b.drag.x += all.w
	return all.w
}

func (b barLayout) hit(x, y int) barButton {
	for id, area := range b.buttons {
		if area.has(x, y) {
			return barButton(id)
		}
	}
	return noButton
}

func (a *app) drawButtons() {
	topBar := a.barHeight()
	if a.welcome == nil {
		a.drawLogo()
	}
	hover := noButton
	for id, b := range a.strip.buttons {
		if b.w == 0 {
			continue
		}
		button := barButton(id)
		x := b.x + b.w/2
		color := a.dim
		over := a.tabRow.drag == nil && a.drag == "" && !a.popupOpen() && b.has(a.mx, a.my) && (!a.confirming() || button >= minimizeButton)
		save := button == saveButton || button == saveAllButton
		face := box{b.x + 2, topBar/2 - 14, b.w - 4, 28}
		if (save || button == newTabButton) && over && a.focused && a.pressed == noButton {
			hover = button
		}
		if over {
			fill := a.hover
			color = a.fg
			if a.pressed == button {
				fill = a.active
			}
			if button == closeButton {
				fill, color = 0xc13e50, 0xffffff
				if a.pressed == button {
					fill = 0x9c3040
				}
			}
			if save {
				a.toolFace(face, true, a.pressed == button)
			} else if button == newTabButton {
				a.roundFace(box{x - 14, topBar/2 - 14, 28, 28})
			} else {
				a.fill(b.x, b.y, b.w, b.h, fill)
			}
		} else if button == settingsButton && a.settings != nil {
			a.underline(b, true)
			color = a.filterText()
		}
		switch button {
		case saveButton:
			a.icon(iconSave, x, topBar/2, color)
		case saveAllButton:
			a.icon(iconSaveAll, x, topBar/2, color)
		case newTabButton:
			a.icon(iconPlus, x, topBar/2, color)
		case settingsButton:
			a.icon(iconGear, x, topBar/2, color)
		case minimizeButton:
			a.icon(iconMinimize, x, topBar/2, color)
		case maximizeButton:
			icon := iconMaximize
			if a.win.maximized() {
				icon = iconRestore
			}
			a.icon(icon, x, topBar/2, color)
		case closeButton:
			a.icon(iconClose, x, topBar/2, color)
		}
	}
	a.saveHover = hover
}

func (a *app) drawButtonHint() {
	if h := a.commitHint; h != nil {
		a.drawCommitHint(h)
		return
	}
	label, shortcut := "", ""
	commit := -1
	button := a.strip.buttons[a.saveHover]
	y := a.barHeight() + 4
	wrap := a.status.wrap
	merge, overMerge := mergeButton{}, false
	if a.focused && a.drag == "" && !a.popupOpen() && !a.confirming() {
		merge, overMerge = a.mergeButtonAt(a.mx, a.my)
	}
	switch {
	case overMerge:
		button, label, shortcut = merge.box, merge.tip, merge.key
		y = button.y + button.h + 6
	case a.hoverStatusButton(wrap):
		button = wrap
		y = button.y - 34
		label, shortcut = "Turn on word wrap", "Alt+Z"
		name := a.wrapPath()
		if a.wrapEnabled(name) {
			label = "Turn off word wrap"
		}
	case a.saveHover == saveButton:
		label, shortcut = "Save", "Ctrl+S"
	case a.saveHover == newTabButton:
		label, shortcut = "New tab", "Ctrl+N"
	case a.saveHover == saveAllButton:
		label, shortcut = "Save all", "Ctrl+Shift+S"
	case a.current() == nil && a.focused && a.drag == "" && a.editorRegion(a.mx, a.my) == editorDuck:
		label = switchProjectLabel
		button = a.startLayout().duck
		y = button.y - 34
	case a.gitView != nil && a.settings == nil && a.sidebarResults() == nil && a.focused && !a.popupOpen() && !a.confirming() && a.commitLayout().button.has(a.mx, a.my):
		label, shortcut = "Commit"+a.commitCount(), "Ctrl+Enter"
		if a.amending() {
			label = "Amend the last commit"
			if len(a.git.staged) > 0 {
				label += " with" + a.commitCount()
			}
		}
		if op := a.syncUI.snap.Operation; op != "" {
			label = "Continue · " + op
		}
		button = a.commitLayout().button
		y = button.y - 34
		if a.canCancelGit() {
			label, shortcut = "Cancel Git operation", ""
		} else if a.git.conflicts {
			label, shortcut = "Resolve conflicts before committing", ""
		}
	case a.gitView != nil && a.sidebarResults() == nil && a.canAmend() && a.hoverStatusButton(a.commitLayout().amend):
		label = "Amend the last commit"
		if a.amending() {
			label = "Stop amending"
		}
		button = a.commitLayout().amend
		y = button.y - 34
	case a.hoverStatusButton(a.status.keyboard):
		label, shortcut = "Keyboard mode · "+a.prefs.KeyboardMode, "Ctrl+Shift+M"
		button = a.status.keyboard
		y = button.y - 34
	case a.hoverStatusButton(a.status.language):
		button = a.status.language
		y = button.y - 34
		name := "Language server"
		s := a.currentServer()
		if s != nil {
			name = s.Name
		}
		state, _ := a.serverState(s)
		label = name + " · " + state
	case a.hoverStatusButton(a.status.branch):
		label = "Show branch panel"
		if a.graphPanelOpen() {
			label = "Hide branch panel"
		}
		button = a.status.branch
		if button.w == 30 {
			label += " · " + a.fitName(&a.small, a.git.branch, a.w/2)
		}
		y = button.y - 34
	case a.hoverStatusButton(a.status.problems):
		label = "Show problems"
		if a.problemsHeight() > 0 {
			label = "Hide problems"
		}
		if errors, warnings := a.problemCounts(); errors > 0 && warnings > 0 {
			label += " · " + plural(errors, "error") + ", " + plural(warnings, "warning")
		}
		button = a.status.problems
		y = button.y - 34
	case a.hoverStatusButton(a.syncGear()):
		label = "Git controls"
		if a.syncCanCancel() {
			label = "Cancel Git operation"
		}
		button = a.syncGear()
		y = button.y - 34
	case a.hoverStatusButton(a.graphSearchButton()):
		label = "Search history"
		button = a.graphSearchButton()
		y = button.y - 34
	case a.hoverStatusButton(a.status.branches):
		label = "Switch branch"
		button = a.status.branches
		y = button.y - 34
	case a.hoverStatusButton(a.status.git):
		label, shortcut = "Show Git changes", "Ctrl+Shift+G"
		if a.gitView != nil {
			label = "Show all files"
		}
		button = a.status.git
		y = button.y - 34
	case a.focused && !a.popupOpen() && a.dialog == "" && a.drag == "" && len(a.blame.hits) > 0 && a.historyAt(a.mx, a.my) < 0:
		if hit := a.blameAt(a.mx, a.my); hit.id != "" {
			label = authorLabel(hit.author, hit.email)
		}
		button = box{x: a.mx, y: a.my}
		y = clamp(a.my-36, 8, a.h-38)
		label = a.fitName(&a.small, label, a.w-36)
	case a.commits() != nil && a.focused && !a.popupOpen() && a.dialog == "" && a.drag == "":
		if i := a.historyAt(a.mx, a.my); i >= 0 {
			commit = i
			label = a.commits().rows[i].id
		}
	}
	// Arm one repaint on entry. Moving within a button keeps its deadline.
	if label != a.buttonHint {
		a.buttonHint, a.buttonHintAt = label, time.Time{}
		if label != "" {
			a.buttonHintAt = time.Now().Add(400 * time.Millisecond)
		}
	}
	if label == "" || !a.buttonHintAt.IsZero() {
		return
	}
	if commit >= 0 {
		a.showCommitHint(commit)
		return
	}
	shortcut = a.shortcutLabel(shortcut)
	w, h, keys := a.width(&a.small, label)+20, 30, a.shortcutWidth(shortcut)
	if shortcut != "" {
		w += keys + 8
		h = keyRow + 2
		if y < button.y {
			y -= h - 30 // grow away from the button
		}
	}
	x := clamp(button.x+button.w/2-w/2, 8, a.w-w-8)
	a.panel(box{x, y, w, h}, 7)
	a.note(x+10, y+h/2+4, label, a.fg)
	a.shortcutAtRight(x+w-8, y+h/2-1, keys, shortcut, a.fg, false, false)
}

func (a *app) releaseButton(x, y int) {
	id := a.pressed
	a.pressed = noButton
	a.paint = true
	if id != a.strip.hit(x, y) {
		return
	}
	switch id {
	case settingsButton:
		a.toggleSettings()
	case minimizeButton:
		a.win.minimize()
	case maximizeButton:
		a.win.toggleMaximize()
	case closeButton:
		a.quit = true
	case saveButton, saveAllButton:
		a.saveFiles(id == saveAllButton)
	}
}

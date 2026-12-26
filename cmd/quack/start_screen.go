package main

import (
	"path/filepath"
	"time"
)

// The actions below the duck, while no file is open.
var startActions = [...]struct {
	region     editorRegion
	icon       symbol
	label, key string
}{
	{editorOpenFile, iconFile, "Open file", "Ctrl+P"},
	{editorSearchProject, iconSearch, "Search project", "Ctrl+Shift+F"},
	{editorCommands, iconQuickOpen, "Command palette", "Ctrl+Shift+P"},
}

type startLayout struct {
	duck, path, tip box
	showName        bool
	pathText        string
	actions         [len(startActions)]box
	lines           []tipLine
}

// Center the whole stack between the bars. Reserve the status bar even before
// Git answers, so the duck and its click target stay put after the first frame.
func (a *app) startLayout() startLayout {
	const (
		margin     = 12
		nameHeight = 40
		pathHeight = 26
		actionRow  = keyRow + 2
		tipGap     = 24
	)
	top := a.barHeight()
	height := min(a.h-statusHeight, a.editorBottom()) - top
	width := a.w - a.Width
	x := a.Width + width/2
	room := height - 2*margin
	var l startLayout

	// Keep the duck and all three actions in the smallest window. Add the
	// project details, then the tip, only when each fits in full.
	head := projectDuckSize + 12
	rows := len(startActions) * actionRow
	if a.root != "" && head+nameHeight+rows <= room {
		l.showName = true
		head += nameHeight
		if head+pathHeight+rows <= room {
			l.pathText = a.fitName(&a.ui, a.root, min(480, width-2*startCopyWidth-8))
			head += pathHeight
		}
	}
	h := head + rows
	y := top + (height-h)/2
	// Center around the usual two-line tip, even when the current tip is
	// shorter. Extra lines in a narrow window can grow into the space below.
	if available := room - h - tipGap; available >= tipHeight(1) {
		reserve := tipHeight(2)
		if available < reserve {
			reserve = tipHeight(1)
		}
		tipY := top + (height+h+tipGap-reserve)/2
		l.tip, l.lines = a.measureTip(width-2*margin, top+height-margin-tipY)
		if l.tip.h > 0 {
			l.tip.x, l.tip.y = x-l.tip.w/2, tipY
			y = tipY - tipGap - h
		}
	}
	l.duck = box{x - projectDuckSize/2, y, projectDuckSize, projectDuckSize}
	if l.pathText != "" {
		w := a.width(&a.ui, l.pathText)
		l.path = box{x - w/2, y + projectDuckSize + 38, w + startCopyWidth, 24}
	}
	w := min(340, width-16)
	for i := range l.actions {
		l.actions[i] = box{x - w/2, y + head + i*actionRow, w, actionRow}
	}
	return l
}

// Closing a tab or resizing the tip can move a target under a still pointer.
func (a *app) startCursor() {
	r := a.editorRegion(a.mx, a.my)
	if r == editorEmpty {
		a.win.pointer(cursorArrow)
	} else if r.starts() {
		a.win.pointer(cursorHand)
	}
}

func (a *app) drawStart() {
	l := a.startLayout()
	x, y := l.duck.x+l.duck.w/2, l.duck.y+l.duck.h
	a.logo(iconProjectDuck, x, y-l.duck.h/2)
	if l.showName {
		name := a.fitName(&a.heading, filepath.Base(a.root), min(380, a.w-a.Width-40))
		a.label(&a.heading, x-a.width(&a.heading, name)/2, y+30, name, a.fg)
	}
	region := outsideEditor
	if a.focused && a.drag == "" && !a.confirming() {
		region = a.editorRegion(a.mx, a.my)
	}
	if l.pathText != "" {
		a.drawStartPath(l, region == editorRootPath)
	}
	icons := l.actions[0].w >= 320
	for i, v := range startActions {
		b := l.actions[i]
		over := region == v.region
		left := b.x + 10
		if icons {
			left += 28
		}
		a.commandRow(b, left, v.label, a.shortcutLabel(v.key), over, false, over && a.link.start == v.region)
		if icons {
			a.icon(v.icon, b.x+19, b.y+b.h/2, a.toolInk(over, false))
		}
	}
	a.drawTip(l.tip, l.lines, region == editorTip)
}

// The copy icon belongs to the target, but the path stays centered without it.
const startCopyWidth = 24

func (a *app) drawStartPath(l startLayout, over bool) {
	path, b := l.pathText, l.path
	copied := !a.rootCopied.IsZero()
	color := a.dim
	if over {
		color = a.fg
	}
	a.text(b.x, b.y+16, path, color)
	if !over && !copied {
		return
	}
	icon, color := a.copyIcon(over, copied)
	right := b.x + b.w
	a.icon(icon, right-startCopyWidth/2+2, b.y+b.h/2, color)
	// A narrow window only has room for the check.
	if copied && right+4+a.width(&a.small, "Copied") <= a.w-8 {
		a.note(right+4, b.y+16, "Copied", color)
	}
}

func (a *app) copyRoot() {
	if !copyText(a.root) {
		a.copyFailed("path")
		return
	}
	a.rootCopied = time.Now().Add(time.Second)
	a.paint = true
}

func (a *app) tickRootCopy(now time.Time) {
	if !a.rootCopied.IsZero() && !now.Before(a.rootCopied) {
		a.rootCopied = time.Time{}
		a.paint = true
	}
}

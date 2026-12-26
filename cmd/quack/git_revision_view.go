package main

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	revisionBar   = 28
	revisionInset = 12 // of the title, from the sidebar
)

// Extra gutter for + and - so they can't be read as part of the code.
const stackedSign = 8

// Distance from the text to the middle of its change marker.
func (p *revisionPreview) markInset() int {
	if p.split && p.stacked {
		return 8 + stackedSign
	}
	return 8
}

func (a *app) revisionDivider() int { return (a.Width + a.editorRight()) / 2 }
func (a *app) revisionClose() box {
	return box{a.w - revisionBar, a.barHeight(), revisionBar, revisionBar - 1}
}

// Keep navigation beside the change count without taking space from
// the view toggle or close button in narrow windows.
func (a *app) revisionSteps(p *revisionPreview) box {
	if !p.split || len(p.hunks) == 0 || p.busy() || p.draft.root != p.snapshot {
		return box{}
	}
	right := a.revisionDivider()
	if p.stacked {
		right = a.diffViewBar().x
	}
	if right-a.Width < 240 {
		return box{}
	}
	return box{right - 56, a.barHeight(), 56, revisionBar - 1}
}

// One heading for both versions. Name the path once unless it changed.
func (p *revisionPreview) title() string {
	if !p.split || !p.stacked {
		return p.leftTitle
	}
	left, path, _ := strings.Cut(p.leftTitle, " · ")
	right, next, moved := strings.Cut(p.rightTitle, " · ")
	if moved && next != path {
		return p.leftTitle + " → " + p.rightTitle
	}
	return left + " → " + right + " · " + path
}

// Commit hashes keep the color of their lane in the Git history.
func (a *app) revisionTitle(x, y int, title string) int {
	previous := ""
	for title != "" {
		n := strings.IndexByte(title, ' ') + 1
		if n == 0 {
			n = len(title)
		}
		word := strings.TrimSuffix(title[:n], " ")
		tint := a.fg
		if (previous == "" || previous == "→" || previous == "Base") && shortHash(word) {
			tint = a.hashColor(word)
		}
		x = a.note(x, y, title[:n], tint)
		previous, title = word, title[n:]
	}
	return x
}

func shortHash(s string) bool {
	return len(s) == 7 && strings.Trim(s, "0123456789abcdef") == ""
}

// Parents sit below the inspected commit. Bound the scan, since this runs
// on every frame and a repository can have a million commits.
const hashScan = 4096

func (a *app) hashColor(hash string) ink {
	h := a.history
	if h != nil && h.inspect != nil && len(h.rows) == 0 {
		h = a.graph // opened from the panel or blame
	}
	if h == nil {
		return a.blue
	}
	first := clamp(h.selected, 0, len(h.rows))
	// The selection can move in the panel while the commit stays open.
	if v := a.inspection(); v != nil && (first == len(h.rows) || h.rows[first].id != v.id) {
		for i := 0; i < min(len(h.rows), hashScan); i++ {
			if h.rows[i].id == v.id {
				first = i
				break
			}
		}
	}
	for _, c := range h.rows[first:min(len(h.rows), first+hashScan)] {
		if strings.HasPrefix(c.id, hash) {
			return a.laneColor(c.lane)
		}
	}
	return a.blue
}

// Room for the old line numbers beside the new ones.
func (a *app) stackedNumbers(p *revisionPreview) int {
	if !a.prefs.LineNumbers {
		return 0
	}
	return max(a.lineDigits(p.old), a.lineDigits(p.draft))*a.cw + 10
}

// Old numbers on the left, new ones on the right. A removed line has no
// new number and an added line has no old one.
func (a *app) drawStackedNumbers(p *revisionPreview, x0, row, baseline int, color ink) {
	x := x0 - stackedSign
	if p.leftRows.has(row) {
		old := color
		if p.rightRows.has(row) {
			old = a.muted
		}
		a.lineNumberAt(x-a.stackedNumbers(p), p.leftRows.source(row), baseline, old, false)
	}
	if p.rightRows.has(row) {
		a.lineNumberAt(x, p.rightRows.source(row), baseline, color, false)
	}
}

// The change holding the caret, or -1.
func (a *app) revisionChange(p *revisionPreview) int {
	d := a.doc()
	h := p.hunkAt(p.gaps(p.right).view(d.root.prefix(d.main().Head).lines))
	for i := range p.hunks {
		if h == &p.hunks[i] {
			return i
		}
	}
	return -1
}

// Every way to read a comparison shares this heading and the line below it.
func (a *app) drawComparisonHeading() {
	x, y := a.Width+1, a.barHeight()
	a.fill(x, y, a.w-x, revisionBar, a.top)
	a.fill(x, y+revisionBar-1, a.w-x, 1, a.border)
}

func (a *app) drawRevisionBar(p *revisionPreview) {
	if p.working {
		// Saving can change the label without changing the diff.
		p.rightTitle = p.draft.workingTitle()
	}
	y := a.barHeight()
	mid := y + revisionBar/2
	a.drawComparisonHeading()
	end := a.diffViewBar().x - 8
	if p.split && !p.stacked {
		if space := end - a.revisionDivider() - 12; space > 50 {
			a.revisionTitle(a.revisionDivider()+10, mid+4, a.fitName(&a.small, p.rightTitle, space))
		}
		end = min(end, a.revisionDivider()-6)
	}
	if steps := a.revisionSteps(p); steps.w > 0 {
		end = steps.x - 4
		for i, symbol := range []symbol{iconUp, iconDown} {
			btn := box{steps.x + i*steps.w/2, steps.y, steps.w / 2, steps.h}
			a.toolIcon(btn, symbol, a.overTool(btn), false)
		}
	}
	message := strconv.Itoa(len(p.hunks)) + " changes"
	switch {
	case p.busy():
		message = ""
		if p.due.IsZero() && p.labelAt.IsZero() {
			message = "Comparing…"
		}
	case p.problem != "":
		message = p.problem
	case len(p.hunks) == 0:
		message = "Identical"
	case len(p.hunks) == 1:
		message = "1 change"
	default:
		if i := a.revisionChange(p); i >= 0 {
			message = strconv.Itoa(i+1) + " of " + message
		}
	}
	space := max(0, end-a.Width-18)
	if w := a.width(&a.small, message) + 14; space-w >= 100 {
		space -= w
	}
	title := a.fitName(&a.small, p.title(), space)
	x := a.revisionTitle(a.Width+revisionInset, mid+4, title) + 14
	if x+a.width(&a.small, message) <= end {
		a.note(x, mid+4, message, a.dim)
	}
	a.drawDiffViews()
	a.drawRevisionClose()
}

func (a *app) drawRevisionClose() {
	// Square like the view buttons it touches.
	c := a.revisionClose()
	a.toolIcon(c, iconTabClose, a.overTool(c), false)
}

// The inline action on the heading of an expanded change.
func (a *app) revisionRestore(y int) box {
	return box{a.codeRight() - 174, y, 144, a.lh}
}

// Fit a control into a row of code at any line height.
func (b box) toolRow() box {
	h := min(toolHeight, b.h-2)
	return box{b.x + 2, b.y + (b.h-h)/2, b.w - 4, h}
}

// In a one-line replacement, emphasize the text between the unchanged
// prefix and suffix. Avoid guessing line pairs or scanning giant lines.
func (p *revisionPreview) replacement(h *gitHunk, right bool) cursor {
	if !p.split || h.added != 1 || h.removed != 1 || p.snapshot != p.draft.root {
		return cursor{}
	}
	old, next := p.old.root, p.draft.root
	a, b := old.start(h.old), next.start(h.line)
	endA, endB := old.end(h.old), next.end(h.line)
	if max(endA-a, endB-b) > syntaxLineLimit {
		return cursor{}
	}
	left, rightText := old.read(a, endA), next.read(b, endB)
	start := 0
	for start < min(len(left), len(rightText)) && left[start] == rightText[start] {
		start++
	}
	for start > 0 && start < len(left) && !utf8.RuneStart(left[start]) {
		start--
	}
	i, j := len(left), len(rightText)
	for i > start && j > start && left[i-1] == rightText[j-1] {
		i--
		j--
	}
	for i < len(left) && !utf8.RuneStart(left[i]) {
		i++
		j++
	}
	if right {
		return cursor{b + start, b + j}
	}
	return cursor{a + start, a + i}
}

func (a *app) drawReplacement(span selectionSpan, rtl hebrewRuns, x, y int, tint ink) {
	rtl.spans(span, func(part selectionSpan) {
		left, width := x+part.left*a.cw, (part.right-part.left)*a.cw
		a.fill(left, y+2, width, a.lh-4, tint.opacity(42))
		a.fill(left, y+a.lh-3, width, 1, tint)
		// Keep the underline and gutter color, but don't render green
		// syntax over red deletions or a muted comment over either tint.
		a.matchInks = append(a.matchInks, matchInk{a.drawX(left), a.drawX(left + width), a.fg})
	})
}

func (a *app) drawRevisionMark(p *revisionPreview, h *gitHunk, right bool, y int, pane box, x0 int, first bool) ink {
	tint := a.red
	if right || h.removed == 0 {
		tint = a.gitNew
	}
	x := x0 - p.markInset()
	if !right && !p.split && h.removed == 0 {
		a.fill(x-4, y-2, 9, 4, tint)
		return a.muted
	}
	a.fill(pane.x, y, pane.w, a.lh, tint.opacity(28))
	over := abs(a.mx-x) <= 7 && a.my >= y && a.my < y+a.lh
	// One column needs a sign, since position no longer tells old from new.
	if p.split && p.stacked {
		a.fill(pane.x, y, 3, a.lh, tint)
		if over {
			a.rounded(box{x - 7, y + a.lh/2 - 8, 15, 16}, 4, tint.opacity(60))
		}
		if icon := iconMinus; first {
			if right {
				icon = iconPlus
			}
			a.icon(icon, x, y+a.lh/2, tint)
		}
		return tint
	}
	w := 3
	if over {
		w = 6
	}
	a.fill(x-w/2, y, w, a.lh, tint)
	return tint
}

func (a *app) drawRevisionGap(p *revisionPreview, row, y, baseline int, pane box, x0 int, horizontal scrollShift) {
	if p.split && p.stacked {
		return
	}
	if p.split || p.open == nil {
		a.fill(pane.x, y, pane.w, a.lh, a.pane)
		return
	}
	h := p.open
	i := row - h.old - h.removed
	if i == 0 {
		a.fill(pane.x, y, pane.w, a.lh, a.top)
		a.note(pane.x+10, y+a.lh/2+4, a.fitName(&a.small, p.rightTitle, pane.w-44), a.dim)
		if !p.draft.readOnly {
			b := a.revisionRestore(y)
			a.toolButton(b.toolRow(), "Restore This Change", false, a.overTool(b))
		}
		c := box{pane.x + pane.w - 28, y, 28, a.lh}
		a.closeButton(c, a.overTool(c))
		return
	}
	if i < 1 || i > h.added {
		return
	}
	a.fill(pane.x, y, pane.w, a.lh, a.gitNew.opacity(30))
	a.icon(iconPlus, x0-8, y+a.lh/2, a.gitNew)
	line := h.line + i - 1
	if a.prefs.LineNumbers {
		a.lineNumberAt(x0, line, baseline, a.gitNew, false)
	}
	t := p.draft.root
	size := p.draft.indent.size()
	left := t.start(line)
	from, b := t.visibleText(line, left, t.end(line), max(0, horizontal.logical/a.cw), a.columns()+2, size)
	x := x0 + (t.prefix(from).cells(size)-t.prefix(left).cells(size))*a.cw - horizontal.logical
	a.clip = box{x0 - 2, pane.y, pane.x + pane.w - x0 + 2, pane.h}
	a.shiftX = horizontal
	kind, _ := p.draft.languageFor(p.rightPath)
	a.codeText(b, x, x0, baseline, size, syntax{kind: kind}, from == left)
	a.shiftX = scrollShift{}
	a.clip = pane
}

// The left pane and right pane share a vertical scroll position, while
// selections, horizontal offsets, Find and keyboard focus are independent.
func (a *app) revisionHit(x, y int) (*gitHunk, bool) {
	p := a.revision
	s := a.editorList()
	if p.busy() || p.working && !a.liveComparison(p) || p.snapshot != p.draft.root || y < s.top() || y >= s.top()+s.height || x < a.Width+splitGrab || x >= a.editorRight() {
		return nil, false
	}
	row := a.baseRow(s.index(y))
	if h := p.open; h != nil && row >= h.old+h.removed && row <= h.old+h.removed+h.added {
		return h, true
	}
	edge, d := a.Width, p.old
	if a.revisionSide(x, y) {
		edge, _ = a.revisionPane(true)
		d = p.draft
	}
	if abs(x-edge-a.documentGutter(d)+p.markInset()) <= 8 {
		if !p.split {
			if h := p.hunkAt(a.baseRow(s.index(y + a.lh/2))); h != nil && h.removed == 0 {
				return h, false
			}
		}
		if p.split {
			gaps := p.gaps(d == p.draft)
			if gaps.view(gaps.source(row)) != row {
				return nil, false
			}
		}
		return p.hunkAt(row), false
	}
	return nil, false
}

func (a *app) revisionHover(x, y int) bool {
	p := a.revision
	if p == nil || p.old == nil {
		return false
	}
	if a.diffViewBar().has(x, y) || a.revisionClose().has(x, y) || a.revisionSteps(p).has(x, y) {
		return true
	}
	h, _ := a.revisionHit(x, y)
	return h != nil
}

func (a *app) setGitGutter(gutter bool) {
	old := a.prefs
	a.prefs.GitGutter = gutter
	a.diffViewChanged(old)
}

func (a *app) diffViewChanged(old preferences) {
	gutter := a.prefs.GitGutter
	// A view is one choice, and split and unified keep it in two settings.
	// Save it whole: also what this window had already while another window
	// saved something else, and on top of a save that failed.
	for _, p := range []*preferences{&old, a.unsaved} {
		if p == nil {
			continue
		}
		p.GitGutter = !gutter
		if !gutter {
			p.DiffLayout = "other"
		}
	}
	if err := a.savePreferences(old); err != nil {
		a.message("Could not save diff view · " + err.Error())
	}
	if a.review != nil {
		focused := a.focus == "tree"
		a.openReview(a.review.item)
		if !focused {
			a.focus = "review"
		}
	} else if p := a.revision; p != nil && p.working {
		a.closeRevision()
	} else if p := a.revision; p != nil && p.split == gutter {
		p.toggleSplit()
	}
	a.paint = true
}

func (a *app) revisionPress(e event) bool {
	p := a.revision
	if a.findFocused() && (e.y < a.barHeight()+revisionBar || p.right != a.revisionSide(e.x, e.y)) {
		a.blurFind()
	}
	if e.y < a.barHeight()+revisionBar {
		if e.button == 1 {
			if a.revisionClose().has(e.x, e.y) {
				a.closePreview()
			}
			if view, ok := a.diffViewAt(e.x, e.y); ok {
				a.setDiffView(view)
				if a.focus != "tree" && a.review == nil {
					a.focus = "code"
				}
			}
		}
		return true
	}
	p.right = a.revisionSide(e.x, e.y)
	a.focus = "code"
	if (p.working || a.review != nil) && a.pickGitLine(e, p) {
		return true
	}
	h, inline := a.revisionHit(e.x, e.y)
	if h == nil {
		row := a.editorList().index(e.y)
		if a.handlers == &wrappedEditor {
			return !a.wrapGrid().segment(row, a.wrapSide()).valid
		}
		return a.viewRow(a.sourceLine(row)) != row
	}
	if e.button == 3 || p.split && e.button == 1 {
		if a.review != nil || p.working {
			a.changeMenu(e, p, h)
			return true
		}
		if p.draft.readOnly {
			if e.button == 3 && a.inspection() != nil {
				a.showRevisionMenu(e, a.copyID(a.inspection().id))
			}
			return true
		}
		a.showRevisionMenu(e, menuAction{icon: iconUndo, label: "Restore This Change", run: func() { a.restoreRevisionChange(p, h) }})
		return true
	}
	if e.button != 1 {
		return true
	}
	if inline {
		if a.baseRow(a.editorList().index(e.y)) == h.old+h.removed {
			if !p.draft.readOnly && a.revisionRestore(e.y).has(e.x, e.y) {
				a.restoreRevisionChange(p, h)
			} else {
				p.open = nil
			}
		}
		return true
	}
	if p.open == h {
		p.open = nil
	} else {
		p.open = h
		s := a.editorList()
		a.revealRow(s, min(h.old+h.removed+h.added, h.old+s.pageRows()-2), 1)
	}
	return true
}

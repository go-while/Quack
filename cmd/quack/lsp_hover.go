package main

import (
	"net/url"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const (
	hoverDelay      = 350 * time.Millisecond
	hoverLeaveDelay = 180 * time.Millisecond
)

// There is at most one hover in flight. Moving away drops its result
// without interrupting the shared server, even during cold startup.
type hoverState struct {
	doc             *document
	version, ticket uint64
	due, leave      time.Time
	anchor          box
	pending         chan hoverResult
	card            *hoverCard
	content         lspbridge.HoverContent
	refresh         bool
	issues          []*lspbridge.Diagnostic
}

type hoverResult struct {
	ticket  uint64
	content lspbridge.HoverContent
}

type hoverCard struct {
	text              string
	commitID          string // Set for Git history cards.
	runs              []lspbridge.HoverRun
	diagnostics       []hoverDiagnostic
	panel             box
	lines             []hoverLine
	row               position
	rows              int
	step, baseline    int
	selection         cursor
	copyDown, copied  int
	copiedUntil       time.Time
	wordUntil         time.Time
	pressedLink, over string
}

type hoverDiagnostic struct {
	end, severity int
}

func (h *hoverState) busy() bool {
	return h.doc != nil && (!h.due.IsZero() || !h.leave.IsZero() || h.pending != nil)
}

func (a *app) hoverDrag() bool {
	return a.drag == "hoverSelect" || a.drag == "hoverScroll"
}

// Selecting in a hover card copies on release. Don't let a habitual copy
// shortcut close the card and replace its text with the editor's line.
func (a *app) keepHover() bool {
	c := a.activeHoverCard()
	return c != nil && (a.hoverDrag() || c.copied != 0)
}

func (a *app) dismissHover() {
	if a.lsp == nil {
		return
	}
	h := &a.lsp.hover
	if h.doc == nil {
		return
	}
	a.releaseHoverCard(h.card)
	*h = hoverState{ticket: h.ticket + 1, pending: h.pending}
}

func (a *app) activeHoverCard() *hoverCard {
	if a.commitHint != nil {
		return &a.commitHint.hoverCard
	}
	if a.lsp != nil {
		return a.lsp.hover.card
	}
	return nil
}

// The card that a drag selects or scrolls. A page of an extension is one too.
func (a *app) selectableCard() *hoverCard {
	c := a.activeHoverCard()
	if p := a.page(); c == nil && p != nil {
		c = &p.card
	}
	return c
}

func (a *app) releaseHoverCard(c *hoverCard) {
	if c != nil {
		if a.hoverDrag() {
			a.drag = ""
			a.selectionFrame = time.Time{}
		}
		if a.arrow.pos == &c.row {
			a.arrow = arrowMotion{}
		}
		if a.cadence.pos == &c.row {
			a.stopWheel()
		}
		if a.wheel.pos == &c.row {
			a.wheel = wheelMotion{}
		}
		a.paint = true
	}
}

const maxSymbolBytes = 1024

func symbolPart(t *tree, i int) bool {
	return i >= 0 && i < t.len() && (t.kind(i) == 1 || t.at(i) == '$')
}

// For a menu click on selected punctuation or whitespace, look on either
// side of the insertion point, staying inside the selection.
func selectedSymbol(t *tree, selection cursor, at int) cursor {
	at = clamp(at, selection.lo(), selection.hi())
	lo, hi := max(selection.lo(), at-maxSymbolBytes), min(selection.hi(), at+maxSymbolBytes)
	for left, right := at, at; left > lo || right < hi; {
		if left > lo {
			left = t.prev(left)
			if symbolPart(t, left) {
				return symbolSpan(t, left, false)
			}
		}
		if right < hi {
			if symbolPart(t, right) {
				return symbolSpan(t, right, false)
			}
			right = t.next(right)
		}
	}
	return cursor{}
}

// Avoid walking an arbitrarily long generated identifier on the UI thread.
func symbolSpan(t *tree, at int, allowPrevious bool) cursor {
	if !symbolPart(t, at) && allowPrevious && at > 0 {
		at = t.prev(at)
	}
	if !symbolPart(t, at) {
		return cursor{}
	}
	lo, hi := at, at
	for lo > 0 && symbolPart(t, t.prev(lo)) {
		lo = t.prev(lo)
		if at-lo > maxSymbolBytes {
			return cursor{}
		}
	}
	for symbolPart(t, hi) {
		hi = t.next(hi)
		if hi-lo > maxSymbolBytes {
			return cursor{}
		}
	}
	return cursor{lo, hi}
}

// A click uses the nearest insertion point. Hover needs the character
// under the whole pixel cell, including the right side of the final letter.
func (a *app) plainSymbolAt(x, y int) (cursor, box, bool) {
	line, top, ok := a.plainTextLineAt(x, y)
	if !ok {
		return cursor{}, box{}, false
	}
	d := a.doc()
	left := a.codeX() - a.horizontal.pixels(a.columnPos(d), a.cw)
	if x < left {
		return cursor{}, box{}, false
	}
	col := (x - left) / a.cw
	rtl := d.root.lineDirections(line, d.indent.size())
	at := d.root.offset(line, rtl.cell(col), d.indent.size())
	span := symbolSpan(d.root, at, false)
	if span.empty() {
		return cursor{}, box{}, false
	}
	start, _ := d.root.xy(span.lo(), d.indent.size())
	end, _ := d.root.xy(span.hi(), d.indent.size())
	rtl.spans(selectionSpan{start, end}, func(part selectionSpan) {
		if col >= part.left && col < part.right {
			start, end = part.left, part.right
		}
	})
	anchor := box{left + start*a.cw, top, (end - start) * a.cw, a.lh}
	return span, anchor, anchor.has(x, y)
}

func (a *app) canHover() bool {
	var row *position
	if a.lsp != nil && a.lsp.hover.card != nil {
		row = &a.lsp.hover.card.row
	}
	return a.commitHint == nil && a.focused && (!a.symbolHeld || a.keepHover()) && (a.drag == "" || a.hoverDrag()) && a.settings == nil && a.dialog == "" && !a.popupOpen() &&
		a.scanning == nil && !a.movingExcept(row) && a.lspAvailable() && a.doc().root.len() <= lspbridge.MaxDocument
}

func (a *app) scheduleHover(x, y int) {
	if !a.canHover() || x < a.codeX() {
		return
	}
	h := &a.languageClient().hover
	if h.anchor.has(x, y) {
		return
	}
	h.doc, h.version = a.doc(), a.doc().version
	h.due = time.Now().Add(hoverDelay)
}

func (a *app) tickHoverCard(c *hoverCard, now time.Time) {
	if c != nil {
		if !c.wordUntil.IsZero() && !now.Before(c.wordUntil) {
			c.selection = cursor{}
			c.wordUntil = time.Time{}
			a.paint = true
		}
		if !c.copiedUntil.IsZero() && !now.Before(c.copiedUntil) {
			c.copiedUntil = time.Time{}
			a.paint = true
		}
		if a.paint && !a.hoverDrag() && c.panel.has(a.mx, a.my) {
			a.hoverPointer(c)
		}
	}
}

func (a *app) tickHover(now time.Time) {
	c := a.lsp
	h := &c.hover
	if h.doc == nil {
		return
	}
	if h.doc != a.doc() || h.doc.version != h.version || !a.canHover() {
		a.dismissHover()
		return
	}
	a.tickHoverCard(h.card, now)
	if !h.leave.IsZero() && !now.Before(h.leave) {
		a.dismissHover()
		if a.editorRegion(a.mx, a.my) == editorText {
			a.scheduleHover(a.mx, a.my)
		}
		return
	}
	if h.pending != nil {
		select {
		case res := <-h.pending:
			h.pending = nil
			if res.ticket == h.ticket && strings.TrimSpace(res.content.Hover) != "" {
				h.content = res.content
				a.updateHoverCard()
				a.paint = true
			}
		default:
			return
		}
	}
	if h.due.IsZero() || now.Before(h.due) {
		return
	}
	h.due = time.Time{}
	span, anchor, ok := a.symbolAt(a.mx, a.my)
	a.hoverDiagnostics(anchor)
	if !ok {
		return
	}
	s, err := a.lspSnapshot(lspbridge.Hover, span.lo(), "")
	if err != nil {
		return
	}
	done := make(chan hoverResult, 1)
	h.pending = done
	ticket := h.ticket
	go func() {
		reply, _ := s.run(c.ctx, c)
		done <- hoverResult{ticket, reply.HoverContent}
	}()
}

// The same boxes that draw the waves and the end-of-line message are
// their hover targets, including punctuation and empty diagnostic ranges.
func (a *app) hoverDiagnostics(symbol box) {
	h := &a.lsp.hover
	h.refresh = false
	h.anchor, h.issues = symbol, nil
	x, y := a.mx, a.my
	list := a.editorList()
	visual := list.index(y)
	line := a.sourceLine(visual)
	row := a.lsp.diagnostics.rows[line]
	if row != nil && a.editorRegion(x, y) == editorText {
		lens := row.lens.has(x, y)
		if lens {
			h.anchor = row.lens
		}
		for _, span := range row.spans {
			b := span.hit
			if a.handlers == &wrappedEditor {
				s := a.wrapGrid().segment(visual, a.wrapSide())
				if !s.valid || s.virtual {
					continue
				}
				left := a.codeX() + s.indent*a.cw
				origin := left + s.cells(s.left)*a.cw
				start := max(left, origin+span.start*a.cw)
				right := a.codeRight()
				if s.to < s.end {
					right = min(right, left+s.cells(s.to)*a.cw)
				}
				end := min(right, origin+span.end*a.cw)
				if start >= end && !lens {
					continue
				}
				b = box{start, list.origin() + visual*a.lh, end - start, a.lh}
			}
			if lens || b.has(x, y) || symbol.w > 0 && b.y == symbol.y && b.x < symbol.x+symbol.w && b.x+b.w > symbol.x {
				if len(h.issues) == 0 || h.issues[len(h.issues)-1] != span.item {
					h.issues = append(h.issues, span.item)
				}
				if h.anchor.w == 0 {
					h.anchor = b
				}
			}
		}
	}
	a.updateHoverCard()
	if h.card != nil {
		a.paint = true
	}
}

func (a *app) updateHoverCard() {
	h := &a.lsp.hover
	// A late reply must not replace the text being selected or scrolled.
	if c := h.card; c != nil && (a.hoverDrag() || c.copyDown != 0 || !c.selection.empty() || c.over != "" ||
		c.row != 0 || a.wheel.pos == &c.row || a.arrow.pos == &c.row) {
		return
	}
	if h.content.Hover == "" && len(h.issues) == 0 {
		h.card = nil
		return
	}
	c := &hoverCard{text: h.content.Hover}
	var prefix strings.Builder
	for _, issue := range h.issues {
		label := "Error"
		if issue.Severity == lspbridge.Warning {
			label = "Warning"
		}
		if issue.Source != "" {
			label += " · " + issue.Source
		}
		if issue.Code != "" {
			label += " (" + issue.Code + ")"
		}
		prefix.WriteString(label + "  " + strings.ReplaceAll(strings.ReplaceAll(issue.Message, "\r", ""), "\t", "    ") + "\n")
		c.diagnostics = append(c.diagnostics, hoverDiagnostic{prefix.Len(), issue.Severity})
	}
	if prefix.Len() != 0 {
		c.text = strings.TrimSuffix(prefix.String()+c.text, "\n")
	}
	for _, run := range h.content.Runs {
		run.Start += prefix.Len()
		run.End += prefix.Len()
		c.runs = append(c.runs, run)
	}
	h.card = c
}

// Treat data received over the helper pipe as untrusted. Only explicit
// clicks on web URLs can open another application.
func (a *app) openHoverLink(link string) {
	u, err := url.Parse(link)
	if err == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") {
		a.openExternal(link)
	}
}

func (c *hoverCard) copiedText(row int, word bool) {
	now := time.Now()
	c.copied = row
	c.copiedUntil = now.Add(time.Second)
	if c.commitID != "" {
		if word {
			c.wordUntil = now.Add(200 * time.Millisecond)
		} else {
			c.selection = cursor{}
		}
	}
}

func hoverRow(s scrollList, y int) int {
	return min(s.count-1, s.index(clamp(y, s.top(), s.top()+s.height-1)))
}

func (a *app) copyHoverSelection(c *hoverCard, word bool) {
	if !c.selection.empty() && copyText(c.text[c.selection.lo():c.selection.hi()]) {
		i := hoverRow(a.hoverList(c), a.my)
		row := c.copyRow(i)
		if line := c.lines[i]; line.clockX != 0 && (c.selection.lo() >= line.clockAt || a.mx >= line.clockX) {
			row = clockRow
		}
		c.copiedText(row, word)
	}
}

func (a *app) hoverHit(c *hoverCard, x, y int) (int, string) {
	s := a.hoverList(c)
	line := c.lines[hoverRow(s, y)]
	x -= c.panel.x + hoverPadX + line.indent
	at := line.start
	for i, cell := range line.cells {
		left, right := line.badgeInsets(i)
		x -= left
		if x < 0 {
			return at, ""
		}
		if x < cell.width {
			if x >= cell.width/2 {
				at = cell.end
			}
			return at, cell.link
		}
		at = cell.end
		x -= cell.width + right
	}
	return at, ""
}

// Use the painted row for both the link preview and the selection endpoint.
// The content can move under a stationary pointer during a wheel gesture.
func (a *app) hoverPointer(c *hoverCard) (at int, body bool, button int) {
	x, y := a.mx, a.my
	s := a.hoverList(c)
	button = c.copyButtonAt(s, x, y)
	body = button == 0 && !c.track().has(x, y) && y >= s.top() && y < s.top()+s.height &&
		y >= s.origin() && s.index(y) < s.count
	at, c.over = a.hoverHit(c, x, y)
	if !body {
		c.over = ""
	}
	if a.win != nil {
		icon := cursorArrow
		if body {
			icon = cursorText
		}
		if c.over != "" || button != 0 {
			icon = cursorHand
		}
		a.win.pointer(icon)
	}
	if a.drag == "hoverSelect" {
		c.selection.Head = at
	}
	return
}

func (a *app) hoverCardMouse(c *hoverCard, e event) bool {
	if c != nil && c.rows > 0 && (c.panel.has(e.x, e.y) || a.hoverDrag() || c.copyDown != 0) {
		if (e.kind == evUp || e.kind == evDown) && e.button != 1 {
			return true
		}
		// Captured wheel coordinates can be stale during a selection.
		if e.kind != evWheel || a.drag != "hoverSelect" {
			a.mx, a.my = e.x, e.y
		}
		if e.kind == evWheel && c.rows < len(c.lines) {
			a.scroll(e)
		}
		at, body, button := a.hoverPointer(c)
		switch e.kind {
		case evDown:
			a.stopScroll()
			// A pending word highlight must never clear a new drag.
			if !c.wordUntil.IsZero() {
				c.wordUntil = time.Time{}
				c.selection = cursor{}
			}
			c.copyDown, c.pressedLink = button, c.over
			if track := c.track(); track.has(e.x, e.y) {
				a.dragButton = e.button
				a.startDrag(a.hoverList(c).withTrack(track), e.y, "hoverScroll")
			} else if body {
				if e.clicks == 2 && c.over == "" {
					c.selection = wordAt(&input{text: c.text}, at)
					a.copyHoverSelection(c, true)
				} else {
					c.selection = point(at)
					a.drag = "hoverSelect"
				}
			}
		case evUp:
			if a.drag == "hoverSelect" {
				a.drag = ""
				a.selectionFrame = time.Time{}
				if !c.selection.empty() {
					a.copyHoverSelection(c, false)
				} else if c.over != "" && c.pressedLink == c.over {
					a.openHoverLink(c.over)
				}
			} else if button != 0 && c.copyDown == button && copyText(c.copyValue(button)) {
				c.copiedText(button, false)
			}
			c.copyDown, c.pressedLink = 0, ""
		}
		a.paint = true
		return true
	}
	return false
}

func (a *app) hoverMouse(e event) bool {
	h := &a.lsp.hover
	if h.doc == nil {
		return false
	}
	c := h.card
	if a.hoverCardMouse(c, e) {
		h.leave = time.Time{}
		return true
	}
	if e.kind == evMouse && h.anchor.has(e.x, e.y) {
		h.leave = time.Time{}
		if c != nil && c.over != "" {
			c.over = ""
			a.paint = true
		}
		return false
	}
	if e.kind == evMouse && c != nil {
		// Allow a short diagonal crossing between the word and panel.
		if h.leave.IsZero() {
			h.leave = time.Now().Add(hoverLeaveDelay)
		}
		a.mx, a.my = e.x, e.y
		return true
	}
	a.dismissHover()
	return false
}

func (a *app) drawHover() {
	h := &a.lsp.hover
	if h.refresh && h.doc != nil && h.due.IsZero() && (h.anchor.w == 0 || h.anchor.has(a.mx, a.my)) {
		_, anchor, _ := a.symbolAt(a.mx, a.my)
		a.hoverDiagnostics(anchor)
	}
	c := h.card
	if c == nil || !a.canHover() {
		return
	}
	if c.lines == nil {
		a.layoutHover(c, h.anchor)
		if c.rows == 0 {
			a.dismissHover()
			return
		}
	}
	a.full()
	a.panel(c.panel, 7)
	a.drawHoverLines(c)
	a.drawHoverCopy(c, c.copyButton(), 1)
}

func (a *app) drawHoverCopy(c *hoverCard, button box, id int) {
	over := button.has(a.mx, a.my)
	if over {
		a.inlineFace(button)
	}
	icon, color := a.copyIcon(over, !c.copiedUntil.IsZero() && (c.commitID == "" || c.copied == id))
	x := c.codeRight(a.scale) - a.px(button.w/2)
	if button.x != c.copyButton().x {
		x = a.px(button.x + button.w/2)
	}
	a.iconAt(icon, x, a.drawY(button.y+button.h/2), color)
}

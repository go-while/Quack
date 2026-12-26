package main

import (
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// A page of an extension covers the editor until the user closes it or opens
// something else. It is a hover card of the size of the editor, measured a
// few blocks at a time, so that a long page doesn't hold up a frame.
type extensionPage struct {
	extension, title string
	card             hoverCard
	blocks           []pageBlock
	next             int // block to measure
	key              pageKey
	wantRow          position // scroll here once its line is there
	wantAt           int      // or to this place in the text
	over             pageOver
}

type pageBlock struct {
	start int // in the text of the page
	text  string
	runs  []lspbridge.HoverRun
}

type pageKey struct {
	width, height, left, top int
	scale                    scale
	font, size               float64
	sans, mono               string
	palette                  *palette
}

// What the page covers. It goes away once that changes.
type pageOver struct {
	tab      *tab
	inspect  *commitInspector
	revision *revisionPreview
	review   *gitReview
	merge    *mergeEditor
}

const (
	pageBlockSize  = 2048
	pageBlockLines = 100
	maxPageLines   = 20000
	pageWidth      = 920
	pageBudget     = time.Millisecond
)

// Check the page in the reader and cut it into blocks at the ends of lines.
func newExtensionPage(q extbridge.Page) (*extensionPage, error) {
	invalid := extbridge.Errorf(extbridge.InvalidArgument, "The page is not valid")
	if len(q.Text) > 2*extbridge.MaxPage || !utf8.ValidString(q.Text) {
		return nil, invalid
	}
	last := 0
	for _, r := range q.Runs {
		if r.Start < last || r.End <= r.Start || r.End > len(q.Text) || !utf8.RuneStart(q.Text[r.Start]) || r.End < len(q.Text) && !utf8.RuneStart(q.Text[r.End]) {
			return nil, invalid
		}
		last = r.End
	}
	text := strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' || r == 0x7f {
			return ' ' // also one byte
		}
		return r
	}, q.Text)
	if text == "" {
		text = "\n"
	}
	p := &extensionPage{title: extensionText(q.Title, 100), card: hoverCard{text: text}}
	runs := q.Runs
	for start := 0; start < len(text); {
		end, lines := start, 0
		for end < len(text) && lines < pageBlockLines {
			n := strings.IndexByte(text[end:], '\n') + 1
			if n == 0 {
				n = len(text) - end
			}
			if end > start && end+n-start > pageBlockSize {
				break
			}
			if n > 2*pageBlockSize { // one long line
				n = pageBlockSize
				if i := strings.LastIndexByte(text[end:end+n], ' '); i > 0 {
					n = i + 1
				}
				for !utf8.RuneStart(text[end+n]) {
					n--
				}
			}
			end, lines = end+n, lines+1
		}
		b := pageBlock{start: start, text: text[start:end]}
		for _, r := range runs {
			if r.Start >= end {
				break
			}
			r.Start, r.End = max(r.Start, start)-start, min(r.End, end)-start
			b.runs = append(b.runs, r)
		}
		for len(runs) > 0 && runs[0].End <= end {
			runs = runs[1:]
		}
		p.blocks = append(p.blocks, b)
		start = end
	}
	return p, nil
}

func (a *app) pageOver() pageOver {
	return pageOver{a.current(), a.inspection(), a.revision, a.review, a.syncUI.editor}
}

// The page on screen, if any.
func (a *app) page() *extensionPage {
	if p := a.extensions.page; p != nil && a.session != nil && p.over == a.pageOver() {
		return p
	}
	return nil
}

func (a *app) showPage(p *extensionPage) {
	old := a.page()
	if old != nil && old.extension == p.extension && old.title == p.title {
		p.wantRow = max(old.card.row, old.wantRow) // a newer version of the same page
	}
	a.closePage()
	if a.settings == nil {
		a.dismissHover()
	}
	p.over = a.pageOver()
	a.extensions.page = p
	a.bindEditor()
	a.paint = true
}

func (a *app) closePage() {
	p := a.extensions.page
	if p == nil {
		return
	}
	a.releaseHoverCard(&p.card)
	a.extensions.page, a.paint = nil, true
	if a.session != nil {
		a.bindEditor()
	}
}

func (a *app) pageArea() box {
	y := a.barHeight() + revisionBar
	return box{a.Width + 1, y, a.w - a.Width - 1, max(0, a.editorBottom()-y)}
}

// Measure more blocks until the time is up. At least one, so that there is
// always something to point at.
func (a *app) measurePage(p *extensionPage, until time.Time) {
	c := &p.card
	for p.next < len(p.blocks) && len(c.lines) < maxPageLines {
		b := p.blocks[p.next]
		p.next++
		part := hoverCard{text: b.text, runs: b.runs}
		part.wrap(a.measureHover(&part), min(c.panel.w, pageWidth), 2*a.cw, true)
		for _, line := range part.lines {
			line.start += b.start
			for i := range line.cells {
				line.cells[i].end += b.start
			}
			c.lines = append(c.lines, line)
		}
		if !time.Now().Before(until) {
			break
		}
	}
	if len(c.lines) >= maxPageLines {
		p.next = len(p.blocks)
	}
	c.rows = max(1, (c.panel.h-2*hoverPadY)/c.step)
	if len(c.lines) > int(p.wantRow)+c.rows || !p.measuring() {
		c.row, p.wantRow = max(c.row, p.wantRow), 0
	}
	if p.wantAt > 0 && (c.lines[len(c.lines)-1].start > p.wantAt || !p.measuring()) {
		c.row = position(max(0, sort.Search(len(c.lines), func(i int) bool { return c.lines[i].start > p.wantAt })-1))
		p.wantAt = 0
	}
}

func (p *extensionPage) measuring() bool { return p.key != pageKey{} && p.next < len(p.blocks) }

// Start over when the size or a font changes, and return to the same text.
func (a *app) layoutPage(p *extensionPage) {
	area := a.pageArea()
	key := pageKey{area.w, area.h, area.x, area.y, a.scale, a.Font, a.prefs.InterfaceSize, a.prefs.InterfaceFont, a.prefs.FontFile, a.palette}
	if p.key == key {
		return
	}
	c := &p.card
	if i := int(c.row); i > 0 && i < len(c.lines) && p.wantAt == 0 {
		p.wantAt = c.lines[i].start
	}
	p.key, p.next, c.lines, c.panel, c.row = key, 0, nil, area, 0
	a.hoverMetrics(c)
	a.measurePage(p, time.Now().Add(2*pageBudget))
}

// Go on with the rest between frames.
func (a *app) pollPage() {
	p := a.extensions.page
	if p == nil {
		return
	}
	if a.page() == nil {
		a.closePage()
		return
	}
	if p.measuring() && !a.paint {
		wanted := p.wantAt > 0 || p.wantRow > 0 || len(p.card.lines) <= int(p.card.row)+p.card.rows
		a.measurePage(p, time.Now().Add(pageBudget))
		a.paint = wanted || !p.measuring() // the rest is out of sight
	}
}

func (a *app) drawPage(p *extensionPage) {
	area := a.pageArea()
	a.fill(area.x, a.barHeight(), area.w, revisionBar, a.top)
	a.fill(area.x, a.barHeight()+revisionBar-1, area.w, 1, a.border)
	mid := a.barHeight() + revisionBar/2
	a.icon(iconExtension, area.x+16, mid, a.blue)
	a.note(area.x+30, mid+4, a.fitName(&a.small, p.title, max(0, a.revisionClose().x-area.x-40)), a.fg)
	a.drawRevisionClose()
	a.layoutPage(p)
	a.hoverList(&p.card).bound()
	a.drawHoverLines(&p.card)
	if b := p.card.copyButton(); area.has(a.mx, a.my) && !a.popupOpen() {
		a.drawHoverCopy(&p.card, b, 1)
	}
	a.full()
}

func (a *app) pageMouse(e event) bool {
	p := a.page()
	if p == nil || a.popupOpen() || a.drag != "" && !a.hoverDrag() {
		return false
	}
	c := &p.card
	inside := e.x > a.Width+splitGrab && e.x < a.w && e.y >= a.barHeight() && e.y < a.editorBottom()
	if !inside && !a.hoverDrag() && c.copyDown == 0 {
		if c.over != "" {
			c.over, a.paint = "", true
		}
		return false
	}
	if e.kind == evDown {
		a.focus = "code"
		if e.button == 1 && a.revisionClose().has(e.x, e.y) {
			a.stopScroll()
			a.closePage()
			return true
		}
	}
	if p.key != (pageKey{}) && a.hoverCardMouse(c, e) {
		return true
	}
	if e.kind == evMouse {
		a.paint = true
		if a.win != nil {
			icon := cursorArrow
			if a.revisionClose().has(e.x, e.y) {
				icon = cursorHand
			}
			a.win.pointer(icon)
		}
	}
	return true
}

func (a *app) pageKey(e event) bool {
	p := a.page()
	if p == nil || a.focus != "code" || e.alt || p.key == (pageKey{}) {
		return false
	}
	s := a.hoverList(&p.card)
	c := &p.card
	switch {
	case e.key == "Escape":
		a.closePage()
	case e.ctrl && !e.shift && e.key == "C":
		if !c.selection.empty() && !copyText(c.text[c.selection.lo():c.selection.hi()]) {
			a.copyFailed("the text")
		}
	case e.ctrl && !e.shift && e.key == "A":
		c.selection = cursor{0, len(c.text)}
	case e.key == "Home":
		a.scrollTo(s, 0)
	case e.key == "End":
		a.scrollTo(s, float64(s.limit()))
	case e.ctrl:
		return false
	case e.key == "Up":
		a.scrollPage(s, -1)
	case e.key == "Down":
		a.scrollPage(s, 1)
	case e.key == "PageUp", e.key == "PageDown":
		a.scrollPage(s, e.pageDirection()*s.pageStep())
	default:
		return false
	}
	a.paint = true
	return true
}

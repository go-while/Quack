package main

import (
	"bytes"
	"math"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const (
	hoverPadX      = 12
	hoverPadY      = 6
	hoverCopyWidth = 26
	hoverLineLimit = 512
)

func (a *app) hoverList(c *hoverCard) scrollList {
	return scrollList{
		header: c.panel.y + hoverPadY, pos: &c.row, stride: c.step,
		height: c.rows * c.step, count: len(c.lines), motion: &a.wheel,
	}
}

func (c *hoverCard) track() box {
	if len(c.lines) <= c.rows {
		return box{}
	}
	return box{c.panel.x + c.panel.w - scrollW, c.panel.y + hoverPadY - scrollArrowOutset, scrollW, c.rows*c.step + 2*scrollArrowOutset}
}

func (c *hoverCard) copyButton() box {
	// The scrollbar replaces the normal right inset.
	right := c.panel.x + c.panel.w - max(5, c.track().w)
	return box{right - hoverCopyWidth, c.panel.y + hoverPadY, hoverCopyWidth, c.step}
}

// A Git field occupies [first, end) display rows after wrapping. Its
// first row is the stable button ID, plus one to reserve zero for no hit.
type hoverCopyField struct {
	value      string
	first, end int
	buttonX    int // optional inline position, otherwise use the right edge
}

func (c *hoverCard) copyRow(i int) int {
	if f := c.lines[i].field; f != nil && f.value != "" {
		return f.first + 1
	}
	return i + 1
}

func (c *hoverCard) hoveredCopyButton(s scrollList, x, y int) (box, int) {
	if c.commitID == "" || !c.panel.has(x, y) || c.track().has(x, y) || y < max(s.top(), s.origin()) || y >= s.top()+s.height {
		return box{}, 0
	}
	i := s.index(y)
	if i >= s.count {
		return box{}, 0
	}
	b := c.copyButton()
	f := c.lines[i].field
	if f != nil && f.buttonX != 0 {
		b.x = f.buttonX
		b.y = s.origin() + i*c.step
		if x >= b.x+b.w && (c.copied != i+1 || c.copiedUntil.IsZero()) {
			return box{}, 0
		}
		if f.value != "" {
			return b, i + 1
		}
	}
	if f != nil && f.value != "" {
		// Center over the visible part so even a message taller than the
		// viewport has one reachable button. Stay within the field at edges.
		top, bottom := s.origin()+f.first*c.step, s.origin()+f.end*c.step
		mid := (max(top, s.top()) + min(bottom, s.top()+s.height)) / 2
		b.y = clamp(mid-b.h/2, top, bottom-b.h)
		return b, f.first + 1
	}
	// A selection on a row without a copy action still gets feedback.
	if c.copied == i+1 && !c.copiedUntil.IsZero() {
		b.y = s.origin() + i*c.step
		return b, i + 1
	}
	return box{}, 0
}

func (c *hoverCard) copyButtonAt(s scrollList, x, y int) int {
	if c.commitID == "" {
		if c.copyButton().has(x, y) {
			return 1
		}
		return 0
	}
	b, id := c.hoveredCopyButton(s, x, y)
	if id != 0 && b.has(x, y) && c.copyValue(id) != "" {
		return id
	}
	return 0
}

func (c *hoverCard) copyValue(button int) string {
	if c.commitID == "" {
		return c.text
	}
	if f := c.lines[button-1].field; f != nil {
		return f.value
	}
	return ""
}

func (c *hoverCard) codeRight(dpi scale) int {
	right := c.panel.x + c.panel.w
	if c.track().w == 0 {
		return dpi.px(right - 5)
	}
	// Mirror the panel's inner border across the thumb in device pixels.
	center := dpi.px(right - scrollCenterInset)
	return 2*center + dpi.thumbWidth()%2 - dpi.px(right-1)
}

// Measure each display unit once. Painting, dragging across soft wraps and
// clicking links use these same advances even as the typeface changes.
type hoverCell struct {
	end, width int
	sub        int // what rounding left out of its position, in 64ths
	style      lspbridge.HoverStyle
	ellipsis   bool
	branch     uint16 // one-based ref index, zero outside a Git badge
	color      ink
	link       string
}

type hoverLine struct {
	start, indent int
	cells         []hoverCell
	face          *face // optional fixed face for a whole line
	baseline      int   // of that face, zero for the baseline of the card
	avatar        *avatarAuthor
	field         *hoverCopyField
	clockX        int // left edge of the clock before a Git timestamp
	clockAt       int // where the timestamp starts in the text
}

// Most hovers reuse the sidebar faces. Only a separate editor zoom needs
// another proportional font, shared by the regular and slanted glyphs.
type hoverFonts struct{ body, italic face }

func (p *painter) releaseHoverFonts() {
	if p.hoverFonts != nil {
		p.hoverFonts.body.Close()
		p.hoverFonts = nil
	}
}

func (a *app) hoverFace(style lspbridge.HoverStyle) *face {
	if style&(lspbridge.InlineCode|lspbridge.CodeBlock) != 0 {
		return &a.code
	}
	body, italic := &a.files, &a.italic
	if h := a.hoverFonts; h != nil {
		body, italic = &h.body, &h.italic
	}
	if style&lspbridge.Emphasis != 0 {
		return italic
	}
	return body
}

func (a *app) measureHover(c *hoverCard) []hoverLine {
	var lines []hoverLine
	remaining := hoverLineLimit * 128
	runs := c.runs
	var run lspbridge.HoverRun
	var lexer syntax
	source := []byte(c.text)
	for start := 0; start < len(source) && len(lines) < hoverLineLimit && remaining > 0; {
		end := bytes.IndexByte(source[start:], '\n')
		if end < 0 {
			end = len(source)
		} else {
			end += start
		}
		var cells []hoverCell
		var tokenEnd, pen int
		color := a.fg
		for at := start; at < end; {
			if at >= run.End {
				// Empty lines can skip an entire run, e.g. a blank code block.
				for len(runs) > 0 && runs[0].End <= at {
					runs = runs[1:]
				}
				run = lspbridge.HoverRun{End: len(source)}
				if len(runs) > 0 {
					if runs[0].Start > at {
						run.End = runs[0].Start
					} else {
						run, runs = runs[0], runs[1:]
						lexer = syntax{kind: fenceKind([]byte(run.Language))}
					}
				}
			}
			if at >= tokenEnd {
				tokenEnd, color = min(run.End, end), a.fg
				switch {
				case run.Style&lspbridge.CodeBlock != 0:
					n, tint := lexer.next(a.palette, source[at:tokenEnd], at == start)
					tokenEnd, color = at+n, tint
				case run.URL != "" || run.Style&lspbridge.Heading != 0:
					color = a.blue
				case run.Style&lspbridge.InlineCode != 0:
					color = a.teal
				case run.Style&lspbridge.Emphasis != 0:
					color = a.purple
				case run.Style&(lspbridge.Quote|lspbridge.Strike) != 0:
					color = a.dim
				}
			}
			n, exact := a.labelUnit(a.hoverFace(run.Style), c.text[at:end])
			at += n
			// Whole cells that add up to the exact width of the line.
			x := (pen + 32) / 64
			w, sub := (pen+exact+32)/64-x, pen-x*64
			pen += exact
			cells = append(cells, hoverCell{end: at, width: w, sub: sub, style: run.Style, color: color, link: run.URL})
			// A single generated signature can be many megabytes long.
			remaining--
			if remaining == 0 {
				break
			}
		}
		lines = append(lines, hoverLine{start: start, cells: cells})
		start = end + 1
	}
	return lines
}

// Only the first line shares space with the copy icon. In a scrollable
// hover any line can move to the top, so keep its right edge clear.
func (c *hoverCard) wrap(lines []hoverLine, maxW, continuation int, scroll bool) int {
	c.lines = c.lines[:0]
	width := 0
	for _, line := range lines {
		start, cells := line.start, line.cells
		indent := line.indent
		for {
			if len(c.lines) == hoverLineLimit {
				return width
			}
			margin := 2 * hoverPadX
			if len(c.lines) == 0 || scroll {
				margin += hoverCopyWidth
			}
			n, w, cut, cutWidth := 0, indent, 0, 0
			for i, cell := range cells {
				if i > 0 && w+cell.width > maxW-margin {
					if cut > 0 {
						n, w = cut, cutWidth
					}
					break
				}
				n, w = i+1, w+cell.width
				ch := c.text[cell.end-1]
				if ch == ' ' || cell.style&lspbridge.CodeBlock != 0 && (ch == ',' || ch == '(' || ch == '.') {
					cut, cutWidth = n, w
				}
			}
			width = max(width, w+margin)
			line.start, line.indent, line.cells = start, indent, cells[:n:n]
			c.lines = append(c.lines, line)
			if n == len(cells) {
				break
			}
			if cells[0].style&lspbridge.CodeBlock != 0 {
				indent = continuation
			}
			start, cells = cells[n-1].end, cells[n:]
		}
	}
	return min(width, maxW)
}

func (a *app) hoverMetrics(c *hoverCard) {
	line, baseline := a.fileLine, a.fileBaseline
	if a.Font != a.prefs.InterfaceSize {
		if a.hoverFonts == nil {
			body := newFace(a.systemFonts.sans, a.codePx)
			a.hoverFonts = &hoverFonts{body, face{body.Face, make(map[rune]glyph)}}
		}
		line, baseline = a.lineMetrics(&a.hoverFonts.body)
	}
	c.step = max(line, int(math.Ceil(a.Font))+6)
	c.baseline = c.step/2 + baseline
}

func (a *app) layoutHover(c *hoverCard, anchor box) {
	left, right := a.Width+6, a.codeRight()-6
	above, below := anchor.y-a.barHeight()-5, a.editorBottom()-anchor.y-anchor.h-5
	a.hoverMetrics(c)
	capacity := clamp((max(above, below)-2*hoverPadY)/c.step, 1, 12)
	lines := a.measureHover(c)
	width := c.wrap(lines, right-left, 2*a.cw, false)
	if len(c.lines) > capacity {
		width = c.wrap(lines, right-left-scrollW, 2*a.cw, true) + scrollW
	}
	c.rows = min(len(c.lines), capacity)
	height := 2*hoverPadY + c.rows*c.step
	y := anchor.y + anchor.h
	if height > below {
		y = anchor.y - height
	}
	x := clamp(anchor.x-hoverPadX, left, right-width)
	c.panel = box{x, max(a.barHeight(), y), width, height}
}

func (a *app) drawHoverLines(c *hoverCard) {
	b, step := c.panel, c.step
	s := a.hoverList(c)
	track := c.track()
	b.w -= track.w
	a.clip = box{b.x, s.top(), c.panel.w, s.height}
	codeLeft, codeRight := a.px(b.x+5), c.codeRight(a.scale)
	parent := a.shiftY
	scroll := s.shift(a.scale)
	a.shiftY = scrollShift{parent.logical + scroll.logical, parent.physical + scroll.physical}
	origin := s.origin()
	if button, id := c.hoveredCopyButton(s, a.mx, a.my); id != 0 {
		a.drawHoverCopy(c, button, id)
	}
	for i := s.index(s.top() - 1); i < s.count; i++ {
		y := origin + i*step
		if y > s.top()+s.height {
			break
		}
		line := c.lines[i]
		x := b.x + hoverPadX + line.indent
		if who := line.avatar; who != nil {
			a.drawAvatar(b.x+hoverPadX, y+step/2, step, who.name, who.email, c.commitID)
		}
		if len(line.cells) == 0 {
			continue
		}
		style := line.cells[0].style
		switch {
		case style&lspbridge.Rule != 0:
			a.divider(b.x+14, y+step/2, b.w-28)
			continue
		case style&lspbridge.CodeBlock != 0:
			if c.rows > 1 {
				top := a.drawY(y)
				a.emit(codeLeft, top, codeRight-codeLeft, a.drawY(y+step)-top, -1, 0, a.top)
			}
		case style&lspbridge.Quote != 0:
			a.fill(b.x+5, y, 2, step, a.muted)
		}
		var diagnostic ink
		for _, issue := range c.diagnostics {
			if line.start < issue.end {
				diagnostic = a.diagnosticColor(issue.severity)
				break
			}
		}
		at, baseline := line.start, y+c.baseline
		if line.baseline != 0 {
			baseline = y + line.baseline
		}
		textX := x // where the pen started, on a whole pixel
		for j, cell := range line.cells {
			left, right := line.badgeInsets(j)
			if left != 0 {
				a.drawHintBadge(line.cells[j:], x, y+step/2)
			}
			if x += left; left != 0 {
				textX = x
			}
			color := cell.color
			if diagnostic != 0 {
				color = diagnostic
			}
			if at < c.selection.hi() && cell.end > c.selection.lo() {
				a.fill(x, y, cell.width, step, a.selection)
			} else if cell.style&lspbridge.InlineCode != 0 {
				a.fill(x, y+2, cell.width, step-4, a.teal.opacity(22))
			}
			f := line.face
			if f == nil {
				f = a.hoverFace(cell.style)
			}
			s := c.text[at:cell.end]
			if cell.ellipsis {
				s = "…"
			}
			pen := (x-textX)*64 + cell.sub
			a.labelFrom(f, textX, pen, a.drawY(baseline), s, color)
			if cell.style&lspbridge.Strong != 0 {
				a.labelFrom(f, textX+1, pen, a.drawY(baseline), s, color.opacity(145))
			}
			if cell.link != "" {
				a.fill(x, baseline+2, cell.width, 1, a.blue)
			}
			if cell.style&lspbridge.Strike != 0 {
				a.fill(x, y+step/2, cell.width, 1, color)
			}
			at, x = cell.end, x+cell.width+right
			if right != 0 {
				textX = x
			}
		}
		if line.clockX != 0 {
			a.clock(line.clockX+7, y+step/2, c.copied == clockRow && !c.copiedUntil.IsZero())
		}
	}
	a.shiftY = parent
	a.full()
	if track.w > 0 {
		// Snap the visible arrow tips to the same pixels as the code background.
		tip := (a.scrollArrowSize() + a.thumbWidth()%2) / 2
		active := a.drag == "hoverScroll" || track.has(a.mx, a.my)
		a.drawScrollbarAt(s.withTrack(track), track.x+track.w, active, a.drawY(s.top())+tip, a.drawY(s.top()+s.height)-tip)
	}
}

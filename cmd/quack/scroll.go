package main

import (
	"math"
	"time"
)

// Keep the fractional row / column in the session so zoom and DPI changes
// preserve the visible text. Input, clipping and hit testing use logical pixels.
type position float64

func (p position) pixels(stride int) int { return int(math.Round(float64(p) * float64(stride))) }

// On composited X11 displays a successful swap interval request can still
// leave swaps unthrottled. Keep accepting wheel input between display frames.
type scrollClock struct {
	interval time.Duration
	next     time.Time
}

func (c *scrollClock) ready(now time.Time, scrolling bool) bool {
	if !scrolling || c.interval == 0 {
		c.next = time.Time{}
		return true
	}
	if now.Before(c.next) {
		return false
	}
	// Advance from the deadline so millisecond timer rounding doesn't
	// accumulate. After a stall, resume without a burst of catch-up swaps.
	if now.Sub(c.next) >= c.interval {
		c.next = now
	}
	c.next = c.next.Add(c.interval)
	return true
}

func (c *scrollClock) timeout(ms int, now time.Time) int {
	if c.next.IsZero() {
		return ms
	}
	return max(0, int((c.next.Sub(now)+time.Millisecond-1)/time.Millisecond))
}

const (
	codePad      = 6
	treePad      = 5
	wheelPixels  = 64
	axisDebounce = 120 * time.Millisecond
)

// Direct Manipulation reports how far the content moved in physical pixels.
// The wheel path expects positive right/up, in units of wheelPixels. Keep
// fractions all the way to scrollShift so a 1px pan at 200% stays 1px.
func (e *event) panPixels(dpi scale) {
	unit := float64(dpi) * wheelPixels
	e.dx, e.dy = -e.dx/unit, e.dy/unit
}

// Wheel deltas can be fractions of a notch. At zero, map one notch
// to one row, but keep native pixel gestures at their original resolution.
func (p preferences) wheelDistance(e event, line int) float64 {
	if p.ScrollSpeed > 0 {
		return wheelPixels * p.ScrollSpeed
	}
	if e.continuous {
		return wheelPixels
	}
	return float64(line)
}

// Track cadence separately from the animation. A step can arrive after
// the previous animation has settled, or several can queue in one frame.
type wheelCadence struct {
	pos                  *position
	last                 uint32
	positive, horizontal bool
	discrete             bool
	gain                 float64
}

// Use SDL arrival times (unsigned subtraction also handles tick rollover).
// A high-resolution stream can occasionally contain an exact whole notch.
func (c *wheelCadence) sample(pos *position, e event, delta float64, now time.Time, p preferences) {
	at := e.wheelTime
	if at == 0 {
		at = uint32(now.UnixMilli())
	}
	gap := at - c.last
	horizontal := e.shift || math.Abs(e.dx) > math.Abs(e.dy)
	discrete := !e.continuous && math.Trunc(e.dx) == e.dx && math.Trunc(e.dy) == e.dy
	if c.pos == pos && !c.discrete && gap < uint32(axisDebounce/time.Millisecond) {
		discrete = false
	}
	if c.pos != pos || c.positive != (delta > 0) || c.horizontal != horizontal || !c.discrete {
		gap = 300
	}
	*c = wheelCadence{pos: pos, last: at, positive: delta > 0, horizontal: horizontal, discrete: discrete, gain: 1}
	if discrete && p.ScrollSpeed > 0 && p.AdaptivePower > 0 {
		// Start gently after a pause or reversal. 30 ms between steps is 1x.
		rate := 30 / float64(max(1, min(300, gap)))
		c.gain = max(0.10, min(3, math.Pow(rate, p.AdaptivePower)))
	}
}

type scrollList struct {
	pos                        *position
	stride, pad, height, count int
	header                     int // top of the list in window coordinates
	inset                      int // fixed heading above the scrolling rows
	motion                     *wheelMotion
	tall, extra                int // one row with this much added height
	scrollPastEnd              bool
	minimap                    bool
}

func (a *app) plainEditorList() scrollList {
	topBar := a.barHeight()
	d := a.doc()
	s := scrollList{
		header: topBar, pos: &d.row, stride: a.lh, pad: codePad, height: a.editorBottom() - topBar - a.findBarHeight(),
		count: d.root.lines(), motion: &a.wheel, scrollPastEnd: a.prefs.ScrollPastEnd,
		minimap: a.mapWidth() > 0,
	}
	if p := a.revision; p != nil && p.old != nil {
		s.inset = revisionBar
		s.height -= s.inset
		s.pos = &p.row
		s.count = p.rowCount()
		return s
	}
	if a.workBar() {
		s.inset = revisionBar
		s.height -= s.inset
	}
	if d.binary() {
		grid := a.hexGrid()
		if d.hexCols != grid.cols {
			// Keep the same bytes in view when the pane changes width.
			a.stopScroll()
			d.row *= position(d.hexCols) / position(grid.cols)
			d.hexCols = grid.cols
		}
		s.inset = a.hexHeaderHeight()
		s.height -= s.inset
		s.count = (d.root.len()-1)/grid.cols + 1
		return s
	}
	if h := a.changes.open; h != nil {
		s.pos = &a.changes.row
		s.count += h.removed + 1
	}
	return s
}
func (a *app) plainEditorColumns() scrollList {
	return a.documentColumns(a.doc(), a.codeRight()-a.codeX())
}

// A unified comparison scrolls sideways as a whole. Drawing and hit
// testing must agree on its position for removed lines too.
func (p *revisionPreview) oneColumn() bool {
	return p != nil && p.old != nil && p.split && p.stacked
}

func (a *app) columnPos(d *document) *position {
	if p := a.revision; p.oneColumn() {
		return &p.draft.col
	}
	return &d.col
}

func (a *app) documentColumns(d *document, space int) scrollList {
	width := d.root.widestLine(d.indent.size())
	if p := a.revision; p != nil && p.open != nil {
		width = max(width, p.draft.root.widestLine(p.draft.indent.size()))
	}
	if h := a.changes.open; h != nil && h.removed > 0 {
		width = max(width, a.changes.before.widestLine(d.indent.size()))
	}
	if p := a.revision; p.oneColumn() {
		width = max(p.old.root.widestLine(p.old.indent.size()), p.draft.root.widestLine(p.draft.indent.size()))
		d = p.draft
	}
	width += 3
	if a.prefs.LineBlame {
		width = max(width, a.inlineBlameColumns(d, space))
	}
	return scrollList{pos: a.columnPos(d), stride: a.cw, height: space, count: width, motion: &a.horizontal}
}

// File navigation uses one ordered slice. Each Git tree scrolls just its
// own rows, with the collapsible header at entries[first-1] pinned above.
type sidebarPane struct {
	scrollList
	first int
}

const gitHeaderHeight = 22

func (a *app) sidebarStride() int {
	size := int(math.Ceil(a.prefs.InterfaceSize))
	return max(20, size+size/4+7, a.fieldLine()+4)
}

func (a *app) sidebarPanes() (sidebarPane, sidebarPane) {
	row := a.searchRow()
	topBar := row.y + row.h + a.changesHeader() + a.searchFilters().h
	entryH := a.sidebarStride()
	s := scrollList{header: topBar, pos: &a.TreeRow, stride: entryH, pad: treePad, height: a.contentBottom() - topBar - a.searchFooterHeight(), count: len(a.entries), motion: &a.sideMotion}
	if view := a.sidebarResults(); view != nil {
		s.pos = &view.resultRow
		s.count = len(view.results)
		s.tall, s.extra = view.resultSelect, a.searchExtra(view)
		if view.searchInfo != "" || a.searchBusy() && a.searchBar.footer {
			s.height -= max(32, entryH)
		}
	} else if v := a.inspection(); v != nil {
		s.height -= a.graphPanelHeight() + a.conflictHeight()
		s = a.inspectorList(v, s)
	} else if h := a.history; h != nil {
		s.height -= a.conflictHeight()
		s = a.commitRows(h, s)
	} else if v := a.gitView; v != nil {
		height := max(0, s.height-a.commitLayout().height)
		s.inset = min(gitHeaderHeight, height/2)
		staged := s
		staged.pos, staged.count = &v.stagedRow, len(a.entries)-v.split-1
		if staged.count == 0 {
			staged.pad = 0
		}
		s.pos, s.count = &v.row, v.split-1
		if s.count == 0 {
			s.pad = 0
		}
		// Keep short lists together. When both overflow, reserve half the
		// available rows for each and let either use the other's spare room.
		room := height - 2*s.inset
		stagedRows := staged.count*entryH + 2*staged.pad
		s.height = min(s.count*entryH+2*s.pad, room-min(room/2, stagedRows))
		staged.header = s.top() + s.height
		staged.height = min(stagedRows, room-s.height)
		return sidebarPane{s, 1}, sidebarPane{staged, v.split + 1}
	} else {
		s.height -= a.graphPanelHeight() + a.conflictHeight()
		if a.naming != nil && a.dialog != "rename" {
			s.count++ // temporary row for the new name
		}
	}
	return sidebarPane{scrollList: s}, sidebarPane{}
}

func (a *app) commitStride() int { return max(22, a.fieldLine()+1) }

func (a *app) commitRows(h *gitHistory, s scrollList) scrollList {
	s.pos, s.count = &h.row, len(h.rows)
	s.stride, s.inset = a.commitStride(), gitHeaderHeight+a.syncHeight()
	s.height -= s.inset
	if a.historyLanes(s) {
		s.height -= a.graphPx(historyTrackHeight)
	}
	return s
}

func (a *app) sidebarList() scrollList {
	p, _ := a.sidebarPanes()
	return p.scrollList
}

func (a *app) sidebarAt(y int) sidebarPane {
	if a.rebaseShown() {
		return a.rebasePane()
	}
	if a.viewShown() {
		return a.viewPane()
	}
	if b := a.conflictsPanel(); b.h > 0 && y >= b.y && y < b.y+b.h {
		return a.conflictPane()
	}
	if g := a.graphPane(); g.pos != nil && y >= g.header {
		return g
	}
	p, staged := a.sidebarPanes()
	if staged.pos != nil && y >= staged.header {
		return staged
	}
	return p
}

func (p sidebarPane) scrollMode() string {
	switch p.first {
	case graphRows:
		return "graphScroll"
	case conflictRows:
		return "conflictScroll"
	case rebaseRows:
		return "rebaseScroll"
	case viewRows:
		return "viewScroll"
	}
	if p.first > 1 {
		return "stagedScroll"
	}
	return "sideScroll"
}

func (a *app) revealTreeRow(i int) {
	p, staged := a.sidebarPanes()
	if staged.pos != nil && i >= staged.first {
		p = staged
	}
	a.revealRow(p.scrollList, i-p.first, 1)
}
func (s scrollList) limit() int {
	// Scroll the last row to the top without adding virtual lines to the document.
	if s.scrollPastEnd && s.count > 1 {
		return s.pad + (s.count-1)*s.stride
	}
	return max(0, s.count*s.stride+s.extra+2*s.pad-s.height)
}
func (s scrollList) offset() int       { return s.pos.pixels(s.stride) }
func (s scrollList) visualOffset() int { return s.motion.pixels(s.pos, s.stride) }
func (s scrollList) top() int          { return max(bar, s.header) + s.inset }
func (s scrollList) origin() int       { return s.top() + s.pad - s.visualOffset() }
func (s scrollList) moveTo(px int)     { *s.pos = position(clamp(px, 0, s.limit())) / position(s.stride) }
func (s scrollList) pageRows() int     { return max(1, (s.height-s.pad)/s.stride) }
func (s scrollList) pageStep() int     { return max(1, s.pageRows()-1) }

func (s scrollList) index(y int) int {
	y = max(0, y-s.origin())
	if s.extra > 0 && y >= (s.tall+1)*s.stride {
		y = max(s.tall*s.stride, y-s.extra)
	}
	return y / s.stride
}

// The distance from the first row to this one.
func (s scrollList) rowTop(i int) int {
	top := i * s.stride
	if i > s.tall {
		top += s.extra
	}
	return top
}

func (s scrollList) rowHeight(i int) int { return s.rowTop(i+1) - s.rowTop(i) }

// Input can arrive faster than the animation advances. Use the pending
// destination for page repeats and the rendered offset for hit testing.
func (s scrollList) destination() float64 {
	if m := s.motion; m.pos == s.pos && m.stride == s.stride {
		return m.target
	}
	return float64(*s.pos) * float64(s.stride)
}

// Clamp a list index to the fully visible rows at the scroll destination.
func (s scrollList) visibleRow(row int) int {
	top := int(math.Round(s.destination())) - s.pad
	first := (top + s.stride - 1) / s.stride
	last := (top+s.height)/s.stride - 1
	return clamp(row, first, max(first, last))
}

func (a *app) scrollPage(s scrollList, rows int) {
	a.scrollTo(s, s.destination()+float64(rows*s.stride))
}

func (s scrollList) bound() {
	limit := s.limit()
	*s.pos = max(0, min(*s.pos, position(limit)/position(s.stride)))
	// A resize or a refreshed result list can move the edge mid-gesture.
	if m := s.motion; m.pos == s.pos && m.limit != float64(limit) {
		m.limit = float64(limit)
		m.target = min(m.target, m.limit)
		if m.pull > 0 {
			m.pull = 0
		}
	}
}

// Test against the destination, not an intermediate animation frame.
// Retarget only when the item would be clipped at that destination.
func (a *app) revealRow(s scrollList, index, margin int) {
	start := s.rowTop(index) + s.pad
	a.revealRange(s, start, start+s.rowHeight(index), margin*s.stride+s.pad)
}

func (a *app) revealRange(s scrollList, start, end, margin int) {
	offset := int(math.Round(s.destination()))
	space := min(margin, max(0, s.height-(end-start)))
	if start < offset {
		a.scrollTo(s, float64(start-space))
	} else if end > offset+s.height {
		a.scrollTo(s, float64(end+space-s.height))
	}
}

const (
	scrollArrowH      = 11
	scrollArrowOutset = 3
	scrollCenterInset = scrollW/2 + 1
	minThumbH         = 20
)

// Extend the track to align the arrow tips with the rows without changing
// the visible page or the scroll distance.
func (s scrollList) withTrack(track box) scrollList {
	if track.w > 0 {
		s.pad += s.header - track.y
		s.header, s.height = track.y, track.h
	}
	return s
}

func (s scrollList) arrowHeight() int {
	if s.minimap || s.height <= 2*scrollArrowH+minThumbH {
		return 0
	}
	return scrollArrowH
}

func (s scrollList) thumb() (int, int) {
	return s.thumbAt(s.offset())
}

func (s scrollList) thumbAt(offset int) (int, int) {
	limit := s.limit()
	if limit == 0 || s.height <= 0 {
		return s.top(), 0
	}
	arrow := s.arrowHeight()
	track := s.height - 2*arrow
	h := min(track, max(minThumbH, track*s.height/(s.height+limit)))
	return s.top() + arrow + (track-h)*min(limit, offset)/limit, h
}

func (s scale) thumbWidth() int { return int(math.Ceil(5 * float64(s))) }

func (p *painter) drawScrollbar(s scrollList, right int, active bool) {
	inset := s.arrowHeight() / 2
	p.drawScrollbarAt(s, right, active, p.drawY(s.top()+inset), p.drawY(s.top()+s.height-inset))
}

func (p *painter) drawScrollbarAt(s scrollList, right int, active bool, upPx, downPx int) {
	y, h := s.thumb()
	if h == 0 {
		return
	}
	color := p.pane.mix(p.fg, 86)
	if active {
		color = p.muted
	}
	// Snap the diameter once so both panes get identical semicircular
	// ends, even at fractional DPI or when the sidebar is resized.
	if p.scrollCap.w == 0 {
		p.scrollCap = p.cacheMask(diskMaskSize(p.thumbWidth(), false))
	}
	d := p.scrollCap
	x := p.px(right - scrollCenterInset)
	left, top, bottom := x-d.w/2, p.drawY(y), p.drawY(y+h)
	r := min(d.w/2, (bottom-top)/2)
	p.emit(left, top, d.w, r, d.x, d.y, color)
	p.emit(left, top+r, d.w, bottom-top-2*r, -1, 0, color)
	p.emit(left, bottom-r, d.w, r, d.x, d.y+d.h-r, color)
	if s.arrowHeight() > 0 {
		p.iconAt(iconScrollUp, x, upPx, color)
		p.iconAt(iconScrollDown, x, downPx, color)
	}
}

func (a *app) startDrag(s scrollList, y int, mode string) {
	shown, offset, _ := a.displayedTrack(s, s.offset())
	start, h := shown.thumbAt(offset)
	if h == 0 || y < s.top() || y >= s.top()+s.height {
		return
	}
	arrow := s.arrowHeight()
	if y < s.top()+arrow || y >= s.top()+s.height-arrow {
		a.startArrow(s, mode, y < s.top()+arrow, time.Now())
		return
	}
	a.arrow = arrowMotion{}
	a.drag = mode
	a.grab = y - start
	if a.grab < 0 || a.grab >= h {
		a.grab = h / 2
		a.dragList(s, y)
	}
}

func (a *app) scrollTarget(mode string) scrollList {
	switch mode {
	case "scroll", "minimap":
		if a.doc() != nil {
			return a.editorList()
		}
	case "overviewScroll":
		if a.overview() != nil {
			return a.overviewList()
		}
	case "reviewScroll":
		if a.compactReview() {
			return a.reviewList()
		}
	case "problemScroll":
		return a.problemsList()
	case "sideScroll":
		return a.sidebarList()
	case "graphScroll":
		return a.graphPane().scrollList
	case "conflictScroll":
		return a.conflictPane().scrollList
	case "rebaseScroll":
		if a.rebaseShown() {
			return a.rebasePane().scrollList
		}
	case "viewScroll":
		if a.viewShown() {
			return a.viewPane().scrollList
		}
	case "mergeScroll", "mergeTopScroll":
		if c := a.merging(); c != nil {
			v, f := a.mergeView(c)
			return a.mergeList(c, v, f, mode == "mergeScroll")
		}
	case "stagedScroll":
		_, staged := a.sidebarPanes()
		return staged.scrollList
	case "commands":
		if a.picker != nil {
			return a.commandLayout().scrollbar()
		}
	case "hoverScroll":
		if c := a.selectableCard(); c != nil {
			return a.hoverList(c).withTrack(c.track())
		}
	case "settings":
		if a.settings != nil && !a.settings.open {
			return a.pageScroll()
		}
	case "fonts":
		if a.settings != nil && a.settings.open {
			return a.fontList()
		}
	case "recent":
		if a.welcome != nil {
			return a.welcomeLayout().recent
		}
	}
	return scrollList{}
}

func (a *app) dragList(s scrollList, y int) {
	shown, offset, live := a.displayedTrack(s, int(math.Round(s.destination())))
	start, h := shown.thumbAt(offset)
	// A single thumb pixel can represent thousands of lines. Moving
	// sideways must preserve the exact destination, even mid-animation.
	if h == 0 || y-a.grab == start {
		return
	}
	arrow := s.arrowHeight()
	track := max(1, s.height-2*arrow-h)
	at := clamp(y-s.top()-arrow-a.grab, 0, track)
	px := (at*shown.limit() + track - 1) / track
	if live != nil {
		if at == track {
			px = s.limit()
		} else {
			px = (wrapIndex{rows: a.minimap.rows}).mapOffset(px, s.stride, *live)
		}
	}
	a.scrollTo(s, float64(px))
}

// The session holds a bounded row/column. Only rendering and pointer hit
// testing see the temporary displacement past the edge. All distances in
// the animation are logical pixels, independent of the font or display DPI.
type wheelMotion struct {
	pos           *position
	stride        int
	target, limit float64
	pull, stretch float64
	velocity      float64
	stepped       bool
	input, last   time.Time
}

func (m *wheelMotion) distance(pos *position, stride int) float64 {
	offset := float64(*pos) * float64(stride)
	if m.pos == pos {
		offset += m.stretch
	}
	return offset
}

func (m *wheelMotion) pixels(pos *position, stride int) int {
	return int(math.Round(m.distance(pos, stride)))
}

// Layout and hit testing work in logical pixels. Snap the exact offset
// independently to the display grid, once for the whole scrolling surface.
type scrollShift struct{ logical, physical int }

func (m *wheelMotion) shift(pos *position, stride int, dpi scale) scrollShift {
	offset := m.distance(pos, stride)
	return scrollShift{int(math.Round(offset)), int(math.Round(offset * float64(dpi)))}
}

func (s scrollList) shift(dpi scale) scrollShift {
	return s.motion.shift(s.pos, s.stride, dpi)
}

func (m *wheelMotion) begin(pos *position, stride, limit int, now time.Time) {
	if m.pos != pos || m.stride != stride {
		*m = wheelMotion{pos: pos, stride: stride, target: float64(*pos) * float64(stride), last: now.Add(-time.Second / 60)}
	}
	m.limit = float64(limit)
}

// All absolute destinations use the continuous scroll filter. Repeated
// reveals leave an existing destination and its frame clock intact.
func (a *app) scrollTo(s scrollList, px float64) {
	if a.cadence.pos == s.pos {
		a.stopWheel()
	}
	limit := s.limit()
	target := max(0, min(px, float64(limit)))
	m := s.motion
	if target == s.destination() {
		return
	}
	now := time.Now()
	m.begin(s.pos, s.stride, limit, now)
	m.target = target
	m.stepped = false
	m.velocity, m.pull, m.stretch = 0, 0, 0
	m.input = now
	if a.prefs.instantScroll() {
		m.advance(now, a.prefs)
	}
	a.paint = true
}

func (m *wheelMotion) push(pos *position, stride, limit, extent int, step float64, stepped bool, now time.Time, p preferences) {
	if step == 0 {
		return
	}
	m.begin(pos, stride, limit, now)
	m.stepped = stepped
	if !stepped || step*m.velocity < 0 {
		m.velocity = 0
	}
	prior := 0.0
	if p.OverscrollBounce && m.pull != 0 {
		prior = m.spring(now)
	}
	if prior*step < 0 {
		// Unwind only the visible stretch on reversal. Releasing a long
		// pull must not jump to the edge on the first tiny trackpad delta.
		prior = math.Copysign(min(math.Abs(prior), math.Abs(m.stretch)), prior)
		undo := math.Copysign(min(math.Abs(step), math.Abs(prior)), step)
		prior += undo
		step -= undo
	}
	want := min(m.target, m.limit) + step
	m.target = max(0, min(want, m.limit))

	// Compress excess travel with increasing resistance.
	excess := want - m.target
	span := min(48.0, float64(extent)*0.12)
	if p.OverscrollBounce && excess != 0 && span > 0 {
		remaining := max(0, span-math.Abs(prior))
		m.pull = math.Copysign(span-remaining*math.Exp(-0.22*math.Abs(excess)/span), excess)
	} else if step == 0 {
		m.pull = prior
	} else {
		m.pull = 0
	}
	m.input = now
	if p.instantScroll() {
		m.advance(now, p)
	}
}

// A short pause in wheel events marks the end of the gesture.
// This is the exact displacement of a critically damped spring at rest.
func (m *wheelMotion) spring(now time.Time) float64 {
	t := max(0, now.Sub(m.input).Seconds()-0.024) * 48
	return m.pull * (1 + t) * math.Exp(-t)
}

func (m *wheelMotion) advance(now time.Time, p preferences) {
	if m.pos == nil {
		return
	}
	// Integrate once per rendered frame, independent of the input sample rate.
	dt := max(0, now.Sub(m.last).Seconds())
	m.last = now
	goal := m.target
	if m.pull != 0 {
		if pull := m.spring(now); math.Abs(pull) >= 0.1 {
			goal += pull
		} else {
			m.pull = 0
		}
	}
	scale := float64(m.stride)
	current := float64(*m.pos)*scale + m.stretch
	// Once the spring catches up with the visible stretch, follow it
	// directly. A second low-pass here makes the edge feel sticky.
	returning := m.stretch != 0 && math.Abs(goal-m.target) <= math.Abs(m.stretch) &&
		(m.stretch < 0 && m.target == 0 || m.stretch > 0 && m.target == m.limit)
	switch {
	case p.instantScroll() || returning:
		current = goal
	case m.stepped && m.pull == 0 && m.stretch == 0:
		// Windows may deliver whole wheel notches even for a slow two-finger
		// pan. Ease into each step and keep velocity when the next one arrives.
		// Match the old response at 0.30 and scale its time constant
		// with the same factor used by continuous input.
		rate := 32 * math.Log1p(-p.SmoothFactor) / math.Log(0.7)
		diff := goal - current
		v := max(min(0, rate*diff), min(max(0, rate*diff), m.velocity))
		u := rate*diff - v
		decay := math.Exp(-rate * dt)
		current = goal - (diff+u*dt)*decay
		m.velocity = (v + rate*u*dt) * decay
	default:
		current += (goal - current) * (1 - math.Pow(1-p.SmoothFactor, dt*60))
		m.velocity = 0
	}
	if math.Abs(goal-current) < 0.1 {
		current = goal
	}
	bounded := max(0, min(current, m.limit))
	*m.pos = position(bounded / scale)
	m.stretch = current - bounded
	if m.pull == 0 && current == m.target {
		*m = wheelMotion{}
	}
}

// Keep the lock independent of animation so direct input and a settled
// filter have the same gesture boundaries. A tie favors vertical scrolling.
type scrollGesture struct {
	view       *position
	last       time.Time
	horizontal bool
	pending    float64
}

func (g *scrollGesture) axis(view *position, e event, now time.Time) (horizontal bool, delta float64) {
	dx, dy := e.dx, -e.dy
	if e.shift {
		*g = scrollGesture{}
		if math.Abs(dy) > math.Abs(dx) {
			dx = dy
		}
		return true, dx
	}
	if g.view != view || now.Sub(g.last) >= axisDebounce {
		*g = scrollGesture{view: view, horizontal: math.Abs(dx) > math.Abs(dy)}
	}
	g.last = now
	delta, cross := dy, dx
	if g.horizontal {
		delta, cross = dx, dy
	}
	// Keep near-diagonal jitter on the current axis. A clear single-axis
	// step turns immediately. For mixed or subpixel input, confirm the
	// turn on the next sample and include the first sample's distance.
	switch {
	case math.Abs(cross) <= 1.5*math.Abs(delta):
		g.pending = 0
	case g.pending*cross > 0:
		g.horizontal = !g.horizontal
		delta, g.pending = cross+g.pending, 0
	case math.Abs(delta)*wheelPixels < 1 && math.Abs(cross)*wheelPixels >= 2:
		g.horizontal = !g.horizontal
		delta, g.pending = cross, 0
	default:
		g.pending = cross
	}
	return g.horizontal, delta
}

// A caret can cross both edges at once, and a search can reveal a match
// in the editor and its entry in the sidebar in the same frame.
func (a *app) motions() [4]*wheelMotion {
	return [4]*wheelMotion{&a.wheel, &a.horizontal, &a.sideMotion, &a.fieldMotion}
}

// Keys interrupt wheel inertia, but must not discard a pending reveal.
func (a *app) stopWheel() {
	if a.cadence.pos != nil {
		for _, m := range a.motions() {
			if m.pos == a.cadence.pos {
				*m = wheelMotion{}
			}
		}
	}
	a.cadence.pos = nil // keep the last input visible in Settings
	a.gesture = scrollGesture{}
}

func (a *app) stopScroll() {
	a.stopWheel()
	for _, m := range a.motions() {
		*m = wheelMotion{}
	}
	a.selectionFrame = time.Time{}
}
func (a *app) scrolling() bool {
	return a.movingExcept(nil) || (a.drag == "select" || a.drag == "hoverSelect" || a.drag == messageDrag) && !a.selectionFrame.IsZero()
}

func (a *app) movingExcept(pos *position) bool {
	for _, m := range a.motions() {
		if m.pos != nil && m.pos != pos {
			return true
		}
	}
	return false
}

const selectionScrollCap = 1200 // logical pixels per second

func (s scrollList) selectionSpeed(y int) float64 {
	distance := y - clamp(y, s.top(), s.top()+s.height-1)
	return float64(clamp(12*distance, -selectionScrollCap, selectionScrollCap))
}

func (a *app) animateScroll(now time.Time) {
	a.animateArrow(now)
	wheel := a.wheel.pos != nil || a.horizontal.pos != nil
	for _, m := range a.motions() {
		if m.pos != nil {
			m.advance(now, a.prefs)
			a.paint = true
		}
	}
	last := a.selectionFrame
	a.selectionFrame = time.Time{}
	var s scrollList
	switch {
	case a.drag == "hoverSelect":
		s = a.hoverList(a.selectableCard())
	case a.drag == messageDrag && a.inspection() != nil:
		s = a.sidebarList()
	case a.drag == "select" && a.doc() != nil:
		s = a.editorList()
	default:
		return
	}
	speed := s.selectionSpeed(a.my)
	if speed != 0 {
		// Stop at the last page. If the user already scrolled farther,
		// allow a smooth drag back up without snapping the viewport.
		s.scrollPastEnd = false
		limit := max(*s.pos, position(s.limit())/position(s.stride))
		// Keep fractional pixels across frames. Let an active wheel gesture
		// finish before taking over its position, even on its last frame.
		if !wheel && !last.IsZero() {
			dt := min(0.05, max(0.0, now.Sub(last).Seconds()))
			step := position(speed * dt / float64(s.stride))
			*s.pos = max(0, min(limit, *s.pos+step))
			a.paint = true
		}
		if speed < 0 && *s.pos > 0 || speed > 0 && *s.pos < limit {
			a.selectionFrame = now
		}
	}
	if wheel || !last.IsZero() {
		if a.drag == "hoverSelect" {
			a.hoverPointer(a.selectableCard())
		} else if a.drag == messageDrag {
			a.extendMessage()
		} else {
			a.extendSelection(s)
		}
	}
}

func (a *app) scroll(e event) {
	a.scrollAt(e, time.Now())
}

func (a *app) scrollAt(e event, now time.Time) {
	a.wrapWork = nil
	if e.dx == 0 && e.dy == 0 {
		return
	}
	var s scrollList
	var d *document
	card, merge := a.activeHoverCard(), a.merging()
	switch {
	case card != nil:
		s = a.hoverList(card)
	case a.picker != nil:
		s = a.commandLayout().scroll
	case a.settings != nil:
		s = a.pageScroll()
		if a.settings.open {
			s = a.fontList()
		}
	case a.drag != "select" && e.x < a.Width:
		s = a.sidebarAt(e.y).scrollList
		if s.height <= 0 {
			return
		}
		a.searchBar.hold = false
	case a.drag != "select" && e.y < a.barHeight() && a.tabRow.view.w > 0:
		s = a.tabList()
		if !a.tabRow.view.has(e.x, e.y) || s.limit() == 0 {
			return
		}
		a.tabRow.follow = false
	case a.drag != "select" && a.problemsPanel().has(e.x, e.y):
		s = a.problemsList()
	case a.page() != nil:
		s = a.hoverList(&a.page().card)
	case merge != nil:
		v, f := a.mergeView(merge)
		merge.versionsLead = e.y < f.bar.y
		s = a.mergeList(merge, v, f, !merge.versionsLead)
	case a.compactReview():
		s = a.reviewList()
	case a.overview() != nil:
		s = a.overviewList()
	default:
		d = a.doc()
		if d == nil {
			return
		}
		s = a.editorList()
	}
	horizontal, delta := false, -e.dy
	commits := a.commits()
	graph := commits != nil && s.pos == &commits.row && a.historyScroll().limit() > 0
	columns := merge != nil && (s.pos == &merge.at || s.pos == &merge.above)
	if graph || columns || d != nil && !d.binary() || a.compactReview() && s.pos == &a.review.row {
		horizontal, delta = a.gesture.axis(s.pos, e, now)
	} else if s.pos == &a.tabRow.offset {
		// Both wheel axes move the same strip. Count a diagonal sample once.
		a.gesture = scrollGesture{}
		if math.Abs(e.dx) > math.Abs(delta) {
			delta = e.dx
		}
	} else {
		// Vertical lists can't use a horizontal lock. Ignore sideways
		// noise without letting it suppress the next vertical sample.
		a.gesture = scrollGesture{}
		if math.Abs(e.dx) > math.Abs(e.dy) {
			return
		}
	}
	if delta == 0 {
		return
	}
	if horizontal {
		if graph {
			s = a.historyScroll()
		} else if columns {
			v, f := a.mergeView(merge)
			if v.key.wrap {
				return
			}
			s = a.mergeColumns(merge, v, f)
		} else if a.handlers == &wrappedEditor || a.compactReview() && a.wrapEnabled(a.wrapPath()) {
			return
		} else if a.compactReview() {
			s = a.reviewColumns()
		} else {
			s = a.editorColumns()
			if p := a.revision; p != nil && p.split {
				d = p.old
				side := a.revisionSide(e.x, e.y)
				if side {
					d = p.draft
				}
				edge, right := a.revisionPane(side)
				s = a.documentColumns(d, right-edge-a.documentGutter(d))
			}
		}
	}
	limit := s.limit()
	if horizontal && d != nil && d.src != nil && d.src.ready != nil {
		// A restored position may be beyond the widest line indexed so far.
		limit = max(limit, s.offset())
	}
	a.cadence.sample(s.pos, e, delta, now, a.prefs)
	if a.settings != nil {
		a.paint = true
	}
	// An outward nudge at a hard edge shouldn't capture the next swipe.
	if !a.prefs.OverscrollBounce && (delta < 0 && *s.pos == 0 || delta > 0 && s.offset() >= limit) {
		a.gesture = scrollGesture{}
		if s.motion.pos != s.pos {
			return
		}
	}
	// Wheel gestures still follow one axis, even during a diagonal reveal.
	for _, m := range a.motions() {
		if m != s.motion && m != &a.fieldMotion && m.pos != nil {
			*m = wheelMotion{}
		}
	}
	line := s.stride
	if horizontal || line == 1 {
		line = a.lh
	}
	step := delta * a.prefs.wheelDistance(e, line) * a.cadence.gain
	if a.cadence.discrete && a.prefs.ScrollSpeed > 0 && a.prefs.AdaptivePower > 0 {
		// A small reversal should stop a fast swipe immediately, even when
		// there is still a long way to go to its previous target.
		m := s.motion
		if m.pos == s.pos && m.pull == 0 && m.stretch == 0 {
			current := float64(*s.pos) * float64(s.stride)
			if (m.target-current)*step < 0 {
				m.target = current
				m.velocity = 0
			}
		}
	}
	stepped := a.cadence.discrete && a.win != nil && a.win.touchpadSource != ""
	s.motion.push(s.pos, s.stride, limit, s.height, step, stepped, now, a.prefs)
	// With the filter disabled push can settle without another animation tick.
	if a.drag == "select" && a.prefs.instantScroll() {
		a.extendSelection(a.editorList())
	}
	a.paint = true
}

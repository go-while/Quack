package main

import (
	"image"
	"math"
	"time"
)

const (
	tabTop     = 5
	tabMin     = 112
	tabIcon    = 19 // left of the file icon, 7 before its center
	tabOverlap = 19
	tabFade    = 30
	tabLabel   = 44 // left inset with a file icon
	tabEnd     = 40 // close button and right slant
	tabBadge   = 20 // Git status letter before the close button
)

type tabArea struct {
	box
	idx int // live tab index, or the complemented slot index while closing
}

func (t tabArea) closeBox() box {
	if t.w < tabLabel+tabEnd {
		return box{}
	}
	return box{t.x + t.w - 35, t.y + t.h/2 - 11, 22, 22}
}

type tabTitle struct {
	// The look last painted. A closing tab keeps it while it shrinks, since
	// falling back to the dim colors reads as a fade.
	selected, hover bool

	owner        *tab
	path, label  string
	name         string // the full label, before fitting
	width, inset int
	x, w         int
	shift        float64 // animated displacement from the normal slot
	kind         gitKind
}

func (a *app) measureTab(title *tabTitle, t *tab, space int) {
	path := t.Name
	name := t.title()
	if title.path != path {
		*title = tabTitle{owner: t, path: path, name: name, width: a.width(&a.files, name)}
	} else if title.name != name {
		// Typing renames an unnamed tab. Keep its place in any animation.
		title.name, title.width, title.w = name, a.width(&a.files, name), 0
	}
	kind := a.git.mark(path).kind
	end := tabEnd
	if kind.badge() != "" {
		end += tabBadge
	}
	limit := max(220, int(a.prefs.InterfaceSize*14))
	if t.diff.whole() {
		limit = max(limit, title.width+tabLabel+end) // always short, and ends in what tells it apart
	}
	w := min(space, clamp(title.width+tabLabel+end, tabMin, limit))
	if title.w == w && title.kind == kind {
		return
	}
	title.w, title.inset, title.kind = w, tabLabel, kind
	// On narrow windows, give the filename priority over the icon.
	if w < tabLabel+end+min(title.width, int(3*a.prefs.InterfaceSize)) {
		title.inset = 16
	}
	title.label = name
	if available := w - title.inset - end; title.width > available {
		at := ellipsisMiddle
		if t.Untitled && t.diff == nil {
			at = ellipsisEnd // a line of text, not a file name
		}
		title.label = a.fitLabel(&a.files, name, available, at)
	}
}

type tabStrip struct {
	view        box
	gitDigest   [32]byte
	extent      int
	offset      position
	follow      bool // Reveal the selection until the user scrolls away.
	titles      []tabTitle
	drag        *tabDrag
	landing     *tabLanding
	transition  *tabTransition
	swapPreview bool
	guest       closingGuest
	overview    string // the last title of the commit's own tab
	last        time.Time
}

func (a *app) tabList() scrollList {
	r := &a.tabRow
	return scrollList{pos: &r.offset, stride: 1, height: r.view.w, count: r.extent, motion: &a.wheel}
}

// Measure in content coordinates. Only visible tabs need drawing and hit
// testing, but the full extent includes both partially visible ends.
func (a *app) layoutTabs(space int) {
	topBar := a.barHeight()
	r := &a.tabRow
	// Avoid looking up every open path and its ancestors on each frame.
	refresh := r.view.w != space || r.gitDigest != a.git.digest
	r.gitDigest = a.git.digest
	r.syncTitles(a.Tabs, a.Active)
	r.view = box{a.Width, 0, space, topBar}
	r.extent = 0
	for i, t := range a.Tabs {
		title := &r.titles[i]
		if refresh || title.path != t.Name || t.Untitled && title.name != t.title() {
			a.measureTab(title, t, space)
		}
		title.x = max(0, r.extent-tabOverlap)
		r.extent = title.x + title.w
	}
	a.tabs = a.tabs[:0]
	if r.transition != nil {
		a.layoutTransition(r.transition)
		return
	}
	s := a.tabList()
	s.bound()
	if r.follow && r.drag == nil && r.last.IsZero() && len(r.titles) > 0 {
		s.moveTo(r.revealOffset(a.Active))
	}

	start := s.visualOffset()
	for i, t := range r.titles {
		x := t.x + int(math.Round(t.shift))
		if x >= start+space && r.last.IsZero() && r.drag == nil {
			break
		}
		if x < start+space && x+t.w > start {
			b := box{r.view.x + x - start, tabTop, t.w, topBar - tabTop}
			a.tabs = append(a.tabs, tabArea{b, i})
		}
	}
}

// Round the shoulders into the slanted sides and flare out at the base.
// Drawing and picking use the same inset at each height.
func tabInset(y, h float64) float64 {
	corner := func(d float64) float64 {
		if d >= 6 {
			return 0
		}
		return 6 - math.Sqrt(d*(12-d))
	}
	return 3 + 10*(1-y/h) + corner(y) - 0.5*corner(h-y)
}

func tabContains(b box, x, y int) bool {
	if !b.has(x, y) || y < tabTop {
		return false
	}
	inset := tabInset(float64(y-b.y)+0.5, float64(b.h))
	return float64(min(x-b.x, b.x+b.w-1-x))+0.5 >= inset
}

// A file from a commit has its own tab while it fills the editor. No tab in
// the strip is selected or in front then.
func (a *app) fileTabSelected() bool {
	return a.page() == nil && (a.mergeTabOpen() || a.syncUI.editor == nil && (a.inspection() == nil && a.review == nil || a.showingKept()))
}

func (a *app) tabAt(x, y int) (tabArea, bool) {
	if view := a.tabRow.view; view.w > 0 && !view.has(x, y) || tabContains(a.guest, x, y) {
		return tabArea{}, false
	}
	var hit tabArea
	found := false
	for _, t := range a.tabs {
		if t.idx < 0 || !tabContains(t.box, x, y) {
			continue
		}
		// Several input events can arrive before the next layout.
		if t.idx >= len(a.Tabs) || t.idx < len(a.tabRow.titles) && a.tabRow.titles[t.idx].owner != a.Tabs[t.idx] {
			continue
		}
		// The selected tab is in front. Otherwise the right tab overlaps
		// the left, matching the back-to-front order in tabBar.
		if t.idx == a.Active && a.fileTabSelected() {
			return t, true
		}
		hit, found = t, true
	}
	if a.overOverviewTab(x, y) {
		return tabArea{}, false
	}
	return hit, found
}

func (a *app) tabBar() {
	topBar := a.barHeight()
	a.fill(a.Width, 0, a.w-a.Width, topBar, a.top)
	a.fill(a.Width, topBar-1, a.w-a.Width, 1, a.border)
	drafts, t := a.hasDrafts(), a.current()
	layout, space := layoutBar(a.w, a.Width, topBar, drafts || t != nil && t.Untitled && t.dirty(), a.frameStyle())
	if !drafts && layout.buttons[saveAllButton].w > 0 {
		space += layout.dropSaveAll()
	}
	space = max(0, space-newTabWidth)
	extent := a.layoutGuest(space)
	// Inactive tabs and fades stop above the divider. Only the active
	// tab's curved base extends through it to meet the document.
	view := a.tabRow.view
	view.h--
	a.clip = view
	a.shiftX = a.tabShift()
	hover, on := a.tabAt(a.mx, a.my)
	on = on && !a.popupOpen() && !a.confirming() && a.tabRow.drag == nil && a.drag == ""
	var active *tabArea
	for i := range a.tabs {
		b := &a.tabs[i]
		if b.idx == a.Active && a.fileTabSelected() {
			active = b
		} else {
			a.drawTab(*b, on && hover.idx == b.idx)
		}
	}
	// The tab a commit's file is closing is the last in the strip.
	shift := a.shiftX
	a.shiftX = scrollShift{}
	a.drawClosingGuest()
	a.shiftX = shift
	if active != nil {
		// The selected tab also covers the commit's tab on its right.
		a.shiftX = scrollShift{}
		a.drawOverviewTab()
		a.shiftX = shift
		a.clip = a.tabRow.view
		a.drawTab(*active, on && hover.idx == active.idx)
	}
	a.shiftX = scrollShift{}
	a.tabFades(view, a.tabsHidden(space))
	a.full()
	if active == nil {
		a.drawOverviewTab() // above the fade of the tabs on its left
	}
	a.drawGuest()
	left := a.Width + max(4, min(space, extent))
	layout.buttons[newTabButton] = box{left, 0, newTabWidth, topBar}
	left += newTabWidth
	layout.drag.w += layout.drag.x - left
	layout.drag.x = left
	a.strip = layout
	a.setDragArea(layout.drag)
	a.drawButtons()
}

// At the right stop, snap in window coordinates so fractional DPI cannot
// move a fixed tab by a pixel as the content origin changes.
func (a *app) tabShift() scrollShift {
	s := a.tabList()
	if s.motion.distance(s.pos, 1) == float64(s.limit()) {
		return scrollShift{}
	}
	return s.shift(a.scale)
}

func (a *app) drawTab(b tabArea, hover bool) {
	tabMid := b.y + b.h/2
	var title tabTitle
	if b.idx < 0 {
		title = *a.tabRow.transition.slots[^b.idx].closing
	} else {
		title = a.tabRow.titles[b.idx]
	}
	t := title.owner
	// Snap the combined translation once. During auto-scroll the dragged
	// tab moves exactly against the strip and stays fixed under the mouse.
	if title.shift != 0 {
		scroll := a.shiftX
		a.shiftX.logical -= int(math.Round(title.shift))
		origin := a.tabRow.view.x + title.x
		distance := a.wheel.distance(&a.tabRow.offset, 1) - title.shift
		a.shiftX.physical = a.px(origin) - int(math.Round((float64(origin)-distance)*float64(a.scale)))
		defer func() { a.shiftX = scroll }()
	}
	selected := b.idx == a.Active && a.fileTabSelected()
	if b.idx < 0 {
		selected, hover = title.selected, title.hover
	} else {
		a.tabRow.titles[b.idx].selected, a.tabRow.titles[b.idx].hover = selected, hover
	}
	text := a.tabFace(b.box, a.bg, selected, hover || a.treeMenu != nil && a.treeMenu.tab == t)
	close := b.closeBox()
	if title.inset == tabLabel {
		clip := a.clip
		if close.w == 0 {
			a.clip.w = min(clip.w, b.x+b.w-16-clip.x)
		}
		if t.diff.whole() {
			a.icon(iconGitDiff, b.x+tabIcon+7, tabMid, text)
		} else {
			a.fileIcon(b.x+tabIcon, tabMid, t.path())
		}
		a.clip = clip
	}
	if close.w == 0 {
		return
	}
	cx := close.x + close.w/2
	hot := hover && b.idx >= 0 && close.has(a.mx, a.my)
	if hot {
		a.roundFace(close.inset(1))
	}
	if t.Pinned {
		color := a.blue
		if hot {
			color = a.fg
		}
		a.icon(iconPin, cx, tabMid, color)
		if t.dirty() {
			a.icon(iconDot, cx+7, tabMid+7, a.blue)
		}
	} else if hot {
		a.icon(iconTabClose, cx, tabMid, a.fg)
	} else if t.dirty() {
		a.icon(iconDot, cx, tabMid, a.blue)
	} else if hover || selected {
		a.icon(iconTabClose, cx, tabMid, a.dim)
	}
	font := &a.files
	if t.Preview && !t.dirty() {
		font = &a.italic
	}
	if title.kind != gitClean {
		text = a.gitColor(title.kind)
	}
	right := close.x
	if badge := title.kind.badge(); badge != "" && b.w >= title.inset+tabEnd+tabBadge {
		a.noteCenter(right-tabBadge/2, tabMid+4, badge, text)
		right -= tabBadge
	}
	clip := a.clip
	a.clip.w = min(clip.w, right-clip.x)
	if t.missing {
		text = a.red
	}
	x := b.x + title.inset
	end := a.label(font, x, tabMid+a.fileBaseline, title.label, text)
	if t.missing || title.kind == gitDeleted {
		a.fill(x, tabMid, end-x, 1, text)
	}
	a.clip = clip
}

// Cache the silhouette, gradient and edge together in the glyph atlas.
// All tabs reuse the same end caps and repeat the flat center as needed.
func tabMasks(dpi scale, bar int) *image.Alpha {
	w, h := dpi.px(112), dpi.px(bar)-dpi.px(tabTop)
	img := image.NewAlpha(image.Rect(0, 0, w, 3*h))
	s := float64(dpi)
	for y := 0; y < h; y++ {
		t := (float64(y) + 0.5) / float64(h)
		shade := 1 - t*t*(3-2*t)
		var edge [4]float64
		for i := range edge {
			f := (float64(y) + (float64(i)+0.5)/4) / float64(h)
			edge[i] = tabInset(f*float64(bar-tabTop), float64(bar-tabTop)) * s
		}
		for x := 0; x < w; x++ {
			coverage, rim := 0.0, 0.0
			for _, inset := range edge {
				d := float64(min(x+1, w-x)) - inset
				outer := min(1.0, max(0.0, d))
				coverage += outer
				rim += outer - min(1.0, max(0.0, d-s))
			}
			if y < dpi.px(1) {
				rim = coverage
			}
			i := y*w + x
			img.Pix[i] = uint8(255*coverage/4 + 0.5)
			img.Pix[i+w*h] = uint8(255*coverage*shade/4 + 0.5)
			img.Pix[i+2*w*h] = uint8(255*rim/4 + 0.5)
		}
	}
	return img
}

// Draw an empty tab and return the color for its label. The selected tab runs
// into the page below, so it takes that color.
func (p *painter) tabFace(b box, page ink, selected, hover bool) ink {
	base, tint, text := p.pane, p.fg.opacity(19), p.dim
	if selected {
		base, tint, text = page, p.blue.opacity(45), p.fg
	} else if hover {
		base, tint, text = p.hover, p.fg.opacity(23), p.fg
	}
	p.tabShape(b, base, tint, selected)
	return text
}

func (p *painter) tabShape(b box, base, tint ink, selected bool) {
	if p.tabMask.w == 0 {
		p.tabMask = p.cacheMask(tabMasks(p.scale, tabTop+b.h))
	}
	m := p.tabMask
	d := p.drawRect(b)
	// A tab inside a scrolling page can start at any fractional pixel.
	// Keep the mask rows aligned and anchor the bottom to the divider.
	if b.y != tabTop {
		d.y += d.h - m.h/3
		d.h = m.h / 3
	}
	cap := min(p.px(20), d.w/2)
	right := min(p.px(20), d.w-cap)
	layer := func(row, h int, c ink) {
		v := m.y + row*d.h
		p.emit(d.x, d.y, cap, h, m.x, v, c)
		for x := cap; x < d.w-right; {
			w := min(m.w-2*cap, d.w-right-x)
			p.emit(d.x+x, d.y, w, h, m.x+cap, v, c)
			x += w
		}
		p.emit(d.x+d.w-right, d.y, right, h, m.x+m.w-right, v, c)
	}
	layer(0, d.h, base)
	layer(1, d.h, tint)
	if selected {
		layer(2, d.h, p.blue.opacity(100))
		layer(0, p.px(2), p.blue)
	} else {
		layer(2, d.h, p.fg.opacity(35))
	}
}

// Measure how much is hidden past each end. While tabs expand or shrink, use
// the final layout so that the fades never grow or dissolve along with them.
func (a *app) tabsHidden(space int) [2]int {
	r := &a.tabRow
	if m := r.transition; m != nil {
		return m.hidden
	}
	s := a.tabList()
	limit := s.limit()
	if !r.guest.start.IsZero() {
		// A closing guest is still giving its room back to the strip.
		limit = max(0, r.extent-space)
	}
	offset := s.visualOffset()
	return [2]int{offset, limit - offset}
}

func (p *painter) tabFades(view box, sides [2]int) {
	b := p.rect(view)
	for side, hidden := range sides {
		if hidden <= 0 {
			continue
		}
		w := min(p.px(tabFade), b.w/4, p.px(hidden*2))
		for i := 0; i < w; i++ {
			x := b.x + i
			if side == 1 {
				x = b.x + b.w - 1 - i
			}
			t := float64(i) / float64(w)
			p.emit(x, 0, 1, b.h, -1, 0, p.top.opacity(uint8(255*(1-t*t*(3-2*t))+0.5)))
		}
	}
}

package main

import (
	_ "embed"
	"math"
	"math/rand"
	"strings"
	"time"
)

// Edit tips.txt to add or change a tip.
//
//go:embed tips.txt
var tipsFile string

const (
	tipTitle  = "Did you know?"
	tipWidth  = 435 // room for the text, before padding
	tipPad    = 20
	tipHeader = 38
	tipRow    = 28
	tipIcon   = 34 // bulb and gap before the title
)

// A word or a shortcut, with a space before it unless it touches the last one.
type tipPart struct {
	text       string
	key, space bool
}

var tips = parseTips(tipsFile)

func parseTips(text string) [][]tipPart {
	var list [][]tipPart
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && line[0] != '#' {
			list = append(list, parseTip(line))
		}
	}
	return list
}

func parseTip(line string) []tipPart {
	var parts []tipPart
	space := false
	for i, s := range strings.Split(line, "`") {
		if i%2 == 1 {
			parts = append(parts, tipPart{s, true, space})
			space = false
			continue
		}
		for j, word := range strings.Split(s, " ") {
			space = space || j > 0
			if word != "" {
				parts = append(parts, tipPart{word, false, space})
				space = false
			}
		}
	}
	return parts
}

func (a *app) pickTip() {
	a.tipsLeft = rand.Perm(len(tips))
	if len(a.tipsLeft) > 0 {
		a.tip, a.tipsLeft = a.tipsLeft[0], a.tipsLeft[1:]
	}
}

// Leave out tips that need a command with no shortcut in this keymap.
func (a *app) tipParts(index int) []tipPart {
	parts := append([]tipPart(nil), tips[index]...)
	for i := range parts {
		if p := &parts[i]; p.key {
			if p.text = a.shortcutLabel(p.text); p.text == "" {
				return nil
			}
		}
	}
	return parts
}

type tipLine struct {
	parts []tipPart
	width int
}

func (a *app) tipPartWidth(p tipPart) int {
	if p.key {
		return a.shortcutWidth(p.text)
	}
	return a.width(&a.ui, p.text)
}

func (a *app) tipSpace(before, p tipPart) int {
	if !p.space {
		if before.key || p.key {
			return 2
		}
		return 0
	}
	w := a.width(&a.ui, " ")
	if before.key || p.key {
		w += 2
	}
	return w
}

// Break only at spaces, so punctuation stays with its key. Return nil if a
// single word or shortcut is too wide.
func (a *app) wrapTip(parts []tipPart, width int) []tipLine {
	var lines []tipLine
	for i := 0; i < len(parts); {
		end, w := i+1, a.tipPartWidth(parts[i])
		for ; end < len(parts) && !parts[end].space; end++ {
			w += a.tipSpace(parts[end-1], parts[end]) + a.tipPartWidth(parts[end])
		}
		if w > width {
			return nil
		}
		gap := 0
		if i > 0 {
			gap = a.tipSpace(parts[i-1], parts[i])
		}
		if n := len(lines); n > 0 && lines[n-1].width+gap+w <= width {
			last := &lines[n-1]
			last.parts = append(last.parts, parts[i:end]...)
			last.width += gap + w
		} else {
			lines = append(lines, tipLine{append([]tipPart(nil), parts[i:end]...), w})
		}
		i = end
	}
	return lines
}

// Lines of similar length look better centered than a full one and a leftover.
func (a *app) balanceTip(parts []tipPart, width, rows int) []tipLine {
	lines := a.wrapTip(parts, width)
	if len(lines) > rows {
		return nil
	}
	for w := width - 16; len(lines) > 1 && w > 0; w -= 16 {
		narrow := a.wrapTip(parts, w)
		if narrow == nil || len(narrow) > len(lines) {
			break
		}
		lines = narrow
	}
	return lines
}

// Mouse hit testing needs the same line count as painting. Only wrap again
// when the text, font metrics or available width can have changed.
type tipKey struct {
	index, width, rows, atlas int
	keys                      *keymap
	mode                      string
}

type tipCache struct {
	key   tipKey
	lines []tipLine
}

func (a *app) tipLines(width, rows int) []tipLine {
	key := tipKey{a.tip, width, rows, a.atlas, a.keymap(), a.prefs.KeyboardMode}
	if a.tipCache.key != key {
		a.tipCache = tipCache{key: key}
		if len(tips) > 0 && !a.useTip(a.tip) {
			a.chooseNextTip()
		}
	}
	return a.tipCache.lines
}

func (a *app) useTip(index int) bool {
	c := &a.tipCache
	lines := a.balanceTip(a.tipParts(index), c.key.width, c.key.rows)
	if len(lines) == 0 {
		return false
	}
	a.tip, c.key.index, c.lines = index, index, lines
	return true
}

// Keep skipped tips available if the window grows or the keymap changes.
// Only reshuffle after every usable tip has appeared. Exclude the current
// one from the first draw of the new round, but keep it for a later click.
func (a *app) chooseNextTip() bool {
	for round := 0; round < 2; round++ {
		order := a.tipsLeft
		if round == 1 {
			order = rand.Perm(len(tips))
		}
		for i, index := range order {
			if index != a.tip && a.useTip(index) {
				order[i] = order[0]
				a.tipsLeft = order[1:]
				return true
			}
		}
	}
	return false
}

func tipHeight(rows int) int { return tipHeader + rows*tipRow + 12 }

func (a *app) measureTip(width, height int) (box, []tipLine) {
	lines := a.tipLines(min(width-2*tipPad, tipWidth), (height-tipHeight(0))/tipRow)
	if len(lines) == 0 {
		return box{}, nil
	}
	w := tipIcon + a.width(&a.strong, tipTitle)
	for _, line := range lines {
		w = max(w, line.width)
	}
	w, h := w+2*tipPad, tipHeight(len(lines))
	if m := a.tipMotion; m != nil && m.previous != nil {
		w, h = m.resize(m.from.w, w), m.resize(m.from.h, h)
	}
	return box{w: min(w, width), h: min(h, height)}, lines
}

const (
	tipPress  = 110 * time.Millisecond
	tipOut    = 105 * time.Millisecond
	tipResize = 140 * time.Millisecond
	tipIn     = 440 * time.Millisecond
)

type tipPose struct {
	sx, sy float64
	fade   uint8
}

var (
	tipRest = tipPose{sx: 1, sy: 1}
	tipHeld = tipPose{sx: .978, sy: .928}
)

type tipTransition struct {
	start    time.Time
	elapsed  time.Duration
	initial  tipPose
	from     box
	previous []tipLine // nil while pressing
}

// Make room early for a longer sentence. Let shorter ones pull the
// edges in behind them. The text only disappears for the swap itself.
func (m *tipTransition) resize(from, to int) int {
	elapsed := m.elapsed
	if to < from {
		elapsed -= tipResize / 2
	}
	return from + int(math.Round(float64(to-from)*tipEase(elapsed, tipResize)))
}

func (a *app) pressTip(now time.Time) {
	initial := tipRest
	if m := a.tipMotion; m != nil {
		// Let a rapid second click finish the swap already in flight.
		if m.elapsed < tipOut*2 {
			return
		}
		initial = m.bounce()
	}
	a.tipMotion = &tipTransition{start: now, initial: initial}
	a.paint = true
}

func (a *app) nextTip(now time.Time) {
	l := a.startLayout()
	if len(l.lines) == 0 || !a.chooseNextTip() {
		return
	}
	// A quick tap can release partway through the squeeze.
	initial := tipHeld
	if m := a.tipMotion; m != nil {
		if m.previous != nil && m.elapsed < tipOut {
			return
		}
		initial = m.bounce()
	}
	a.tipMotion = &tipTransition{start: now, initial: initial, from: l.tip, previous: l.lines}
	a.paint = true
}

func (a *app) animateTip(now time.Time) {
	m := a.tipMotion
	if m == nil {
		return
	}
	a.paint = true
	m.elapsed = now.Sub(m.start)
	if !a.focused || a.current() != nil || a.settings != nil || a.gitPreviewOpen() {
		a.tipMotion = nil
	} else if m.previous == nil {
		// A held button needs no more frames once it is fully pressed.
		if a.link.start != editorTip || m.elapsed >= tipPress {
			a.tipMotion = nil
		}
	} else if m.elapsed >= tipOut+tipIn {
		a.tipMotion = nil
		if a.win != nil && a.drag == "" && !a.popupOpen() && a.dialog == "" {
			a.startCursor()
		}
	}
}

func tipEase(elapsed, duration time.Duration) float64 {
	t := max(0, min(1, float64(elapsed)/float64(duration)))
	return t * t * (3 - 2*t)
}

// An underdamped spring released from rest. Ease the last ripple to
// exactly zero so text returns to the native pixel grid without a snap.
func tipSpring(elapsed, halfPeriod time.Duration) float64 {
	t := float64(elapsed) / float64(halfPeriod)
	s, c := math.Sincos(math.Pi * t)
	tail := 1 - tipEase(elapsed-tipIn/2, tipIn/2)
	return math.Exp(-t) * (c + s/math.Pi) * tail
}

func (m *tipTransition) bounce() tipPose {
	if m.previous == nil {
		t := tipEase(m.elapsed, tipPress)
		return tipPose{sx: m.initial.sx + (tipHeld.sx-m.initial.sx)*t, sy: m.initial.sy + (tipHeld.sy-m.initial.sy)*t}
	}
	const squeezeX, squeezeY = .055, .125
	if m.elapsed < tipOut {
		t := tipEase(m.elapsed, tipOut)
		return tipPose{
			sx:   m.initial.sx + (1-squeezeX-m.initial.sx)*t,
			sy:   m.initial.sy + (1-squeezeY-m.initial.sy)*t,
			fade: m.initial.fade + uint8(float64(255-m.initial.fade)*t),
		}
	}
	// Stretch upward first, then let the sides catch up.
	elapsed := m.elapsed - tipOut
	return tipPose{
		sx:   1 - squeezeX*tipSpring(elapsed, 154*time.Millisecond),
		sy:   1 - squeezeY*tipSpring(elapsed, 112*time.Millisecond),
		fade: uint8(255 * (1 - tipEase(elapsed, tipOut))),
	}
}

// Match the duck's warm yellow, with a darker amber on light backgrounds.
func (p *palette) tipAccent() ink {
	if p.lightBackground() {
		return 0x965300
	}
	return 0xffd264
}

func (a *app) drawTip(area box, lines []tipLine, over bool) {
	if len(lines) == 0 {
		return
	}
	accent := a.tipAccent()
	edge, fill := a.bg.mix(accent, 44), a.bg.mix(accent, 10)
	if over {
		edge, fill = a.bg.mix(accent, 112), a.bg.mix(accent, 18)
	}
	pose := tipRest
	if m := a.tipMotion; m != nil && (m.previous != nil || over) {
		pose = m.bounce()
		if m.previous != nil && m.elapsed < tipOut {
			lines = m.previous
		}
	} else if over && a.link.start == editorTip {
		pose = tipHeld
	}
	if pose.sy < 1 {
		fill = fill.mix(accent, uint8(110*(1-pose.sy)))
	}
	center := area.x + area.w/2
	if math.Abs(pose.sx-1) > .0005 || math.Abs(pose.sy-1) > .0005 {
		// Scale the card around its heading without changing its click target.
		a.beginZoom(center, area.y+22, pose.sx, pose.sy)
		defer a.endZoom()
	}
	a.outlined(area, 14, edge, fill)
	left := center - (a.width(&a.strong, tipTitle)+tipIcon)/2
	idea := iconIdea
	if pose.sy < .94 {
		idea = iconIdeaSquint
	}
	lift := int(math.Round(60 * max(0, pose.sy-1) * float64(a.scale)))
	a.iconAt(idea, a.drawX(left+14), a.drawY(area.y+22)-lift, accent)
	a.label(&a.strong, left+tipIcon, area.y+27, tipTitle, accent)
	if pose.fade == 255 {
		return
	}
	clip := a.clip
	a.clip = box{area.x + 12, area.y + tipHeader - 2, area.w - 24, area.h - tipHeader - 1}
	a.drawTipLines(area, lines)
	if pose.fade > 0 {
		a.fillBox(a.clip, fill.opacity(pose.fade))
	}
	a.clip = clip
}

func (a *app) drawTipLines(area box, lines []tipLine) {
	color := a.dim.mix(a.fg, 120)
	for i, line := range lines {
		x, mid := area.x+area.w/2-line.width/2, area.y+tipHeader+i*tipRow+tipRow/2
		for j, p := range line.parts {
			if j > 0 {
				x += a.tipSpace(line.parts[j-1], p)
			}
			if p.key {
				a.drawShortcut(x, mid, area.w, p.text, a.fg, false, false)
			} else {
				a.text(x, mid+5, p.text, color)
			}
			x += a.tipPartWidth(p)
		}
	}
}

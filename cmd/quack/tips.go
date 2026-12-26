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
	if m := a.tipMotion; m != nil {
		// Only move the edges while both sentences are hidden.
		t := tipEase(m.elapsed-tipOut+tipResize/2, tipResize)
		w = m.from.w + int(math.Round(float64(w-m.from.w)*t))
		h = m.from.h + int(math.Round(float64(h-m.from.h)*t))
	}
	return box{w: min(w, width), h: min(h, height)}, lines
}

const (
	tipPressed = .965
	tipOut     = 90 * time.Millisecond
	tipResize  = 64 * time.Millisecond // centered on the swap
	tipIn      = 270 * time.Millisecond
)

type tipTransition struct {
	start    time.Time
	elapsed  time.Duration
	from     box
	previous []tipLine
}

func (a *app) nextTip(now time.Time) {
	l := a.startLayout()
	if len(l.lines) == 0 || !a.chooseNextTip() {
		return
	}
	// Count every click, even when the previous tip is still fading out.
	if m := a.tipMotion; m == nil || m.elapsed >= tipOut {
		a.tipMotion = &tipTransition{start: now, from: l.tip, previous: l.lines}
	}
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

// Sink a little further on release, then spring past full size and settle.
// The old and new sentences trade places at the deepest point.
func (m *tipTransition) bounce() (zoom float64, fade uint8) {
	const depth = .06
	if m.elapsed < tipOut {
		zoom = tipPressed + (1-depth-tipPressed)*tipEase(m.elapsed, tipOut)
		fade = uint8(255 * tipEase(m.elapsed, tipOut-tipResize/2))
	} else {
		t := float64(m.elapsed-tipOut) / float64(tipIn)
		zoom = 1 - depth*(1-t)*(1-t)*math.Cos(3*math.Pi*t)
		fade = uint8(255 * (1 - tipEase(m.elapsed-tipOut-tipResize/2, tipOut)))
	}
	return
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
	zoom, fade := 1.0, uint8(0)
	if m := a.tipMotion; m != nil {
		zoom, fade = m.bounce()
		if m.elapsed < tipOut {
			lines = m.previous
		}
	}
	if over && a.link.start == editorTip {
		zoom = min(zoom, tipPressed)
		fill = a.bg.mix(accent, 30)
	}
	center := area.x + area.w/2
	if math.Abs(zoom-1) > .001 {
		// Scale the card around its heading without changing its click target.
		a.beginZoom(center, area.y+22, zoom)
		defer a.endZoom()
	}
	a.outlined(area, 14, edge, fill)
	left := center - (a.width(&a.strong, tipTitle)+tipIcon)/2
	a.icon(iconIdea, left+14, area.y+22, accent)
	a.label(&a.strong, left+tipIcon, area.y+27, tipTitle, accent)
	if fade == 255 {
		return
	}
	clip := a.clip
	a.clip = box{area.x + 12, area.y + tipHeader - 2, area.w - 24, area.h - tipHeader - 1}
	a.drawTipLines(area, lines)
	if fade > 0 {
		a.fillBox(a.clip, fill.opacity(fade))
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

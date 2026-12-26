package main

import (
	_ "embed"
	"math/rand"
	"strings"
)

// Edit tips.txt to add or change a tip.
//
//go:embed tips.txt
var tipsFile string

const (
	tipLead   = "Did you know?"
	tipRow    = 26
	tipRows   = 2 // the room to make for a tip
	tipMargin = 12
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
			list = append(list, parseTip(tipLead+" "+line))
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

func (a *app) pickTip() { a.tip = rand.Intn(len(tips)) }

// The picked tip with the shortcuts in effect. Move on to the next one if a
// command it needs has no shortcut.
func (a *app) currentTip() []tipPart {
next:
	for i := range tips {
		parts := append([]tipPart(nil), tips[(a.tip+i)%len(tips)]...)
		for j := range parts {
			if p := &parts[j]; p.key {
				if p.text = a.shortcutLabel(p.text); p.text == "" {
					continue next
				}
			}
		}
		return parts
	}
	return nil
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
func (a *app) balanceTip(parts []tipPart, width int) []tipLine {
	lines := a.wrapTip(parts, width)
	for w := width - 16; len(lines) > 1 && w > 0; w -= 16 {
		narrow := a.wrapTip(parts, w)
		if narrow == nil || len(narrow) > len(lines) {
			break
		}
		lines = narrow
	}
	return lines
}

func (a *app) drawTip() {
	area, ok := a.startTip()
	if !ok {
		return
	}
	lines := a.balanceTip(a.currentTip(), area.w)
	// Leave out a tip that would run into the status bar or a panel.
	if area.y+len(lines)*tipRow > min(a.h-statusHeight, a.editorBottom()) {
		return
	}
	lead := len(strings.Fields(tipLead))
	for i, line := range lines {
		x, mid := area.x+(area.w-line.width)/2, area.y+i*tipRow+tipRow/2
		for j, p := range line.parts {
			if j > 0 {
				x += a.tipSpace(line.parts[j-1], p)
			}
			if p.key {
				a.drawShortcut(x, mid, area.w, p.text, a.fg, false, false)
			} else {
				color := a.dim
				if lead > 0 {
					color = a.fg
				}
				a.text(x, mid+5, p.text, color)
			}
			lead--
			x += a.tipPartWidth(p)
		}
	}
}

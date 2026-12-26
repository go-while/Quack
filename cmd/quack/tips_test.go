package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTips(t *testing.T) {
	if strings.Count(tipsFile, "`")%2 != 0 {
		t.Error("a key is missing a backtick")
	}
	// Mouse gestures and keys that only work in a search field.
	other := []string{"Alt+Click", "Alt+Shift+Drag", "Alt+C", "Alt+W"}
	a := scrollApp()
	for _, f := range []*face{&a.ui, &a.small} {
		for r, g := range f.glyphs {
			g.advance = 7
			f.glyphs[r] = g
		}
	}
	for _, tip := range tips {
		var text []string
		for _, p := range tip {
			text = append(text, p.text)
			if _, ok := nativeCommands[p.text]; p.key && !ok && !slices.Contains(other, p.text) {
				t.Errorf("no command has the shortcut %q", p.text)
			}
			for _, r := range p.text {
				if r > '~' {
					t.Errorf("%q may be missing from the font", r)
				}
			}
		}
		if n := len(a.wrapTip(tip, tipWidth)); n < 1 || n > 2 {
			t.Errorf("%d lines: %s", n, strings.Join(text, " "))
		}
	}
}

func TestTipShowsShortcutsInEffect(t *testing.T) {
	a := scrollApp()
	a.tip = slices.IndexFunc(tips, func(parts []tipPart) bool {
		return slices.ContainsFunc(parts, func(p tipPart) bool { return p.key && p.text == "Ctrl+J" })
	})
	keys := func() (list []string) {
		for _, line := range a.tipLines(tipWidth, 2) {
			for _, p := range line.parts {
				if p.key {
					list = append(list, p.text)
				}
			}
		}
		return
	}
	a.shortcuts = newKeymap(a.prefs.Shortcuts, map[string]string{"Join Lines": "Ctrl+K J"})
	if got := keys(); !slices.Equal(got, []string{"Ctrl+K J"}) {
		t.Fatal("expected the custom shortcut", got)
	}
	a.shortcuts = newKeymap(a.prefs.Shortcuts, map[string]string{"Join Lines": ""})
	if got := keys(); slices.Contains(got, "") || slices.Equal(got, []string{"Ctrl+J"}) {
		t.Fatal("expected another tip without the shortcut", got)
	}
}

func TestTipPunctuationStaysWithKey(t *testing.T) {
	want := []tipPart{{"Try", false, false}, {"Ctrl+P", true, true}, {",", false, false}, {"now", false, true}}
	if got := parseTip("Try `Ctrl+P`, now"); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestStartLayoutCentered(t *testing.T) {
	a := scrollApp()
	a.Tabs, a.root = nil, "/work/project"
	for _, width := range []int{300, 647} {
		a.w = a.Width + width
		for a.h = 300; a.h < 1000; a.h++ {
			l := a.startLayout()
			last := l.actions[len(l.actions)-1]
			end := last.y + last.h
			if l.tip.h > 0 {
				if l.tip.y <= end || l.tip.x < a.Width || l.tip.x+l.tip.w > a.w || l.tip.y+l.tip.h > a.h-statusHeight-12 {
					t.Fatal("tip outside editor or overlapping actions", width, a.h, l.tip)
				}
				for _, line := range l.lines {
					if line.width+2*tipPad > l.tip.w {
						t.Fatal("tip too wide", width, line.width, l.tip)
					}
				}
				// The stack is centered for two lines whenever they fit,
				// independent of the tip drawn in that space.
				end = l.tip.y + tipHeight(2)
				if end > a.h-statusHeight-12 {
					end = l.tip.y + tipHeight(1)
				}
			} else if a.h >= 590 {
				t.Fatal("missing tip", width, a.h)
			}
			above, below := l.duck.y-a.barHeight(), a.h-statusHeight-end
			if above < 0 || below < 0 || abs(above-below) > 1 {
				t.Fatal("unequal space around the start screen", width, a.h, above, below)
			}
		}
	}
}

func TestStartLayoutAnchorsTip(t *testing.T) {
	a := scrollApp()
	a.Tabs, a.root, a.h = nil, "/work/project", 590
	a.tip = slices.IndexFunc(tips, func(parts []tipPart) bool {
		return slices.ContainsFunc(parts, func(p tipPart) bool { return p.key && p.text == "Alt+Z" })
	})
	wide := a.startLayout()
	a.w = a.Width + 300
	narrow := a.startLayout()
	if len(wide.lines) != 1 || len(narrow.lines) != 2 || narrow.tip.h-wide.tip.h != tipRow {
		t.Fatal("expected the card to grow by one row", wide, narrow)
	}
	if wide.duck.y != narrow.duck.y || wide.tip.y != narrow.tip.y {
		t.Fatal("the top of the card and the duck should stay put when the tip wraps", wide, narrow)
	}
	for _, l := range []startLayout{wide, narrow} {
		w := tipIcon + a.width(&a.strong, tipTitle)
		for _, line := range l.lines {
			w = max(w, line.width)
		}
		if l.tip.w != w+2*tipPad {
			t.Fatal("the sides should fit the widest line", l.tip.w, w)
		}
	}
}

func TestTipClick(t *testing.T) {
	a := previewApp(t)
	a.win, a.focused, a.h = &window{}, true, 590
	a.pickTip()
	b := a.startLayout().tip
	x, y := b.x+b.w/2, b.y+20
	a.mouse(event{kind: evMouse, x: x, y: y})
	if a.win.cursor != cursorHand || a.editorRegion(x, b.y+b.h-5) != editorTip {
		t.Fatal("the heading and body should both be clickable")
	}
	if a.editorRegion(b.x-1, y) == editorTip || a.editorRegion(b.x+b.w, y) == editorTip {
		t.Fatal("the clickable area extends past the sides of the card")
	}
	first := a.tip
	a.mouse(event{kind: evDown, button: 1, x: x, y: y})
	a.mouse(event{kind: evUp, button: 1, x: b.x - 1, y: y})
	if a.tip != first || a.tipMotion != nil {
		t.Fatal("releasing outside the card advanced the tip")
	}
	clickAt(a, x, y)
	if a.tip == first || a.tipMotion == nil || !a.animating() {
		t.Fatal("click did not advance and animate the tip")
	}
	second, motion := a.tip, a.tipMotion
	clickAt(a, x, b.y+b.h-10)
	if a.tip == second || a.tip == first || a.tipMotion != motion {
		t.Fatal("rapid click should advance without restarting the press")
	}
	a.animateTip(motion.start.Add(tipOut + tipIn))
	if a.tipMotion != nil || a.animating() {
		t.Fatal("tip kept the frame clock running after settling")
	}
	a.openCommands()
	if a.editorRegion(x, y) == editorTip {
		t.Fatal("tip still active behind the command palette")
	}
}

func TestTipShuffle(t *testing.T) {
	a := scrollApp()
	a.Tabs, a.root, a.h, a.focused = nil, "/work/project", 590, true
	a.pickTip()
	last := -1
	now := time.Now()
	for round := 0; round < 3; round++ {
		seen := make(map[int]bool)
		for range tips {
			l := a.startLayout()
			if len(l.lines) == 0 || seen[a.tip] || a.tip == last {
				t.Fatal("missing or repeated tip", round, len(seen), a.tip)
			}
			seen[a.tip], last = true, a.tip
			a.nextTip(now)
			if a.startLayout().tip != l.tip {
				t.Fatal("card jumped on click")
			}
			for _, elapsed := range []time.Duration{tipOut, tipOut + tipIn} {
				a.animateTip(now.Add(elapsed))
				next := a.startLayout()
				if next.duck != l.duck || next.actions != l.actions || next.path != l.path ||
					next.tip.y != l.tip.y || next.tip.x+next.tip.w/2 != l.tip.x+l.tip.w/2 {
					t.Fatal("the stack or tip heading moved between tips", l.tip, next.tip)
				}
			}
			now = now.Add(tipOut + tipIn)
		}
	}
}

func TestTipShuffleSkipsUnavailable(t *testing.T) {
	a := scrollApp()
	a.shortcuts = newKeymap(a.prefs.Shortcuts, map[string]string{"Join Lines": ""})
	a.pickTip()
	// Only a single line fits. Check that the shuffle still covers every
	// available tip before repeating, even across a round boundary.
	available := 0
	for i := range tips {
		if len(a.wrapTip(a.tipParts(i), tipWidth)) == 1 {
			available++
		}
	}
	if available < 2 || available == len(tips) {
		t.Fatal("expected a mix of available and unavailable tips")
	}
	seen := make(map[int]bool)
	for range available {
		if len(a.tipLines(tipWidth, 1)) != 1 || seen[a.tip] {
			t.Fatal("tip did not fit or was already seen", a.tip)
		}
		seen[a.tip] = true
		if !a.chooseNextTip() || len(a.tipCache.lines) != 1 {
			t.Fatal("ran out of tips")
		}
	}
}

func TestTipPress(t *testing.T) {
	a := previewApp(t)
	a.win, a.focused, a.h = &window{}, true, 590
	b := a.startLayout().tip
	click := event{kind: evDown, button: 1, x: b.x + b.w/2, y: b.y + 20}
	first := a.tip
	a.mouse(click)
	m := a.tipMotion
	if m == nil || m.bounce() != tipRest {
		t.Fatal("press should begin at rest")
	}
	a.animateTip(m.start.Add(tipPress / 2))
	half := m.bounce()
	if half.sy >= half.sx || half.sx >= 1 || half.sy <= tipHeld.sy || half.fade != 0 {
		t.Fatal("expected a gradual squeeze with the sentence still visible", half)
	}
	a.animateTip(m.start.Add(tipPress))
	if a.animating() || a.tip != first {
		t.Fatal("holding down should stop the clock without advancing")
	}
	click.kind = evUp
	a.mouse(click)
	if a.tip == first || a.tipMotion == nil || a.tipMotion.bounce() != tipHeld {
		t.Fatal("release should continue from the held size")
	}
}

func TestTipBounce(t *testing.T) {
	a := scrollApp()
	a.Tabs, a.root, a.h, a.focused = nil, "/work/project", 590, true
	a.link.start = editorTip
	now := time.Now()
	a.pressTip(now)
	now = now.Add(tipPress / 3)
	a.animateTip(now)
	partial := a.tipMotion.bounce()
	a.nextTip(now)
	m := a.tipMotion
	if m == nil || m.bounce() != partial {
		t.Fatal("quick tap should preserve the current squeeze")
	}
	m.elapsed = tipOut
	deep := m.bounce()
	m.elapsed += 112 * time.Millisecond
	stretch := m.bounce()
	m.elapsed += 42 * time.Millisecond
	wide := m.bounce()
	m.elapsed = tipOut + 224*time.Millisecond
	settle := m.bounce()
	m.elapsed = tipOut + tipIn
	if deep.sy >= tipHeld.sy || deep.fade != 255 || stretch.sy <= 1 || stretch.fade != 0 ||
		wide.sx <= stretch.sx || wide.sy >= stretch.sy || settle.sy >= 1 || settle.sy <= tipHeld.sy || m.bounce() != tipRest {
		t.Fatal("expected a squeeze, stretch, delayed widening and soft landing", deep, stretch, wide, settle)
	}
}

package main

import (
	"slices"
	"strings"
	"testing"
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
		for _, line := range a.tipLines(tipWidth) {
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
				if l.tip.y <= end || l.tip.x < a.Width || l.tip.x+l.tip.w > a.w {
					t.Fatal("tip outside editor or overlapping actions", width, a.h, l.tip)
				}
				for _, line := range l.lines {
					if line.width+2*tipPad > l.tip.w {
						t.Fatal("tip too wide", width, line.width, l.tip)
					}
				}
				end = l.tip.y + l.tip.h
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

func TestStartLayoutFollowsTipHeight(t *testing.T) {
	a := scrollApp()
	a.Tabs, a.root, a.h = nil, "/work/project", 590
	a.tip = slices.IndexFunc(tips, func(parts []tipPart) bool {
		return slices.ContainsFunc(parts, func(p tipPart) bool { return p.key && p.text == "Alt+Z" })
	})
	wide := a.startLayout()
	a.w = a.Width + 300
	narrow := a.startLayout()
	if len(wide.lines) != 1 || len(narrow.lines) != 2 || wide.duck.y-narrow.duck.y != tipRow/2 {
		t.Fatal("the stack should move up by half a line when the tip wraps", wide, narrow)
	}
}

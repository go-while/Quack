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
		if n := len(a.wrapTip(tip, 435)); n < 1 || n > tipRows {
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
		for _, p := range a.currentTip() {
			if p.key {
				list = append(list, p.text)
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

func TestTipFitsBelowActions(t *testing.T) {
	a := scrollApp()
	a.Tabs, a.root = nil, "/work/project"
	shown := false
	for a.w, a.h = 700, 200; a.h < 1000; a.h++ {
		area, ok := a.startTip()
		if !ok {
			continue
		}
		shown = true
		last := a.startActionBox(len(startActions) - 1)
		if a.projectDuckArea().y < a.barHeight() || area.y != last.y+last.h+keyRow || area.y+area.h > a.h-statusHeight {
			t.Fatal("no room for the tip", a.h, area)
		}
	}
	if !shown {
		t.Fatal("no tip at any height")
	}
}

package main

import "testing"

func settingsApp(w int) *app {
	a := scrollApp()
	a.win = &window{pixelScale: 1, style: customFrame, layoutScale: 1}
	prepareStatusPainter(a)
	a.w, a.h = w, 700
	a.ui, a.files, a.strong, a.heading, a.code = a.small, a.small, a.small, a.small, a.small
	// Drawing without a GL context needs every mask in the atlas already.
	for i := range a.icons {
		a.icons[i] = box{w: 20, h: 20}
	}
	for i := range a.disks {
		a.disks[i] = box{w: 2 * i, h: 2 * i}
	}
	for i := range a.logos {
		for j := range a.logos[i] {
			a.logos[i][j] = box{w: 20, h: 20}
		}
	}
	a.small.glyphs['🦆'] = a.small.glyphs['x']
	a.tabMask = box{w: 112, h: 3 * 40}
	a.scrollCap = box{w: 8, h: 8}
	a.prefs.FontLigatures = false
	a.mx, a.my = -1, -1
	a.toggleSettings()
	a.settingsView()
	return a
}

func (a *app) clickAt(x, y int) {
	a.mouse(event{kind: evDown, x: x, y: y, button: 1, clicks: 1})
	a.mouse(event{kind: evUp, x: x, y: y, button: 1})
}

func TestSettingsGroups(t *testing.T) {
	for _, w := range []int{540, 1100} {
		a := settingsApp(w)
		a.cadence.discrete = true // shows Adaptive power
		a.prefs.EnableLSP = true
		seen := make(map[setting]settingsGroup)
		for g := settingsGroup(0); g < settingsGroups; g++ {
			a.showSettings(g)
			a.settingsView()
			end := a.pageScroll().origin() + a.settings.height
			for _, c := range a.settings.controls {
				if c.x < 0 || c.x+c.w > a.w || c.y+c.h > end {
					t.Fatal("control outside its page", w, g, c, end)
				}
				if other, ok := seen[c.id]; ok {
					t.Fatal("setting in two groups", c.id, other, g)
				}
				seen[c.id] = g
			}
		}
		for id, want := range map[setting]settingsGroup{
			firstTheme: appearanceSettings, interfaceFamily: appearanceSettings, fontFamily: appearanceSettings, sizeUp: appearanceSettings, heightUp: appearanceSettings,
			firstKeyboard: shortcutSettings, firstPreset: shortcutSettings, shortcutFilter: shortcutSettings, firstShortcut: shortcutSettings, showNumbers: editorSettings, showCurrent: editorSettings, fontLigatures: editorSettings, wordWrapSetting: editorSettings,
			indentGuides: editorSettings, smoothCaretBlink: editorSettings, hideFindOnBlur: editorSettings, showMinimap: editorSettings, mapWider: editorSettings,
			bounceEdges: scrollingSettings, scrollPastEnd: scrollingSettings, speedSlider: scrollingSettings, smoothSlider: scrollingSettings, powerSlider: scrollingSettings,
			loadFolderSetting: extensionsSettings, reloadSetting: extensionsSettings, enableLSP: projectSettings, semanticHighlighting: projectSettings, autoFetchSetting: projectSettings, firstAvatar: projectSettings, clearCaches: projectSettings,
		} {
			if got, ok := seen[id]; !ok || got != want {
				t.Fatal("missing or misplaced setting", w, id, got, ok)
			}
		}
	}
}

func TestSettingsTabs(t *testing.T) {
	a := settingsApp(1200)
	s := a.settings
	if s.tabs.narrow || s.tabs.hidden != [2]int{} || a.strip.drag.x < s.tabs.view.x+s.tabs.view.w {
		t.Fatal("tabs should fit beside the drag area", s.tabs, a.strip.drag)
	}
	middle := func(g settingsGroup) (int, int) {
		b := s.tabs.boxes[g]
		return b.x + b.w/2, b.y + b.h/2
	}
	s.focus, s.scroll = sizeUp, 40
	x, y := middle(scrollingSettings)
	a.mouse(event{kind: evMouse, x: x, y: y})
	if a.win.cursor != cursorHand {
		t.Fatal("tab cursor")
	}
	a.clickAt(x, y)
	if s.group != scrollingSettings || s.focus != 0 || s.scroll != 0 || a.drag != "" {
		t.Fatal("click did not open the group", s.group, s.focus, s.scroll)
	}
	a.settingsView()

	// Middle clicks and drags close and move the editor's tabs. These stay.
	before := s.tabs
	x, y = middle(editorSettings)
	for _, button := range []int{2, 3} {
		a.mouse(event{kind: evDown, x: x, y: y, button: button})
		a.mouse(event{kind: evUp, x: x, y: y, button: button})
	}
	if a.settings != s || s.group != scrollingSettings || a.treeMenu != nil {
		t.Fatal("other buttons changed the tabs")
	}
	x, y = middle(scrollingSettings)
	a.mouse(event{kind: evDown, x: x, y: y, button: 1})
	a.mouse(event{kind: evMouse, x: x - 200, y: y})
	a.settingsView()
	a.mouse(event{kind: evUp, x: x - 200, y: y, button: 1})
	if s.tabs != before || s.group != scrollingSettings || a.tabRow.drag != nil {
		t.Fatal("dragging moved a tab")
	}

	// An open font menu takes the click, as it does over other controls.
	a.showSettings(appearanceSettings)
	s.open, s.menu = true, box{40, 200, 200, 90}
	x, y = middle(projectSettings)
	a.clickAt(x, y)
	if s.open || s.group != appearanceSettings {
		t.Fatal("click outside the menu also switched groups")
	}
}

func TestSettingsTabKeys(t *testing.T) {
	a := settingsApp(1100)
	s := a.settings
	for _, tt := range []struct {
		e    event
		want settingsGroup
	}{
		{event{key: "Tab", ctrl: true}, editorSettings},
		{event{key: "Tab", ctrl: true, shift: true}, appearanceSettings},
		{event{key: "Tab", ctrl: true, shift: true}, extensionsSettings},
		{event{key: "Tab", ctrl: true}, appearanceSettings},
		{event{key: "4", ctrl: true}, scrollingSettings},
		{event{key: "9", ctrl: true}, scrollingSettings},
		{event{key: "2", ctrl: true}, editorSettings},
	} {
		a.key(tt.e)
		if s.group != tt.want {
			t.Fatal(tt.e, s.group)
		}
		a.settingsView()
	}
	// SDL can send the digit as text too.
	a.key(event{key: "3", ctrl: true})
	a.typed("3")
	if f := a.shortcutField(); f == nil || f.text != "" {
		t.Fatal("typed into the filter")
	}
	a.key(event{key: "2", ctrl: true})
	a.settingsView()
	// Tab alone still walks through the controls of the open group.
	a.key(event{key: "Tab"})
	if s.group != editorSettings || s.focus != showNumbers {
		t.Fatal("Tab", s.group, s.focus)
	}
}

func TestSettingsTabsInNarrowWindow(t *testing.T) {
	a := settingsApp(540)
	s := a.settings
	for g := settingsGroup(0); g < settingsGroups; g++ {
		a.showSettings(g)
		a.settingsView()
		view, b := s.tabs.view, s.tabs.boxes[g]
		back := a.backBox()
		if !s.tabs.narrow || view.x != back.x+back.w || view.x+view.w > a.strip.drag.x || a.strip.drag.w <= 0 {
			t.Fatal("tabs overlap the title bar", g, view, a.strip.drag)
		}
		if b.x < view.x || b.x+b.w > view.x+view.w {
			t.Fatal("open tab is hidden", g, b, view)
		}
		// Each neighbor can be reached with the mouse.
		for _, next := range []settingsGroup{g - 1, g + 1} {
			x := b.x + 4
			if next > g {
				x = b.x + b.w - 5
			}
			if next < 0 || next == settingsGroups {
				continue
			}
			if got, ok := s.tabAt(x, tabTop+8); !ok || got != next {
				t.Fatal("neighbor out of reach", g, next, got, ok)
			}
		}
	}
}

func TestFindBlurLayout(t *testing.T) {
	for _, w := range []int{540, 1100} {
		a := settingsApp(w)
		a.showSettings(editorSettings)
		a.settingsView()
		controls := map[setting]box{}
		for _, c := range a.settings.controls {
			controls[c.id] = c.box
		}
		m, step, find := controls[showMinimap], controls[mapWider], controls[hideFindOnBlur]
		if w == 1100 {
			if find.y != m.y || find.x < step.x+step.w {
				t.Fatal("expected find toggle beside minimap width", m, step, find)
			}
		} else if find.x != m.x || find.y < m.y+m.h {
			t.Fatal("expected find toggle below minimap", m, find)
		}
	}
}

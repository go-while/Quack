package main

// The groups of settings, in tab order.
type settingsGroup int

const (
	appearanceSettings settingsGroup = iota
	editorSettings
	shortcutSettings
	scrollingSettings
	projectSettings
	extensionsSettings
	settingsGroups
)

var settingsTitles = [settingsGroups]string{"Appearance", "Editor", "Shortcuts", "Scrolling", "Project tools", "Extensions"}

var settingsIcons = [settingsGroups]symbol{iconPalette, iconEditor, iconRegular, iconMouse, iconWrench, iconExtension}

const (
	settingsTabInset = 20 // clear of the slanted sides
	settingsTabIcon  = 24 // with the gap before the title
)

// Tabs for a fixed set of groups. They look like the editor's, but can't be
// moved or closed.
type settingsTabs struct {
	view   box
	boxes  [settingsGroups]box
	hidden [2]int // past each end
	narrow bool   // Back keeps only its icon
}

func (a *app) showSettings(group settingsGroup) {
	s := a.settings
	if group == s.group {
		return
	}
	a.stopScroll()
	a.drag = ""
	s.group, s.scroll = group, 0
	s.focus, s.pressed, s.open = 0, 0, false
	s.keys = shortcutPage{}
	if group == extensionsSettings {
		section := installedSection
		if len(a.extensions.installed) == 0 {
			section = discoverSection
		}
		a.extensionSection(section)
	}
	if group == shortcutSettings {
		s.focus = shortcutFilter // ready to type
	}
	s.controls = s.controls[:0] // the next frame places the new ones
	a.paint = true
}

// Fit the tabs between Back and the window buttons. When they don't fit, keep
// the open group centered so that its neighbors stay within reach.
func (a *app) layoutSettingsTabs() {
	t := &a.settings.tabs
	end := a.strip.drag.x
	extent := tabOverlap
	for i, title := range settingsTitles {
		w := a.width(&a.files, title) + settingsTabIcon + 2*settingsTabInset
		t.boxes[i] = box{extent - tabOverlap, tabTop, w, a.barHeight() - tabTop}
		extent += w - tabOverlap
	}
	t.narrow = false
	back := a.backBox()
	if back.x+back.w+extent > end {
		t.narrow = true
		back = a.backBox()
	}
	left := back.x + back.w
	t.view = box{left, 0, max(0, min(extent, end-left)), a.barHeight()}
	open := t.boxes[a.settings.group]
	limit := extent - t.view.w
	offset := clamp(open.x+(open.w-t.view.w)/2, 0, limit)
	t.hidden = [2]int{offset, limit - offset}
	for i := range t.boxes {
		t.boxes[i].x += left - offset
	}
}

func (s *settingsPage) tabAt(x, y int) (settingsGroup, bool) {
	if s.open || !s.tabs.view.has(x, y) {
		return 0, false
	}
	// The open tab is in front. Otherwise each tab overlaps the one on its left.
	if tabContains(s.tabs.boxes[s.group], x, y) {
		return s.group, true
	}
	for i := settingsGroups - 1; i >= 0; i-- {
		if tabContains(s.tabs.boxes[i], x, y) {
			return i, true
		}
	}
	return 0, false
}

func (a *app) drawSettingsTabs() {
	s := a.settings
	hover, over := s.tabAt(a.mx, a.my)
	over = over && !a.popupOpen() && a.drag == ""
	draw := func(i settingsGroup) {
		b := s.tabs.boxes[i]
		text := a.tabFace(b, a.pane, i == s.group, over && i == hover)
		a.icon(settingsIcons[i], b.x+settingsTabInset+8, b.y+b.h/2, text)
		a.label(&a.files, b.x+settingsTabInset+settingsTabIcon, b.y+b.h/2+a.fileBaseline, settingsTitles[i], text)
	}
	view := s.tabs.view
	view.h-- // only the open tab reaches through the divider
	a.clip = view
	for i := settingsGroup(0); i < settingsGroups; i++ {
		if i != s.group {
			draw(i)
		}
	}
	a.clip = s.tabs.view
	draw(s.group)
	a.tabFades(view, s.tabs.hidden)
	a.full()
}

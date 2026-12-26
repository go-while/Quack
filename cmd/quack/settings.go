package main

import "time"

type setting int

const settingsScrollStep = 32

const (
	backToEditor setting = iota + 1
	clearCaches
	fontFamily
	sizeDown
	sizeUp
	heightDown
	heightUp
	interfaceFamily
	interfaceDown
	interfaceUp
	scaleDown
	scaleUp
	showNumbers
	showCurrent
	fontLigatures
	indentGuides
	wordWrapSetting
	smoothCaretBlink
	hideFindOnBlur
	enableLSP
	semanticHighlighting
	showMinimap
	mapNarrower
	mapWider
	bounceEdges
	scrollPastEnd
	speedSlider
	speedDown
	speedUp
	smoothSlider
	smoothDown
	smoothUp
	powerSlider
	powerDown
	powerUp
	autoFetchSetting
	fetchLess
	fetchMore
	firstTheme
	firstKeyboard  setting = 50
	firstAvatar    setting = 60
	firstPreset    setting = 70
	shortcutFilter setting = 99
	firstFont      setting = 100
	firstExtension setting = 1 << 19 // beyond any number of fonts
	firstShortcut  setting = 1 << 20
)

type settingControl struct {
	box
	id setting
}

type settingsPage struct {
	group          settingsGroup
	tabs           settingsTabs
	keys           shortcutPage
	discovery      discoveryPage
	fonts          []fontChoice // for the open menu
	family         setting      // the control that opened it
	controls       []settingControl
	focus, pressed setting
	scroll         position
	height         int
	menu           box
	factorTrack    box
	dragFactor     float64
	autoScale      int // percent, read once from the desktop
	open           bool
	fontIndex      int
	fontScroll     position
	problem        string
	cacheProblem   string
	cachesCleared  bool
}

func (a *app) toggleSettings() {
	a.stopScroll()
	a.drag, a.pressed = "", noButton
	a.paint = true
	if a.settings != nil {
		a.settings = nil
	} else {
		a.settings = &settingsPage{}
	}
	if a.Font != a.prefs.FontSize {
		a.fonts()
	}
}

func (a *app) pageScroll() scrollList {
	topBar := a.barHeight()
	return scrollList{
		header: topBar, pos: &a.settings.scroll, stride: 1, height: a.h - topBar,
		count: a.settings.height, motion: &a.wheel,
	}
}

func (a *app) fontList() scrollList {
	s := a.settings
	return scrollList{header: s.menu.y, pos: &s.fontScroll, stride: fontRow, height: s.menu.h, count: len(s.fonts), motion: &a.wheel}
}

func (a *app) settingsHit(x, y int) setting {
	topBar := a.barHeight()
	s := a.settings
	if !s.open && a.backBox().has(x, y) {
		return backToEditor
	}
	if s.open {
		if s.menu.has(x, y) {
			if x >= s.menu.x+s.menu.w-scrollW && a.fontList().limit() > 0 {
				return 0
			}
			list := a.fontList()
			i := list.index(y)
			if y >= list.origin() && i < len(s.fonts) {
				return firstFont + setting(i)
			}
		}
		return 0
	}
	if y >= topBar {
		if s.group == extensionsSettings {
			if id := s.discovery.tabAt(x, y); id != 0 {
				return id
			}
		}
		for _, c := range s.controls {
			if c.id >= discoverSection && c.id <= registriesSection {
				continue
			}
			if c.has(x, y) && (c.id < firstShortcut || y >= s.keys.listTop) {
				return c.id
			}
		}
	}
	return 0
}

func (s *settingsPage) currentFont(path string) int {
	for i, f := range s.fonts {
		if f.path == path {
			return i
		}
	}
	return 0
}

func (p *preferences) fontPath(family setting) *string {
	if family == interfaceFamily {
		return &p.InterfaceFont
	}
	return &p.FontFile
}

func (a *app) changeSetting(id setting) {
	s, p := a.settings, a.prefs
	s.open = false
	if id >= firstShortcut {
		a.changeShortcut(id)
		return
	}
	if id >= firstExtension {
		a.changeExtensionSetting(id)
		return
	}
	switch {
	case (id == shortcutFilter || id == extensionFilter):
		return
	case id == backToEditor:
		a.toggleSettings()
		return
	case id == clearCaches:
		a.clearCaches()
		return
	case id == fontFamily || id == interfaceFamily:
		s.open, s.family = true, id
		s.fonts = installedFonts(*p.fontPath(id), id == fontFamily)
		s.fontIndex = s.currentFont(*p.fontPath(id))
		s.fontScroll = position(max(0, s.fontIndex-2))
		return
	case id >= firstFont:
		*p.fontPath(s.family) = s.fonts[id-firstFont].path
	case id >= firstPreset:
		p.Shortcuts = shortcutPresets[id-firstPreset]
	case id >= firstAvatar:
		p.GitAvatars = avatarModes[id-firstAvatar]
	case id >= firstKeyboard:
		p.KeyboardMode = keyboardModes[id-firstKeyboard]
	case id >= firstTheme:
		p.Theme = themes[id-firstTheme].name
	case id == sizeDown || id == sizeUp:
		step := fontSizeStep
		if id == sizeDown {
			step = -step
		}
		p.FontSize = fontSize(p.FontSize + step)
	case id == interfaceDown || id == interfaceUp:
		step := fontSizeStep
		if id == interfaceDown {
			step = -step
		}
		p.InterfaceSize = fontSize(p.InterfaceSize + step)
	case id == scaleDown || id == scaleUp:
		if next, ok := a.nextScale(id == scaleUp); ok {
			p.Scale = next
		}
	case id == heightDown || id == heightUp:
		step := 10
		if id == heightDown {
			step = -10
		}
		p.LineHeight = clamp(p.LineHeight+step, 120, 200)
	case id == autoFetchSetting:
		p.AutoFetch = !p.AutoFetch
		a.syncUI.auto = time.Time{}
		a.syncUI.paused = false
	case id == fetchLess || id == fetchMore:
		p.FetchMinutes = clamp(p.FetchMinutes+int(id-fetchLess)*2-1, 1, 120)
		a.syncUI.auto = time.Time{}
	case id == showNumbers:
		p.LineNumbers = !p.LineNumbers
	case id == showCurrent:
		p.HighlightLine = !p.HighlightLine
	case id == fontLigatures:
		p.FontLigatures = !p.FontLigatures
	case id == wordWrapSetting:
		p.WordWrap = !p.WordWrap
	case id == indentGuides:
		p.IndentGuides = !p.IndentGuides
	case id == smoothCaretBlink:
		p.SmoothCaretBlink = !p.SmoothCaretBlink
	case id == hideFindOnBlur:
		p.KeepFind = !p.KeepFind
	case id == enableLSP:
		p.EnableLSP = !p.EnableLSP
	case id == semanticHighlighting:
		p.SemanticHighlighting = !p.SemanticHighlighting
	case id == showMinimap:
		p.Minimap = !p.Minimap
	case id == mapNarrower:
		p.MinimapWidth = max(minMapWidth, p.MinimapWidth-8)
	case id == mapWider:
		p.MinimapWidth = min(maxMapWidth, p.MinimapWidth+8)
	case id == bounceEdges:
		p.OverscrollBounce = !p.OverscrollBounce
	case id == scrollPastEnd:
		p.ScrollPastEnd = !p.ScrollPastEnd
	case id >= speedSlider && id <= powerUp:
		c := p.scrollControl(id)
		v := s.dragFactor
		switch id {
		case c.slider + 1:
			v = *c.value - 0.01
		case c.slider + 2:
			v = *c.value + 0.01
		}
		*c.value = c.clamp(v)
	}
	if p != a.prefs {
		a.applyPreferences(p)
	}
}

func (id setting) slider() bool {
	return id == speedSlider || id == smoothSlider || id == powerSlider
}

func (s *settingsPage) factorAt(c scrollControl, x int) float64 {
	v := float64(x-s.factorTrack.x) / float64(max(1, s.factorTrack.w))
	if c.slider == speedSlider {
		// Reserve half of the speed track for fine adjustments below 1x.
		if v > 0.5 {
			return c.clamp(1 + (2*v-1)*(maxScrollSpeed-1))
		}
		return c.clamp(2 * v)
	}
	return c.clamp(c.low + v*(c.high-c.low))
}

func (a *app) settingsMouse(e event) {
	topBar := a.barHeight()
	s := a.settings
	x, y := e.x, e.y
	button, id := a.strip.hit(x, y), a.settingsHit(x, y)
	group, overTab := s.tabAt(x, y)
	a.paint = true
	switch e.kind {
	case evMouse:
		icon := cursorArrow
		if e.resizeCursor != 0 {
			icon = e.resizeCursor
		} else if !s.open && (button != noButton || id != 0 || overTab) {
			icon = cursorHand
		}
		if (id == shortcutFilter || id == extensionFilter) && !s.open {
			icon = cursorText
		}
		if a.win != nil {
			a.win.pointer(icon)
		}
		if s.pressed.slider() {
			s.dragFactor = s.factorAt(a.prefs.scrollControl(s.pressed), x)
		}
	case evDown:
		if s.open && !s.menu.has(x, y) {
			s.open, s.pressed, s.focus = false, 0, 0
			a.stopScroll()
			return
		}
		if e.button != 1 {
			return
		}
		a.stopScroll()
		// Its own buttons keep the row open until the release.
		if i, part, ok := a.settingsHit(e.x, e.y).shortcut(); !ok || part == editShortcut || shortcutSetting(i, editShortcut) != s.keys.recording {
			a.stopRecording()
		}
		s.focus = 0
		if button == settingsButton {
			a.toggleSettings()
		} else if button != noButton {
			a.pressed = button
		} else if overTab {
			a.showSettings(group)
		} else if id >= discoverSection && id <= registriesSection {
			a.extensionSection(id)
		} else if id == shortcutFilter || id == extensionFilter {
			s.focus = id
			a.clickInput(&s.keys.filter, s.keys.filterBox, e)
		} else if id.slider() {
			s.pressed, s.focus = id, id
			s.dragFactor = s.factorAt(a.prefs.scrollControl(s.pressed), x)
		} else if s.open && s.menu.has(x, y) && x >= s.menu.x+s.menu.w-scrollW && a.fontList().limit() > 0 {
			a.startDrag(a.fontList(), y, "fonts")
		} else if !s.open && y >= topBar && x >= a.w-scrollW {
			a.startDrag(a.pageScroll(), y, "settings")
		} else {
			s.pressed = id
		}
	case evUp:
		if e.button != 1 {
			return
		}
		a.drag = ""
		pressed := s.pressed
		s.pressed = 0
		if a.pressed != noButton {
			a.releaseButton(x, y)
		} else if pressed.slider() {
			// Commit once on release instead of syncing settings on every pixel.
			s.dragFactor = s.factorAt(a.prefs.scrollControl(pressed), x)
			a.changeSetting(pressed)
		} else if id != 0 && id == pressed {
			a.changeSetting(id)
		}
	}
}

func (a *app) revealSetting(id setting) {
	s, view := a.settings, a.pageScroll()
	for _, c := range s.controls {
		if c.id != id {
			continue
		}
		y := view.offset() + c.y - view.header
		above := 8
		if id == shortcutFilter || id == extensionFilter {
			y, above = s.keys.filterTop+8, 0
		} else if id >= firstShortcut {
			above += s.keys.filterBox.h + 22 // clear of the filter
		}
		a.revealRange(view, y-above, y+c.h+8, 0)
		return
	}
}

func (a *app) settingsKey(e event) {
	s := a.settings
	if e.ctrl && e.key == "Q" {
		a.quit = true
		return
	}
	if e.ctrl && e.key == "Tab" {
		step := settingsGroup(1)
		if e.shift {
			step = settingsGroups - 1
		}
		a.showSettings((s.group + step) % settingsGroups)
		return
	}
	if e.ctrl && isTabNumber(e.key) {
		if group := settingsGroup(e.key[0] - '1'); group < settingsGroups {
			a.showSettings(group)
		}
		a.keys.skipText = e.key // which would end up in the filter
		return
	}
	if s.open {
		s.pressed = 0
		switch e.key {
		case "Escape", "Tab":
			s.open = false
			a.stopScroll()
		case "Return", "Keypad Enter", "Space":
			a.changeSetting(firstFont + setting(s.fontIndex))
		case "Up", "Down", "PageUp", "PageDown", "Home", "End":
			list := a.fontList()
			page := e.pageDirection() * list.pageRows()
			switch e.key {
			case "Up":
				s.fontIndex = (s.fontIndex + len(s.fonts) - 1) % len(s.fonts)
			case "Down":
				s.fontIndex = (s.fontIndex + 1) % len(s.fonts)
			case "PageUp", "PageDown":
				s.fontIndex = list.visibleRow(s.fontIndex) + page
			case "Home":
				s.fontIndex = 0
			case "End":
				s.fontIndex = len(s.fonts) - 1
			}
			s.fontIndex = clamp(s.fontIndex, 0, len(s.fonts)-1)
			if page != 0 {
				a.scrollPage(list, page)
			} else {
				a.revealRow(list, s.fontIndex, 0)
			}
			s.focus = s.family
		}
		return
	}
	if a.shortcutKey(e) {
		return
	}
	view := a.pageScroll()
	if s.focus.slider() {
		switch e.key {
		case "Left", "Right", "Home", "End":
			c := a.prefs.scrollControl(s.focus)
			switch e.key {
			case "Left":
				s.dragFactor = *c.value - 0.01
			case "Right":
				s.dragFactor = *c.value + 0.01
			case "Home":
				s.dragFactor = c.low
			case "End":
				s.dragFactor = c.high
			}
			a.changeSetting(s.focus)
			return
		case "Return", "Keypad Enter", "Space":
			return
		}
	}
	switch e.key {
	case "Up":
		a.scrollTo(view, view.destination()-settingsScrollStep)
	case "Down":
		a.scrollTo(view, view.destination()+settingsScrollStep)
	case "PageUp", "PageDown":
		a.scrollPage(view, e.pageDirection()*view.pageRows())
	case "Home":
		a.scrollTo(view, 0)
	case "End":
		a.scrollTo(view, float64(view.limit()))
	case "Tab", "Left", "Right":
		n := len(s.controls)
		if n == 0 {
			return
		}
		next := 0
		for i, c := range s.controls {
			if s.focus == c.id {
				next = (i + 1) % n
				if e.shift || e.key == "Left" {
					next = (i + n - 1) % n
				}
				break
			}
		}
		s.focus = s.controls[next].id
		a.revealSetting(s.focus)
	case "Return", "Keypad Enter", "Space":
		if s.focus != 0 {
			a.changeSetting(s.focus)
		}
	}
}

package main

import (
	"math"
	"strconv"
)

const fontRow = keyRow

func (a *app) control(id setting, b box) bool {
	s := a.settings
	s.controls = append(s.controls, settingControl{b, id})
	if !s.open && id == s.focus {
		if id == fontFamily || id == interfaceFamily || id == clearCaches || id >= firstTheme && id != shortcutFilter && id != extensionFilter && id < firstShortcut {
			a.focusRing(b, actionRadius)
		}
		return true
	}
	return !s.open && a.picker == nil && a.my >= a.barHeight() && b.has(a.mx, a.my) && (id < firstShortcut || a.my >= s.keys.listTop)
}

const (
	settingsTop = 28
	warningH    = 34
	settingsEnd = 24
	toggleH     = 44
	minimapGap  = 10 // keeps the hint clear of the stepper
	hintH       = 16 // below the label of a toggle
	sliderH     = 68
	fontsH      = 76
	avatarsH    = 140
	cachesH     = 60
)

type settingToggle struct {
	id    setting
	label string
	hint  string // explains a less obvious label
	on    bool
}

func (t settingToggle) height() int {
	if t.id == showMinimap {
		return toggleH + hintH + minimapGap
	}
	if t.hint != "" {
		return toggleH + hintH
	}
	return toggleH
}

// The space for one group of settings. Drawing a row moves y below it.
type settingsColumn struct {
	x, y, w int
	columns int
}

func (c settingsColumn) gap() int {
	if c.w < 580 {
		return 8
	}
	return 12
}

// A toggle and the value it controls share a row when they fit.
func (c settingsColumn) pairH(item settingToggle) int {
	if c.columns == 1 {
		return item.height() + toggleH
	}
	return item.height()
}

func (c settingsColumn) togglesH(items []settingToggle) int {
	h := 0
	for i := 0; i < len(items); i += c.columns {
		h += c.rowH(items, i)
	}
	return h
}

// The height of the row that starts at item i.
func (c settingsColumn) rowH(items []settingToggle, i int) int {
	h := 0
	for _, item := range items[i:min(i+c.columns, len(items))] {
		h = max(h, item.height())
	}
	return h
}

func (a *app) editorToggles() []settingToggle {
	return []settingToggle{
		{showNumbers, "Line numbers", "", a.prefs.LineNumbers},
		{showCurrent, "Highlight current line", "", a.prefs.HighlightLine},
		{fontLigatures, "Code ligatures", "Joins symbols like != and =>", a.prefs.FontLigatures},
		{wordWrapSetting, "Word wrap", "Continues long lines on the next row", a.prefs.WordWrap},
		{indentGuides, "Indent guides", "Vertical lines that mark nested code", a.prefs.IndentGuides},
		{smoothCaretBlink, "Smooth caret blinking", "Fades the text cursor in and out", a.prefs.SmoothCaretBlink},
		{showMinimap, "Minimap", "File overview beside the code", a.prefs.Minimap},
		{hideFindOnBlur, "Hide find/replace on blur", "Off keeps it open until you close it", !a.prefs.KeepFind},
	}
}

func (a *app) projectToggles() []settingToggle {
	return []settingToggle{
		{enableLSP, "Language servers (LSP)", "Shows errors and hover details", a.prefs.EnableLSP},
		{semanticHighlighting, "Semantic highlighting", "Colors names by their meaning", a.prefs.SemanticHighlighting},
	}
}

func (a *app) fetchToggle() settingToggle {
	return settingToggle{autoFetchSetting, "Git auto-fetch", "Checks for new remote commits", a.prefs.AutoFetch}
}

func (a *app) scrollingToggles() []settingToggle {
	return []settingToggle{
		{bounceEdges, "Overscroll bounce", "Springs back from past an edge", a.prefs.OverscrollBounce},
		{scrollPastEnd, "Scroll past last line", "Lets the last line move up to the top", a.prefs.ScrollPastEnd},
	}
}

func (a *app) previewHeight() int { return 4*a.lh + 32 }

// The scroll range has to be known before anything is drawn.
func (a *app) settingsHeight(c settingsColumn) int {
	h := a.settings.top() + settingsEnd
	switch a.settings.group {
	case appearanceSettings:
		return h + 162 + 2*fontsH + a.previewHeight()
	case editorSettings:
		return h + c.togglesH(a.editorToggles())
	case shortcutSettings:
		return h + a.shortcutsHeight(c)
	case extensionsSettings:
		return h + a.extensionsHeight(c)
	case scrollingSettings:
		h += c.togglesH(a.scrollingToggles()) + 2*sliderH
		if a.cadence.discrete {
			h += sliderH
		}
		if a.win != nil && a.win.touchpadSource != "" {
			h += 22
		}
		return h
	}
	return h + c.togglesH(a.projectToggles()) + c.pairH(a.fetchToggle()) + avatarsH + cachesH
}

func (a *app) settingsView() {
	topBar := a.barHeight()
	s := a.settings
	s.controls = s.controls[:0]
	a.fill(0, 0, a.w, a.h, a.pane)
	a.fill(0, 0, a.w, topBar, a.top)
	a.fill(0, topBar-1, a.w, 1, a.border)
	a.strip, _ = layoutBar(a.w, a.Width, topBar, false, a.frameStyle())
	a.layoutSettingsTabs()
	left := s.tabs.view.x + s.tabs.view.w
	a.strip.drag = box{left, 0, a.strip.buttons[settingsButton].x - left, topBar}
	col := a.dim
	if a.settingsHit(a.mx, a.my) == backToEditor {
		col = a.blue
		if s.pressed == backToEditor {
			col = a.fg
		}
	}
	back := a.backBox()
	a.icon(iconBack, back.x+23, topBar/2, col)
	if !s.tabs.narrow {
		a.text(back.x+42, topBar/2+5, "Back to editor", col)
	}
	a.drawSettingsTabs()
	a.drawButtons()

	w := min(810, a.w-48)
	c := settingsColumn{x: (a.w - w) / 2, w: w, columns: 2}
	if w < 540 {
		c.columns = 1
	}
	if !a.cadence.discrete && s.focus >= powerSlider && s.focus <= powerUp {
		s.focus = 0
	}
	s.height = a.settingsHeight(c)
	view := a.pageScroll()
	a.setDragArea(a.strip.drag)
	view.bound()
	a.shiftY = view.shift(a.scale)
	c.y = view.origin()
	a.clip = box{0, topBar, a.w, a.h - topBar}
	a.settingsWarning(c)
	c.y += s.top()
	var menu box
	switch s.group {
	case appearanceSettings:
		menu = a.appearanceSettings(c)
	case editorSettings:
		a.editorSettings(c)
	case shortcutSettings:
		a.shortcutSettings(c)
	case scrollingSettings:
		a.scrollingSettings(c)
	case projectSettings:
		a.projectSettings(c)
	case extensionsSettings:
		a.extensionSettings(c)
	}
	a.shiftY = scrollShift{}
	track := box{a.w - scrollW, topBar, scrollW, view.height}
	a.drawScrollbar(view, a.w, a.drag == "settings" || !s.open && track.has(a.mx, a.my))
	if s.open {
		a.fontMenu(menu)
	}
	a.full()
}

// A failed save or cleanup shows above every group.
func (s *settingsPage) warning() string {
	if s.cacheProblem != "" {
		return s.cacheProblem
	}
	return s.problem
}

func (s *settingsPage) top() int {
	if s.warning() != "" {
		return settingsTop + warningH
	}
	return settingsTop
}

func (a *app) settingsWarning(c settingsColumn) {
	if problem := a.settings.warning(); problem != "" {
		a.badge(c.x+11, c.y+settingsTop+7, 11, iconWarning, a.red)
		a.note(c.x+29, c.y+settingsTop+12, a.fitName(&a.small, problem, c.w-29), a.red)
	}
}

// Returns the field of the open font menu.
func (a *app) appearanceSettings(c settingsColumn) (menu box) {
	s, gap := a.settings, c.gap()
	a.text(c.x, c.y+12, "Color theme", a.fg)
	for i := range themes {
		left := c.x + i*(c.w+gap)/len(themes)
		right := c.x + (i+1)*(c.w+gap)/len(themes) - gap
		a.themeTile(i, box{left, c.y + 25, right - left, 103})
	}
	c.y += 162
	stepW := clamp(c.w/4, 132, 180)
	row := func(id setting, label, name string) (first, second box) {
		field := box{c.x, c.y + 16, c.w - 2*(stepW+gap), 38}
		a.text(field.x, field.y-13, label, a.fg)
		over := a.control(id, field)
		if s.open && s.family == id {
			a.well(field, actionRadius, a.blue, true)
			menu = field
		} else {
			a.actionFace(field, actionRadius, plainAction, over, s.pressed == id)
		}
		if name == "" {
			name = "Default"
		}
		a.text(field.x+12, field.y+24, a.fitName(&a.ui, name, field.w-42), a.fg)
		a.icon(iconDown, field.x+field.w-18, field.y+19, a.dim)
		c.y += fontsH
		first = box{field.x + field.w + gap, field.y, stepW, field.h}
		second = first
		second.x += stepW + gap
		return first, second
	}
	size, scale := row(interfaceFamily, "Interface font", a.sansName)
	sizeStepper := func(b box, id setting, label string, px float64) {
		a.stepper(b, id, label, strconv.FormatFloat(px, 'f', -1, 64)+" px", px > minFontSize, px < maxFontSize)
	}
	sizeStepper(size, interfaceDown, "Interface size", a.prefs.InterfaceSize)
	a.scaleStepper(scale)
	size, height := row(fontFamily, "Code font", a.monoName)
	sizeStepper(size, sizeDown, "Code size", a.prefs.FontSize)
	a.stepper(height, heightDown, "Line height", strconv.Itoa(a.prefs.LineHeight)+"%", a.prefs.LineHeight > 120, a.prefs.LineHeight < 200)
	a.preview(box{c.x, c.y, c.w, a.previewHeight()})
	return menu
}

func (a *app) editorSettings(c settingsColumn) {
	a.settingToggles(&c, a.editorToggles())
}

func (a *app) minimapRow(b box, item settingToggle) {
	// The width sits beside the switch it belongs to, above the hint.
	mw := a.prefs.MinimapWidth
	hint := item.hint
	item.hint = ""
	w := 46 + a.width(&a.ui, item.label) + 16
	a.toggleRow(box{b.x, b.y, w, 40}, item)
	a.stepper(box{b.x + w, b.y + 1, 136, 38}, mapNarrower, "", strconv.Itoa(mw)+" px", item.on && mw > minMapWidth, item.on && mw < maxMapWidth)
	a.toggleHint(box{b.x, b.y + minimapGap, b.w, 40}, hint)
}

func (a *app) scrollingSettings(c settingsColumn) {
	a.settingToggles(&c, a.scrollingToggles())
	slider := func(id setting, label, hint string) {
		a.scrollSlider(box{c.x, c.y, c.w, 38}, id, label, hint)
		c.y += sliderH
	}
	slider(speedSlider, "Scroll speed", "0 = instant, one line per step    ·    1 = normal    ·    2 = double")
	slider(smoothSlider, "Smooth factor", "Higher values reach the target faster. At 1, scrolling is immediate.")
	if a.cadence.discrete {
		slider(powerSlider, "Adaptive power", "Higher values slow gentle swipes and boost fast ones. 0 = fixed speed.")
	}
	if a.win != nil && a.win.touchpadSource != "" {
		a.note(c.x, c.y+10, a.win.scrollInfo(a.cadence), a.dim)
	}
}

func (a *app) projectSettings(c settingsColumn) {
	gap := c.gap()
	a.settingToggles(&c, a.projectToggles())
	minutes := a.prefs.FetchMinutes
	a.pairedSetting(&c, a.fetchToggle(), fetchLess, "Fetch interval", strconv.Itoa(minutes)+" min", minutes > 1, minutes < 120)
	a.text(c.x, c.y+25, "Git avatars", a.fg)
	for i, line := range []string{
		"Author pictures in the graph, file history, commit details and blame.",
		"Local initials are drawn by Quack, without going online.",
		"Remote avatars come from the Git host in the repository's remote.",
		"If missing, Quack sends Gravatar a hash of the email, then uses initials.",
	} {
		a.note(c.x, c.y+43+16*i, a.fitName(&a.small, line, c.w), a.dim)
	}
	bw := min(170, (c.w-2*gap)/3)
	for i, mode := range avatarModes {
		b := box{c.x + i*(bw+gap), c.y + 102, bw, 38}
		id := firstAvatar + setting(i)
		a.actionButton(b, mode, chosenAction(mode == a.prefs.GitAvatars), a.control(id, b), a.settings.pressed == id)
	}
	c.y += avatarsH
	a.cachesSetting(c)
}

func (a *app) cachesSetting(c settingsColumn) {
	label := "Clear caches"
	if a.clearingCaches != nil {
		label = "Clearing…"
	} else if a.settings.cachesCleared {
		label = "Caches cleared"
	}
	a.text(c.x, c.y+34, "Caches", a.fg)
	a.note(c.x, c.y+52, a.fitName(&a.small, "Rebuilds display data and removes saved avatars.", c.w-186), a.dim)
	b := box{c.x + c.w - 170, c.y + 16, 170, 38}
	a.actionButton(b, label, plainAction, a.control(clearCaches, b), a.settings.pressed == clearCaches)
}

func (a *app) settingToggles(c *settingsColumn, items []settingToggle) {
	w := c.w / c.columns
	for i, item := range items {
		b := box{c.x + i%c.columns*w, c.y, w, item.height() - 4}
		if item.id == showMinimap {
			a.minimapRow(b, item)
		} else if item.id == semanticHighlighting && !a.prefs.EnableLSP {
			a.inactiveToggle(b, item)
		} else {
			a.toggleRow(b, item)
		}
		if i%c.columns == c.columns-1 || i == len(items)-1 {
			c.y += c.rowH(items, i-i%c.columns)
		}
	}
}

func (a *app) pairedSetting(c *settingsColumn, item settingToggle, less setting, detail, value string, lower, higher bool) {
	a.toggleRow(box{c.x, c.y, c.w / c.columns, item.height() - 4}, item)
	b := box{c.x + c.w - 136, c.y + 1, 136, 38}
	left := max(c.x+c.w/2, b.x-16-a.width(&a.ui, detail))
	if c.columns == 1 {
		b.y += item.height()
		left = c.x + 46
	}
	color := a.fg
	if !item.on {
		color = a.muted
	}
	a.text(left, b.y+24, detail, color)
	a.stepper(b, less, "", value, item.on && lower, item.on && higher)
	c.y += c.pairH(item)
}

func (a *app) scrollSlider(b box, id setting, label, hint string) {
	s := a.settings
	control := a.prefs.scrollControl(id)
	value := *control.value
	if s.pressed == id {
		value = s.dragFactor
	}
	c := a.blue
	a.text(b.x, b.y+24, label, a.fg)
	a.note(b.x, b.y+56, hint, a.dim)
	steps := box{b.x + b.w - 136, b.y, 136, b.h}
	track := box{b.x + 152, b.y, steps.x - b.x - 180, b.h}
	s.factorTrack = track
	active := a.control(id, box{track.x - 10, b.y, track.w + 20, b.h})
	v := (value - control.low) / (control.high - control.low)
	if id == speedSlider {
		v = value / 2
		if value > 1 {
			v = (1 + (value-1)/(maxScrollSpeed-1)) / 2
		}
	}
	x := track.x + int(math.Round(v*float64(track.w)))
	y := b.y + b.h/2
	a.well(box{track.x, y - 3, track.w, 6}, 3, a.thumb, false)
	a.rounded(box{track.x, y - 2, x - track.x, 4}, 2, c)
	if active || s.pressed == id {
		a.rounded(box{x - 12, y - 12, 24, 24}, 12, c.opacity(75))
	}
	a.accentFace(box{x - 9, y - 9, 18, 18}, 9, c, s.pressed == id)
	a.stepper(steps, id+1, "", strconv.FormatFloat(value, 'f', 2, 64), value > control.low, value < control.high)
}

func (a *app) themeTile(i int, b box) {
	t := &themes[i]
	selected := a.prefs.Theme == t.name
	edge, n := a.border, 1
	id := firstTheme + setting(i)
	if a.control(id, b) {
		edge = a.dim
	}
	if selected {
		edge, n = a.blue, 2
		a.halo(b, 9, 3, edge.opacity(38))
	}
	if a.settings.pressed == id {
		b.y++
	} else {
		a.rounded(box{b.x, b.y + 2, b.w, b.h}, 9, ink(0).opacity(70))
	}
	inner, r := a.bordered(b, 9, n, edge, t.bg)
	a.lightPixels(inner, r, t.blue.opacity(45))
	// A miniature code sample uses each theme's own syntax colors.
	unit := (b.w - 26) / 25
	x, y := b.x+13, b.y+12
	for j, c := range []ink{t.purple, t.function, t.green, t.teal, t.gold} {
		offset := 0
		if j > 0 && j < 4 {
			offset = 3 * unit
		}
		w := []int{6, 9, 5, 8, 7}[j] * unit
		a.rounded(box{x + offset, y + j*10, w, 4}, 2, c)
		a.rounded(box{x + offset + w + 4, y + j*10, []int{11, 5, 10, 4, 0}[j] * unit, 4}, 2, []ink{t.function, t.gold, t.dim, t.green, t.fg}[j])
	}
	// Stay inside the outline at fractional scales too.
	line := a.drawRect(box{b.x, b.y + 66, b.w, 1})
	row := box{inner.x, line.y, inner.w, inner.y + inner.h - line.y}
	a.roundedPixels(row, r, t.pane)
	a.emit(row.x, row.y, row.w, r, -1, 0, t.pane)
	a.emit(row.x, row.y, row.w, max(1, line.h), -1, 0, t.border)
	if selected {
		a.accentFace(box{b.x + b.w - 29, b.y + 73, 21, 21}, 10, t.blue, false)
		a.icon(iconCheck, b.x+b.w-19, b.y+83, t.bg)
	}
	if b.w < 132 {
		a.note(b.x+9, b.y+88, t.name, t.fg)
	} else {
		a.text(b.x+13, b.y+89, t.name, t.fg)
	}
}

func (a *app) stepper(b box, id setting, label, value string, lower, higher bool) {
	a.text(b.x, b.y-13, label, a.fg)
	a.well(b, actionRadius, a.border, false)
	for i, icon := range []symbol{iconMinus, iconPlus} {
		k := box{b.x + i*(b.w-36), b.y, 36, b.h}
		on := (lower || higher) && a.control(id+setting(i), k)
		c := a.fg
		if i == 0 && !lower || i == 1 && !higher {
			c = a.thumb
		} else {
			a.buttonFace(k.inset(3), 5, a.buttonBase(on), a.settings.pressed == id+setting(i))
			if on {
				c = a.blue
			}
		}
		a.icon(icon, k.x+18, b.y+19, c)
	}
	color := a.fg
	if !lower && !higher {
		color = a.muted
	}
	a.textIn(b, value, color)
}

// The next step, and whether the window can use it.
func (a *app) nextScale(up bool) (int, bool) {
	if a.win == nil || scaleOverride() > 0 {
		return a.prefs.Scale, false
	}
	s, now := a.settings, a.win.layoutScale.percent()
	if s.autoScale == 0 {
		s.autoScale = a.win.autoScale()
	}
	from := a.prefs.Scale
	if from > 0 {
		from = now // smaller than the setting when the display is
	}
	next := stepScale(from, s.autoScale, up)
	if next == 0 {
		return 0, true
	}
	want := scale(next) / 100
	return next, next != now && (!up || want.fit(a.win.displayArea()) == want)
}

func (a *app) scaleStepper(b box) {
	value := "Auto"
	if v := scaleOverride(); v > 0 {
		value = strconv.Itoa(scale(v).percent()) + "%"
	} else if a.prefs.Scale > 0 && a.win != nil {
		value = strconv.Itoa(a.win.layoutScale.percent()) + "%"
	}
	_, lower := a.nextScale(false)
	_, higher := a.nextScale(true)
	a.stepper(b, scaleDown, "Scale", value, lower, higher)
}

func (a *app) toggleRow(b box, item settingToggle) {
	c := a.fg
	over := a.control(item.id, b)
	if over {
		c = a.blue
	}
	track := box{b.x, b.y + 10, 36, 20}
	a.toggleSwitch(track, item.on, over, a.settings.pressed == item.id)
	a.text(b.x+46, b.y+25, item.label, c)
	a.toggleHint(b, item.hint)
}

func (a *app) toggleHint(b box, hint string) {
	if hint != "" {
		a.note(b.x+46, b.y+43, a.fitName(&a.small, hint, b.w-54), a.dim)
	}
}

// Semantic highlighting comes from a language server. Without one, show
// what it needs. The knob keeps the saved choice.
func (a *app) inactiveToggle(b box, item settingToggle) {
	a.switchFace(box{b.x, b.y + 10, 36, 20}, item.on, false, a.border, a.muted)
	a.toggleHint(b, item.hint)
	x := a.text(b.x+46, b.y+25, item.label, a.dim) + 12
	hints := []string{"Requires LSP"}
	if item.on {
		hints = []string{"Saved on · LSP off", "Requires LSP"}
	}
	for _, hint := range hints {
		if x+a.width(&a.small, hint) < b.x+b.w {
			a.note(x, b.y+24, hint, a.muted)
			return
		}
	}
}

func (a *app) toggleSwitch(track box, on, over, pressed bool) {
	fill, knob := a.thumb, a.fg
	if on {
		fill, knob = a.blue, a.bg
	}
	if over {
		a.halo(track, 10, 2, a.blue.opacity(53))
	}
	a.switchFace(track, on, pressed, fill, knob)
}

func (a *app) switchFace(track box, on, pressed bool, fill, knob ink) {
	a.rounded(track, 10, fill)
	a.light(track, 10, ink(0).opacity(95))
	dot := box{track.x + 2, track.y + 2, 16, 16}
	if on {
		dot.x += 16
	}
	a.buttonFace(dot, 8, knob, pressed)
}

func (a *app) preview(b box) {
	a.outlined(b, 8, a.border, a.bg)
	a.light(box{b.x + 1, b.y + 1, b.w - 2, 15}, 7, ink(0).opacity(45))
	old := a.clip
	a.clip.x, a.clip.w = b.x+12, b.w-24
	for i, line := range []string{"const greet = name => {", "    const message = \"Hello 🦆\"", "    if (name != null) print(message, name)", "}"} {
		y := b.y + 16 + i*a.lh
		baseline := y + a.codeBaseline(a.prefs.FontSize)
		if i == 1 && a.prefs.HighlightLine {
			a.fill(b.x, y, b.w, a.lh, a.lineBG)
		}
		x := b.x + 20
		if a.prefs.LineNumbers {
			c := a.muted
			if i == 1 {
				c = a.fg
			}
			a.char(&a.code, rune('1'+i), x, baseline, c)
			x += a.cw + 18
		}
		if a.prefs.IndentGuides {
			a.drawGuides(x, y, 4, indentDepth([]byte(line), 4))
		}
		a.codeText([]byte(line), x, x, baseline, 4, syntax{kind: jsCode}, true)
	}
	a.clip = old
}

func (a *app) fontMenu(field box) {
	topBar := a.barHeight()
	s := a.settings
	above, below := field.y-topBar-12, a.h-field.y-field.h-12
	n := min(8, len(s.fonts), max(1, max(above, below)/fontRow))
	b := box{field.x, field.y + field.h + 5, field.w, n * fontRow}
	if below < b.h {
		b.y = field.y - 5 - b.h
	}
	s.menu = b
	list := a.fontList()
	list.bound()
	a.panel(b.inset(-4), 9)
	current := s.currentFont(*a.prefs.fontPath(s.family))
	old := a.clip
	a.clip = b
	if list.limit() > 0 {
		a.clip.w -= scrollW
	}
	a.shiftY = list.shift(a.scale)
	for i := list.index(b.y - 1); i < len(s.fonts); i++ {
		r := box{b.x, list.origin() + i*fontRow, a.clip.w, fontRow}
		if r.y > b.y+b.h {
			break
		}
		c := a.fg
		if i == current {
			c = a.blue
		}
		row := box{r.x + 1, r.y, r.w - 2, r.h}
		keyboard := s.focus == fontFamily && i == s.fontIndex
		if keyboard || row.has(a.mx, a.my) && b.has(a.mx, a.my) {
			a.menuHighlight(row, a.blue, keyboard, s.pressed == firstFont+setting(i))
		}
		if i == current {
			a.icon(iconCheck, r.x+17, r.y+r.h/2, c)
		}
		a.text(r.x+33, r.y+r.h/2+5, a.fitName(&a.ui, s.fonts[i].name, r.w-50), c)
	}
	a.shiftY = scrollShift{}
	a.clip = old
	a.drawScrollbar(list, b.x+b.w, a.drag == "fonts" || b.has(a.mx, a.my) && a.mx >= b.x+b.w-scrollW)
}

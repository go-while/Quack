package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsPage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir()) // exercise the system font paths without fontconfig
	a := scrollApp()
	a.win = &window{pixelScale: 1}
	a.palette = &themes[0]
	a.Font = 16
	a.focus = "code"
	a.strip, _ = layoutBar(a.w, a.Width, bar, true, customFrame)
	gear := a.strip.buttons[settingsButton]
	if gear.x+gear.w != a.strip.buttons[minimizeButton].x {
		t.Fatal("gear must be beside minimize")
	}
	for _, kind := range []int{evDown, evUp} {
		a.mouse(event{kind: kind, x: gear.x + 10, y: 15, button: 1})
	}
	if a.settings == nil {
		t.Fatal("settings not opened")
	}
	root := a.doc().root
	a.typed("should not edit")
	a.key(event{key: "Delete"})
	a.key(event{key: "W", ctrl: true})
	a.changeSetting(firstTheme + 1)
	a.changeSetting(fontFamily)
	a.changeSetting(firstFont + setting(a.settings.currentFont(dejavuMonoPath)))
	a.changeSetting(sizeUp)
	a.changeSetting(sizeUp)
	a.changeSetting(heightUp)
	a.changeSetting(showNumbers)
	a.changeSetting(showCurrent)
	a.changeSetting(fontLigatures)
	a.changeSetting(indentGuides)
	a.changeSetting(speedSlider)
	a.changeSetting(smoothCaretBlink)
	p, err := loadPreferences()
	must(t, err)
	if p != a.prefs || p.Theme != "Monokai" || p.FontFile != dejavuMonoPath || p.FontSize != 17 || p.LineHeight != 160 || p.LineNumbers || p.HighlightLine || p.FontLigatures || p.IndentGuides || p.ScrollSpeed != 0 || p.SmoothCaretBlink {
		t.Fatal("saved preferences", p)
	}
	if a.name != "Monokai" || a.Font != 17 || a.lh != 28 || a.gutter() != 16 || a.monoName != "DejaVu Sans Mono" {
		t.Fatal("live preview", a.monoName, a.lh)
	}
	a.key(event{key: "Escape"})
	if a.settings == nil {
		t.Fatal("Escape should not close Settings")
	}
	a.key(event{ctrl: true, key: ","})
	if a.settings != nil || a.doc() == nil || a.doc().root != root || a.focus != "code" {
		t.Fatal("settings modified the editor")
	}
	a.scroll(event{x: a.Width + 30, dy: -1})
	if a.scrolling() || a.editorList().offset() != a.lh {
		t.Fatal("instant line scrolling")
	}
}

func TestSettingsDefaultsAndZoom(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p, err := loadPreferences()
	must(t, err)
	if p != defaults() {
		t.Fatal(p)
	}
	s := session{Font: 20}
	s.setFontBase(16)
	if s.Font != 20 {
		t.Fatal("lost zoom from old session")
	}
	s.setFontBase(18)
	if s.Font != 18 {
		t.Fatal("new default not applied")
	}
	must(t, p.save())
	path, err := settingsPath()
	must(t, err)
	must(t, os.WriteFile(path, []byte("{\"FontSize\":500,\"Theme\":\"missing\",\"LineHeight\":0}"), 0600))
	p, err = loadPreferences()
	must(t, err)
	if p.FontSize != 36 || p.InterfaceSize != 36 || p.LineHeight != 120 || p.Theme != "Quack" || !p.LineNumbers || !p.FontLigatures || !p.IndentGuides || !p.SmoothCaretBlink || p.ScrollSpeed != 1 || !p.OverscrollBounce || !p.ScrollPastEnd {
		t.Fatal(p)
	}
}

func TestHalfFontSizes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, dpi := range []scale{1, 1.25, 1.7, 2} {
		must(t, defaults().save())
		a := scrollApp()
		a.win = &window{pixelScale: dpi}
		a.settings = &settingsPage{}
		a.Font = a.prefs.FontSize
		a.fonts()
		code, files := a.codePx, a.files.Metrics().Height
		if code != float64(dpi.px(16)) {
			t.Fatal("whole size", dpi, code)
		}
		a.changeSetting(sizeUp)
		a.changeSetting(interfaceUp)
		p, err := loadPreferences()
		must(t, err)
		if p != a.prefs || p.FontSize != 16.5 || p.InterfaceSize != 16.5 || a.Font != 16.5 {
			t.Fatal("saved sizes", dpi, p.FontSize, p.InterfaceSize, a.Font)
		}
		if a.codePx <= code || a.codePx >= float64(dpi.px(17)) || a.files.Metrics().Height < files {
			t.Fatal("the step doesn't show", dpi, code, a.codePx)
		}
		a.changeSetting(sizeDown)
		a.changeSetting(interfaceDown)
		if a.prefs != defaults() || a.codePx != code {
			t.Fatal("step back", dpi, a.prefs)
		}
	}
	if fontSize(16.3) != 16.5 || fontSize(9.5) != 10 || fontSize(36.5) != 36 {
		t.Fatal("sizes in between")
	}
}

// Earlier releases stored whole sizes and fail to open a project otherwise.
func TestSessionFontSize(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	s, err := openSession(root)
	must(t, err)
	path := s.state
	s.close()
	must(t, os.WriteFile(path, []byte(`{"Font":20,"FontBase":18}`), 0600))
	s, err = openSession(root)
	must(t, err)
	if s.Font != 20 || s.FontBase != 18 {
		t.Fatal("earlier session", s.Font, s.FontBase)
	}
	s.Font, s.FontBase = 16.5, 17.5
	data, err := json.Marshal(s)
	must(t, err)
	s.close()
	var old struct{ Font, FontBase int }
	if err = json.Unmarshal(data, &old); err != nil || old.Font != 0 {
		t.Fatal("not readable by an earlier release", old, err)
	}
	must(t, os.WriteFile(path, data, 0600))
	s, err = openSession(root)
	must(t, err)
	defer s.close()
	if s.Font != 16.5 || s.FontBase != 17.5 {
		t.Fatal("lost the size", s.Font, s.FontBase)
	}
}

func TestMinimapSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := scrollApp()
	a.Font = a.prefs.FontSize
	a.settings = &settingsPage{}
	if !a.prefs.Minimap || a.prefs.MinimapWidth != 104 {
		t.Fatal("minimap defaults", a.prefs)
	}
	a.changeSetting(mapWider)
	a.changeSetting(showMinimap)
	p, err := loadPreferences()
	must(t, err)
	if p.Minimap || p.MinimapWidth != 112 {
		t.Fatal("saved minimap settings", p)
	}
	a.changeSetting(showMinimap)
	a.changeSetting(mapNarrower)
	if a.mapWidth() != 104 {
		t.Fatal("restored minimap width", a.mapWidth())
	}
}

func TestScrollControls(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := scrollApp()
	a.Font = a.prefs.FontSize
	a.settings = &settingsPage{factorTrack: box{50, 90, 300, 38}}
	a.settings.controls = []settingControl{{a.settings.factorTrack, speedSlider}}
	if a.settings.factorAt(a.prefs.scrollControl(speedSlider), 200) != 1 || a.settings.factorAt(a.prefs.scrollControl(speedSlider), 275) != 5.5 {
		t.Fatal("expected normal speed at the midpoint and faster speeds on the right")
	}
	a.mouse(event{kind: evDown, x: 68, y: 105, button: 1})
	a.mouse(event{kind: evUp, x: 134, y: 105, button: 1})
	if a.prefs.ScrollSpeed != 0.56 {
		t.Fatal("slider", a.prefs.ScrollSpeed)
	}
	a.key(event{key: "Right"})
	a.changeSetting(bounceEdges)
	a.changeSetting(scrollPastEnd)
	p, err := loadPreferences()
	must(t, err)
	if p.ScrollSpeed != 0.57 || p.OverscrollBounce || p.ScrollPastEnd {
		t.Fatal("saved scroll settings", p)
	}
	a.key(event{key: "Home"})
	a.changeSetting(speedDown)
	if a.prefs.ScrollSpeed != 0 {
		t.Fatal("minimum")
	}
	a.key(event{key: "End"})
	a.changeSetting(speedUp)
	if a.prefs.ScrollSpeed != maxScrollSpeed {
		t.Fatal("maximum")
	}
	path, err := settingsPath()
	must(t, err)
	for _, tt := range []struct {
		json string
		want float64
	}{
		{`{"ScrollFactor":0.1,"SmoothScroll":true}`, 1},
		{`{"ScrollFactor":0.8,"SmoothScroll":false}`, 0},
		{`{"SmoothScroll":false,"ScrollSpeed":2.5}`, 2.5},
		{`{"ScrollSpeed":12}`, maxScrollSpeed}, {`{"ScrollSpeed":1.1}`, 1.1}, {`{"ScrollSpeed":-1}`, 0}, {`{"ScrollSpeed":0.326}`, 0.33},
	} {
		must(t, os.WriteFile(path, []byte(tt.json), 0600))
		p, err := loadPreferences()
		must(t, err)
		if p.ScrollSpeed != tt.want {
			t.Fatal("invalid factor", p.ScrollSpeed)
		}
	}
}

func TestAdaptiveControls(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := scrollApp()
	a.Font = a.prefs.FontSize
	track := box{50, 90, 300, 38}
	a.settings = &settingsPage{factorTrack: track}
	for _, tt := range []struct {
		id                setting
		middle, low, high float64
	}{
		{speedSlider, 1, 0, 10}, {smoothSlider, 0.51, 0.01, 1}, {powerSlider, 1, 0, 2},
	} {
		a.settings.controls = []settingControl{{track, tt.id}}
		a.mouse(event{kind: evDown, x: 60, y: 95, button: 1})
		a.mouse(event{kind: evUp, x: 200, y: 95, button: 1})
		value := func() float64 { return *a.prefs.scrollControl(tt.id).value }
		if value() != tt.middle {
			t.Fatal("drag", tt.id, value())
		}
		a.key(event{key: "End"})
		a.changeSetting(tt.id + 2)
		if value() != tt.high {
			t.Fatal("maximum", tt.id, value())
		}
		a.key(event{key: "Home"})
		a.changeSetting(tt.id + 1)
		if value() != tt.low {
			t.Fatal("minimum", tt.id, value())
		}
		a.key(event{key: "Right"})
		p, err := loadPreferences()
		must(t, err)
		if value() != tt.low+0.01 || p != a.prefs {
			t.Fatal("persisted value", tt.id, value(), p)
		}
	}
	path, err := settingsPath()
	must(t, err)
	must(t, os.WriteFile(path, []byte(`{"ScrollFactor":0.45,"SmoothScroll":true,"AdaptivePower":-1}`), 0600))
	p, err := loadPreferences()
	must(t, err)
	if p.ScrollSpeed != 1 || p.SmoothFactor != 0.45 || p.AdaptivePower != 0 {
		t.Fatal("legacy smoothing", p)
	}
	must(t, os.WriteFile(path, []byte(`{"ScrollSpeed":1.5,"SmoothFactor":0.8,"ScrollFactor":0.2,"AdaptivePower":8}`), 0600))
	p, err = loadPreferences()
	must(t, err)
	if p.ScrollSpeed != 1.5 || p.SmoothFactor != 0.8 || p.AdaptivePower != 2 {
		t.Fatal("new settings", p)
	}
}

func TestFileFontSize(t *testing.T) {
	a := scrollApp()
	a.win = &window{pixelScale: 1.7}
	a.Font = 20 // A project's code zoom is independent of the preference.
	prevHeight, prevAdvance := 0, 0
	for _, size := range []float64{10, 12, 16, 24, 36} {
		a.prefs.InterfaceSize = size
		a.fonts()
		if a.searchBox().h < a.fieldLine() || a.sidebarList().stride < a.fieldLine()+4 {
			t.Fatal("field text clipped", size)
		}
		advance, _ := a.files.GlyphAdvance('M')
		if italic, _ := a.italic.GlyphAdvance('M'); italic != advance {
			t.Fatal("preview and permanent title widths differ")
		}
		list := a.sidebarList()
		if list.stride <= prevHeight || advance.Round() <= prevAdvance {
			t.Fatal("sidebar sizing", size, list.stride, advance)
		}
		prevHeight, prevAdvance = list.stride, advance.Round()
		y := list.origin() + list.stride
		if list.index(y-1) != 0 || list.index(y) != 1 {
			t.Fatal("incorrect hit area at", size)
		}
		a.search.set("test")
		a.results = make([]result, 100)
		if a.sidebarList().stride != list.stride || a.sidebarList().index(y) != 1 {
			t.Fatal("results and file tree row sizes differ")
		}
		a.clearSearch()
	}
}

func TestSettingsFontScroll(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	s := &settingsPage{open: true, menu: box{40, 150, 300, 4 * fontRow}, fonts: make([]fontChoice, 40)}
	a.settings = s
	a.mouse(event{kind: evWheel, x: 120, y: 165, continuous: true, dy: -0.25})
	if a.settingsHit(120, 150+fontRow-17) != firstFont || a.settingsHit(120, 150+fontRow-16) != firstFont+1 || s.scroll != 0 || a.TreeRow != 0 {
		t.Fatal("font menu offset")
	}
	a.key(event{key: "End"})
	if a.settingsHit(120, 150+4*fontRow-1) != firstFont+39 {
		t.Fatal("keyboard navigation")
	}
	a.key(event{key: "Escape"})
	if s.open || a.settings == nil {
		t.Fatal("Escape should close the menu first")
	}
}

func TestPreviousSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	must(t, os.MkdirAll(dir+"/qc", 0700))
	must(t, os.WriteFile(dir+"/qc/settings.json", []byte(`{"Theme":"QuickCode","FontSize":22}`), 0600))
	p, err := loadPreferences()
	must(t, err)
	if p.Theme != "Quack" || p.FontSize != 22 {
		t.Fatal(p)
	}
	p.FontSize = 14
	must(t, p.save())
	loaded, err := loadPreferences()
	must(t, err)
	if loaded != p {
		t.Fatal("old settings overrode new preferences")
	}
}

func TestCompactInputLayouts(t *testing.T) {
	a := scrollApp()
	a.win = &window{pixelScale: 1.7}
	a.w, a.h, a.Width = 540, 300, 240
	a.Font = 20
	for _, size := range []float64{10, 16, 24, 30, 36} {
		a.prefs.InterfaceSize = size
		a.fonts()
		h := a.barHeight()
		if size <= 24 && h != bar || a.editorList().top() != h || a.sidebarList().top() != h {
			t.Fatal("mismatched top offsets", size, h)
		}
		for _, mode := range []string{"find", "replace", "goto"} {
			a.dialog = mode
			l := a.dialogLayout()
			p := l.panel
			if p.y < h || p.y+p.h > a.contentBottom() {
				t.Fatal(mode, size, p)
			}
			for _, id := range []dialogPart{queryField, replaceField} {
				if l.parts[id].w == 0 {
					continue
				}
				b := l.textBox(id)
				if b.h < a.fieldLine() || l.hit(b.x+b.w-1, b.y+b.h-1) != id || !p.has(b.x, b.y+b.h-1) {
					t.Fatal(mode, size, id, b)
				}
			}
		}
		a.dialog = ""
		a.openCommands()
		l := a.commandLayout()
		if l.field.h < a.fieldLine() || l.field.y+l.field.h >= l.list.y || l.panel.y+l.panel.h > a.h {
			t.Fatal("palette", size, l)
		}
		a.finishCommands(false)
	}
}

func TestUpgradeConfigAndRecents(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	prev := filepath.Join(base, "qe")
	must(t, os.MkdirAll(prev, 0700))
	must(t, os.WriteFile(filepath.Join(prev, "settings.json"), []byte(`{"FontSize":21,"Theme":"Nord"}`), 0600))
	p, err := loadPreferences()
	must(t, err)
	if p.Theme != "Nord" || p.FontSize != 21 {
		t.Fatal(p)
	}
	must(t, os.WriteFile(filepath.Join(prev, "snippets.json"), []byte(`{"hi":"hello"}`), 0600))
	var custom map[string]string
	must(t, readConfig("snippets.json", &custom))
	if custom["hi"] != "hello" {
		t.Fatal(custom)
	}
	must(t, os.WriteFile(filepath.Join(prev, "recent.json"), []byte(`["ssh://example.org/project"]`), 0600))
	must(t, rememberProject(base))
	list, err := loadRecent()
	must(t, err)
	if len(list) != 2 || list[0].root != base || list[1].name != "project" {
		t.Fatal(list)
	}
}

func TestInterfaceFontSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := scrollApp()
	a.win = &window{pixelScale: 1}
	a.settings = &settingsPage{}
	a.Font = a.prefs.FontSize
	a.fonts()
	lh, code := a.lh, a.monoName
	a.changeSetting(interfaceFamily)
	i := a.settings.currentFont(dejavuMonoPath)
	if !a.settings.open || i == 0 {
		t.Skip("DejaVu Sans Mono isn't listed")
	}
	a.changeSetting(firstFont + setting(i))
	a.changeSetting(interfaceUp)
	a.changeSetting(interfaceUp)
	p, err := loadPreferences()
	must(t, err)
	if p != a.prefs || p.InterfaceFont != dejavuMonoPath || p.InterfaceSize != 17 || p.FontFile != "" || p.FontSize != 16 {
		t.Fatal("saved interface font", p)
	}
	if a.sansName != "DejaVu Sans Mono" || a.monoName != code || a.lh != lh || a.Font != 16 {
		t.Fatal("the interface changed the code font", a.sansName, a.monoName, a.lh)
	}
	files := a.files.Metrics()
	a.changeSetting(sizeUp)
	a.changeSetting(sizeUp)
	if a.files.Metrics() != files || a.Font != 17 || a.prefs.InterfaceSize != 17 {
		t.Fatal("the code size changed the interface")
	}
	a.prefs.InterfaceSize = 36
	a.changeSetting(interfaceUp)
	if a.prefs.InterfaceSize != 36 {
		t.Fatal("maximum size")
	}
	path, err := settingsPath()
	must(t, err)
	bad := filepath.Join(t.TempDir(), "missing.ttf")
	p.InterfaceFont = bad
	a.applyPreferences(p)
	if a.prefs.InterfaceFont == bad || a.settings.problem == "" {
		t.Fatal("applied a missing interface font")
	}
	// Settings saved before the sizes were split keep their appearance.
	must(t, os.WriteFile(path, []byte(`{"FontSize":20}`), 0600))
	p, err = loadPreferences()
	must(t, err)
	if p.InterfaceSize != 20 {
		t.Fatal("upgraded size", p.InterfaceSize)
	}
	must(t, os.WriteFile(path, []byte(`{"FontSize":20,"InterfaceSize":5}`), 0600))
	p, err = loadPreferences()
	must(t, err)
	if p.InterfaceSize != 10 || p.FontSize != 20 {
		t.Fatal("separate sizes", p)
	}
}

func TestSettingsInTwoWindows(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	must(t, defaults().save())
	window := func() *app {
		a := scrollApp()
		a.win = &window{pixelScale: 1}
		a.settings = &settingsPage{}
		a.Font = a.prefs.FontSize
		return a
	}
	check := func(want preferences) {
		t.Helper()
		p, err := loadPreferences()
		must(t, err)
		if p != want {
			t.Fatalf("saved %+v, want %+v", p, want)
		}
	}
	a, b := window(), window()
	want := defaults()

	a.changeSetting(firstTheme + 1)
	a.changeSetting(firstAvatar + 2)
	want.Theme, want.GitAvatars = themes[1].name, avatarModes[2]
	b.changeSetting(showMinimap)
	want.Minimap = false
	check(want)
	a.setGitGutter(true)
	want.GitGutter = true
	check(want)
	// A view is one choice: the one picked last wins in both of its settings,
	// whether the layout, the gutter or neither changes in the window that picks.
	b.setDiffView(unifiedView)
	want.GitGutter, want.DiffLayout = false, unifiedLayout
	check(want)
	b.setGitGutter(true)
	a.setDiffView(splitView)
	b.setDiffView(unifiedView)
	check(want)
	a.setGitGutter(true)
	b.setDiffView(unifiedView)
	check(want)
	if b.prefs.Theme != themes[0].name {
		t.Fatal("a save changed the look of the other window")
	}
	// The later choice wins when both windows change the same setting.
	b.changeSetting(firstTheme + 2)
	want.Theme = themes[2].name
	check(want)
}

func TestSettingsAfterFailedSave(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	must(t, defaults().save())
	a := scrollApp()
	a.win = &window{pixelScale: 1}
	a.settings = &settingsPage{}
	a.Font = a.prefs.FontSize
	blocked := fixture(t, "file", "")
	t.Setenv("XDG_CONFIG_HOME", blocked)
	a.changeSetting(showNumbers)
	a.changeSetting(showCurrent)
	if a.settings.problem == "" {
		t.Fatal("expected a failed save")
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	a.changeSetting(showMinimap)
	p, err := loadPreferences()
	must(t, err)
	if p != a.prefs || p.LineNumbers || p.HighlightLine || p.Minimap {
		t.Fatal("lost a change from the failed save", p)
	}

	// A missing or damaged file gets everything this window knows.
	path, err := settingsPath()
	must(t, err)
	must(t, os.Remove(path))
	a.changeSetting(indentGuides)
	if p, err = loadPreferences(); err != nil || p != a.prefs {
		t.Fatal("missing file", p, err)
	}
	must(t, os.WriteFile(path, []byte(`{"Theme":"Nord",}`), 0600))
	a.changeSetting(scrollPastEnd)
	if p, err = loadPreferences(); err != nil || p != a.prefs {
		t.Fatal("damaged file", p, err)
	}

	// A failed save hides no later pick of the diff view, and no half of one.
	t.Setenv("XDG_CONFIG_HOME", blocked)
	a.setDiffView(unifiedView)
	t.Setenv("XDG_CONFIG_HOME", dir)
	a.setGitGutter(true)
	if p, err = loadPreferences(); err != nil || p != a.prefs || !p.GitGutter {
		t.Fatal("gutter picked after a failed save", p, err)
	}
	a.setDiffView(unifiedView)
	other := a.prefs
	other.GitGutter = true // picked in another window
	must(t, other.save())
	t.Setenv("XDG_CONFIG_HOME", blocked)
	a.changeSetting(showNumbers)
	t.Setenv("XDG_CONFIG_HOME", dir)
	a.setDiffView(unifiedView)
	if p, err = loadPreferences(); err != nil || p != a.prefs || p.GitGutter || p.DiffLayout != unifiedLayout {
		t.Fatal("unified picked after a failed save", p, err)
	}
}

func TestSettingsReadError(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := settingsPath()
	must(t, err)
	// A directory gives a read error even when the tests run as root.
	must(t, os.MkdirAll(path, 0700))
	old := defaults()
	a := &app{prefs: old}
	a.prefs.FontSize++
	if err := a.savePreferences(old); err == nil || a.unsaved == nil || *a.unsaved != old {
		t.Fatal("failed to keep pending settings after a read error", err)
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		t.Fatal("replaced unreadable settings", err)
	}
}

func TestUnreadableSettingsKept(t *testing.T) {
	for _, damaged := range []string{`{"Theme":"Nord",}`, `{"Theme":"Nord","FontSize":"16"}`, ""} {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		must(t, defaults().save())
		path, err := settingsPath()
		must(t, err)
		a := scrollApp()
		a.win = &window{pixelScale: 1}
		a.settings = &settingsPage{}
		a.Font = a.prefs.FontSize
		a.changeSetting(showCurrent)
		if _, err = os.Stat(path + ".bad"); !os.IsNotExist(err) {
			t.Fatal("moved a readable file", err)
		}

		// Nothing is overwritten while the file cannot be moved away.
		must(t, os.WriteFile(path, []byte(damaged), 0600))
		must(t, os.MkdirAll(path+".bad/used", 0700))
		a.changeSetting(showNumbers)
		if data, err := os.ReadFile(path); err != nil || string(data) != damaged || a.settings.problem == "" {
			t.Fatalf("lost %q: %q %v", damaged, data, err)
		}
		must(t, os.RemoveAll(path+".bad"))

		// The next save moves it and has both changes, later ones leave it alone.
		a.changeSetting(showMinimap)
		a.changeSetting(indentGuides)
		if data, err := os.ReadFile(path + ".bad"); err != nil || string(data) != damaged {
			t.Fatalf("kept %q of %q: %v", data, damaged, err)
		}
		if p, err := loadPreferences(); err != nil || p != a.prefs || a.settings.problem != "" {
			t.Fatal("saved", p, err, a.settings.problem)
		}
	}
}

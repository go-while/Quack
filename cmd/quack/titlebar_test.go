package main

import "testing"

func TestMacTitleBar(t *testing.T) {
	a := scrollApp()
	a.win = &window{style: macFrame, layoutScale: 1}
	for _, width := range []int{540, 1190} {
		a.w, a.Width = width, min(260, width-300)
		for _, dirty := range []bool{false, true} {
			b, space := layoutBar(width, a.Width, bar, dirty, a.frameStyle())
			gear, logo := b.buttons[settingsButton], a.logoArea()
			if logo.x+logo.w != width || gear.x+gear.w != logo.x ||
				b.hit(gear.x, 20) != settingsButton || b.hit(logo.x, 20) != noButton {
				t.Fatal("expected the duck immediately after settings", gear, logo)
			}
			if b.buttons[minimizeButton].w+b.buttons[maximizeButton].w+b.buttons[closeButton].w != 0 {
				t.Fatal("duplicate window controls")
			}
			first := gear
			if dirty {
				first = b.buttons[saveButton]
			}
			if space < 96 || b.drag.x != a.Width+space || b.drag.x+b.drag.w != first.x {
				t.Fatal("tabs or drag area overlap actions", b)
			}
		}
	}
	a.settings = &settingsPage{}
	for _, dpi := range []scale{0.75, 1, 2} {
		a.win.layoutScale = dpi
		if a.settingsHit(dpi.logical(60), 21) != 0 || a.settingsHit(dpi.logical(90)+10, 21) != backToEditor {
			t.Fatal("Back to editor overlaps the traffic lights", dpi)
		}
	}
}

func TestMacSidebar(t *testing.T) {
	a := scrollApp()
	a.win = &window{style: macFrame, layoutScale: 1}
	a.files.glyphs = map[rune]glyph{'x': {advance: 8}}
	a.focus = "code"
	a.Width, a.h = 150, 500
	a.mouse(event{kind: evDown, x: 110, y: 21, button: 1})
	a.mouse(event{kind: evDown, x: a.w - 24, y: 21, button: 1})
	a.mouse(event{kind: evUp, x: a.w - logoWidth - 1, y: 21, button: 1})
	if a.focus != "code" || a.drag != "" || a.pressed != noButton {
		t.Fatal("title bar entered search or pressed a button")
	}
	for _, size := range []float64{16, 36} {
		a.prefs.InterfaceSize = size
		row, list := a.searchRow(), a.sidebarList()
		if row.y != a.barHeight() || row.x != 0 || row.w != a.Width || row.h < a.fieldLine() ||
			list.top() != row.y+row.h || list.top()+list.height != a.contentBottom() ||
			a.sidebarTrack(list).y != list.top() || a.editorList().top() != row.y {
			t.Fatal("misaligned Mac sidebar", row, list)
		}
	}
	a.prefs.InterfaceSize = 16
	a.search.set("xxxx")
	f := a.searchBox()
	a.mouse(event{kind: evDown, x: f.x + 17, y: 60, button: 1})
	if a.focus != "search" || a.search.at != 2 || a.drag != "input" || a.clearBox().y != f.y {
		t.Fatal("misplaced search controls", f)
	}
	a.mouse(event{kind: evUp, button: 1})
	for _, kind := range []int{evDown, evUp} {
		a.mouse(event{kind: kind, button: 1, x: a.Width - 18, y: 60})
	}
	if a.searchMode() {
		t.Fatal("clear search did not restore the file list")
	}
	a.entries[0] = entry{name: "first.go"}
	a.mouse(event{kind: evDown, button: 3, x: 40, y: 96})
	if a.treeMenu == nil || a.treeMenu.item.name != "first.go" {
		t.Fatal("wrong file under the search row")
	}
}

func TestLogoClickAndDrag(t *testing.T) {
	for _, style := range []frameStyle{customFrame, macFrame, systemFrame} {
		a := scrollApp()
		a.win = &window{style: style, layoutScale: 1}
		b := a.logoArea()
		x, y := b.x+b.w/2, b.h/2
		mouse := func(kind, button, dx, dy int) {
			a.mouse(event{kind: kind, button: button, x: x + dx, y: y + dy})
		}
		mouse(evMouse, 0, 0, 0)
		if a.win.cursor != cursorArrow {
			t.Fatal("drag area should use the title bar cursor", style)
		}
		mouse(evDown, 1, 0, 0)
		mouse(evUp, 1, 0, b.h)
		for _, offset := range [][2]int{{1, 0}, {0, -4}, {60, 50}} {
			mouse(evDown, 1, 0, 0)
			mouse(evMouse, 0, offset[0], offset[1])
			if a.drag != "window" {
				t.Fatal("logo drag did not start a window move", style, offset)
			}
			mouse(evMouse, 0, 0, 0)
			mouse(evUp, 1, 0, 0)
		}
		mouse(evDown, 1, 0, 0)
		mouse(evUp, 1, 0, 0)
		if a.closeProject || a.newWindow || a.treeMenu != nil || a.quit || a.drag != "" || a.focus == "search" || a.pressed != noButton {
			t.Fatal("left click or drag activated the logo", style)
		}
	}
}

func TestProjectDuckHint(t *testing.T) {
	a := scrollApp()
	a.Tabs, a.h, a.focused = nil, 600, true
	duck := a.startLayout().duck
	a.mx, a.my = duck.x+duck.w/2, duck.y+duck.h/2
	a.drawButtonHint()
	if a.buttonHint != "Switch Project" || a.buttonHintAt.IsZero() {
		t.Fatal("expected a delayed hint on the center duck")
	}
	a.openCommands()
	a.drawButtonHint()
	if a.buttonHint != "" || !a.buttonHintAt.IsZero() {
		t.Fatal("palette should hide the duck hint")
	}
	a.finishCommands(false)
	a.drawButtonHint()
	a.mx = duck.x - 1
	a.drawButtonHint()
	if a.buttonHint != "" || !a.buttonHintAt.IsZero() {
		t.Fatal("leaving the duck should clear its hint")
	}
}

func TestLogoMenu(t *testing.T) {
	for _, style := range []frameStyle{customFrame, macFrame, systemFrame} {
		a := scrollApp()
		a.win = &window{style: style, layoutScale: 1}
		open := func() treeMenuLayout {
			t.Helper()
			b := a.logoArea()
			for _, kind := range []int{evDown, evUp} {
				a.mouse(event{kind: kind, button: 3, x: b.x + b.w/2, y: b.h / 2})
			}
			m := a.treeMenu
			if m == nil || !m.logo || m.count() != 2 || m.action(0).label != "Switch Project" || m.action(1).label != "New Window" {
				t.Fatal("wrong duck menu", style, m)
			}
			l := a.treeMenuLayout()
			if l.panel.x < 0 || l.panel.x+l.panel.w > a.w || l.panel.y < b.h {
				t.Fatal("menu outside the content area", style, l.panel)
			}
			return l
		}
		l := open()
		a.mouse(event{kind: evDown, button: 1, x: l.rows[0].x + 5, y: l.rows[0].y + 5})
		a.mouse(event{kind: evUp, button: 1, x: l.rows[1].x + 5, y: l.rows[1].y + 5})
		a.key(event{key: "Escape"})
		if a.treeMenu != nil || a.closeProject || a.newWindow {
			t.Fatal("drag across rows or escape activated an action", style)
		}
		open()
		a.key(event{key: "Up"})
		a.key(event{key: "Return"})
		if a.treeMenu != nil || !a.newWindow || a.closeProject || a.quit {
			t.Fatal("keyboard selection should open a new window", style)
		}
		a.newWindow = false
		row := open().rows[0]
		for _, kind := range []int{evDown, evUp} {
			a.mouse(event{kind: kind, button: 1, x: row.x + 5, y: row.y + 5})
			if kind == evDown && a.closeProject {
				t.Fatal("switched before mouse release")
			}
		}
		if a.treeMenu != nil || !a.closeProject || a.newWindow || a.quit {
			t.Fatal("switch project should return to welcome", style)
		}
	}
}

func TestLogoRespectsDialogs(t *testing.T) {
	a := scrollApp()
	click := func() {
		for _, kind := range []int{evDown, evUp} {
			a.mouse(event{kind: kind, x: 25, y: 21, button: 3})
		}
	}
	a.dialog = "close"
	click()
	if a.treeMenu != nil || a.dialog != "close" {
		t.Fatal("clicked through a confirmation")
	}
	a.dialog = ""
	a.settings = &settingsPage{open: true}
	click()
	if a.treeMenu != nil || a.settings.open {
		t.Fatal("first click should dismiss the font menu")
	}
	click()
	if a.treeMenu == nil || !a.treeMenu.logo || !a.popupOpen() {
		t.Fatal("logo unavailable in settings")
	}
}

func TestLogoMiddleClick(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft")
	doc := a.doc()
	press := event{kind: evDown, x: 25, y: bar / 2, button: 2}
	release := press
	release.kind = evUp
	a.mouse(press)
	a.mouse(event{kind: evMouse, x: 31, y: bar / 2})
	a.mouse(release)
	a.mouse(press)
	a.mouse(event{kind: evUp, button: 1, x: 25, y: bar / 2})
	if a.newWindow || a.closeProject || a.quit {
		t.Fatal("middle drag or mismatched release activated the logo")
	}
	a.mouse(release)
	if !a.newWindow || a.closeProject || a.quit || a.drag != "" || a.doc() != doc || !a.current().dirty() {
		t.Fatal("middle click should request a new window and leave the draft open")
	}
}

func TestTitleBarLayout(t *testing.T) {
	const sidebar = 240
	for _, width := range []int{540, 619, 620, 1190} {
		for _, dirty := range []bool{false, true} {
			b, space := layoutBar(width, sidebar, bar, dirty, customFrame)
			if space < 64 || sidebar+space != b.drag.x || b.drag.w < 24 {
				t.Fatalf("width %d dirty %v: tab space %d, drag area %+v", width, dirty, space, b.drag)
			}
			right := width
			for id := closeButton; id > noButton; id-- {
				r := b.buttons[id]
				if id == newTabButton {
					continue // placed after the tabs
				}
				if !dirty && id <= saveAllButton {
					if r.w != 0 {
						t.Fatal("save controls with clean tabs")
					}
					continue
				}
				if r.x+r.w != right || b.hit(r.x, bar/2) != id || b.hit(right-1, bar/2) != id || b.hit(r.x, bar) != noButton {
					t.Fatalf("bad hit area for button %d: %+v", id, r)
				}
				right = r.x
			}
			if b.drag.x+b.drag.w != right {
				t.Fatal("drag area must end where the first button starts")
			}
		}
	}
	b, space := layoutBar(900, sidebar, bar, false, systemFrame)
	if space != 900-sidebar-40 || b.hit(890, bar/2) != settingsButton {
		t.Fatal("duplicate controls on a system-decorated window")
	}
}

func TestCloseButton(t *testing.T) {
	a := &app{session: &session{Width: 260}, painter: &painter{w: 1000}}
	a.strip, _ = layoutBar(a.w, a.Width, bar, true, customFrame)
	click := func(button, releaseX int) {
		a.mouse(event{kind: evDown, x: 980, y: 20, button: button})
		if a.quit {
			t.Fatal("quit on press")
		}
		a.mouse(event{kind: evUp, x: releaseX, y: 20, button: button})
	}
	click(3, 980)
	click(1, 500)
	if a.quit || a.pressed != noButton {
		t.Fatal("right click or release outside activated close")
	}
	a.dialog = "close"
	click(1, 980)
	if !a.quit {
		t.Fatal("close must still work with a dialog open")
	}
}

func TestSaveButtons(t *testing.T) {
	a := previewApp(t)
	for _, name := range []string{"a.go", "b.go"} {
		a.open(name)
		a.typed("draft")
	}
	a.w, a.Width = 540, 240
	a.strip, _ = layoutBar(a.w, a.Width, bar, a.hasDrafts(), customFrame)
	click := func(down, up barButton) {
		for i, id := range []barButton{down, up} {
			b := a.strip.buttons[id]
			a.mouse(event{kind: []int{evDown, evUp}[i], button: 1, x: b.x + b.w/2, y: bar / 2})
		}
	}
	click(saveButton, saveAllButton)
	if a.saving != nil {
		t.Fatal("releasing on a different button started a save")
	}
	click(saveButton, saveButton)
	if a.saving == nil || !a.finishSave(true) || a.current().dirty() || !a.Tabs[0].dirty() {
		t.Fatal("Save should write only the active tab")
	}
	click(saveAllButton, saveAllButton)
	if a.saving == nil || !a.finishSave(true) || a.hasDrafts() {
		t.Fatal("Save all should write the remaining drafts")
	}
}

func TestIconCoverage(t *testing.T) {
	for _, dpi := range []scale{1, 163.0 / 96, 2} {
		for id := iconSearch; id < iconCount; id++ {
			mask := (&painter{scale: dpi}).iconMask(id)
			visible, smooth := false, false
			for i, alpha := range mask.Pix {
				if alpha == 0 {
					continue
				}
				x, y := i%mask.Stride, i/mask.Stride
				// The logo reaches the edge of its artwork, and so does its shadow.
				logo := id >= iconDuckShadow && id <= iconStartShadow
				if !logo && (x == 0 || y == 0 || x == mask.Rect.Dx()-1 || y == mask.Rect.Dy()-1) {
					t.Fatalf("clipped icon %d at %.2fx", id, dpi)
				}
				visible = true
				smooth = smooth || alpha < 255
			}
			if !visible || (id <= iconClose && !smooth) {
				t.Fatalf("missing icon or edge coverage for %d at %.2fx", id, dpi)
			}
		}
	}
}

func TestTitleBarDoubleClick(t *testing.T) {
	a := scrollApp()
	a.win = &window{style: customFrame, layoutScale: 1}
	a.strip, _ = layoutBar(a.w, a.Width, bar, false, customFrame)
	a.setDragArea(a.strip.drag)
	for _, b := range []box{a.strip.drag, a.logoArea()} {
		press := event{kind: evDown, button: 1, clicks: 1, x: b.x + b.w/2, y: b.h / 2}
		release := press
		release.kind = evUp
		a.focus = "search"
		a.mouse(press)
		if a.drag != "window" || a.focus == "search" {
			t.Fatal("press should prepare a window move and leave search", b)
		}
		a.mouse(release)
		press.clicks = 2
		a.mouse(press)
		if a.drag != "" {
			t.Fatal("double click should not start a window move", b)
		}
		a.mouse(release)
	}
	a.treeMenu = &treeMenu{logo: true}
	a.setDragArea(a.strip.drag)
	b := a.strip.drag
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: b.x + b.w/2, y: b.h / 2})
	if a.drag != "" {
		t.Fatal("a press outside a menu should only dismiss it")
	}
}

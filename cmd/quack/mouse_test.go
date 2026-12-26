package main

import (
	"math"
	"slices"
	"testing"
	"time"
)

func TestSidebarDividerDoubleClick(t *testing.T) {
	a := scrollApp()
	a.w = 800
	y := bar + 30
	doubleClick := func(offset, want int) {
		t.Helper()
		x := a.Width + offset
		for clicks := 1; clicks <= 2; clicks++ {
			a.paint = false
			a.mouse(event{kind: evDown, x: x, y: y, button: 1, clicks: clicks})
			if clicks == 2 && (a.drag != "" || !a.paint || a.Width != want) {
				t.Fatalf("width %d, want %d, drag %q, paint %t", a.Width, want, a.drag, a.paint)
			}
			a.mouse(event{kind: evUp, x: x, y: y, button: 1, clicks: clicks})
		}
	}
	a.Width = 325
	standard := func() int { return max(minSidebarWidth, int(math.Round(defaultSidebarShare*float64(a.w)))) }
	doubleClick(-splitGrab, 500)
	doubleClick(splitGrab, standard())

	// A manual drag to the limit must count as fully expanded too.
	a.w = 1100
	a.mouse(event{kind: evDown, x: a.Width, y: y, button: 1, clicks: 1})
	a.mouse(event{kind: evMouse, x: 1000, y: y})
	a.mouse(event{kind: evUp, x: 1000, y: y, button: 1})
	if a.Width != 800 {
		t.Fatal("drag limit", a.Width)
	}
	doubleClick(0, standard())

	a.w, a.Width = 540, 180
	doubleClick(0, 240)
	doubleClick(0, minSidebarWidth)
}

func TestSidebarFollowsWindow(t *testing.T) {
	a := scrollApp()
	fit := func(w, want int) {
		t.Helper()
		a.w = w
		if a.fitSidebar(); a.Width != want {
			t.Fatalf("window %d: sidebar %d, want %d", w, a.Width, want)
		}
	}
	// Projects saved before the share existed keep their width.
	a.SidebarShare, a.Width = 0, 300
	fit(1000, 300)
	fit(1500, 450)
	// A small window limits the width without changing the share.
	fit(400, minSidebarWidth)
	fit(1000, 300)
	a.resizeSidebar(200)
	fit(2000, 400)
	// The old default becomes the new one.
	a.SidebarShare, a.Width = 0, oldSidebarWidth
	fit(1000, 270)
	fit(2000, 540)
}

func TestSidebarDividerHighlight(t *testing.T) {
	a := scrollApp()
	a.scale, a.palette = 1, &themes[0]
	a.clip = box{0, 0, a.w, a.h}
	check := func(want bool) {
		t.Helper()
		a.list = nil
		a.drawHandles()
		got := false
		for _, q := range a.list {
			got = got || int(q.x) == a.Width-2 && q.w == 2 && q.color&0xffffff == a.blue
		}
		if got != want {
			t.Fatal("wrong divider highlight", got, a.mx, a.Width, a.drag)
		}
	}
	move := func(x int, want bool) {
		t.Helper()
		a.paint = false
		a.mouse(event{kind: evMouse, x: x, y: bar + 50})
		if !a.paint {
			t.Fatal("divider did not repaint", x)
		}
		check(want)
	}
	a.mx, a.my = a.Width+40, bar+50
	check(false)
	move(a.Width+1, true)
	move(a.Width+40, false)
	move(a.Width-1, true)
	a.mouse(event{kind: evDown, button: 1, x: a.Width - 1, y: bar + 50})
	move(a.w-10, true) // past the widest sidebar
	a.paint = false
	a.mouse(event{kind: evUp, button: 1, x: a.w - 10, y: bar + 50})
	if !a.paint {
		t.Fatal("release did not repaint")
	}
	check(false)
}

func TestSearchBlursOnOutsidePress(t *testing.T) {
	for _, tc := range []struct {
		name string
		x, y int
	}{
		{"empty sidebar", 70, bar + 90},
		{"empty editor", 430, bar + 50},
		{"splitter", 199, 20},
		{"logo", 20, 20},
		{"empty tab strip", 430, 20},
		{"status bar", 430, bar + 145},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, quick := range []bool{false, true} {
				a := scrollApp()
				a.Tabs = nil
				a.git.branch = "main" // Keep the status bar visible without a document.
				a.focus, a.quick = "search", quick
				a.search.set("query")
				a.results = []result{{path: "match"}}
				a.mouse(event{kind: evDown, button: 1, x: tc.x, y: tc.y})
				if a.focus == "search" || !a.paint {
					t.Fatal("search stayed focused or did not repaint")
				}
				a.typed("x")
				if a.search.text != "query" || a.quick != quick || len(a.results) != 1 {
					t.Fatal("outside click changed the search")
				}
			}
		})
	}
}

func TestSearchFilterReturnsFocusToFind(t *testing.T) {
	for _, mode := range []string{"find", "replace"} {
		for _, target := range []string{"button", "status bar"} {
			t.Run(mode+" "+target, func(t *testing.T) {
				a := keyApp(t, regularMode, "abc")
				a.h = 600
				a.git.branch = "main" // Keep the status bar clickable.
				a.search.set("abc")
				a.prompt(mode)
				typeKeys(a, "b")
				b := a.searchFilterButtons()[0]
				clickAt(a, b.x+b.w/2, b.y+b.h/2)
				if a.dialog != mode || a.focus != "search" {
					t.Fatal("filter click", a.dialog, a.focus)
				}
				if target == "button" {
					clickPart(a, caseOption)
				} else {
					clickAt(a, 430, a.contentBottom()+5)
				}
				if a.dialog != mode || a.focus != "dialog" {
					t.Fatal("outside press", a.dialog, a.focus)
				}
				typeKeys(a, "c")
				if a.field.text != "bc" || a.search.text != "abc" {
					t.Fatal("typed into the wrong field", a.field.text, a.search.text)
				}
				checkText(t, a, "abc")
				press(a, "Tab", 0)
				if mode == "replace" && a.focus != "replacement" {
					t.Fatal("Tab", a.focus)
				}
			})
		}
	}
}

func TestSearchDragOutsideKeepsFocus(t *testing.T) {
	a := scrollApp()
	a.files.glyphs = map[rune]glyph{'x': {advance: 8}}
	a.search.set("xxx")
	b := a.searchBox()
	a.mouse(event{kind: evDown, button: 1, x: b.x + 1, y: b.h / 2})
	a.mouse(event{kind: evMouse, x: a.Width + 40, y: bar + 12})
	a.mouse(event{kind: evUp, button: 1, x: a.Width + 40, y: bar + 12})
	if a.focus != "search" || a.search.anchor != 0 || a.search.at != 3 {
		t.Fatal("lost selection or focus", a.focus, a.search)
	}
}

func TestFastHoverTransitions(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	code, treeTrack, editorTrack := a.codeX()+80, a.Width-6, a.w-6
	// Each move is a single event after the last frame was presented.
	move := func(x, y, cursor int, repaint bool) {
		t.Helper()
		a.paint = false
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != cursor || a.paint != repaint {
			t.Fatalf("at (%d,%d) cursor=%d repaint=%v, want %d %v", x, y, a.win.cursor, a.paint, cursor, repaint)
		}
	}
	y := bar + 18
	for _, show := range []bool{true, false} {
		a.prefs.Minimap = show
		move(50, y, cursorArrow, true)
		move(code, y, cursorText, true)
		move(code+20, y+5, cursorText, false)
		move(a.codeX()-1, y, cursorArrow, false)
		move(a.codeX(), y, cursorText, false)
		move(treeTrack, y, cursorArrow, true)
		move(code, y, cursorText, true)
		move(editorTrack, y, cursorArrow, true)
		if show {
			move(a.codeRight()+8, y, cursorArrow, false)
			move(editorTrack, y, cursorArrow, false)
		}
		move(code, y, cursorText, true)
	}
	move(a.Width-1, y, cursorWE, true)
	a.entries = a.entries[:1]
	move(treeTrack, y, cursorArrow, true)
	a.search.text = "test"
	a.results = make([]result, 100)
	move(treeTrack, y, cursorArrow, true)
	move(code, y, cursorText, true)
}

func TestEmptyEditorCursor(t *testing.T) {
	a := previewApp(t)
	a.win = &window{}
	move := func(x, y, want int) {
		t.Helper()
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != want {
			t.Fatalf("at (%d,%d) cursor=%d, want %d", x, y, a.win.cursor, want)
		}
	}
	x, y := a.Width+180, bar+50
	move(90, bar/2, cursorText)
	move(x, y, cursorArrow)
	a.open("a.go")
	move(x, y, cursorText)
	press(a, "W", ctrl)
	if a.current() != nil || a.win.cursor != cursorArrow {
		t.Fatal("closing the last tab left a text cursor over the empty editor")
	}
	move(x+1, y, cursorArrow)
}

func TestEmptyEditorDuckSwitchesProject(t *testing.T) {
	a := previewApp(t)
	a.win = &window{}
	a.w, a.h = 1190, 790
	duck := a.startLayout().duck
	x, y := duck.x+duck.w/2, duck.y+duck.h/2
	a.mouse(event{kind: evMouse, x: x, y: y})
	if a.win.cursor != cursorHand {
		t.Fatal("expected a hand over the duck")
	}
	down := event{kind: evDown, button: 1, x: x, y: y}
	up := event{kind: evUp, button: 1, x: x, y: y}
	a.mouse(down)
	a.mouse(event{kind: evMouse, x: duck.x - 1, y: y})
	a.mouse(event{kind: evUp, button: 1, x: duck.x - 1, y: y})
	if a.closeProject || a.win.cursor != cursorArrow {
		t.Fatal("releasing outside the duck should cancel the click and restore the arrow")
	}

	a.open("a.go")
	a.mouse(event{kind: evMouse, x: x, y: y})
	a.mouse(down)
	a.mouse(up)
	if a.closeProject || a.win.cursor != cursorText {
		t.Fatal("the duck intercepted a click in an open file")
	}
	press(a, "W", ctrl)
	if a.win.cursor != cursorHand {
		t.Fatal("closing the last file should restore the hand over the duck")
	}
	a.mouse(down)
	if a.closeProject {
		t.Fatal("switched projects before release")
	}
	a.mouse(up)
	if !a.closeProject || a.newWindow || a.quit {
		t.Fatal("expected the Switch Project action")
	}
}

func TestEmptyEditorActions(t *testing.T) {
	for i, v := range startActions {
		a := previewApp(t)
		a.win = &window{}
		a.w, a.h = 1190, 790
		b := a.startLayout().actions[i]
		x, y := b.x+b.w/2, b.y+b.h/2
		a.mouse(event{kind: evMouse, x: x, y: y})
		if a.win.cursor != cursorHand || a.editorRegion(x, y) != v.region {
			t.Fatal("no hover over", v.label)
		}
		// Moving to the next row or away has to repaint the highlight.
		a.paint = false
		a.mouse(event{kind: evMouse, x: b.x - 1, y: y})
		if !a.paint || a.win.cursor != cursorArrow {
			t.Fatal("hover stayed on", v.label)
		}
		down := event{kind: evDown, button: 1, x: x, y: y}
		a.mouse(down)
		a.mouse(event{kind: evUp, button: 1, x: b.x - 1, y: y})
		if a.picker != nil || a.focus == "search" {
			t.Fatal("releasing outside should cancel", v.label)
		}
		a.mouse(down)
		if a.picker != nil || a.focus == "search" {
			t.Fatal("ran before release", v.label)
		}
		a.mouse(event{kind: evUp, button: 1, x: x, y: y})
		if palette := v.region == editorCommands; (a.picker != nil) != palette || (a.focus == "search") == palette || a.quick != (v.region == editorOpenFile) {
			t.Fatal("wrong action for", v.label, a.focus, a.quick)
		}
	}
}

func TestStartPathCopy(t *testing.T) {
	a := previewApp(t)
	a.win = &window{}
	a.w, a.h = 1190, 790
	prepareStatusPainter(a)
	a.ui.glyphs, a.heading.glyphs = a.small.glyphs, a.small.glyphs
	a.icons[iconDuplicate], a.icons[iconCheck] = box{x: 1001, w: 20, h: 20}, box{x: 1002, w: 20, h: 20}
	drawn := func(id symbol) bool {
		a.list = nil
		l := a.startLayout()
		b := l.path
		a.drawStartPath(l, a.editorRegion(a.mx, a.my) == editorRootPath)
		if text := int(a.list[0].x); text < b.x || text > b.x+7 {
			t.Fatal("the path moved", text, b)
		}
		return slices.ContainsFunc(a.list, func(q quad) bool { return int(q.u) == a.icons[id].x })
	}
	l := a.startLayout()
	path, b, duck := l.pathText, l.path, l.duck
	if mid := b.x + a.width(&a.ui, path)/2; mid != duck.x+duck.w/2 {
		t.Fatal("the path is not centered", mid, duck)
	}
	y := b.y + b.h/2
	a.mouse(event{kind: evMouse, x: b.x - 1, y: y})
	if drawn(iconDuplicate) || a.win.cursor != cursorArrow {
		t.Fatal("copy icon without hover")
	}
	// The icon belongs to the target.
	for _, x := range []int{b.x + 2, b.x + b.w - 2} {
		a.mouse(event{kind: evMouse, x: x, y: y})
		if !drawn(iconDuplicate) || a.win.cursor != cursorHand {
			t.Fatal("no copy icon on hover", x)
		}
	}
	clickAt(a, b.x+2, y)
	// Without a clipboard, a warning takes the place of the confirmation.
	if a.rootCopied.IsZero() != (a.noticeIcon == iconWarning) {
		t.Fatal("copying the path should confirm or warn", a.rootCopied, a.notice)
	}
	a.rootCopied = time.Now()
	if !drawn(iconCheck) || drawn(iconDuplicate) {
		t.Fatal("expected a check after copying")
	}
	a.tickRootCopy(a.rootCopied)
	if !a.rootCopied.IsZero() || drawn(iconCheck) {
		t.Fatal("the check should clear")
	}
}

func TestGutterCursor(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	for _, numbers := range []bool{true, false} {
		a.prefs.LineNumbers = numbers
		x, y := a.Width+6, a.editorList().origin()+2
		a.mouse(event{kind: evMouse, x: x, y: y})
		a.mouse(event{kind: evDown, x: x, y: y, button: 1})
		a.mouse(event{kind: evMouse, x: x, y: y + a.lh})
		a.mouse(event{kind: evUp, x: x, y: y + a.lh, button: 1})
		if a.win.cursor != cursorArrow || a.doc().main() != (cursor{0, a.doc().root.start(2)}) {
			t.Fatal("expected an arrow and two selected lines", numbers)
		}
	}
}

func TestScrollDragCursor(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	for _, tc := range []struct {
		x    int
		drag string
	}{
		{a.Width - 6, "sideScroll"},
		{a.w - 6, "scroll"},
		{a.codeRight() + 8, "minimap"},
		{a.w - 6, "minimap"},
	} {
		a.prefs.Minimap = tc.drag != "scroll"
		s := a.editorList()
		if tc.drag == "sideScroll" {
			s = a.sidebarList()
		}
		top, _ := s.thumb()
		a.mouse(event{kind: evMouse, x: tc.x, y: top + 6})
		a.mouse(event{kind: evDown, x: tc.x, y: top + 6, button: 1})
		if a.drag != tc.drag || a.win.cursor != cursorArrow {
			t.Fatal("missed scrollbar", tc.drag)
		}
		for _, x := range []int{50, a.Width, a.w - 6, a.codeRight() + 10, a.codeX() + 60} {
			a.mouse(event{kind: evMouse, x: x, y: bar + 40})
			if a.win.cursor != cursorArrow {
				t.Fatal("cursor changed during drag", tc.drag, x)
			}
		}
		a.mouse(event{kind: evUp, x: a.mx, y: a.my, button: 3})
		if a.drag != tc.drag {
			t.Fatal("unrelated release ended drag", tc.drag)
		}
		a.paint = false
		a.mouse(event{kind: evUp, x: a.mx, y: a.my, button: 1})
		if a.drag != "" || !a.paint || a.win.cursor != cursorText {
			t.Fatal("stale scrollbar highlight or cursor", tc.drag)
		}
	}
}

func TestSettingsScrollDragCursor(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	a.settings = &settingsPage{height: 800, menu: box{80, bar + 20, 200, 90}, fonts: make([]fontChoice, 20)}
	for _, open := range []bool{false, true} {
		a.settings.open = open
		x, list := a.w-6, a.pageScroll()
		if open {
			x, list = 274, a.fontList()
		}
		top, _ := list.thumb()
		y := top + 6
		a.mouse(event{kind: evMouse, x: x, y: y})
		grabbed := a.win.cursor
		a.mouse(event{kind: evDown, x: x, y: y, button: 1})
		e := event{kind: evMouse, x: a.w - 1, y: y + 40, resizeCursor: cursorWE}
		a.mouse(e)
		if a.drag == "" || a.win.cursor != grabbed {
			t.Fatal("settings scrollbar lost cursor", open)
		}
		e.kind, e.button = evUp, 1
		a.mouse(e)
		if a.drag != "" || a.win.cursor != cursorWE {
			t.Fatal("missed resize cursor on release", open)
		}
	}
}

func TestMenuPressAndDismissal(t *testing.T) {
	a := previewApp(t)
	a.win = &window{}
	a.h = 480
	a.open("a.go")
	a.doc().set(point(7))
	action := func(kind int, b box) {
		a.mouse(event{kind: kind, x: b.x + 4, y: b.y + 4, button: 1, clicks: 1})
	}
	cancel := func(b, other box) { action(evDown, b); action(evMouse, other); action(evUp, other) }
	click := func(b box) { action(evDown, b); action(evUp, b) }
	code := box{a.codeX(), a.editorList().origin(), 10, 10}
	treeContext(t, a, "b.go")
	rows := a.treeMenuLayout().rows
	cancel(rows[2], rows[4])
	if a.treeMenu == nil || a.naming != nil || a.trash != nil || a.win.cursor != cursorArrow {
		t.Fatal("drag across tree actions")
	}
	click(code)
	if a.treeMenu != nil || a.doc().main() != point(7) {
		t.Fatal("tree click-through")
	}

	a.status.indent = box{500, a.contentBottom(), 80, statusHeight}
	action(evDown, a.status.indent)
	if a.status.menu != statusIndent {
		t.Fatal("press did not open the status menu")
	}
	action(evUp, a.status.indent)
	buttons := a.indentLayout().buttons
	before := a.doc().indent
	cancel(buttons[indentFirst], buttons[indentFirst+1])
	if a.doc().indent != before || a.status.menu != statusIndent {
		t.Fatal("drag applied indentation")
	}
	a.status.focus = indentLast
	press(a, "Down", 0)
	if a.status.focus != indentAuto {
		t.Fatal("indentation did not wrap")
	}
	click(code)
	if a.status.menu != 0 || a.doc().main() != point(7) || a.drag != "" {
		t.Fatal("indent click-through")
	}

	a.openCommands()
	l := a.commandLayout()
	action(evMouse, l.field)
	if a.win.cursor != cursorText {
		t.Fatal("palette input cursor")
	}
	other := l.list
	other.y += commandHeight
	cancel(l.list, other)
	if a.picker == nil || a.win.cursor != cursorArrow {
		t.Fatal("drag across commands")
	}
	cancel(l.field, l.list)
	if a.picker.selected != 1 {
		t.Fatal("input drag changed the active command")
	}
	press(a, "Escape", 0)

	a.settings = &settingsPage{open: true, fonts: make([]fontChoice, 3), menu: box{40, 90, 240, 90}}
	press(a, "Up", 0)
	if a.settings.fontIndex != 2 {
		t.Fatal("font list did not wrap")
	}
	press(a, "Down", 0)
	if a.settings.fontIndex != 0 {
		t.Fatal("font list did not wrap")
	}
	action(evMouse, a.settings.menu)
	if a.win.cursor != cursorArrow {
		t.Fatal("font row cursor")
	}
	click(box{logoWidth + 1, 0, 50, bar})
	if a.settings == nil || a.settings.open {
		t.Fatal("outside click also activated Back")
	}
}

func TestCancelEditorLinks(t *testing.T) {
	a := tabApp(t, 400)
	b := a.tabs[0].closeBox()
	a.mouse(event{kind: evDown, button: 1, x: b.x + 4, y: b.y + 4})
	a.mouse(event{kind: evUp, button: 1, x: 10, y: 100})
	if len(a.Tabs) != 4 {
		t.Fatal("drag closed a tab")
	}
	a.focus = "search"
	a.search.set("a")
	b = a.clearBox()
	a.mouse(event{kind: evDown, button: 1, x: b.x + 4, y: b.y + 4})
	if a.search.text != "" {
		t.Fatal("press did not clear the query")
	}
	a.mouse(event{kind: evUp, button: 1, x: 10, y: 100})
	a.focus = "search"
	a.search.set("a")
	a.results = []result{{group: true}, {}, {group: true}, {}}
	a.resultSelect = 1
	press(a, "Up", 0)
	if a.resultSelect != 3 {
		t.Fatal("wrap across group")
	}
	press(a, "Down", 0)
	if a.resultSelect != 1 {
		t.Fatal("wrap to first result")
	}
}

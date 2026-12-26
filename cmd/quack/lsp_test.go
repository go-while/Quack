package main

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func TestLSPPreference(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := scrollApp()
	a.current().Name = "file.go"
	a.win = &window{pixelScale: 1}
	a.Font = 16
	a.palette = &themes[0]
	a.focus = "code"
	check := func(enabled bool) {
		t.Helper()
		p, err := loadPreferences()
		must(t, err)
		if a.prefs.EnableLSP != enabled || p.EnableLSP != enabled || a.lsp != nil || a.scanning != nil {
			t.Fatalf("want enabled=%v with no helper, got prefs=%v saved=%v client=%v", enabled, a.prefs.EnableLSP, p.EnableLSP, a.lsp)
		}
		a.openCommands()
		names := map[string]bool{}
		for _, c := range a.picker.all {
			names[c.name] = true
		}
		if names["Disable LSP"] != enabled || names["Enable LSP"] == enabled || names["LSP: Go to Definition"] != enabled || names["LSP: Hover"] || names["LSP: Rename Symbol"] != enabled {
			t.Fatal("wrong LSP commands")
		}
		a.finishCommands(false)
	}
	run := func(name string) {
		t.Helper()
		a.openCommands()
		a.typed(name)
		if len(a.picker.matches) == 0 || a.picker.matches[0].name != name {
			t.Fatal("missing", name)
		}
		a.finishCommands(true)
	}
	// A stale command cannot start a scan on an old or default configuration.
	a.runCommand(command{id: lspDefinition})
	check(false)
	path, err := settingsPath()
	must(t, err)
	must(t, os.MkdirAll(filepath.Dir(path), 0700))
	must(t, os.WriteFile(path, []byte(`{"FontSize":16}`), 0600))
	check(false)
	run("Enable LSP")
	check(true)
	a.settings = &settingsPage{}
	a.changeSetting(enableLSP)
	a.settings = nil
	check(false)
	a.settings = &settingsPage{}
	a.changeSetting(enableLSP)
	a.settings = nil
	check(true)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a.lsp = &lspClient{ctx: ctx, stop: stop}
	run("Disable LSP")
	if ctx.Err() == nil {
		t.Fatal("helper still running")
	}
	check(false)
	run("Enable LSP")
	a.settings = &settingsPage{}
	a.changeSetting(enableLSP)
	a.settings = nil
	check(false)
	if len(a.usage.recent) != 0 {
		t.Fatal("stale LSP command in history")
	}
}

func TestLSPDefinition(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	text := "start\r\n\t😀éfunc"
	d.root = tiny(text)
	d.saved = d.root
	a.lspLocations(lspbridge.Definition, []lspbridge.Location{{Name: a.activeName(), Line: 1, Character: 4}})
	if d.main().Head != strings.Index(text, "func") {
		t.Fatal(d.main())
	}
	a.lspLocations(lspbridge.Definition, []lspbridge.Location{{Name: "../outside.go"}})
	if d != a.doc() || !strings.Contains(a.notice, "outside") {
		t.Fatal("accepted outside project", a.notice)
	}
}

func TestLSPOnDemand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell helper")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("PATH", dir)
	a := scrollApp()
	a.root = dir
	a.current().Name = "file.go"
	a.focus = "code"
	a.prefs.EnableLSP = true
	defer a.stopLSP()
	must(t, os.WriteFile(filepath.Join(dir, "quack-lsp"), []byte(`#!/bin/sh
echo started >> starts
while IFS= read -r line; do
  echo "$line" >> requests
  echo '{"Definitions":[{"Name":"file.go","Line":0,"Character":1}]}'
done
echo stopped > stopped
`), 0700))
	a.typed("draft")
	if a.lsp != nil {
		t.Fatal("typing launched LSP")
	}
	wait := func(check func() bool) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for !check() {
			if time.Now().After(end) {
				t.Fatal("timed out", a.notice)
			}
			time.Sleep(time.Millisecond)
		}
	}
	for i := 0; i < 2; i++ {
		a.askLSP(lspDefinition)
		wait(func() bool { a.pollScan(); return a.scanning == nil })
		if a.doc().main().Head != 1 {
			t.Fatal("missing definition", a.notice)
		}
	}
	a.runCommand(command{id: toggleLSP})
	wait(func() bool { _, err := os.Stat(filepath.Join(dir, "stopped")); return err == nil })
	starts, err := os.ReadFile(filepath.Join(dir, "starts"))
	must(t, err)
	data, err := os.ReadFile(filepath.Join(dir, "requests"))
	must(t, err)
	if string(starts) != "started\n" || strings.Count(string(data), `"Text":"draft`) != 2 {
		t.Fatal("lost draft or did not reuse helper")
	}
}

func TestSymbolHoverAndMenu(t *testing.T) {
	a := scrollApp()
	a.current().Name = "file.ts"
	a.focused, a.focus = true, "code"
	d := a.doc()
	d.root = tiny("const value = 42\n")
	d.saved = d.root
	x, y := a.codeX()+11*a.cw-1, a.editorList().origin()+a.lh/2
	move := event{kind: evMouse, x: x, y: y}
	a.mouse(move)
	if a.lsp != nil {
		t.Fatal("disabled hover created a client")
	}
	a.prefs.EnableLSP = true
	defer a.stopLSP()
	a.mouse(move)
	h := &a.lsp.hover
	if h.due.IsZero() || h.pending != nil || a.lsp.input != nil {
		t.Fatal("hover must wait for dwell")
	}
	token, anchor, ok := a.symbolAt(x, y)
	if !ok || token != (cursor{6, 11}) {
		t.Fatal(token, anchor)
	}
	if _, _, ok := a.symbolAt(x+1, y); ok {
		t.Fatal("space is not a symbol")
	}
	if _, _, ok := a.symbolAt(x, y+3*a.lh); ok {
		t.Fatal("below document")
	}
	// Supply a delayed result from the previously hovered token.
	h.pending = make(chan hoverResult, 1)
	h.pending <- hoverResult{h.ticket, lspbridge.HoverContent{Hover: "old"}}
	a.mouse(event{kind: evMouse, x: a.codeX() + 1, y: y})
	a.tickHover(time.Now())
	if h.card != nil || !d.main().empty() || d.main().Head != 0 {
		t.Fatal("late hover moved the caret or displayed stale text")
	}
	h.anchor = anchor
	h.due = time.Time{}
	h.pending = make(chan hoverResult, 1)
	h.pending <- hoverResult{h.ticket, lspbridge.HoverContent{Hover: "const value: 42"}}
	a.tickHover(time.Now())
	if h.card == nil || d.main().Head != 0 {
		t.Fatal("hover should appear without moving caret")
	}
	a.key(event{key: "Escape"})
	if h.card != nil {
		t.Fatal("hover survived Escape")
	}
	a.mouse(event{kind: evDown, button: 3, x: x, y: y})
	if a.treeMenu == nil || a.treeMenu.doc != d || a.treeMenu.symbolOffset != 6 || d.main().Head != a.at(x, y) || a.drag != "" {
		t.Fatal("right click missed token")
	}
	for i, action := range symbolActions {
		if a.treeMenu.action(len(clipboardActions)+i).label != action.name || action.method == lspbridge.Hover {
			t.Fatal("incorrect symbol menu", action)
		}
	}
	a.treeMenuKey(event{key: "Up"})
	a.treeMenuKey(event{key: "Return"})
	if a.picker == nil || a.picker.field.text != "value" || a.treeMenu != nil {
		t.Fatal("rename did not use clicked symbol")
	}
	a.finishCommands(false)
	a.stopLSP()
	a.prefs.EnableLSP = false
	a.mouse(event{kind: evDown, button: 3, x: x, y: y})
	if a.treeMenu == nil || a.treeMenu.count() != len(clipboardActions) || a.lsp != nil {
		t.Fatal("disabled symbol menu")
	}
}

func TestSymbolMenuAfterDrag(t *testing.T) {
	for _, tc := range []struct {
		name     string
		from, to int
		click    int // pixels from the start of the line, 10 per cell
		want     string
	}{
		{"last letter", 6, 11, 109, "greet"},
		{"right edge", 6, 11, 112, "greet"},
		{"left edge", 11, 6, 58, "greet"},
		{"inside expression", 6, 18, 83, "greet"},
		{"selected punctuation", 6, 18, 111, "greet"},
		{"second name", 6, 18, 133, "value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := scrollApp()
			a.current().Name = "file.ts"
			a.prefs.EnableLSP = true
			d := a.doc()
			d.root = tiny("let x=greet(value)\n")
			d.saved = d.root
			x, y := a.codeX(), a.editorList().origin()+a.lh/2
			a.mouse(event{kind: evDown, button: 1, clicks: 1, x: x + tc.from*a.cw, y: y})
			a.mouse(event{kind: evMouse, x: x + tc.to*a.cw, y: y})
			a.mouse(event{kind: evUp, button: 1, x: x + tc.to*a.cw, y: y})
			selection := cursor{tc.from, tc.to}
			if d.main() != selection {
				t.Fatal("drag selected", d.main())
			}
			for _, kind := range []int{evDown, evUp} {
				a.mouse(event{kind: kind, button: 3, clicks: 1, x: x + tc.click, y: y})
			}
			if a.treeMenu == nil || a.treeMenu.doc != d || a.drag != "" || d.main() != selection {
				t.Fatalf("menu=%v drag=%q selection=%v", a.treeMenu, a.drag, d.main())
			}
			press(a, "F2", 0)
			if a.picker == nil || a.picker.field.text != tc.want || d.main() != selection {
				t.Fatalf("rename should target %q without clearing the selection", tc.want)
			}
		})
	}
}

func TestSymbolMenuSelectionBounds(t *testing.T) {
	a := scrollApp()
	a.current().Name = "file.ts"
	a.prefs.EnableLSP = true
	d := a.doc()
	d.root = tiny("one + two")
	d.saved = d.root
	x, y := a.codeX(), a.editorList().origin()+a.lh/2
	click := func(x, y int) {
		t.Helper()
		a.mouse(event{kind: evDown, button: 3, clicks: 1, x: x, y: y})
		a.mouse(event{kind: evUp, button: 3, clicks: 1, x: x, y: y})
		if a.treeMenu == nil || a.treeMenu.count() != len(clipboardActions) {
			t.Fatal("menu targeted an unrelated symbol")
		}
		press(a, "Escape", 0)
	}
	d.set(cursor{3, 6})
	click(x+4*a.cw, y)
	if d.main() != (cursor{3, 6}) {
		t.Fatal("cleared punctuation-only selection")
	}
	d.set(cursor{6, 9})
	click(x+14*a.cw, y)
	d.set(cursor{6, 9})
	click(x+8*a.cw, y+a.lh)
}

func TestRenameAcrossDrafts(t *testing.T) {
	a := scrollApp()
	a.root = t.TempDir()
	a.prefs.EnableLSP = true
	a.Tabs = []*tab{{Name: "one.ts"}}
	initial := "let a = 1\n"
	second := "/*😀*/ a\n"
	for name, text := range map[string]string{"one.ts": initial, "two.ts": second} {
		must(t, os.WriteFile(filepath.Join(a.root, name), []byte(text), 0600))
	}
	must(t, a.loadTab(a.current()))
	defer func() {
		for _, tab := range a.Tabs {
			tab.doc.close()
		}
	}()
	a.doc().apply([]change{{0, 0, "// draft\n"}}, false)
	s, err := a.lspSnapshot(lspbridge.Rename, 13, "answer")
	must(t, err)
	file := func(name string, row, col int) renameFile {
		info, err := os.Stat(filepath.Join(a.root, name))
		must(t, err)
		e := lspbridge.TextEdit{NewText: "answer"}
		e.Range.Start = lspbridge.Position{Line: row, Character: col}
		e.Range.End = lspbridge.Position{Line: row, Character: col + 1}
		return renameFile{name, info, []lspbridge.TextEdit{e}}
	}
	before := a.doc().root
	first := file("one.ts", 1, 4)
	for _, bad := range []renameFile{file("two.ts", 0, 3), file("two.ts", 0, 88), file("two.ts", 1, 3)} {
		if a.applyRename(s, []renameFile{first, bad}) == nil || a.doc().root != before || len(a.Tabs) != 1 {
			t.Fatal("partial rename on invalid UTF-16 position")
		}
	}
	f := file("two.ts", 0, 7)
	must(t, a.applyRename(s, []renameFile{first, f}))
	if len(a.Tabs) != 2 || !a.doc().dirty() {
		t.Fatal("missing second draft")
	}
	for _, tab := range a.Tabs {
		d := tab.doc
		if !strings.Contains(string(d.root.read(0, d.root.len())), "answer") || len(d.carets) != 1 {
			t.Fatal(tab.Name)
		}
		raw, err := os.ReadFile(filepath.Join(a.root, tab.Name))
		must(t, err)
		if strings.Contains(string(raw), "answer") {
			t.Fatal("rename saved without user action")
		}
		d.history(false)
	}
	if a.doc().root != before || a.Tabs[1].doc.dirty() {
		t.Fatal("undo lost existing edits")
	}
	a.doc().apply([]change{{0, 0, "x"}}, false)
	if a.applyRename(s, []renameFile{first, f}) == nil {
		t.Fatal("stale rename applied")
	}
}

func TestRenameAfterOutsideChange(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	path := filepath.Join(a.root, "b.go")
	edit := lspbridge.TextEdit{NewText: "answer"}
	edit.Range.End.Character = 5
	edits := map[string][]lspbridge.TextEdit{"b.go": {edit}}
	s := lspSnapshot{dir: a.root, query: lspbridge.Request{NewName: "answer"}, asked: time.Now()}
	a.reviewRename(s, edits)
	if a.picker == nil {
		t.Fatal(a.notice)
	}
	for _, keepTime := range []bool{false, true} {
		if keepTime && runtime.GOOS == "windows" {
			continue
		}
		info, err := os.Stat(path)
		must(t, err)
		a.picker, a.notice = nil, ""
		s.asked = time.Now()
		time.Sleep(50 * time.Millisecond) // file times can be coarse
		must(t, os.WriteFile(path, []byte("other hello\n"), 0600))
		if keepTime {
			must(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
		}
		a.reviewRename(s, edits)
		if a.picker != nil || !strings.Contains(a.notice, "b.go changed") {
			t.Fatalf("time kept %v: %q", keepTime, a.notice)
		}
	}
}

func TestHoverFontZoom(t *testing.T) {
	a := scrollApp()
	a.palette = &themes[0]
	a.win = &window{}
	a.prefs.EnableLSP = true
	a.languageClient()
	for _, dpi := range []scale{1, 1.7} {
		a.win.pixelScale = dpi
		for _, size := range []float64{12, 16, 24, 10, 16.5, 36} {
			a.Font = size
			a.fonts()
			if a.hoverFonts != nil {
				t.Fatal("allocated or retained hover fonts before opening a hover")
			}
			// Spaces exercise real advances without uploading glyphs to the GPU.
			c := &hoverCard{text: "  ", runs: []lspbridge.HoverRun{
				{Start: 1, End: 2, Style: lspbridge.Emphasis},
			}}
			a.layoutHover(c, box{})
			body, italic := a.hoverFace(0), a.hoverFace(lspbridge.Emphasis)
			want := newFace(a.systemFonts.sans, dpi.fontPixels(size))
			line, baseline := a.lineMetrics(&want)
			advance, _ := want.GlyphAdvance(' ')
			if body.Metrics() != want.Metrics() || italic.Face != body.Face || italic == body ||
				a.hoverFace(lspbridge.InlineCode) != &a.code || a.hoverFace(lspbridge.CodeBlock) != &a.code {
				t.Fatalf("wrong hover faces at size %g, scale %g", size, dpi)
			}
			want.Close()
			if c.step != max(line, int(math.Ceil(size))+6) || c.baseline != c.step/2+baseline ||
				c.panel.w != int(math.Round(2*float64(advance)/64/float64(dpi)))+2*hoverPadX+hoverCopyWidth {
				t.Fatalf("wrong hover geometry at size %g, scale %g: %+v", size, dpi, c)
			}
			if size == a.prefs.InterfaceSize && (body != &a.files || italic != &a.italic) {
				t.Fatal("duplicated fonts at base zoom")
			}
			a.resetAtlas()
			if len(body.glyphs)+len(italic.glyphs) != 0 {
				t.Fatal("hover retained stale glyph locations")
			}
		}
	}
	a.stopLSP()
	if a.hoverFonts != nil {
		t.Fatal("retained zoomed hover fonts after disabling LSP")
	}
}

func TestHoverLayout(t *testing.T) {
	a := scrollApp()
	a.palette = &themes[0]
	a.Font, a.h, a.w = 16, 500, 587
	a.prefs.Minimap = false
	// Proportional, monospace and emphasis runs have different advances.
	for f, step := range map[*face]int{&a.files: 7, &a.code: 10, &a.italic: 8} {
		f.glyphs = make(map[rune]glyph)
		for r := ' '; r <= '~'; r++ {
			f.glyphs[r] = glyph{advance: step}
		}
	}
	sig := "function city(name: string): string"
	text := sig + "\nSee city docs and examples."
	link := strings.Index(text, "docs")
	card := &hoverCard{text: text, runs: []lspbridge.HoverRun{
		{Start: 0, End: len(sig), Style: lspbridge.CodeBlock, Language: "typescript"},
		{Start: len(sig) + 5, End: len(sig) + 9, Style: lspbridge.InlineCode},
		{Start: link, End: link + 4, Style: lspbridge.Emphasis, URL: "https://example.com/"},
	}}
	a.layoutHover(card, box{260, 50, 45, 24})
	if len(card.lines) != 3 || card.lines[1].indent == 0 || card.lines[0].cells[0].color != a.purple || card.lines[1].cells[0].color != a.teal {
		t.Fatalf("signature lost highlighting on wrap: %+v", card.lines)
	}
	x, y := card.panel.x+hoverPadX, card.panel.y+hoverPadY
	at, url := a.hoverHit(card, x+5*7+4*10+2, y+2*card.step)
	if at != link || url != "https://example.com/" {
		t.Fatal("mixed style link hit", at, link, url)
	}
	a.hoverCardMouse(card, event{kind: evDown, button: 3, x: x + 5*7 + 4*10 + 2, y: y + 2*card.step})
	if a.treeMenu == nil || len(a.treeMenu.actions) != 2 || a.treeMenu.actions[1].label != "Copy URL" || card.pressedLink != "" {
		t.Fatal("right click did not open the link menu")
	}
	a.treeMenu = nil
	start, _ := a.hoverHit(card, x, y)
	end, _ := a.hoverHit(card, x+300, y+card.step)
	if card.text[start:end] != sig {
		t.Fatal("soft wrapping changed selected text", card.text[start:end])
	}
	empty := &hoverCard{text: "\n\ntext", runs: []lspbridge.HoverRun{{End: 1, Style: lspbridge.CodeBlock}}}
	a.layoutHover(empty, box{})
	if len(empty.lines) != 3 || empty.lines[2].cells[0].color != a.fg {
		t.Fatal("empty fence swallowed prose", empty.lines)
	}

	// A short hover has no separate header or fixed minimum width.
	small := &hoverCard{text: "word"}
	a.layoutHover(small, box{260, 50, 45, 24})
	if small.panel.h != small.step+2*hoverPadY || small.panel.w != 4*7+2*hoverPadX+hoverCopyWidth {
		t.Fatal("unexpected space around a single line", small.panel)
	}
	// A long signature at the right edge can extend left before it wraps.
	a.w, a.prefs.Minimap = 1280, true
	wide := &hoverCard{text: strings.Repeat("x", 115)}
	a.layoutHover(wide, box{a.codeRight() - 30, 50, 30, 24})
	b := wide.panel
	if wide.rows != 1 || b.w < 805 || b.x < a.Width || b.x+b.w > a.codeRight() || wide.copyButton().x < b.x+hoverPadX+805 {
		t.Fatal("unnecessary wrap, overflow or copy icon overlap", b)
	}
	// The icon must stay clear of selectable text on every scroll step.
	long := &hoverCard{text: strings.Repeat("item\n", 14)}
	a.layoutHover(long, box{260, 50, 45, 24})
	long.row = position(len(long.lines) - long.rows)
	button := long.copyButton()
	end, _ = a.hoverHit(long, button.x-1, button.y+button.h/2)
	if long.row == 0 || end != int(long.row)*5+4 {
		t.Fatal("copy icon overlaps scrolled text", long.row, end)
	}
	if button.x+button.w != long.track().x || small.copyButton().x+hoverCopyWidth != small.panel.x+small.panel.w-5 {
		t.Fatal("copy button should end at the scrollbar or the normal code inset")
	}
}

func scrollHover(t *testing.T, a *app, lines int) *hoverCard {
	t.Helper()
	a.h, a.Font, a.palette = 560, a.prefs.FontSize, &themes[0]
	a.prefs.EnableLSP, a.focused = true, true
	a.current().Name = "file.go"
	a.files.glyphs = map[rune]glyph{'x': {advance: 8}}
	c := &hoverCard{text: strings.Repeat("xxxx\n", lines)}
	a.languageClient().hover = hoverState{doc: a.doc(), version: a.doc().version, card: c}
	t.Cleanup(a.stopLSP)
	a.layoutHover(c, box{300, 64, 40, a.lh})
	return c
}

func TestHoverScrollbarSpacing(t *testing.T) {
	a := scrollApp()
	c := scrollHover(t, a, 48)
	a.code.glyphs = a.files.glyphs
	c.lines[0].cells[0].style = lspbridge.CodeBlock
	s, track := a.hoverList(c), c.track()
	bar := a.scrollTarget("hoverScroll")
	if bar.top() != track.y || bar.height != track.h || bar.origin() != s.origin() || bar.limit() != s.limit() {
		t.Fatal("arrow hit area changed the text viewport")
	}
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2} {
		a.scale = dpi
		a.scrollCap = box{w: dpi.thumbWidth(), h: dpi.thumbWidth()}
		a.icons[iconScrollUp] = box{w: 2 * dpi.px(10), h: 2 * dpi.px(10)}
		a.icons[iconScrollDown] = a.icons[iconScrollUp]
		a.list = nil
		a.drawHoverLines(c)
		if len(a.list) != 6 {
			t.Fatal("expected a code background, thumb and arrows")
		}
		bg, thumb := a.list[0], a.list[1]
		left := int(thumb.x) - int(bg.x+bg.w)
		right := dpi.px(c.panel.x+c.panel.w-1) - int(thumb.x+thumb.w)
		if left != right || left <= 0 {
			t.Fatalf("scale %g: scrollbar gaps %d and %d", dpi, left, right)
		}
		// The arrow masks have transparent margins. Measure the painted tips.
		mask := (&painter{scale: dpi}).iconMask(iconScrollUp)
		i := 0
		for mask.Pix[i] == 0 {
			i++
		}
		margin := i / mask.Stride
		up, down := a.list[4], a.list[5]
		if int(up.y)+margin != int(bg.y) || int(down.y+down.h)-margin != dpi.px(s.top()+s.height) {
			t.Fatalf("scale %g: arrow tips missed the code edges", dpi)
		}
	}
}

func TestHoverWheel(t *testing.T) {
	a := scrollApp()
	c := scrollHover(t, a, 48)
	s := a.hoverList(c)
	c.lines[1].cells[0].link = "https://example.com/"
	a.prefs.SmoothFactor = 0.25
	e := event{kind: evWheel, x: c.panel.x + hoverPadX, y: s.top() + c.step - 4, dy: -0.5, continuous: true}
	a.mouse(e)
	if s.offset() != 0 || !a.scrolling() || s.destination() != 32 || c.over != "" {
		t.Fatal("hover did not queue a fractional wheel step")
	}
	now := a.wheel.input
	a.animateScroll(now)
	a.tickHover(now)
	if a.lsp.hover.card != c || s.offset() != 8 || c.over == "" {
		t.Fatal("link did not follow the partially visible row", s.offset(), c.over)
	}
	a.animateScroll(now.Add(time.Second))
	if s.offset() != 32 || a.scrolling() || a.doc().row != 0 {
		t.Fatal("wheel did not settle on the hover alone")
	}
	a.prefs.ScrollSpeed = 0
	e.dy, e.continuous = -1, false
	a.mouse(e)
	if s.offset() != 32+c.step || a.scrolling() {
		t.Fatal("instant scrolling should move one row")
	}
	a.prefs.ScrollSpeed = 1
	a.mouse(e)
	a.key(event{key: "Escape"})
	if a.scrolling() || a.cadence.pos != nil || a.lsp.hover.card != nil {
		t.Fatal("dismissed hover retained wheel motion")
	}
	short := scrollHover(t, a, 2)
	a.mouse(e)
	if short.track().w != 0 || a.scrolling() || a.doc().row != 0 {
		t.Fatal("a short hover should consume the wheel without moving")
	}
}

func TestHoverSelectionAutoScroll(t *testing.T) {
	a := scrollApp()
	c := scrollHover(t, a, 24)
	s := a.hoverList(c)
	x, y := c.panel.x+hoverPadX, s.top()+s.height
	a.mouse(event{kind: evDown, x: x, y: s.top() + c.step, button: 1, clicks: 1})
	a.mouse(event{kind: evMouse, x: x + 24, y: y + 200})
	now := time.Unix(100, 0)
	a.animateScroll(now)
	a.paint = false
	if a.wait() != 1 || c.selection != (cursor{5, (c.rows-1)*5 + 3}) {
		t.Fatal("selection must start at the visible edge and keep scheduling frames", c.selection)
	}
	advance := func(frames int) {
		for i := 0; i < frames; i++ {
			now = now.Add(50 * time.Millisecond)
			a.animateScroll(now)
			a.tickHover(now)
		}
	}
	advance(1)
	if s.offset() != selectionScrollCap/20 || c.selection != (cursor{5, s.index(y-1)*5 + 3}) {
		t.Fatal("stationary drag missed the partial bottom line", s.offset(), c.selection)
	}
	a.mouse(event{kind: evMouse, x: x + 16, y: y - 10})
	advance(1)
	if a.scrolling() || s.offset() != selectionScrollCap/20 {
		t.Fatal("reentering the hover did not stop scrolling")
	}
	a.mouse(event{kind: evMouse, x: x + 32, y: y + 200})
	advance(6)
	if s.offset() != s.limit() || a.scrolling() || c.selection != (cursor{5, len(c.text) - 1}) {
		t.Fatal("selection did not stop at the last line", s.offset(), c.selection)
	}
	a.mouse(event{kind: evMouse, x: x, y: s.top() - 200})
	advance(6)
	if s.offset() != 0 || a.scrolling() || c.selection != (cursor{5, 0}) {
		t.Fatal("reverse selection missed the top edge", s.offset(), c.selection)
	}
	a.mouse(event{kind: evMouse, x: x + 16, y: y + 200})
	advance(2)
	a.mouse(event{kind: evUp, button: 1, x: x + 16, y: y + 200})
	row, selected := c.row, c.selection
	advance(1)
	if a.drag != "" || a.scrolling() || c.row != row || c.selection != selected || a.doc().row != 0 || a.doc().main() != point(0) {
		t.Fatal("releasing outside the hover moved the selection or editor")
	}
}

func TestHoverCopyFeedback(t *testing.T) {
	a := scrollApp()
	a.prefs.EnableLSP, a.focused = true, true
	a.current().Name = "file.ts"
	c := a.languageClient()
	defer a.stopLSP()
	now := time.Now()
	card := &hoverCard{text: "value", selection: cursor{0, 5}, panel: box{260, 80, 120, 34}, step: 22, rows: 1, lines: []hoverLine{{}}}
	card.copiedText(1, true)
	if _, id := card.hoveredCopyButton(a.hoverList(card), card.panel.x+hoverPadX, card.panel.y+hoverPadY); card.selection.empty() || !card.wordUntil.IsZero() || id != 0 {
		t.Fatal("LSP should keep its selection and use only its fixed copy icon")
	}
	c.hover = hoverState{doc: a.doc(), version: a.doc().version, card: card}
	a.tickHover(now)
	if card.copiedUntil.IsZero() || a.paint {
		t.Fatal("copy feedback expired early")
	}
	a.tickHover(card.copiedUntil)
	if !card.copiedUntil.IsZero() || !a.paint || c.hover.card != card || card.selection.empty() {
		t.Fatal("feedback should expire without clearing selection or dismissing the hover")
	}
}

func TestLSPDefinitionDuringIndex(t *testing.T) {
	a := previewApp(t)
	a.prefs.Minimap = false
	a.open("a.go")
	must(t, os.WriteFile(filepath.Join(a.root, "large.go"), []byte(strings.Repeat("rows\n", 100000)), 0600))
	a.lspLocations(lspbridge.Definition, []lspbridge.Location{{Name: "large.go", Line: 99000, Character: 2}})
	if a.target == nil {
		t.Fatal("did not wait for the index", a.notice)
	}
	d := a.doc()
	res := <-d.src.indexResults()
	d.src.ready <- res
	a.tick()
	if a.activeName() != "large.go" || a.doc().main() != point(99000*5+2) {
		t.Fatal(a.activeName(), a.doc().main(), a.notice)
	}
}

func TestRenameSymbolKeyWithoutLSP(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.focus = "code"
	press(a, "F2", ctrl)
	if a.naming != nil {
		t.Fatal("renamed the file instead of the symbol")
	}
}

func TestLSPUsesUnopenedDrafts(t *testing.T) {
	a := scrollApp()
	a.root = t.TempDir()
	a.prefs.EnableLSP = true
	for _, name := range []string{"open.ts", "draft.ts", "clean.ts", "large.ts", "changed.ts", "missing.ts"} {
		must(t, os.WriteFile(filepath.Join(a.root, name), []byte("let a = 1\n"), 0600))
	}
	draft := []delta{{Add: []byte("// draft\n")}}
	a.Tabs = []*tab{{Name: "open.ts"}, {Name: "draft.ts"}, {Name: "large.ts"}, {Name: "clean.ts"}, {Name: "changed.ts", Edits: draft}, {Name: "missing.ts", Edits: draft}}
	must(t, os.Remove(filepath.Join(a.root, "missing.ts")))
	must(t, a.loadTab(a.Tabs[0]))
	defer func() {
		for _, tab := range a.Tabs {
			if tab.doc != nil {
				tab.doc.close()
			}
		}
	}()
	// Leave tabs as they are after a restart.
	restart := func(tab *tab, text string) {
		must(t, a.loadTab(tab))
		tab.doc.apply([]change{{0, 0, text}}, false)
		tab.capture()
		tab.doc.close()
		tab.doc = nil
	}
	restart(a.Tabs[2], strings.Repeat("/", lspbridge.MaxDocument))
	for _, action := range []string{lspbridge.Definition, lspbridge.Diagnostics} {
		restart(a.Tabs[1], "// draft\n")
		a.Tabs[1].Edits = draft
		s, err := a.lspSnapshot(action, 0, "")
		must(t, err)
		if len(s.roots) != 2 || contents(s.roots["draft.ts"]) != "// draft\nlet a = 1\n" {
			t.Fatal(action, s.roots)
		}
	}
	if a.Tabs[3].doc != nil || a.Tabs[4].doc != nil {
		t.Fatal("loaded a clean tab or recovered a changed file")
	}
	if _, err := a.lspSnapshot(lspbridge.Rename, 0, "b"); err == nil {
		t.Fatal("rename ignored a draft it cannot open")
	}
}

func TestRenameDuringIndexing(t *testing.T) {
	a := previewApp(t)
	a.prefs.EnableLSP, a.TrustLSP = true, true
	path := filepath.Join(a.root, "a.go")
	must(t, os.WriteFile(path, []byte("name\n"+strings.Repeat("x\n", initialPages*pageSize)), 0600))
	a.open("a.go")
	d := a.doc()
	d.apply([]change{{4, 4, " "}}, false)
	s, err := a.lspSnapshot(lspbridge.Rename, 0, "other")
	must(t, err)
	must(t, d.installIndex(<-d.src.indexResults()))
	if d.root == s.roots["a.go"] {
		t.Fatal("index did not rebuild the root")
	}
	info, err := os.Stat(path)
	must(t, err)
	edit := lspbridge.TextEdit{NewText: "other"}
	edit.Range.End.Character = 4
	files := []renameFile{{"a.go", info, []lspbridge.TextEdit{edit}}}
	must(t, a.applyRename(s, files))
	if string(d.root.read(0, 5)) != "other" || a.applyRename(s, files) == nil {
		t.Fatal("expected rename to accept reindexing but reject edited text")
	}
}

// Hover text is drawn in short pieces, but spaced like one label.
func TestHoverLetterSpacing(t *testing.T) {
	const text = "George Stagas merged illegible minimum"
	sans := readFont(dejavuSansPath)
	for _, dpi := range []scale{1, 1.25, 1.5, 1.7, 2} {
		a := historyHintApp(historyCommit{id: "abc", author: text, subject: text}, dpi)
		f := newFace(sans, dpi.px(12))
		// Presize every glyph so the test never uploads to a texture.
		for r := ' '; r <= '~'; r++ {
			advance, _ := f.GlyphAdvance(r)
			whole := dpi.logical(advance.Round())
			f.glyphs[r] = glyph{at: box{int(r), 0, 1, 1}, advance: whole,
				sub: int(math.Round(float64(advance)/float64(dpi))) - whole*64}
		}
		a.small, a.ui, a.files = f, f, f
		line := hoverLine{face: &a.small}
		c := &hoverCard{text: text, step: 22, baseline: 15, rows: 1, panel: box{40, 40, 900, 34}}
		line.cells = a.measureHover(c)[0].cells
		c.lines = []hoverLine{line}
		a.w = 1000
		a.full()
		a.list = nil
		a.drawHoverLines(c)
		got := a.list
		a.list = nil
		a.label(&a.small, c.panel.x+hoverPadX, c.panel.y+hoverPadY+c.baseline, text, a.fg)
		if len(got) < len(a.list) || len(a.list) != len(text) {
			t.Fatal("missing letters", dpi, len(got), len(a.list))
		}
		for i, want := range a.list {
			if got[i].x != want.x || got[i].u != want.u {
				t.Fatalf("letter %d at scale %g: %d, want %d", i, dpi, got[i].x, want.x)
			}
		}
		f.Close()
	}
}

package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

func scrollApp() *app {
	root := tiny(strings.Repeat(strings.Repeat("x", 130)+"\n", 100))
	d := &document{root: root, saved: root, carets: []cursor{point(0)}}
	a := &app{
		prefs:   defaults(),
		session: &session{Width: 200, TrustLSP: true, Tabs: []*tab{{Name: "file", doc: d}}},
		painter: &painter{w: 960, h: bar + 147, cw: 10, lh: 25},
		entries: make([]entry, 100),
	}
	// Context menus measure their labels, even without loaded fonts.
	for _, f := range []*face{&a.ui, &a.small, &a.strong} {
		f.glyphs = map[rune]glyph{}
		for r := ' '; r <= '~'; r++ {
			f.glyphs[r] = glyph{advance: 6}
		}
		f.glyphs['…'] = glyph{advance: 6}
	}
	return a
}

func TestScrollClock(t *testing.T) {
	start := time.Unix(100, 0)
	for _, hz := range []int{60, 144} {
		c := scrollClock{interval: time.Second / time.Duration(hz)}
		now := start
		for i := 0; i < hz; i++ {
			if !c.ready(now, true) || c.ready(now.Add(time.Millisecond), true) {
				t.Fatal("wheel event triggered an extra frame", hz, i)
			}
			// A fast swap followed by SDL's whole-millisecond wait.
			now = now.Add(3 * time.Millisecond)
			now = now.Add(time.Duration(c.timeout(1, now)) * time.Millisecond)
		}
		if now.Sub(start) != time.Second {
			t.Fatal("frame clock drifted", hz, now.Sub(start))
		}
		now = now.Add(time.Second)
		if c.timeout(1, now) != 0 || !c.ready(now, true) || c.ready(now, true) {
			t.Fatal("expected one frame after a slow swap")
		}
		if !c.ready(now, false) || c.timeout(500, now) != 500 || !c.ready(now, true) {
			t.Fatal("scroll deadline delayed other input or the next gesture")
		}
	}
}

func TestScrollResponse(t *testing.T) {
	now := time.Unix(100, 0)
	for _, rate := range []int{30, 60, 120, 144} {
		a := scrollApp()
		s := a.editorList()
		// Input between frames should accumulate, including a reversal.
		for _, d := range []float64{0.25, 0.5, 0.5, -0.25} {
			a.wheel.push(s.pos, s.stride, s.limit(), s.height, d*wheelPixels, false, now, a.prefs)
		}
		a.animateScroll(now)
		if got := float64(*s.pos) * float64(s.stride); math.Abs(got-19.2) > 0.001 {
			t.Fatalf("first frame moved %g instead of 30%% of 64", got)
		}
		for i := 1; i <= rate/6; i++ {
			a.animateScroll(now.Add(time.Duration(i) * time.Second / time.Duration(rate)))
		}
		want := 64 * (1 - math.Pow(0.7, 11))
		if got := float64(*s.pos) * float64(s.stride); math.Abs(got-want) > 0.001 {
			t.Fatalf("at %d Hz got %g, want %g", rate, got, want)
		}
		a.animateScroll(now.Add(time.Second))
		if s.offset() != 64 || a.scrolling() {
			t.Fatal("filter did not settle on the target")
		}
	}
}

func TestScrollFactor(t *testing.T) {
	now := time.Unix(100, 0)
	for _, speed := range []float64{0, 0.01, 0.3, 0.76, 1, 2, 10} {
		for _, continuous := range []bool{false, true} {
			a := scrollApp()
			a.prefs.ScrollSpeed = speed
			e := event{x: a.codeX(), dy: -0.5, continuous: continuous}
			a.scrollAt(e, now)
			a.scrollAt(e, now)
			if a.scrolling() != (speed > 0) {
				t.Fatalf("speed %g animated=%v", speed, a.scrolling())
			}
			a.animateScroll(now.Add(time.Second))
			want := speed * wheelPixels
			if speed == 0 {
				want = float64(a.lh)
				if continuous {
					want = wheelPixels
				}
			}
			if got := float64(a.doc().row) * float64(a.lh); math.Abs(got-want) > 0.001 || a.scrolling() {
				t.Fatalf("speed %g continuous=%v: got %g, want %g", speed, continuous, got, want)
			}
		}
	}
}

func TestAdaptiveWheel(t *testing.T) {
	// Queue all the events in a single frame, retaining their SDL timestamps.
	now := time.Unix(100, 0)
	for _, power := range []float64{0, 0.5, 1, 2} {
		a := scrollApp()
		a.prefs.AdaptivePower = power
		e := event{x: a.codeX(), dy: -1, wheelTime: 1000}
		for _, tt := range []struct {
			gap  uint32
			rate float64
		}{{0, 0.1}, {400, 0.1}, {150, 0.2}, {60, 0.5}, {30, 1}, {20, 1.5}, {15, 2}, {1, 30}, {0, 30}} {
			prev := a.wheel.target
			e.wheelTime += tt.gap
			a.scrollAt(e, now)
			want := 64 * max(0.1, min(3, math.Pow(tt.rate, power)))
			if got := a.wheel.target - prev; math.Abs(got-want) > 1e-6 || !a.cadence.discrete {
				t.Fatalf("power %g, gap %d: moved %g, want %g", power, tt.gap, got, want)
			}
		}
	}
}

func TestAdaptivePanAndReversal(t *testing.T) {
	now := time.Unix(100, 0)
	a := scrollApp()
	a.win = &window{touchpadSource: "DirectManipulation"}
	e := event{x: a.codeX(), dy: -1}
	a.scrollAt(e, now)
	a.scrollAt(e, now.Add(10*time.Millisecond))
	a.animateScroll(now.Add(20 * time.Millisecond))
	start := a.editorList().offset()
	if start < 7 || a.wheel.target < 190 {
		t.Fatal("missing fast swipe", start, a.wheel.target)
	}
	e.dy = 1
	a.scrollAt(e, now.Add(25*time.Millisecond))
	a.animateScroll(now.Add(time.Second))
	if got := start - a.editorList().offset(); got != 6 && got != 7 {
		t.Fatal("reversal should cancel remaining travel and move slowly", got)
	}
	a.prefs.SmoothFactor = 1
	a.scrollAt(event{x: 50, dy: -1}, now.Add(time.Second))
	a.scrollAt(event{x: a.codeX(), dx: 1}, now.Add(time.Second+8*time.Millisecond))
	if a.sidebarList().offset() != 6 || a.editorColumns().offset() != 6 {
		t.Fatal("acceleration leaked across views")
	}
}

func TestAdaptiveBypassesFractionalInput(t *testing.T) {
	now := time.Unix(100, 0)
	a := scrollApp()
	a.prefs.SmoothFactor = 1
	a.prefs.ScrollSpeed = 0.5
	a.win = &window{touchpadSource: "wheel"}
	for i, dy := range []float64{-0.25, -1, -0.5, -1} {
		a.scrollAt(event{x: a.codeX(), dy: dy}, now.Add(time.Duration(i)*8*time.Millisecond))
		if a.cadence.discrete || a.scrolling() {
			t.Fatal("fractional gesture switched to adaptive mode")
		}
	}
	if got := a.editorList().offset(); got != 88 {
		t.Fatal("fractional distance", got)
	}
	a.scrollAt(event{x: a.codeX(), dy: -1}, now.Add(time.Second))
	if !a.cadence.discrete || a.editorList().offset() != 91 {
		t.Fatal("did not return to adaptive mode")
	}
	a.scrollAt(event{x: a.codeX(), dy: -1, continuous: true}, now.Add(time.Second+8*time.Millisecond))
	if a.cadence.discrete || a.editorList().offset() != 123 {
		t.Fatal("native pan must bypass adaptive mode")
	}
}

func TestSmoothFactor(t *testing.T) {
	now := time.Unix(100, 0)
	for _, windows := range []bool{false, true} {
		prev := 0.0
		for _, factor := range []float64{0.01, 0.1, 0.3, 0.7, 1} {
			a := scrollApp()
			if windows {
				a.win = &window{touchpadSource: "wheel"}
			}
			a.prefs.SmoothFactor = factor
			a.prefs.AdaptivePower = 0
			a.scrollAt(event{x: a.codeX(), dy: -1}, now)
			if a.scrolling() != (factor < 1) {
				t.Fatal("wrong animation mode", factor)
			}
			a.animateScroll(now)
			got := float64(a.doc().row) * float64(a.lh)
			if got <= prev || got > 64 {
				t.Fatalf("factor %g got %g, previous %g", factor, got, prev)
			}
			prev = got
			a.animateScroll(now.Add(time.Minute))
			if a.editorList().offset() != 64 || a.scrolling() {
				t.Fatal("smoothing changed target", factor)
			}
		}
	}
}

func TestWindowsWheelSteps(t *testing.T) {
	now := time.Unix(100, 0)
	for _, hz := range []int{30, 60, 120, 144} {
		a := scrollApp()
		a.win = &window{touchpadSource: "DirectManipulation"}
		a.prefs.ScrollSpeed = 0.5
		a.prefs.AdaptivePower = 0
		e := event{x: a.codeX(), dy: -1}
		a.scrollAt(e, now)
		a.animateScroll(now)
		s := a.editorList()
		last := s.offset()
		if last < 1 || last > 4 {
			t.Fatalf("first frame jumped %d px", last)
		}
		for i := 1; i <= hz; i++ {
			at := now.Add(time.Duration(i) * time.Second / time.Duration(hz))
			if i == hz/10 {
				v := a.wheel.velocity
				a.scrollAt(e, at)
				if v <= 0 || v != a.wheel.velocity {
					t.Fatal("lost velocity between notches")
				}
			}
			a.animateScroll(at)
			if got := s.offset(); got < last || got > wheelPixels {
				t.Fatalf("%d Hz step moved from %d to %d", hz, last, got)
			}
			last = s.offset()
		}
		if last != wheelPixels || a.scrolling() {
			t.Fatalf("%d Hz did not settle at %d", hz, wheelPixels)
		}
		e.dy = 1.0 / 120
		for i := 0; i < 120; i++ {
			a.scrollAt(e, now.Add(time.Second))
		}
		a.animateScroll(now.Add(2 * time.Second))
		if s.offset() != 32 {
			t.Fatal("lost fractional wheel input", s.offset())
		}
	}
}

func TestInstantWheelRows(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	a.lh = 37
	e := event{x: a.codeX(), dy: -1}
	a.scroll(e)
	if a.doc().row != 1 || a.scrolling() {
		t.Fatal("one editor row", a.doc().row)
	}
	e.x = 50
	a.scroll(e)
	if a.TreeRow != 1 || a.scrolling() {
		t.Fatal("one tree row", a.TreeRow)
	}
	a.search.text = "x"
	a.results = make([]result, 100)
	a.scroll(e)
	if a.resultRow != 1 || a.scrolling() {
		t.Fatal("one search result", a.resultRow)
	}
}

func TestAxisDebounce(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	now := time.Unix(100, 0)
	e := event{x: a.codeX(), dx: 0.25, dy: -0.5, continuous: true}
	a.scrollAt(e, now)
	// A stronger sideways sample during the gesture can't switch axes.
	e.dx, e.dy = 0.75, -0.125
	now = now.Add(axisDebounce - time.Millisecond)
	a.scrollAt(e, now)
	if a.editorList().offset() != 40 || a.doc().col != 0 {
		t.Fatal("lost lock during vertical gesture")
	}
	now = now.Add(axisDebounce)
	a.scrollAt(e, now)
	e.dx, e.dy = 0.125, -0.75
	a.scrollAt(e, now.Add(time.Millisecond))
	if a.editorList().offset() != 40 || a.doc().col.pixels(a.cw) != 56 {
		t.Fatal("new horizontal gesture did not lock")
	}
	e.x = 50
	a.scrollAt(e, now.Add(2*time.Millisecond))
	if a.sidebarList().offset() != 48 {
		t.Fatal("moving to the tree should start a fresh gesture")
	}
	a.stopScroll()
	e.dx, e.dy = 1, -0.1
	a.scrollAt(e, now.Add(3*time.Millisecond))
	if a.sidebarList().offset() != 48 {
		t.Fatal("sideways gesture moved the tree")
	}
}

func TestQuickScrollTurn(t *testing.T) {
	for _, smooth := range []bool{false, true} {
		for _, horizontal := range []bool{false, true} {
			a := scrollApp()
			if !smooth {
				a.prefs.ScrollSpeed = 0
			}
			a.prefs.OverscrollBounce = false
			now := time.Unix(100, 0)
			start, turn := event{continuous: true, x: a.codeX(), dx: 1}, event{continuous: true, x: a.codeX(), dy: -1}
			first, second := a.editorColumns(), a.editorList()
			if !horizontal {
				start, turn = turn, start
				first, second = second, first
			}
			a.scrollAt(start, now)
			a.animateScroll(now)
			at := first.offset()
			a.scrollAt(turn, now.Add(45*time.Millisecond))
			a.animateScroll(now.Add(time.Second))
			if at == 0 || first.offset() != at || second.offset() != wheelPixels {
				t.Fatalf("horizontal first=%v smooth=%v: got %d,%d want %d,%d", horizontal, smooth, first.offset(), second.offset(), at, wheelPixels)
			}
		}
	}
}

func TestTrackpadTurnWithNoise(t *testing.T) {
	for _, sidebar := range []bool{false, true} {
		a := scrollApp()
		a.prefs.ScrollSpeed = 0
		a.prefs.OverscrollBounce = false
		x, view := a.codeX(), a.editorList()
		if sidebar {
			x, view = 80, a.sidebarList()
		}
		now := time.Unix(100, 0)
		// A stray initial horizontal pixel followed by a vertical swipe
		// with a small persistent sideways component.
		e := event{x: x, continuous: true, dx: 1.0 / wheelPixels}
		a.scrollAt(e, now)
		e.dx, e.dy = 1.5/wheelPixels, -8.0/wheelPixels
		for i := 1; i <= 30; i++ {
			a.scrollAt(e, now.Add(time.Duration(i)*8*time.Millisecond))
			if i >= 2 && view.offset() != i*8 {
				t.Fatalf("sidebar=%v: after %d samples moved %d pixels", sidebar, i, view.offset())
			}
		}
	}
}

func TestBlockedScrollDoesNotCaptureGesture(t *testing.T) {
	a := scrollApp()
	a.prefs.OverscrollBounce = false
	a.prefs.ScrollSpeed = 0
	now := time.Unix(100, 0)
	a.scrollAt(event{continuous: true, x: a.codeX(), dx: -0.5}, now)
	a.scrollAt(event{continuous: true, x: a.codeX(), dx: -0.04, dy: -0.25}, now.Add(8*time.Millisecond))
	if a.editorList().offset() != 16 || a.doc().col != 0 {
		t.Fatal("horizontal input at the left edge blocked the vertical swipe")
	}
	a.scrollAt(event{continuous: true, x: a.codeX(), dx: 0.25, dy: -0.005}, now.Add(16*time.Millisecond))
	if a.editorColumns().offset() != 16 || a.editorList().offset() != 16 {
		t.Fatal("subpixel noise blocked a horizontal turn")
	}
}

func TestTinyCrossAxisSamples(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	now := time.Unix(100, 0)
	e := event{x: a.codeX(), continuous: true, dy: -0.125}
	a.scrollAt(e, now)
	sideways := event{x: a.codeX(), continuous: true, dx: 0.5 / wheelPixels}
	a.scrollAt(sideways, now.Add(8*time.Millisecond))
	a.scrollAt(e, now.Add(16*time.Millisecond))
	if a.doc().col != 0 || a.editorList().offset() != 16 {
		t.Fatal("isolated half pixel broke the axis lock")
	}
	a.scrollAt(sideways, now.Add(24*time.Millisecond))
	a.scrollAt(sideways, now.Add(32*time.Millisecond))
	if a.doc().col.pixels(a.cw) != 1 || a.editorList().offset() != 16 {
		t.Fatal("lost the start of a slow horizontal turn")
	}
}

func TestAxisSwitchStopsFilter(t *testing.T) {
	a := scrollApp()
	now := time.Unix(100, 0)
	a.scrollAt(event{x: a.codeX(), dy: -1}, now)
	a.animateScroll(now)
	row := a.doc().row
	if !a.scrolling() || row == 0 {
		t.Fatal("expected an unfinished vertical animation")
	}
	now = now.Add(axisDebounce)
	a.scrollAt(event{x: a.codeX(), dx: 1, dy: -0.1}, now)
	a.animateScroll(now.Add(time.Second))
	if a.doc().row != row || a.doc().col.pixels(a.cw) != wheelPixels {
		t.Fatal("vertical animation continued during horizontal scroll")
	}
}

func TestHorizontalScrollPastOffscreenLine(t *testing.T) {
	for _, smooth := range []bool{false, true} {
		a := scrollApp()
		if !smooth {
			a.prefs.ScrollSpeed = 0
		}
		d := a.doc()
		d.root = tiny(strings.Repeat("x", 160) + strings.Repeat("\nshort", 100))
		now := time.Unix(100, 0)
		scroll := func(dx, dy float64) {
			a.scrollAt(event{x: a.codeX(), dx: dx, dy: dy, continuous: true}, now)
			now = now.Add(time.Second)
			a.animateScroll(now)
		}
		scroll(5, 0)
		scroll(0, -10)
		if a.editorList().index(bar) < 1 || d.col.pixels(a.cw) != 320 {
			t.Fatal("expected long line above viewport")
		}
		scroll(-0.25, 0)
		if got := d.col.pixels(a.cw); got != 304 {
			t.Fatalf("smooth=%t: snapped to %d instead of scrolling left 16 pixels", smooth, got)
		}
		scroll(100, 0)
		if got, want := d.col.pixels(a.cw), (160+3)*a.cw-(a.codeRight()-a.codeX()); got != want {
			t.Fatalf("smooth=%t: reached %d instead of document limit %d", smooth, got, want)
		}
	}
}

func TestHorizontalScrollDuringIndexing(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	text := strings.Repeat("a\n", initialPages*pageSize/2) + strings.Repeat("x", 300)
	d, err := loadDoc(fixture(t, "long.txt", text))
	must(t, err)
	defer d.close()
	a.current().doc = d
	d.col = 100
	if d.root.widestLine(4) != 1 {
		t.Fatal("unindexed bytes treated as a single long line")
	}
	a.scroll(event{continuous: true, x: a.codeX(), dx: -1})
	if got := d.col.pixels(a.cw); got != 100*a.cw-wheelPixels {
		t.Fatal("lost restored horizontal offset while indexing", got)
	}
	waitForIndex(t, d)
	a.scroll(event{continuous: true, x: a.codeX(), dx: 100})
	if d.root.widestLine(4) != 300 || d.col.pixels(a.cw) != a.editorColumns().limit() {
		t.Fatal("offscreen line from the background index was ignored")
	}
}

func TestGutterShadow(t *testing.T) {
	a := scrollApp()
	a.scale = 163.0 / 96
	a.prefs.LineNumbers, a.prefs.HighlightLine = false, false
	d := a.doc()
	d.src = &source{}
	// Empty glyphs leave only the shadow in the pane's draw list.
	a.code.glyphs = map[rune]glyph{'x': {}}
	s := a.editorList()
	draw := func(offset float64) []quad {
		d.col = position(offset / float64(a.cw))
		a.list = nil
		a.drawCodePane(s, d, a.Width, a.codeRight())
		return a.list
	}
	for _, theme := range []string{"Monokai", "Daylight"} {
		a.palette = themeFor(theme)
		full, partial := draw(100), draw(8)
		if len(full) != a.px(12) || len(partial) != len(full) || len(draw(0)) != 0 {
			t.Fatal("unexpected gutter shadow width", len(full), len(partial))
		}
		if partial[0].color>>24 <= full[0].color>>24 || partial[0].color>>24 == 255 {
			t.Fatal("shadow did not fade with horizontal scroll", full[0], partial[0])
		}
		a.drawMinimap(s)
		panel := a.rect(a.mapPanel(s))
		for i, q := range full {
			if int(q.x) != a.px(a.codeX()-2)+i || int(q.y) != panel.y || int(q.h) != panel.h ||
				int(a.list[i].x) != panel.x-1-i || q.color != a.list[i].color {
				t.Fatal("gutter shadow did not mirror the minimap", theme, q, a.list[i])
			}
		}
	}
}

func TestFractionalScaleScroll(t *testing.T) {
	a := scrollApp()
	a.Font, a.lh = 12, 15
	a.palette = &themes[0]
	a.focus, a.focused = "code", true
	d := a.doc()
	d.src = &source{}
	d.root = tiny(strings.Repeat("  xxxxxxxxxxxxxxxxx\n", 100) + strings.Repeat("x", 120))
	d.carets = []cursor{{d.root.offset(2, 4, 4), d.root.offset(2, 7, 4)}}
	// Seed the glyph and selection masks to exercise drawing without GL.
	a.code.glyphs = make(map[rune]glyph)
	for _, c := range "0123456789x" {
		a.code.glyphs[c] = glyph{at: box{0, 0, 5, 9}, dy: -8}
	}
	for _, dpi := range []scale{1.25, 1.5, 163.0 / 96, 2} {
		a.scale = dpi
		a.selectionMask = box{w: 4 * a.selectionRadius()}
		d.row, d.col = 0, 0
		a.list = nil
		a.codeView()
		base := a.list
		a.list = nil
		for i := 1; i <= 40; i++ {
			px := float64(i) / 8
			d.row, d.col = position(px/float64(a.lh)), position(px/float64(a.cw))
			a.list = a.list[:0]
			a.codeView()
			shift := uint16(math.Round(px * float64(dpi)))
			for j, want := range base {
				// Compare fully visible rows. The gutter and line highlight
				// follow the text vertically but stay fixed horizontally.
				if want.y >= uint16(dpi.px(a.contentBottom()-20)) || want.x >= uint16(dpi.px(a.codeRight())) {
					continue
				}
				// The gutter shadow can add quads before the fixed minimap.
				if want.h == uint16(dpi.px(a.contentBottom())-dpi.px(bar)) {
					if a.list[len(a.list)-len(base)+j] != want {
						t.Fatal("minimap shadow moved with text")
					}
					continue
				}
				want.y -= shift
				if want.x >= uint16(dpi.px(a.codeX())) {
					want.x -= shift
				}
				if got := a.list[j]; got != want {
					t.Fatalf("scale %g at %g px, quad %d: got %+v want %+v", dpi, px, j, got, want)
				}
			}
		}
	}
}

func TestOverscrollBounce(t *testing.T) {
	for _, smooth := range []bool{false, true} {
		a := scrollApp()
		if !smooth {
			a.prefs.ScrollSpeed = 0
		}
		a.prefs.OverscrollBounce = true
		a.settings = &settingsPage{height: 800, menu: box{w: 170, h: 120}, fonts: make([]fontChoice, 20)}
		views := []scrollList{a.editorList(), a.sidebarList(), a.pageScroll(), a.fontList()}
		a.search.text = "test"
		a.results = make([]result, 50)
		views = append(views, a.sidebarList())
		for _, s := range views {
			for _, sign := range []int{-1, 1} {
				at := 0
				if sign > 0 {
					at = s.limit()
				}
				s.moveTo(at)
				start, _ := s.thumb()
				now := time.Unix(20, 0)
				s.motion.push(s.pos, s.stride, s.limit(), s.height, float64(sign*100)*wheelPixels, false, now, a.prefs)
				a.animateScroll(now.Add(45 * time.Millisecond))
				pull := sign * (s.visualOffset() - at)
				if pull < 1 || pull > min(48, int(math.Round(float64(s.height)*0.12))) || s.offset() != at {
					t.Fatal("overscroll must be bounded and visual only", sign, pull, s.offset())
				}
				if y, _ := s.thumb(); y != start {
					t.Fatal("thumb moved past the track")
				}
				a.animateScroll(now.Add(100 * time.Millisecond))
				if got := sign * (s.visualOffset() - at); got < 0 || got >= pull {
					t.Fatal("not springing back", got, pull)
				}
				a.animateScroll(now.Add(210 * time.Millisecond))
				if s.visualOffset() != at || a.scrolling() {
					t.Fatal("did not return to edge")
				}
			}
		}
	}
}

func TestBounceReturnIgnoresSmoothingLag(t *testing.T) {
	for _, factor := range []float64{0, 0.01, 0.3, 1} {
		a := scrollApp()
		a.h = bar + 720
		a.prefs.ScrollSpeed = factor
		now := time.Unix(100, 0)
		a.scrollAt(event{continuous: true, x: a.codeX(), dy: 1}, now)
		peak := 0.0
		for i := 0; i <= 12; i++ {
			a.animateScroll(now.Add(time.Duration(i) * time.Second / 60))
			peak = max(peak, -a.wheel.stretch)
		}
		if peak <= 0 || peak > 13 || a.scrolling() || a.doc().row != 0 {
			t.Fatalf("factor %g, peak %g, still moving %t", factor, peak, a.scrolling())
		}
	}
}

func TestBounceReversalAndCancellation(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	s := a.editorList()
	a.scroll(event{continuous: true, x: a.codeX(), dx: -2, dy: 2})
	y := s.visualOffset()
	if y >= 0 || a.horizontal.pixels(&a.doc().col, a.cw) != 0 || a.doc().col != 0 || a.doc().row != 0 {
		t.Fatal("a tie should bounce only vertically")
	}
	a.scroll(event{continuous: true, x: a.codeX(), dy: -1.0 / wheelPixels})
	if s.visualOffset() != y+1 {
		t.Fatal("reversal jumped across stretch")
	}
	if a.at(a.codeX(), s.origin()+a.lh+1) != a.doc().root.start(1) {
		t.Fatal("hit test missed stretched row")
	}
	a.stopScroll()
	if s.visualOffset() != 0 || a.scrolling() {
		t.Fatal("leftover stretch")
	}
	a.scroll(event{continuous: true, x: a.codeX(), dx: -2, dy: 1})
	if s.visualOffset() != 0 || a.horizontal.pixels(&a.doc().col, a.cw) >= 0 || a.doc().col != 0 {
		t.Fatal("horizontal overscroll must be visual only and stay on axis")
	}
	a.stopScroll()
	a.prefs.OverscrollBounce = false
	a.scroll(event{continuous: true, x: a.codeX(), dx: -2, dy: 2})
	if a.scrolling() || s.visualOffset() != 0 {
		t.Fatal("bounce switch ignored")
	}
}

func TestPixelScroll(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	d := a.doc()
	for i := 0; i < 4; i++ {
		a.mouse(event{continuous: true, kind: evWheel, x: a.codeX(), dy: -0.25 / wheelPixels})
	}
	if a.editorList().offset() != 1 || a.scrolling() {
		t.Fatal("fractional deltas should accumulate immediately")
	}
	a.scroll(event{continuous: true, x: a.codeX(), dy: -0.5, dx: 0.5})
	if a.editorList().offset() != 33 || d.col != 0 {
		t.Fatal("diagonal scroll", d.row, d.col)
	}
	a.stopScroll()
	a.scroll(event{continuous: true, x: a.codeX(), dx: 0.5})
	// The second line starts two pixels behind the header. Column 4
	// starts eight pixels to the right of the code area's left edge.
	x := a.codeX() + 8
	if a.at(x, bar+22) != d.root.offset(1, 4, 4) || a.at(x, bar+23) != d.root.offset(2, 4, 4) {
		t.Fatal("hit testing must follow the partial row and column")
	}
	a.mouse(event{kind: evDown, x: x, y: bar + 23, clicks: 1})
	a.mouse(event{kind: evDown, x: x + 10, y: bar, clicks: 1, shift: true})
	if d.main() != (cursor{d.root.offset(2, 4, 4), d.root.offset(1, 5, 4)}) {
		t.Fatal("selection", d.main())
	}
	a.reveal()
	if a.editorList().origin()+a.lh < bar {
		t.Fatal("caret still clipped")
	}
}

func TestSidebarPixelScroll(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	a.scroll(event{continuous: true, x: 80, dy: -0.25})
	s := a.sidebarList()
	if s.offset() != 16 || s.index(bar+15) != 0 || s.index(bar+16) != 1 {
		t.Fatal("partial tree row")
	}
	a.entries[1].name = "second.go"
	a.mouse(event{kind: evDown, x: 80, y: bar + 16, button: 3})
	if a.treeMenu == nil || a.treeMenu.item.name != "second.go" {
		t.Fatal("wrong file", a.treeMenu)
	}
	a.key(event{key: "Escape"})
	a.search.text = "x"
	a.results = make([]result, 100)
	a.scroll(event{continuous: true, x: 80, dy: -0.5})
	if a.sidebarList().offset() != 32 || a.sidebarList().index(bar) != 1 {
		t.Fatal("search results")
	}
	a.clearSearch()
	if a.sidebarList().offset() != 16 || a.editorList().offset() != 0 {
		t.Fatal("scroll leaked between panes")
	}
}

func TestWheelMotion(t *testing.T) {
	a := scrollApp()
	a.prefs.AdaptivePower = 0
	s := a.editorList()
	e := event{x: a.codeX(), dy: -1}
	a.scroll(e)
	a.animateScroll(a.wheel.input)
	first := s.offset()
	if first <= 0 || first >= wheelPixels || !a.scrolling() {
		t.Fatal("expected an intermediate frame", first)
	}
	a.scroll(e)
	a.animateScroll(a.wheel.input.Add(time.Second))
	if s.offset() != 2*wheelPixels || a.scrolling() {
		t.Fatal("dropped wheel movement", s.offset())
	}
	e.shift = true
	a.scroll(e)
	a.animateScroll(a.horizontal.input.Add(time.Second))
	if a.doc().col.pixels(a.cw) != wheelPixels || s.offset() != 2*wheelPixels {
		t.Fatal("shift+wheel")
	}
}

func TestContinuousScroll(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	// Six sub-notch samples from an XI2 trace should move the view even
	// though the desktop hasn't emitted a compatibility click yet.
	e := event{kind: evWheel, x: a.codeX(), continuous: true, dy: -0.1015625}
	for i := 1; i <= 6; i++ {
		a.mouse(e)
		if got := a.editorList().offset(); got != (13*i+1)/2 || a.scrolling() {
			t.Fatalf("sample %d: offset %d", i, got)
		}
	}
	// Even an exact whole unit from the trackpad stays direct. A reversal
	// must take effect immediately without leaving an animation behind.
	e.dx, e.dy = 1, -1
	a.mouse(e)
	e.dx, e.dy = -0.5, 0.25
	a.mouse(e)
	a.animateScroll(time.Now().Add(time.Second))
	if a.editorList().offset() != 87 || a.doc().col != 0 {
		t.Fatal("direction change")
	}
	e.x, e.dx, e.dy = 50, 0, -1
	a.mouse(e)
	if a.sidebarList().offset() != wheelPixels || a.scrolling() {
		t.Fatal("tree scroll")
	}
	a.search.text = "x"
	a.results = make([]result, 100)
	a.mouse(e)
	if a.sidebarList().offset() != wheelPixels || a.scrolling() {
		t.Fatal("results scroll")
	}
	a.settings = &settingsPage{height: 1000}
	a.mouse(e)
	if a.pageScroll().offset() != wheelPixels || a.scrolling() {
		t.Fatal("settings scroll")
	}
}

func TestTouchpadPixelPan(t *testing.T) {
	for _, dpi := range []scale{1, 1.25, 1.5, 2} {
		for _, smooth := range []bool{false, true} {
			a := scrollApp()
			if !smooth {
				a.prefs.ScrollSpeed = 0
			}
			now := time.Unix(100, 0)
			pan := func(x int, dx, dy float64) {
				e := event{kind: evWheel, x: x, y: bar + 10, continuous: true, dx: dx, dy: dy}
				e.panPixels(dpi)
				a.scrollAt(e, now)
				a.animateScroll(now)
				now = now.Add(time.Second / 120)
			}
			// Four quarter-pixel updates must add up to one physical pixel,
			// even on a display where that's half a logical pixel.
			for i := 1; i <= 32; i++ {
				pan(a.codeX(), 0, -0.25)
				if got := a.editorList().shift(dpi).physical; !smooth && i%4 == 0 && got != i/4 {
					t.Fatalf("scale %g, sample %d: moved %d pixels", dpi, i, got)
				}
			}
			a.animateScroll(now.Add(time.Second))
			if got := a.editorList().shift(dpi).physical; got != 8 {
				t.Fatalf("scale %g, smooth %t: vertical %d", dpi, smooth, got)
			}
			now = now.Add(time.Second)
			pan(a.codeX(), -3.5, 0)
			pan(a.codeX(), 0.5, 0)
			a.animateScroll(now.Add(time.Second))
			if got := a.editorColumns().shift(dpi).physical; got != 3 {
				t.Fatalf("scale %g, smooth %t: horizontal %d", dpi, smooth, got)
			}
			now = now.Add(time.Second)
			pan(60, 0, -1)
			a.animateScroll(now.Add(time.Second))
			if a.sidebarList().shift(dpi).physical != 1 || a.editorList().shift(dpi).physical != 8 {
				t.Fatal("one-pixel pan should affect only the sidebar")
			}
		}
	}
}

func TestCaretScroll(t *testing.T) {
	for _, key := range []string{"Up", "Down", "Left", "Right"} {
		for _, word := range []bool{false, true} {
			a := scrollApp()
			a.prefs.SmoothFactor = 0.5
			d, s := a.doc(), a.editorList()
			d.root = tiny(strings.Repeat(strings.Repeat("x", 100)+" next\n", 50))
			row, col := 0, 0
			switch key {
			case "Down":
				row = a.visibleRows() - 1
			case "Up":
				row, d.row = 10, 10
			case "Right":
				s, col = a.editorColumns(), a.columns()-1
			case "Left":
				s, col, d.col = a.editorColumns(), 10, 10
			}
			d.set(point(d.root.start(row) + col))
			start := s.offset()
			a.key(event{key: key, ctrl: word})
			end := int(s.destination())
			if start == end || s.offset() != start || !a.scrolling() {
				t.Fatal(key, word, "expected an animated reveal", start, end)
			}
			now := s.motion.input
			a.animateScroll(now)
			if abs(2*s.offset()-start-end) > 1 {
				t.Fatal(key, word, "ignored smoothing", start, s.offset(), end)
			}
			a.animateScroll(now.Add(time.Second))
			x, y := d.root.xy(d.main().Head, d.indent.size())
			left := x*a.cw - d.col.pixels(a.cw)
			top := a.editorList().origin() + y*a.lh
			if a.scrolling() || s.offset() != end || top < bar || top+a.lh > a.contentBottom() ||
				left < 0 || left+a.cw > a.codeRight()-a.codeX() {
				t.Fatal(key, word, "caret still clipped", left, top)
			}
		}
	}
}

func TestCaretScrollBothAxes(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	a.key(event{key: "Right"})
	if a.scrolling() {
		t.Fatal("visible caret started a scroll")
	}
	a.gotoPosition(70, 120)
	if d.row != 0 || d.col != 0 || a.wheel.pos != &d.row || a.horizontal.pos != &d.col {
		t.Fatal("jump must animate both axes")
	}
	now := a.horizontal.input
	a.animateScroll(now)
	row, col := d.row, d.col
	if row <= 0 || col <= 0 || row >= 68 || col >= 80 {
		t.Fatal("missing intermediate frame", row, col)
	}
	// Input between frames must keep both pending targets, even when the
	// next caret is already within the destination viewport.
	a.key(event{key: "Right", shift: true})
	a.key(event{key: "Down", shift: true})
	if d.row != row || d.col != col || d.main().empty() {
		t.Fatal("selection jumped the viewport")
	}
	a.animateScroll(now.Add(time.Second))
	if d.row != 68 || d.col <= col || a.scrolling() {
		t.Fatal("lost jump destination", d.row, d.col)
	}
	a.key(event{key: "Home", ctrl: true})
	a.animateScroll(a.horizontal.input)
	if d.row <= 0 || d.row >= 68 || d.col <= 0 {
		t.Fatal("return did not animate", d.row, d.col)
	}
	a.animateScroll(time.Now().Add(time.Second))
	if d.row != 0 || d.col != 0 || a.scrolling() {
		t.Fatal("missed origin")
	}
}

func TestPageScroll(t *testing.T) {
	for _, binary := range []bool{false, true} {
		a := scrollApp()
		if binary {
			a = binaryApp(t, strings.Repeat("\x00", 4096))
		}
		a.focus = "code"
		a.prefs.SmoothFactor = 0.5
		a.prefs.ScrollSpeed = 3
		d, s := a.doc(), a.editorList()
		rows := (s.height-codePad)/a.lh - 1
		at := func(row int) int {
			if binary {
				return row*d.hexCols + 2
			}
			return d.root.start(row) + 2
		}
		d.set(point(at(0)))
		a.key(event{key: "PageDown"})
		if s.offset() != 0 || a.scrolling() || d.main() != point(at(rows)) {
			t.Fatal("PageDown should stay in view", s.offset(), d.main())
		}
		a.key(event{key: "PageUp"})
		if s.offset() != 0 || a.scrolling() || d.main() != point(at(0)) {
			t.Fatal("PageUp should stay in view", s.offset(), d.main())
		}
		down := event{key: "PageDown", shift: true}
		a.key(down)
		a.key(down)
		if s.offset() != 0 || !a.scrolling() || d.main().Anchor != at(0) {
			t.Fatal("reveal should animate without moving the selection anchor")
		}
		target := (2*rows+2)*a.lh + 2*s.pad - s.height
		a.animateScroll(a.wheel.input)
		if abs(2*s.offset()-target) > 1 {
			t.Fatal("page reveal ignored smooth factor", s.offset(), target)
		}
		a.key(down)
		a.key(event{key: "PageUp"})
		a.animateScroll(a.wheel.input.Add(time.Second))
		if s.visibleRow(2*rows) != 2*rows || d.main() != point(at(2*rows)) || a.scrolling() {
			t.Fatal("lost a page or column during repeats", s.offset(), d.main())
		}
		a.key(event{key: "PageUp"})
		a.animateScroll(a.wheel.input.Add(time.Second))
		if s.offset() != (rows-1)*a.lh || d.main() != point(at(rows)) {
			t.Fatal("PageUp should reveal the caret with one row above it", s.offset(), d.main())
		}
	}
}

func TestPageScrollEdges(t *testing.T) {
	for _, past := range []bool{false, true} {
		a := scrollApp()
		a.prefs.ScrollPastEnd = past
		a.prefs.SmoothFactor = 1
		d, s := a.doc(), a.editorList()
		start := s.limit() - a.lh
		s.moveTo(start)
		d.set(point(d.root.start(s.count - 2)))
		a.key(event{key: "PageDown"})
		want := s.limit()
		if past {
			want = start
		}
		if s.offset() != want || a.scrolling() || d.main() != point(d.root.start(s.count-1)) {
			t.Fatal("page should only scroll if the last line is clipped", s.offset(), want)
		}
		a.prefs.ScrollSpeed, a.prefs.SmoothFactor = 0, 0.3
		a.key(event{key: "PageUp"})
		line := s.count - a.visibleRows()
		if past {
			want = (line - 1) * a.lh
		}
		if s.offset() != want || a.scrolling() || d.main() != point(d.root.start(line)) {
			t.Fatal("zero speed should reveal the caret immediately", s.offset(), d.main())
		}
	}
}

func TestPageFromScrolledView(t *testing.T) {
	for _, tc := range []struct {
		mode     string
		down, up event
	}{
		{regularMode, event{key: "PageDown"}, event{key: "PageUp"}},
		{vimMode, event{key: "F", ctrl: true}, event{key: "B", ctrl: true}},
		{emacsMode, event{key: "V", ctrl: true}, event{key: "V", alt: true}},
	} {
		for _, a := range []*app{scrollApp(), binaryApp(t, strings.Repeat("\x00", 4096))} {
			a.focus, a.prefs.KeyboardMode = "code", tc.mode
			d, s := a.doc(), a.editorList()
			step := s.pageStep()
			at := func(row int) cursor {
				if d.binary() {
					return point(row*d.hexCols + 2)
				}
				return point(d.root.start(row) + 2)
			}
			d.set(at(0))
			s.moveTo(5*step*a.lh + 3)
			a.key(tc.down)
			a.key(tc.down)
			if d.main() != at(2*step) || !a.scrolling() {
				t.Fatal(tc.mode, "PageDown should start from the offscreen caret", d.main())
			}
			a.animateScroll(a.wheel.input.Add(time.Second))
			if s.visibleRow(2*step) != 2*step || a.scrolling() {
				t.Fatal(tc.mode, "PageDown did not reveal the caret", s.offset())
			}
			s.moveTo(0)
			a.key(tc.up)
			if d.main() != at(step) || s.offset() != 0 || a.scrolling() {
				t.Fatal(tc.mode, "PageUp should land in view from below", d.main(), s.offset())
			}
		}
	}
}

func TestSettingsPageScroll(t *testing.T) {
	a := scrollApp()
	a.settings = &settingsPage{height: 1000, menu: box{80, bar + 20, 200, 3 * fontRow}, fonts: make([]fontChoice, 20)}
	for _, s := range []scrollList{a.pageScroll(), a.fontList()} {
		a.settings.open = s.pos == &a.settings.fontScroll
		a.key(event{key: "PageDown"})
		if s.offset() != 0 || !a.scrolling() {
			t.Fatal("expected an animated page")
		}
		a.animateScroll(a.wheel.input.Add(time.Second))
		if s.offset() != s.height || a.settings.open && a.settings.fontIndex != 3 {
			t.Fatal("settings page missed its destination", s.offset(), a.settings.fontIndex)
		}
	}
}

func TestTrackScroll(t *testing.T) {
	for _, mode := range []string{"scroll", "minimap", "sideScroll", "settings", "fonts", "commands", "hoverScroll"} {
		t.Run(mode, func(t *testing.T) {
			a := scrollApp()
			a.h = 560
			a.prefs.Minimap = mode == "minimap"
			a.prefs.SmoothFactor = 0.25
			x := a.w - 6
			switch mode {
			case "sideScroll":
				x = a.Width - 6
			case "settings":
				a.settings = &settingsPage{height: 2000}
			case "fonts":
				a.settings = &settingsPage{open: true, menu: box{80, bar + 20, 200, 180}, fonts: make([]fontChoice, 40)}
				x = 274
			case "commands":
				a.openCommands()
				x = a.commandLayout().track.x + scrollW/2
			case "hoverScroll":
				x = scrollHover(t, a, 48).track().x + scrollW/2
			}
			s := a.scrollTarget(mode)
			send := func(kind, y int) { a.mouse(event{kind: kind, button: 1, x: x, y: y}) }
			bottom := s.top() + s.height - s.arrowHeight() - 1
			send(evDown, bottom)
			send(evUp, bottom)
			if s.offset() != 0 || !a.scrolling() || a.drag != "" {
				t.Fatal("track click jumped or stopped on release")
			}
			a.animateScroll(s.motion.input)
			if abs(4*s.offset()-s.limit()) > 2 {
				t.Fatal("track click ignored smooth factor", s.offset(), s.limit())
			}
			// Grab the moving thumb, then reverse before the next frame.
			start, h := s.thumb()
			before := s.offset()
			send(evDown, start+h/2)
			send(evMouse, bottom)
			send(evMouse, s.top())
			send(evUp, s.top())
			if s.offset() != before || !a.scrolling() {
				t.Fatal("drag should retarget from the displayed position")
			}
			a.animateScroll(s.motion.input)
			if got := s.offset(); got <= 0 || got >= before {
				t.Fatal("missing intermediate drag frame", got)
			}
			a.animateScroll(s.motion.input.Add(time.Second))
			if s.offset() != 0 || a.scrolling() || a.doc().main() != point(0) {
				t.Fatal("drag missed the top or moved the caret")
			}
		})
	}
}

func TestPixelScrollbar(t *testing.T) {
	a := scrollApp()
	a.prefs.ScrollSpeed = 0
	a.prefs.Minimap = false
	a.prefs.ScrollPastEnd = false
	for _, s := range []scrollList{a.sidebarList(), a.editorList()} {
		s.moveTo(15)
		start, h := s.thumb()
		a.startDrag(s, start+3, "scroll")
		a.dragList(s, start+3)
		if s.offset() != 15 {
			t.Fatal("jump on grab")
		}
		a.dragList(s, s.top()+s.height-scrollArrowH-h+3)
		if s.offset() != s.limit() || s.origin()+s.count*s.stride+s.pad != bar+s.height {
			t.Fatal("bottom row misaligned")
		}
		a.dragList(s, s.top()+scrollArrowH+3)
		if s.offset() != 0 {
			t.Fatal("overscroll")
		}
	}
}

func TestScrollbarArrows(t *testing.T) {
	for _, mode := range []string{"sideScroll", "scroll", "settings", "fonts", "commands", "hoverScroll"} {
		t.Run(mode, func(t *testing.T) {
			a := scrollApp()
			a.prefs.Minimap = false
			s, x := a.editorList(), a.w-scrollW/2
			switch mode {
			case "sideScroll":
				s, x = a.sidebarList(), a.Width-scrollW/2
			case "settings":
				a.settings = &settingsPage{height: 800}
				s = a.pageScroll()
			case "fonts":
				menu := box{80, bar + 20, 200, 90}
				a.settings = &settingsPage{open: true, menu: menu, fonts: make([]fontChoice, 20)}
				s, x = a.fontList(), menu.x+menu.w-scrollW/2
			case "commands":
				a.h = 560
				a.openCommands()
				l := a.commandLayout()
				s, x = l.scrollbar(), l.track.x+scrollW/2
			case "hoverScroll":
				c := scrollHover(t, a, 48)
				s, x = a.scrollTarget(mode), c.track().x+scrollW/2
			}
			step := s.stride
			if mode == "settings" {
				step = settingsScrollStep
			}
			click := func(y, want int) {
				t.Helper()
				before := s.offset()
				a.mouse(event{kind: evDown, button: 1, x: x, y: y})
				start := a.arrow.start
				if a.drag != "" || s.offset() != before {
					t.Fatal("arrow click jumped or began a drag")
				}
				a.mouse(event{kind: evUp, button: 1, x: x, y: y})
				a.animateScroll(start.Add(arrowSlide / 2))
				if abs(s.offset()*2-before-want) > 1 {
					t.Fatal("click did not ease through half a step", s.offset())
				}
				a.animateScroll(start.Add(arrowSlide))
				if s.offset() != want || a.arrow.pos != nil {
					t.Fatalf("click at %d: offset %d, want %d", y, s.offset(), want)
				}
			}
			up, down := s.top()+scrollArrowH/2, s.top()+s.height-scrollArrowH/2
			click(up, 0)
			click(down, step)
			click(up, 0)
			s.moveTo(s.limit() - 1)
			click(down, s.limit())
			a.mouse(event{kind: evDown, button: 1, x: x, y: up})
			start := a.arrow.start
			a.animateScroll(start.Add(arrowSlide))
			a.animateScroll(start.Add(arrowDelay))
			if s.offset() != s.limit()-step {
				t.Fatal("held arrow moved before the delay")
			}
			a.mouse(event{kind: evUp, button: 3, x: x, y: up})
			a.animateScroll(start.Add(arrowDelay + 40*time.Millisecond))
			first := s.offset()
			a.animateScroll(start.Add(arrowDelay + 60*time.Millisecond))
			second := s.offset()
			if !(s.limit()-step > first && first > second && second > s.limit()-2*step) {
				t.Fatal("held arrow did not move smoothly", first, second)
			}
			a.mouse(event{kind: evUp, button: 1, x: x, y: up})
			a.animateScroll(start.Add(time.Second))
			if s.offset() != second || a.arrow.pos != nil {
				t.Fatal("continued scrolling on release")
			}
			if mode == "fonts" && !a.settings.open {
				t.Fatal("arrow selected a font")
			}
		})
	}
}

func TestArrowRepeatCancellation(t *testing.T) {
	a := scrollApp()
	a.prefs.Minimap = false
	s := a.editorList()
	e := event{kind: evDown, button: 1, x: a.w - 6, y: a.contentBottom() - 6}
	for i := 0; i < 3; i++ {
		a.mouse(e)
		a.mouse(event{kind: evUp, button: 1, x: e.x, y: e.y})
		a.animateScroll(a.arrow.start.Add(arrowSlide / 3))
	}
	a.animateScroll(a.arrow.start.Add(arrowSlide))
	if *s.pos != 3 {
		t.Fatal("rapid taps lost a row", *s.pos)
	}
	a.mouse(e)
	start := a.arrow.start
	a.animateScroll(start.Add(arrowSlide))
	if ms := a.inputTimeout(500, start.Add(arrowSlide)); ms != int((arrowDelay-arrowSlide)/time.Millisecond) {
		t.Fatal("wrong wake-up during hold delay", ms)
	}
	a.mouse(event{kind: evMouse, x: a.codeX(), y: e.y})
	a.animateScroll(start.Add(time.Second))
	if *s.pos != 4 || a.arrow.pos != nil {
		t.Fatal("leaving the arrow did not stop the hold")
	}
	a.mouse(e)
	a.animateScroll(a.arrow.start.Add(10 * time.Second))
	if s.offset() != s.limit() || a.arrow.pos != nil {
		t.Fatal("hold did not stop at the edge")
	}
}

func TestScrollbarScale(t *testing.T) {
	a := scrollApp()
	a.palette = &themes[0]
	a.prefs.Minimap = false
	a.full()
	for _, dpi := range []scale{1, 163.0 / 96, 2} {
		a.scale = dpi
		// Preload the atlas rectangles to exercise layout without GL.
		w := dpi.thumbWidth()
		if dpi == 163.0/96 && w != 9 {
			t.Fatalf("got %d device pixels at 163 DPI", w)
		}
		a.scrollCap = box{w: w, h: w}
		a.icons[iconScrollUp] = box{w: 2 * dpi.px(10), h: 2 * dpi.px(10)}
		a.icons[iconScrollDown] = a.icons[iconScrollUp]
		s := a.editorList()
		for _, right := range []int{a.w, a.Width, a.Width + 1} {
			a.list = nil
			a.drawScrollbar(s, right, false)
			if len(a.list) != 5 {
				t.Fatal("missing handle or arrows")
			}
			// The window edge can clip the transparent right side of the icon.
			mid := int(a.list[3].x) + dpi.px(10)
			for _, q := range a.list[:3] {
				if int(q.w) != w || int(q.x+q.w/2) != mid {
					t.Fatal("handle and arrow misaligned", dpi, right)
				}
			}
		}
		s.count = 1
		a.list = nil
		a.drawScrollbar(s, a.w, true)
		if len(a.list) > 0 {
			t.Fatal("scrollbar visible without overflow")
		}
	}
}

func TestScrollPastEnd(t *testing.T) {
	for _, text := range []string{"first\nlast", strings.Repeat("row\n", 100), strings.Repeat("row\n", 100) + "last"} {
		a := scrollApp()
		a.prefs.Minimap = false
		d := a.doc()
		d.src = &source{}
		d.root = tiny(text)
		last := d.root.lines() - 1
		now := time.Unix(100, 0)
		a.scrollAt(event{continuous: true, x: a.codeX(), y: bar + 10, dy: -100}, now)
		a.animateScroll(now.Add(time.Second))
		s := a.editorList()
		if s.origin()+last*a.lh != bar || s.count != last+1 || a.at(a.codeX(), bar) != d.root.start(last) {
			t.Fatal("wheel did not align the last document row", last, s.offset())
		}
		d.set(point(d.root.len()))
		a.reveal()
		if s.index(bar) != last {
			t.Fatal("revealing an already visible caret shifted the page")
		}
		s.moveTo(0)
		start, h := s.thumb()
		a.startDrag(s, start+2, "scroll")
		a.dragList(s, bar+s.height-h+2)
		a.animateScroll(a.wheel.input.Add(time.Second))
		if s.origin()+last*a.lh != bar {
			t.Fatal("scrollbar did not reach the same endpoint", s.offset())
		}
		a.prefs.ScrollPastEnd = false
		s = a.editorList()
		s.bound()
		if s.offset() != max(0, d.root.lines()*a.lh+2*codePad-s.height) {
			t.Fatal("disabling scroll past last line left extra space", s.offset())
		}
	}
}

func TestScrollPastEndScope(t *testing.T) {
	a := scrollApp()
	for _, text := range []string{"", "one line"} {
		a.doc().root = tiny(text)
		if a.editorList().limit() != 0 {
			t.Fatal("one row should already be at the top")
		}
	}
	a.doc().root = tiny("first\nlast")
	a.changes.open = &gitHunk{line: 1, removed: 2, added: 1}
	s := a.editorList()
	s.moveTo(s.limit())
	if s.index(bar) != a.changes.open.viewRow(1) {
		t.Fatal("last line unreachable with inline diff")
	}
	if a.editorColumns().limit() != 0 || a.sidebarList().limit() != len(a.entries)*a.sidebarList().stride+2*treePad-s.height {
		t.Fatal("scroll past last line affected another pane or axis")
	}
}

func TestSelectionAutoScroll(t *testing.T) {
	for _, hz := range []int{30, 60, 144} {
		a := scrollApp()
		a.win = &window{}
		d := a.doc()
		d.row, d.col = 35, 4
		s := a.editorList()
		press := event{kind: evDown, x: a.codeX() + a.cw, y: s.top() + 12, clicks: 1, button: 1}
		a.mouse(press)
		anchor := d.main().Head
		now := time.Unix(100, 0)
		y := s.top() + s.height - 1
		x := a.codeX() + 8*a.cw
		start := s.offset()
		// Moving more frequently should not move the document any faster.
		for i := 0; i < 100; i++ {
			a.mouse(event{kind: evMouse, x: x, y: y + 500})
		}
		if s.offset() != start || d.main().Head != a.at(x, y) {
			t.Fatal("pointer distance scrolled or selected offscreen rows")
		}
		a.animateScroll(now)
		a.paint = false
		if a.wait() != 1 {
			t.Fatal("no frames scheduled for a stationary pointer")
		}
		for i := 1; i <= hz/2; i++ {
			a.animateScroll(now.Add(time.Duration(i) * time.Second / time.Duration(hz)))
			col, row := d.root.xy(d.main().Head, d.indent.size())
			if d.main().Anchor != anchor || row != s.index(y) || col != 12 {
				t.Fatalf("at %d Hz anchor/head=%v, col=%d row=%d", hz, d.main(), col, row)
			}
		}
		if s.offset()-start != selectionScrollCap/2 {
			t.Fatal("speed not capped per second", hz, s.offset()-start)
		}
		// Crossing to the opposite side should use the new X and follow
		// the first visible row even without any further mouse events.
		x += 3 * a.cw
		a.mouse(event{kind: evMouse, x: x, y: -200})
		a.animateScroll(now.Add(525 * time.Millisecond))
		a.animateScroll(now.Add(550 * time.Millisecond))
		if s.offset() != start+selectionScrollCap*45/100 || d.main().Head != a.at(x, s.top()) {
			t.Fatal("reverse drag", s.offset(), d.main())
		}
		a.mouse(event{kind: evUp, button: 3})
		if a.drag != "select" {
			t.Fatal("released on unrelated button")
		}
		a.mouse(event{kind: evUp, button: 1, x: x, y: -200})
		last, head := d.row, d.main()
		a.animateScroll(now.Add(time.Second))
		if a.scrolling() || d.row != last || d.main() != head {
			t.Fatal("motion after release")
		}
	}
}

func TestSelectionBinaryScroll(t *testing.T) {
	a := binaryApp(t, strings.Repeat("\x00abc", 1000))
	s := a.editorList()
	g := a.hexGrid()
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: g.hexX(2), y: s.origin() + 2})
	a.mouse(event{kind: evMouse, x: g.ascii + 5*a.cw, y: a.h + 20})
	now := time.Unix(100, 0)
	a.animateScroll(now)
	a.animateScroll(now.Add(50 * time.Millisecond))
	want := s.index(a.contentBottom()-1)*g.cols + 5
	if a.doc().main() != (cursor{2, want + 1}) || s.offset() == 0 {
		t.Fatal("binary drag did not follow the ASCII column", a.doc().main())
	}
	a.mouse(event{kind: evMouse, x: g.hexX(4), y: -1})
	a.animateScroll(now.Add(70 * time.Millisecond))
	want = s.index(s.top())*g.cols + 4
	if a.doc().main() != (cursor{2, want + 1}) {
		t.Fatal("binary drag missed the top row below the header", a.doc().main())
	}
}

func TestSelectionStopsAtEdgesAndOnReentry(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	s := a.editorList()
	s.moveTo(20)
	x := a.codeX() + 50
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: x, y: bar + 50})
	now := time.Unix(100, 0)
	a.mouse(event{kind: evMouse, x: x, y: -40})
	a.animateScroll(now)
	a.animateScroll(now.Add(50 * time.Millisecond))
	if s.offset() != 0 || a.scrolling() || a.doc().main().Head != 5 {
		t.Fatal("ran past first row or kept redrawing")
	}
	a.mouse(event{kind: evMouse, x: x, y: a.contentBottom() + 4})
	a.animateScroll(now.Add(100 * time.Millisecond))
	a.animateScroll(now.Add(125 * time.Millisecond))
	near := s.offset()
	if near == 0 || near >= selectionScrollCap/40 {
		t.Fatal("no fine control near the edge", near)
	}
	a.mouse(event{kind: evMouse, x: x, y: s.top() + 10})
	a.animateScroll(now.Add(150 * time.Millisecond))
	if a.scrolling() || s.offset() != near || a.doc().main().Head != a.at(x, s.top()+10) {
		t.Fatal("reentry did not stop scrolling")
	}
}

func TestSelectionAutoScrollStopsAtLastPage(t *testing.T) {
	for _, text := range []string{"one\ntwo", strings.Repeat("row\n", 100), strings.Repeat("row\n", 100) + "last"} {
		a := scrollApp()
		a.win = &window{}
		a.doc().root = tiny(text)
		s := a.editorList()
		bottom := max(0, s.count*s.stride+2*s.pad-s.height)
		s.moveTo(bottom - 20)
		x := a.codeX() + 5*a.cw
		a.mouse(event{kind: evDown, button: 1, clicks: 1, x: x, y: s.top() + 8})
		a.mouse(event{kind: evMouse, x: x, y: a.h + 100})
		now := time.Unix(100, 0)
		a.animateScroll(now)
		a.animateScroll(now.Add(50 * time.Millisecond))
		if s.offset() != bottom || a.scrolling() || a.doc().main().Head != len(text) {
			t.Fatalf("drag at EOF: offset %d, want %d, scrolling=%v, head=%d", s.offset(), bottom, a.scrolling(), a.doc().main().Head)
		}
	}
}

func TestSelectionFromPastLastPage(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	s := a.editorList()
	start := s.limit() - s.stride
	s.moveTo(start)
	x := a.codeX() + 5*a.cw
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: x, y: s.top() + 8})
	a.mouse(event{kind: evMouse, x: x, y: a.h + 100})
	now := time.Unix(100, 0)
	a.animateScroll(now)
	if a.scrolling() || s.offset() != start {
		t.Fatal("downward drag moved an already visible last line")
	}
	a.mouse(event{kind: evMouse, x: x, y: s.top() - 100})
	a.animateScroll(now.Add(10 * time.Millisecond))
	a.animateScroll(now.Add(20 * time.Millisecond))
	if s.offset() != start-selectionScrollCap/100 {
		t.Fatal("upward drag jumped back to the last page", s.offset())
	}
}

func TestSelectionTracksWheelFrames(t *testing.T) {
	for _, smooth := range []bool{false, true} {
		a := scrollApp()
		a.win = &window{}
		if !smooth {
			a.prefs.ScrollSpeed = 0
		}
		s := a.editorList()
		x, y := a.codeX()+5*a.cw, s.origin()+12
		a.mouse(event{kind: evDown, x: x, y: y, clicks: 1, button: 1})
		anchor := a.doc().main().Anchor
		for _, e := range []event{{kind: evWheel, dy: -4, continuous: true}, {kind: evWheel, dx: 1, continuous: true}} {
			// A captured wheel event can have stale coordinates over chrome.
			a.mouse(e)
			if a.mx != x || a.my != y || a.doc().main().Head != a.at(x, y) {
				t.Fatal("lost drag pointer or direct wheel update")
			}
			now := time.Now()
			for i := 0; i < 60; i++ {
				a.animateScroll(now.Add(time.Duration(i) * time.Second / 60))
				if got := a.doc().main(); got != (cursor{anchor, a.at(x, y)}) {
					t.Fatal("selection lagged behind frame", i, got)
				}
			}
		}
		if s.offset() != 4*wheelPixels || a.doc().col.pixels(a.cw) != wheelPixels || a.TreeRow != 0 || a.scrolling() {
			t.Fatal("wheel did not reach editor", a.doc().row, a.doc().col, a.TreeRow)
		}
	}
}

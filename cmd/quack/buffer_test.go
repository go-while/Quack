package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	must(t, os.WriteFile(path, []byte(text), 0640))
	return path
}
func contents(t *tree) string { return string(t.read(0, t.len())) }
func tiny(s string) *tree     { return (*tree)(nil).replace(0, 0, s) }

func TestHistoryReleasesPoppedRevisions(t *testing.T) {
	d := &document{carets: []cursor{point(0)}}
	for _, s := range []string{"a", "b", "c"} {
		d.typeText(s, false)
	}
	d.history(false)
	d.history(false)
	d.history(true)
	for _, stack := range [][]revision{d.undo, d.redo} {
		for _, r := range stack[len(stack):cap(stack)] {
			if r.root != nil || r.carets != nil || r.packed != nil {
				t.Fatal("popped revision still reachable")
			}
		}
	}
	d.typeText("x", false)
	d.history(true)
	if contents(d.root) != "abx" {
		t.Fatal("discarded redo was applied")
	}
	d.history(false)
	if contents(d.root) != "ab" {
		t.Fatal("lost live undo history")
	}
}

func TestTypedRunSnapshots(t *testing.T) {
	root := tiny("before after")
	d := &document{root: root, saved: root, carets: []cursor{point(7)}}
	var first *tree
	for i := 0; i < 300; i++ {
		d.typeText("x", true)
		if i == 0 {
			first = d.root
		}
	}
	pieces := 0
	d.root.walk(0, d.root.len(), func(*source, int, int) bool { pieces++; return true })
	want := "before " + strings.Repeat("x", 300) + "after"
	if pieces != 5 || contents(first) != "before xafter" || contents(d.root) != want {
		t.Fatal("expected three bounded insertions between the original pieces", pieces)
	}
	d.history(false)
	if d.dirty() || d.main() != point(7) {
		t.Fatal("typing should undo as a group")
	}
	d.history(true)
	if contents(d.root) != want || d.main() != point(307) {
		t.Fatal("redo lost typed characters")
	}
	d.set(point(1))
	d.typeText("y", true)
	d.typeText("z", true)
	d.typeText("\u0301", true)
	if contents(d.root) != "byz\u0301"+want[1:] || d.root.prev(d.main().Head) != 2 {
		t.Fatal("moved caret or combining character crossed a run boundary")
	}
}

func TestSmallFilePage(t *testing.T) {
	for _, n := range []int{8192, 8193, pageSize, pageSize + len(utf8BOM)} {
		text := strings.Repeat("x", n-len(utf8BOM)-4) + "\nλ\t"
		d, err := loadDoc(fixture(t, "sample", utf8BOM+text))
		must(t, err)
		if !d.hasBOM() || d.root.start(1) != len(text)-3 || contents(d.root) != text {
			t.Fatal("wrong offsets after file signature", n)
		}
		d.close()
	}
	// Reading more bytes into the cache must not widen binary detection.
	d, err := loadDoc(fixture(t, "sample", strings.Repeat("x", 8192)+"\x00"))
	must(t, err)
	defer d.close()
	if d.binary() || d.root.at(8192) != 0 {
		t.Fatal("changed the binary sample boundary")
	}
}

func TestPieceTree(t *testing.T) {
	r := rand.New(rand.NewSource(42))
	s := "one\ntwo\nthree\n"
	root := tiny(s)
	for i := 0; i < 2000; i++ {
		a := r.Intn(len(s) + 1)
		b := min(len(s), a+r.Intn(10))
		repl := []string{"a", "b\n", "\n\n", "", "\nhello world", "17", strings.Repeat("x\n", 8)}[r.Intn(7)]
		snap := root
		prev := s
		root = root.replace(a, b, repl)
		s = s[:a] + repl + s[b:]
		if got := contents(root); got != s || contents(snap) != prev {
			t.Fatalf("step %d: %q, want %q", i, got, s)
		}
		if root.lines() != strings.Count(s, "\n")+1 {
			t.Fatal("line count")
		}
		widest := 0
		for _, line := range strings.Split(s, "\n") {
			widest = max(widest, len(line))
		}
		if got := root.widestLine(4); got != widest {
			t.Fatalf("step %d: widest line %d, want %d", i, got, widest)
		}
		at := r.Intn(len(s) + 1)
		x, y := root.xy(at, 4)
		if y != strings.Count(s[:at], "\n") || x != at-1-strings.LastIndexByte(s[:at], '\n') || root.offset(y, x, 4) != at {
			t.Fatalf("position %d at step %d", at, i)
		}
	}
}
func TestCompactLog(t *testing.T) {
	r := rand.New(rand.NewSource(31))
	var history []*tree
	saved := tiny(strings.Repeat("A regular line\n", 64))
	now := saved
	for i := 0; i < 500; i++ {
		history = append(history, now)
		at := r.Intn(now.len() + 1)
		now = now.replace(at, min(now.len(), at+r.Intn(80)), strings.Repeat("x", r.Intn(75)))
		if i%5 == 1 {
			saved = now
		}
		if i%7 == 2 {
			now = history[r.Intn(len(history))]
		}
		log := diff(saved, now)
		d := document{root: saved}
		d.recover(log, true)
		if contents(d.root) != contents(now) || len(d.conflict) > 0 {
			t.Fatalf("replayed wrong text at step %d", i)
		}
	}
}
func waitForIndex(t *testing.T, d *document) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for d.src.ready != nil {
		_, e := d.pollIndex()
		must(t, e)
		if time.Now().After(deadline) {
			t.Fatal("index timeout")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestIndexWhileEditing(t *testing.T) {
	line := "func π(x int) {\treturn x }\r\n"
	text := strings.Repeat(line, 40000)
	d, e := loadDoc(fixture(t, "big.go", text))
	must(t, e)
	defer d.close()
	d.typeText("λ\n", false)
	waitForIndex(t, d)
	if got, want := d.root.widestLine(4), utf8.RuneCountInString(line)-2+3; got != want {
		t.Fatalf("indexed width %d, want %d", got, want)
	}
	if d.root.lines() != 40002 || d.root.start(40000) != 3+39999*len(line) {
		t.Fatal("index replaced a pending edit")
	}
	d.history(false)
	if d.dirty() || d.root.lines() != 40001 {
		t.Fatal("undo")
	}
	for i := 0; i < 40000; i += 29 {
		if d.root.start(i) != i*len(line) || d.root.end(i) != (i+1)*len(line)-2 {
			t.Fatal(i)
		}
		for _, c := range []int{0, 3, 6, 9, 20, 24} {
			off := d.root.offset(i, c, 4)
			x, y := d.root.xy(off, 4)
			if x != c || y != i {
				t.Fatalf("line %d col %d -> %d %d", i, c, x, y)
			}
		}
	}
}
func TestWidthAcrossPagesAndEdits(t *testing.T) {
	// Split CRLF at the first page boundary and a UTF-8 rune at the
	// second. The longest line spans several complete pages.
	first := strings.Repeat("x", pageSize-1)
	long := strings.Repeat("y", pageSize-2) + "π\t" + strings.Repeat("z", 3*pageSize+32)
	text := first + "\r\n" + long + "\nlast"
	d := &document{root: tiny(text), carets: []cursor{point(0)}}
	check := func(want int) {
		t.Helper()
		if got := d.root.widestLine(4); got != want {
			t.Fatalf("width %d, want %d", got, want)
		}
	}
	width := utf8.RuneCountInString(long) + 3
	check(width)
	start := len(first) + 2
	d.apply([]change{{start, start + len(long), ""}}, false)
	check(len(first))
	d.history(false)
	check(width)
	d.history(true)
	check(len(first))
	d.history(false)
	d.apply([]change{{len(first), start, "\t"}}, false)
	check(len(first) + 4 + width)
	d.apply([]change{{0, d.root.len(), "a\r"}}, false)
	check(2)
	d.apply([]change{{2, 2, "\n"}}, false)
	check(1)
}

func TestWindowsAndGiantLine(t *testing.T) {
	s := strings.Repeat("a", 1<<17-2) + "needle" + strings.Repeat("a", 2<<20) + "needle"
	d, e := loadDoc(fixture(t, "large.txt", s))
	must(t, e)
	defer d.close()
	d.set(point(1))
	d.typeText("b", false)
	var positions []int
	must(t, scan(context.Background(), d.root, []byte("needle"), 0, d.root.len(), func(i int) bool { positions = append(positions, i); return true }))
	if len(positions) != 2 || positions[0] != 1<<17-1 || positions[1] != len(s)-5 {
		t.Fatal(positions)
	}
	encoded, _ := json.Marshal(diff(d.saved, d.root))
	if len(encoded) > 200 {
		t.Fatal(len(encoded))
	}
	if d.root.offset(0, 1500000, 4) != 1500000 {
		t.Fatal("horizontal movement")
	}
}
func TestDPI(t *testing.T) {
	t.Setenv("QUACK_SCALE", "1.6979166667")
	if s, _ := desktopScale("x11", 0); s != 1.6979166667 {
		t.Fatal("override")
	}
	s := scale(163.0 / 96)
	if s.px(16) != 27 {
		t.Fatal("font size")
	}
	for i := 0; i < 2500; i++ {
		if s.logical(s.px(i)) != i || s.rect(box{i, 0, 1, 1}).w != s.px(i+1)-s.px(i) {
			t.Fatal(i)
		}
	}
}

func TestWindowsDPI(t *testing.T) {
	t.Setenv("QUACK_SCALE", "")
	t.Setenv("QC_SCALE", "")
	for _, tt := range []struct {
		dpi  float64
		font int
	}{{0, 16}, {96, 16}, {120, 20}, {144, 24}, {168, 28}, {192, 32}} {
		s, follow := desktopScale("windows", tt.dpi/96)
		if !follow || s.px(16) != tt.font || s.logical(tt.font) != 16 {
			t.Fatalf("%g DPI: scale %g, follow %v", tt.dpi, s, follow)
		}
	}
	if s, follow := desktopScale("cocoa", 2); s != 1 || follow {
		t.Fatal("Retina scale already comes from the drawable")
	}
	t.Setenv("QC_SCALE", "1.5")
	if s, follow := desktopScale("windows", 2); s != 1.5 || follow {
		t.Fatal("legacy scale override")
	}
	t.Setenv("QUACK_SCALE", "1")
	if s, follow := desktopScale("windows", 2); s != 1 || follow {
		t.Fatal("explicit scale should stay fixed across displays")
	}
}

func TestScaleSetting(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, key := range []string{"QUACK_SCALE", "QE_SCALE", "QC_SCALE"} {
		t.Setenv(key, "")
	}
	for _, tt := range []struct {
		percent, auto int
		up            bool
		want          int
	}{
		{0, 100, true, 125}, {125, 100, false, 0}, {0, 100, false, 75}, {75, 100, true, 0},
		{150, 170, true, 0}, {0, 170, true, 175}, {175, 170, false, 0}, {0, 170, false, 150},
		{75, 100, false, 75}, {400, 100, true, 400}, {375, 400, true, 0}, {110, 200, true, 125},
	} {
		if got := stepScale(tt.percent, tt.auto, tt.up); got != tt.want {
			t.Fatal(tt, got)
		}
	}
	if s, follow := windowScale("windows", 1.5, 200, box{}); s != 2 || follow {
		t.Fatal("the setting should replace the desktop scale", s, follow)
	}
	if s, follow := windowScale("windows", 1.5, 0, box{}); s != 1.5 || !follow {
		t.Fatal("automatic scale", s, follow)
	}
	for _, tt := range []struct {
		area box
		want scale
	}{{box{w: 1280, h: 720}, 2.37}, {box{w: 1920, h: 1040}, 3.46}, {box{w: 3840, h: 2100}, 4}, {box{w: 300, h: 200}, .75}} {
		if s, _ := windowScale("x11", 1, 400, tt.area); s != tt.want {
			t.Fatal("does not fit the display", tt.area, s)
		}
	}

	a := scrollApp()
	a.win = &window{layoutScale: 1, pixelScale: 1}
	a.settings = &settingsPage{}
	a.mx, a.my = 250, 500
	a.changeSetting(scaleUp)
	p, err := loadPreferences()
	must(t, err)
	if p != a.prefs || p.Scale != 125 || a.win.layoutScale != 1.25 || a.mx != 200 || a.my != 400 {
		t.Fatal("not applied", p.Scale, a.win.layoutScale, a.mx, a.my)
	}
	a.win.layoutScale, a.prefs.Scale = 2.37, 400 // on a smaller display
	if next, ok := a.nextScale(false); next != 225 || !ok {
		t.Fatal("stepped from a scale that isn't in use", next, ok)
	}
	a.win.layoutScale, a.prefs.Scale = 4, 400
	if _, ok := a.nextScale(true); ok {
		t.Fatal("no step above the maximum")
	}
	path, err := settingsPath()
	must(t, err)
	must(t, os.WriteFile(path, []byte(`{"Scale":1000}`), 0600))
	if p, err = loadPreferences(); err != nil || p.Scale != maxScale {
		t.Fatal("unusable scale", p.Scale, err)
	}
	t.Setenv("QUACK_SCALE", "1.5")
	if s, _ := windowScale("x11", 1, 200, box{}); s != 1.5 {
		t.Fatal("the environment should win for one launch", s)
	}
}

func TestPlainPageMatchesGeneralIndex(t *testing.T) {
	for _, line := range []string{"\n", "\r\n", "xyz\r\n", "a\n\nb\nc\n", strings.Repeat("x", pageSize) + "\n"} {
		b := []byte(strings.Repeat(line, pageSize/len(line)+1))[:pageSize]
		a, z := &lineSamples{starts: make([]int, 1, 2*mapRows), step: 1}, &lineSamples{starts: make([]int, 1, 2*mapRows), step: 1}
		c, w := plainSummary(b, a, 0, 0)
		count, width := summarizePage(b, nil, 0, z, 0, 0)
		if c != count || w != width || a.step != z.step || a.last != z.last || !slices.Equal(a.starts, z.starts) {
			t.Fatal("ASCII path disagrees", c, count, w, width)
		}
	}
	// The emoji candidate begins on an ASCII-only page.
	text := strings.Repeat("a", pageSize-1) + "1️⃣!"
	root := tiny(text)
	if root.widestLine(4) != pageSize+2 || root.next(pageSize-1) != len(text)-1 {
		t.Fatal("keycap split at page boundary")
	}
}

func TestIndexPreservesSharedHistory(t *testing.T) {
	text := strings.Repeat("short line\n", 40000)
	d, err := loadDoc(fixture(t, "index.txt", text))
	must(t, err)
	defer d.close()
	for i := 0; i < 60; i++ {
		d.typeText("line\n", false)
	}
	for i := 0; i < 30; i++ {
		d.history(false)
	}
	waitForIndex(t, d)
	for i := 30; i <= 60; i++ {
		if d.root.lines() != 40001+i || d.root.start(40000+i) != len(text)+5*i {
			t.Fatal("redo lost index", i)
		}
		d.history(true)
	}
	for i := 0; i < 60; i++ {
		d.history(false)
	}
	if d.dirty() || contents(d.root) != text {
		t.Fatal("undo lost saved revision")
	}
}

func TestDeferredIndex(t *testing.T) {
	d, err := loadDoc(fixture(t, "huge.txt", strings.Repeat("x\n", 200000)))
	must(t, err)
	defer d.close()
	if d.src.indexStarted || d.src.ready == nil {
		t.Fatal("eager indexing")
	}
	d.typeText("edit", false)
	worker := d.src.indexResults()
	if !d.src.indexStarted || worker != d.src.indexResults() {
		t.Fatal("worker not shared")
	}
	must(t, d.installIndex(<-worker))
	if d.root.lines() != 200001 || string(d.root.read(0, 5)) != "editx" {
		t.Fatal("lost early edit")
	}
}

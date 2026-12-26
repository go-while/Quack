package main

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSkipOccurrence(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("x x x x")
	d.carets = []cursor{{2, 3}, {4, 5}}
	press(a, "D", ctrl|shift)
	if !reflect.DeepEqual(d.carets, []cursor{{2, 3}, {6, 7}}) {
		t.Fatal(d.carets)
	}
	press(a, "D", ctrl|shift)
	if !reflect.DeepEqual(d.carets, []cursor{{2, 3}, {0, 1}}) {
		t.Fatal("wrap", d.carets)
	}
	press(a, "D", ctrl|shift)
	if !reflect.DeepEqual(d.carets, []cursor{{2, 3}, {4, 5}}) {
		t.Fatal("skip selected", d.carets)
	}
	d.root = tiny("x x")
	d.carets = []cursor{{2, 3}, {0, 1}}
	press(a, "D", ctrl|shift)
	if !reflect.DeepEqual(d.carets, []cursor{{2, 3}, {0, 1}}) {
		t.Fatal("no other match", d.carets)
	}
}

func TestReplaceWithinSelection(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("a a a a")
	d.set(cursor{5, 2})
	press(a, "R", ctrl|alt)
	if !a.finder.selection || a.field.text != "" {
		t.Fatal("scope")
	}
	a.typed("a")
	press(a, "Return", 0)
	a.typed("cat")
	press(a, "Return", ctrl)
	if contents(d.root) != "a cat cat a" || d.main() != (cursor{9, 2}) || len(d.carets) != 1 || a.dialog != "" {
		t.Fatal(contents(d.root), d.carets)
	}
	press(a, "Z", ctrl)
	if contents(d.root) != "a a a a" || d.main() != (cursor{5, 2}) {
		t.Fatal("scoped undo")
	}
	press(a, "R", ctrl|alt)
	a.typed("a")
	clickPart(a, replaceEvery)
	if contents(d.root) != "a   a" || d.main() != (cursor{3, 2}) {
		t.Fatal("delete", contents(d.root), d.main())
	}
	d.set(point(0))
	press(a, "R", ctrl|alt)
	if a.dialog != "" {
		t.Fatal("empty selection opened whole file replace")
	}
}

func TestSidebarFilterClosesSelectionReplace(t *testing.T) {
	a := previewApp(t)
	a.h = 600
	a.open("a.go")
	d := a.doc()
	d.root = tiny("a a a a")
	d.set(cursor{5, 2})
	a.search.set("a")
	press(a, "R", ctrl|alt)
	a.typed("a")
	a.replacement.set("b")
	f := a.searchFilters()
	clickAt(a, f.x+5, f.y+5)
	press(a, "Return", 0)
	if contents(d.root) != "a a a a" {
		t.Fatal("Enter after sidebar filter click ran Replace All in Selection", contents(d.root))
	}
	if a.dialog != "" || a.finder.selection || a.focus != "search" {
		t.Fatal("selection dialog stayed open", a.dialog, a.finder.selection, a.focus)
	}
}

func TestSidebarPreservesFindMode(t *testing.T) {
	for _, focus := range []string{"tree", "search"} {
		t.Run(focus, func(t *testing.T) {
			a := previewApp(t)
			a.open("a.go")
			a.focus = focus
			press(a, "R", ctrl|alt)
			if a.dialog != "" {
				t.Fatal("opened whole-file Replace without a selection")
			}
			a.doc().set(cursor{0, 5})
			press(a, "R", ctrl|alt)
			if !a.finder.selection || a.dialog != "replace" {
				t.Fatal("lost selection scope")
			}
			b := binaryApp(t, "\x00\xff")
			b.focus = focus
			press(b, "F", ctrl|alt)
			if !b.finder.hex || b.dialog != "find" {
				t.Fatal("lost hex mode")
			}
		})
	}
}

func TestFindHistoryAndHex(t *testing.T) {
	a := binaryApp(t, "\x0041 ABC\x00\xff41\x00\xff")
	d := a.doc()
	press(a, "F", ctrl)
	a.typed("41")
	press(a, "Return", 0)
	if d.main() != (cursor{1, 3}) {
		t.Fatal("literal", d.main())
	}
	press(a, "A", ctrl)
	a.typed("ABC")
	press(a, "Return", 0)
	press(a, "A", ctrl)
	a.typed("draft")
	for _, tc := range []struct{ k, s string }{{"Up", "ABC"}, {"Up", "41"}, {"Down", "ABC"}, {"Down", "draft"}} {
		press(a, tc.k, 0)
		if a.field.text != tc.s {
			t.Fatal(a.field.text)
		}
	}
	press(a, "Escape", 0)
	press(a, "F", ctrl|alt)
	if !a.finder.hex {
		t.Fatal("missing hex mode")
	}
	a.typed("00 f")
	press(a, "Return", 0)
	if d.main() != (cursor{4, 7}) || !a.disabledPart(nextMatch) {
		t.Fatal("incomplete hex moved cursor")
	}
	a.typed("F")
	press(a, "Return", 0)
	if d.main() != (cursor{7, 9}) {
		t.Fatal("hex", d.main())
	}
	press(a, "Escape", 0)
	press(a, "F3", 0)
	if d.main() != (cursor{11, 13}) {
		t.Fatal("hex repeat", d.main())
	}
	press(a, "F3", shift)
	if d.main() != (cursor{7, 9}) {
		t.Fatal("hex reverse", d.main())
	}
	press(a, "F", ctrl|alt)
	press(a, "Up", 0)
	if a.field.text != "00 fF" {
		t.Fatal("hex history", a.field.text)
	}
}

func TestLongFindCancel(t *testing.T) {
	a := binaryApp(t, "\x00"+strings.Repeat("x", 2<<20)+"\x00\xfe")
	d := a.doc()
	press(a, "F", ctrl|alt)
	a.typed("00FE")
	press(a, "Return", 0)
	if a.scanning == nil {
		t.Fatal("synchronous full scan")
	}
	press(a, "Escape", 0)
	if a.scanning != nil || d.main() != point(0) {
		t.Fatal("cancel")
	}
	press(a, "Return", 0)
	deadline := time.Now().Add(2 * time.Second)
	for a.scanning != nil && time.Now().Before(deadline) {
		a.pollScan()
		time.Sleep(time.Millisecond)
	}
	if a.scanning != nil || d.main() != (cursor{1 + 2<<20, 3 + 2<<20}) {
		t.Fatal("long search", d.main())
	}
	press(a, "Return", shift)
	d.set(point(1))
	a.pollScan()
	if d.main() != point(1) || a.scanning != nil {
		t.Fatal("stale result")
	}
}

func TestSelectEnclosingBrackets(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("fn(first(x), value, last)")
	d.set(point(15))
	choose(t, a, "select inside", selectBrackets)
	if d.selection() != "first(x), value, last" {
		t.Fatal(d.selection())
	}
}

func TestNextOccurrenceSelectionLimit(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny(strings.Repeat("x", 1<<20+1))
	d.set(cursor{0, d.root.len()})
	defer a.cancelScan()
	press(a, "D", ctrl)
	if a.scanning != nil || a.notice != "Select a shorter match" {
		t.Fatal("did not reject the oversized selection", a.notice)
	}
}

func TestNextOccurrencePassesSelected(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("x x x x")
	d.carets = []cursor{{4, 5}, {0, 1}, {2, 3}}
	for i := 0; i < 2; i++ {
		// The second press finds every match selected.
		press(a, "D", ctrl)
		if !reflect.DeepEqual(d.carets, []cursor{{4, 5}, {0, 1}, {2, 3}, {6, 7}}) {
			t.Fatal(d.carets)
		}
	}
	// A match that overlaps a selection is not free either.
	d.root = tiny("100\n000")
	d.carets = []cursor{{1, 3}, {5, 7}}
	press(a, "D", ctrl)
	if !reflect.DeepEqual(d.carets, []cursor{{1, 3}, {5, 7}}) {
		t.Fatal("overlap", d.carets)
	}
	d.root = tiny(strings.Repeat("x\n", 1<<18))
	d.carets = nil
	for i := 0; i < 1<<18; i++ {
		d.carets = append(d.carets, cursor{2 * i, 2*i + 1})
	}
	start := time.Now()
	press(a, "D", ctrl)
	if len(d.carets) != 1<<18 || time.Since(start) > 10*time.Second {
		t.Fatal("slow with many selections", len(d.carets), time.Since(start))
	}
}

func TestFindSummaryTracksScopeAndSelection(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny("cat Cat cat")
	a.field.set("cat")
	check := func(want string) {
		t.Helper()
		if got := a.matchSummary().label; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	check("1 of 2")
	if got := a.matchSummary().target; got != (cursor{0, 3}) {
		t.Fatal(got)
	}
	d.set(cursor{11, 8})
	check("2 of 2")
	a.options.IgnoreCase = true
	check("3 of 3")
	a.finder.selection = true
	check("1 match")
	d.set(cursor{0, 7})
	check("2 matches")
	a.finder.selection = false
	d.apply([]change{{4, 7, "dog"}}, false)
	d.set(cursor{0, 7})
	check("2 of 2")
	if got := a.matchSummary().target; got != (cursor{8, 11}) {
		t.Fatal(got)
	}
}

// The outlined match is always the one Find next selects.
func TestFindTargetMatchesFindNext(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	for _, tc := range []struct{ text, query string }{{"aaaaaa b aa", "aa"}, {"banana banana", "ana"}, {"AAaaA", "aa"}} {
		d.root = tiny(tc.text)
		d.version++
		a.field.set(tc.query)
		a.dialog = "find"
		for _, fold := range []bool{false, true} {
			a.options.IgnoreCase = fold
			for at := 0; at <= len(tc.text); at++ {
				d.set(point(at))
				want := a.matchSummary().target
				a.find(false, false)
				if d.main() != want {
					t.Fatalf("%q from %d: outlined %v, selected %v", tc.query, at, want, d.main())
				}
			}
		}
	}
}

// Project search highlights another query beside Find in a comparison.
func TestFindCountSurvivesProjectSearch(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.options.IgnoreCase = true
	a.field.set("hello")
	first, other := a.matchSummary(), a.textMatcher("world")
	a.finder.summary.label = "kept"
	for i := 0; i < 3; i++ {
		if a.matchSummary().label != "kept" {
			t.Fatal("recounted an unchanged file", first.label)
		}
		if a.textMatcher("hello").folded == nil || a.textMatcher("world") != other {
			t.Fatal("compiled the same search again")
		}
	}
}

func TestReplaceLabelWithoutOrdinal(t *testing.T) {
	a := scrollApp()
	d := a.doc()
	a.field.set("ana")
	for _, text := range []string{"banana", "banana" + strings.Repeat(" ", 1<<20)} {
		d.root = tiny(text)
		d.version++
		d.set(cursor{3, 6})
		if a.replaceOneLabel() != "Replace" || a.matchSummary().preview() {
			t.Fatal("an overlapping match can be replaced even without an ordinal")
		}
		d.set(point(3))
		if a.replaceOneLabel() != "Find next" {
			t.Fatal("an empty selection cannot be replaced")
		}
	}
}

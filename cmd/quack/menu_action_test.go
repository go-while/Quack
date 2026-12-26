package main

import (
	"slices"
	"strings"
	"testing"
)

func TestMenuHeadings(t *testing.T) {
	a := historyApp(t, t.TempDir())
	a.w, a.h = 900, 700
	prepareStatusPainter(a)
	picked := ""
	item := func(name string) menuAction { return choice(iconBranch, name, func() { picked = name }) }
	list := append(section("One", item("a"), item("b")), section("Two", item("c"))...)
	open := func() { a.syncMenu(choice(iconBranch, "Menu", nil), list...) }
	open()
	if got := menuNames(a); !slices.Equal(got, []string{"", "a", "b", "", "c"}) || a.picker.selected != 1 {
		t.Fatal(got, a.picker.selected)
	}
	// The arrows step over the headings in both directions and around the ends.
	for _, step := range []struct {
		key  string
		want int
	}{{"Down", 2}, {"Down", 4}, {"Down", 1}, {"Up", 4}, {"Up", 2}, {"PageUp", 1}, {"PageDown", 4}} {
		if press(a, step.key, 0); a.picker.selected != step.want {
			t.Fatal(step, a.picker.selected)
		}
	}
	if at, n := a.picker.place(); at != 3 || n != 3 {
		t.Fatal(at, n)
	}
	l := a.commandLayout()
	y := func(row int) int { return l.list.y + row*l.scroll.stride + l.scroll.stride/2 }
	if l.field.h != 0 || l.hit(l.list.x+20, y(3)) != -1 || l.hit(l.list.x+20, y(4)) != 4 {
		t.Fatal("wrong rows under the pointer", l.field)
	}
	// Typing brings the field and hides the headings.
	a.typed("c")
	if got := menuNames(a); !slices.Equal(got, []string{"c"}) || a.commandLayout().field.h == 0 {
		t.Fatal(got)
	}
	press(a, "Return", 0)
	if picked != "c" || a.picker != nil {
		t.Fatal(picked)
	}
}

func TestMenuCheckboxKeepsSelection(t *testing.T) {
	a := historyApp(t, t.TempDir())
	on := false
	var show func()
	show = func() {
		a.syncMenu(choice(iconStash, "Menu", nil), cancelChoice(), choice(iconStash, "Stash", nil), checkChoice(on, "Box", func() { on = !on; show() }))
	}
	show()
	for _, want := range []string{"[x] Box", "[ ] Box"} {
		a.picker.selected = 2
		press(a, "Return", 0)
		if got := menuNames(a); got[2] != want || a.picker.selected != 2 {
			t.Fatal(got, a.picker.selected)
		}
	}
}

// Including a file with unsaved edits adds rows above its box.
func TestStashMenuKeepsSelection(t *testing.T) {
	a := historyApp(t, t.TempDir())
	draft := &tab{Name: "b"}
	p := pullPlan{s: syncSnapshot{Root: a.root}, goal: gitGoal{Kind: "pull"}, untracked: []string{"a", "b"}, selected: map[string]bool{}, drafts: map[string]*tab{"b": draft}}
	a.stashMenu(p)
	for _, want := range []string{"[x] b", "[ ] b"} {
		a.picker.selected = slices.IndexFunc(menuNames(a), func(s string) bool { return strings.HasSuffix(s, "] b") })
		press(a, "Return", 0)
		if got := menuNames(a); got[a.picker.selected] != want {
			t.Fatal(got, a.picker.selected)
		}
	}
}

func TestMenuFindsExactRef(t *testing.T) {
	a := historyApp(t, t.TempDir())
	refs := []string{"refs/heads/v1.0-fixes", "refs/remotes/origin/domain", "refs/remotes/origin/main", "refs/tags/v1.0"}
	note := func(i int) string { return "Detached HEAD" }
	for query, want := range map[string]int{"v1.0": 3, "main": 2, "origin/main": 2, "mai": 2, "v1.0-": 0} {
		picked := -1
		a.syncMenu(choice(iconBranch, "Menu", nil), a.refMenu(syncSnapshot{}, refs, note, func(i int) { picked = i })...)
		a.typed(query)
		press(a, "Return", 0)
		if picked != want {
			t.Fatal(query, picked)
		}
	}
}

func TestFitAction(t *testing.T) {
	a := historyApp(t, t.TempDir())
	prepareStatusPainter(a)
	id := strings.Repeat("abcdef0123", 4)
	s := syncSnapshot{Branch: "main", Refs: map[string]string{"refs/heads/main": id}}
	font := &a.small
	fits := func(v menuAction, width int) {
		t.Helper()
		if a.actionWidth(font, v) > width {
			t.Fatalf("%q is wider than %d", v.label, width)
		}
		for _, ref := range v.refs {
			if ref.start < 0 || ref.end > len(v.label) || ref.start >= ref.end {
				t.Fatal(v.label, ref)
			}
		}
	}
	// A subject gives way to the ID, and may contain anything.
	v := a.refAction(s, iconCommit, "%s  %s", nil, id, plain(strings.Repeat("100%s long ", 20)))
	v = a.fitAction(font, v, 200)
	fits(v, 200)
	if len(v.refs) != 1 || v.label[v.refs[0].start:v.refs[0].end] != id[:7] || !strings.HasSuffix(v.label, "…") {
		t.Fatal(v.label, v.refs)
	}
	// The end of a path tells it apart.
	v = a.fitAction(font, choice(iconFile, strings.Repeat("directory/", 20)+"a.go", nil), 200)
	fits(v, 200)
	if !strings.HasSuffix(v.label, "a.go") {
		t.Fatal(v.label)
	}
	// The short branch stays whole beside a long one.
	v = a.fitAction(font, a.refAction(s, iconMerge, "Merge %s into %s", nil, "refs/heads/"+strings.Repeat("long-", 20), "refs/heads/main"), 220)
	fits(v, 220)
	if len(v.refs) != 2 || v.label[v.refs[1].start:v.refs[1].end] != "main" || !v.refs[1].current {
		t.Fatal(v.label, v.refs)
	}
	for width := 0; width < 300; width += 7 {
		fits(a.fitAction(font, v, width), width)
	}
}

func TestSyncMenus(t *testing.T) {
	a, run, git := rebaseApp(t)
	run("remote", "add", "second", "https://example.com/second")
	s := snapshotFor(t, a.root)
	a.moreGitActions(s, choice(iconDownload, "Fetch", func() { a.fetchMenu(s) }).more())
	for i, c := range a.picker.matches {
		v := a.picker.action(c)
		if v == nil || v.section == "" || v.icon == 0 {
			t.Fatal("row without a group or icon", i, c)
		}
	}
	title := a.picker.title
	if title.label != "Git · test/main" || len(title.refs) != 1 || !title.refs[0].current {
		t.Fatal(title)
	}
	// Each row of a list keeps its own target.
	a.manageRemotes(s)
	for _, name := range s.Remotes {
		a.manageRemotes(s)
		pickMenu(t, a, name)
		if a.picker.title.label != name {
			t.Fatal(a.picker.title.label, name)
		}
		if v := a.picker.menu[0]; v.label != git("config", "remote."+name+".url") || v.note != "Copy" {
			t.Fatal("remote URL is not shown", name, v)
		}
	}
	head := git("rev-parse", "HEAD")
	list := a.commitMenu(s, "Commits", strings.Split(git("log", "-3", "--format=%H %s"), "\n"))
	if len(list) != 3 || len(list[0].refs) != 1 || !list[0].refs[0].commit || !strings.HasPrefix(list[0].label, head[:7]+"  ") {
		t.Fatal(list)
	}
	if v := a.refAction(syncSnapshot{}, iconBranch, "%s", nil, syncSnapshot{}.current()); v.label != "HEAD" || v.refs != nil {
		t.Fatal(v)
	}
}

func TestRemoteURLs(t *testing.T) {
	s := syncSnapshot{URLs: "remote.a.url\nhttps://user:token@example.com/x@y\x00remote.a.b.url\ngit@host:repo\x00remote.a.url\nssh://git:secret@host/repo\x00"}
	if got := s.remoteURLs("a"); !slices.Equal(got, []string{"https://example.com/x@y", "ssh://git@host/repo"}) {
		t.Fatal(got)
	}
	if got := s.remoteURLs("a.b"); !slices.Equal(got, []string{"git@host:repo"}) {
		t.Fatal(got)
	}
}

func TestAskMenuShowsEverything(t *testing.T) {
	a := historyApp(t, t.TempDir())
	prepareStatusPainter(a)
	a.ui, a.files, a.strong = a.small, a.small, a.small
	picked := 0
	texts := []string{"Cancel", "Allow " + strings.Repeat("a long name ", 12) + "end", strings.Repeat("x", 400), strings.Repeat("wide ", 90), "short"}
	var items []menuAction
	for i, s := range texts {
		items = append(items, choice(iconRight, s, func() { picked = i }))
	}
	a.w, a.h = 900, 700
	a.askMenu(choice(iconWarning, "Sure?", nil), items...)
	press(a, "Down", 0)
	for _, w := range []int{900, 300, 540, 200, 1200} {
		a.w = w
		a.drawCommands()
		room := a.commandLayout().list.w - menuText - 4
		got, n := make([]string, len(texts)), -1
		for _, v := range a.picker.menu {
			if a.width(&a.ui, v.label) > room {
				t.Fatalf("%d: cut %q, %d > %d", w, v.label, a.width(&a.ui, v.label), room)
			}
			if !v.rest {
				n++
			}
			got[n] += v.label
		}
		for i := range texts {
			if plain := func(s string) string { return strings.ReplaceAll(s, " ", "") }; plain(got[i]) != plain(texts[i]) {
				t.Fatalf("%d: %q", w, got[i])
			}
		}
		if v := a.picker.action(a.picker.matches[a.picker.selected]); v.whole != texts[1] || v.rest {
			t.Fatal(w, "lost the selection", v.label)
		}
		if _, count := a.picker.place(); count != len(texts) {
			t.Fatal(count)
		}
	}
	a.typed("end") // typing finds all the lines of a text
	if v := a.picker.menu; len(a.picker.matches) < 2 || a.picker.action(a.picker.matches[1]).whole != texts[1] {
		t.Fatal(len(v), menuNames(a))
	}
	a.picker.selected = 1
	press(a, "Return", 0)
	if picked != 1 {
		t.Fatal(picked)
	}
}

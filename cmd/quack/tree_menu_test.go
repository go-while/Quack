package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func treeContext(t *testing.T, a *app, name string) {
	t.Helper()
	s := a.sidebarList()
	i := 0
	if name != "" {
		for i < len(a.entries) && a.entries[i].name != name {
			i++
		}
		if i == len(a.entries) {
			t.Fatal("missing tree entry", name)
		}
		a.revealRow(s, i, 0)
		a.animateScroll(time.Now().Add(time.Second))
	}
	y := s.origin() + i*s.stride + s.stride/2
	if name == "" {
		s.moveTo(0)
		y = bar + 1 // padding above the first row
	}
	a.mouse(event{kind: evDown, x: 68, y: y, button: 3})
	a.mouse(event{kind: evUp, x: 68, y: y, button: 3})
	if a.treeMenu == nil || a.treeMenu.item.name != name || a.naming != nil {
		t.Fatalf("menu for %q: %+v", name, a.treeMenu)
	}
}

func clickTreeAction(t *testing.T, a *app, i int) {
	t.Helper()
	r := a.treeMenuLayout().rows[i]
	if r.w == 0 {
		t.Fatal("missing action", i)
	}
	mode := a.treeMenu.action(i).mode
	a.mouse(event{kind: evMouse, x: r.x + 6, y: r.y + r.h/2})
	if a.treeMenu.selected != i {
		t.Fatal("hovered wrong action")
	}
	a.mouse(event{kind: evDown, button: 1, x: r.x + 6, y: r.y + r.h/2})
	if a.treeMenu == nil {
		t.Fatal("tree action ran before release")
	}
	a.mouse(event{kind: evUp, button: 1, x: r.x + 6, y: r.y + r.h/2})
	if a.treeMenu != nil || a.naming == nil || a.dialog != mode {
		t.Fatal("did not start naming", a.dialog, a.notice)
	}
}

func waitForCopy(t *testing.T, a *app) {
	t.Helper()
	if a.copying == nil {
		t.Fatal("copy did not start", a.notice)
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.copying != nil {
		a.finishCopy()
		if time.Now().After(deadline) {
			t.Fatal("copy timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestContextMenuClickAtOrigin(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.h = 600
	selection := cursor{5, 0}
	a.doc().set(selection)
	dismiss := func() {
		t.Helper()
		m := a.treeMenu
		a.mouse(event{kind: evMouse, x: m.x, y: m.y})
		if m.selected != -1 {
			t.Fatal("opening point hovered a menu action")
		}
		a.mouse(event{kind: evDown, button: 1, x: m.x, y: m.y})
		a.mouse(event{kind: evUp, button: 1, x: m.x, y: m.y})
		if a.treeMenu != nil || a.activeName() != "a.go" || a.doc().main() != selection {
			t.Fatal("click at opening point should only dismiss the menu")
		}
	}

	treeContext(t, a, "b.go")
	if b := a.treeMenuLayout().panel; b.x != a.treeMenu.x+2 || b.y != a.treeMenu.y+2 {
		t.Fatal("missing gap below and right of pointer", b)
	}
	dismiss()

	x, y := a.w-40, a.contentBottom()-5
	a.openEditorMenu(x, y)
	if b := a.treeMenuLayout().panel; b.x+b.w != x-2 || b.y+b.h != y-2 {
		t.Fatal("missing gap above and left of pointer", b)
	}
	selection = a.doc().main()
	dismiss()

	// A full symbol menu cannot fit on either side in a small window.
	a.w, a.h = 540, 300
	a.treeMenu = &treeMenu{doc: a.doc(), x: 270, y: 120, selected: -1}
	if !a.treeMenuLayout().panel.has(270, 120) {
		t.Fatal("expected clamped menu to cover its opening point")
	}
	dismiss()
}

func TestTreeMenuTargetAndDismissal(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.h = 480
	a.win = &window{}
	treeContext(t, a, "b.go")
	a.typed("hidden")
	if a.doc().dirty() || a.activeName() != "a.go" {
		t.Fatal("menu affected the editor")
	}
	press(a, "Up", 0)
	if m := a.treeMenu; m.selected != m.count()-1 || m.action(m.selected).mode != "delete" || !m.divider(m.selected) {
		t.Fatal("up did not wrap")
	}
	press(a, "Escape", 0)
	treeContext(t, a, "b.go")
	a.mouse(event{kind: evDown, x: 52, y: bar + treePad + 3*a.sidebarList().stride + 2, button: 1})
	if a.treeMenu != nil || a.activeName() != "a.go" {
		t.Fatal("dismissal click opened a file")
	}
	a.mouse(event{kind: evDown, x: 75, y: a.contentBottom() - 2, button: 3})
	if a.treeMenu == nil || a.treeMenu.count() != 3 || a.treeMenu.action(2).mode != "collapseAll" {
		t.Fatal("empty space should offer creation and Collapse all")
	}
	if b := a.treeMenuLayout().panel; b.y+b.h > a.h {
		t.Fatal("popup exceeded window", b)
	}
	press(a, "Escape", 0)
	treeContext(t, a, "b.go")
	// The same row can belong to a different file by the time Rename runs.
	must(t, os.WriteFile(filepath.Join(a.root, "0"), nil, 0600))
	a.rebuild()
	clickTreeAction(t, a, 2)
	if a.field.text != "b.go" || a.field.at != 1 || a.entries[a.naming.row].name != "b.go" || a.sidebarList().count != len(a.entries) {
		t.Fatal("rename lost its original target")
	}
	a.typed("c")
	press(a, "Return", 0)
	if a.naming == nil || !strings.Contains(a.naming.problem, "already") {
		t.Fatal("collision closed the field")
	}
	press(a, "Home", 0)
	a.typed("new-")
	press(a, "Return", 0)
	if a.naming != nil || a.entries[a.treeSelect].name != "new-c.go" || a.activeName() != "a.go" {
		t.Fatal("wrong item after rename", a.notice)
	}
}

func TestTreeCollapseAll(t *testing.T) {
	a := previewApp(t)
	a.h = 520
	a.open("a.go")
	a.typed("draft")
	d := a.doc()
	root, caret := d.root, d.main()
	a.git.branch = "main"
	sub := filepath.Join("second", "sub")
	deep := filepath.Join(sub, "deep")
	must(t, os.MkdirAll(filepath.Join(a.root, deep), 0700))
	must(t, os.MkdirAll(filepath.Join(a.root, "first", "child"), 0700))
	a.rebuild()
	top := slices.Clone(a.entries)
	for _, target := range []string{"", "a.go", sub} {
		for _, name := range []string{"first", "second", sub, filepath.Join("first", "hidden", "sub")} {
			a.Expanded[name] = true
		}
		a.rebuild()
		a.treeSelect = slices.IndexFunc(a.entries, func(e entry) bool { return e.name == deep })
		treeContext(t, a, target)
		m := a.treeMenu
		last := m.count() - 1
		if target != "" {
			if m.action(last).mode != "delete" || !m.divider(last) || !m.divider(2) {
				t.Fatal("Delete is not last in its own group", target)
			}
			last--
		}
		if m.action(last).label != "Collapse All" || !m.divider(last) {
			t.Fatal("missing Collapse all", target)
		}
		switch target {
		case "":
			press(a, "F2", 0)
			if a.treeMenu != m || len(a.Expanded) == 0 {
				t.Fatal("F2 on empty space changed the tree")
			}
		case "a.go":
			if m.action(2).mode != "fileHistory" {
				t.Fatal("missing file history")
			}
		case sub:
			if m.action(2).mode != "search" {
				t.Fatal("missing folder search")
			}
		}
		r := a.treeMenuLayout().rows[last]
		a.mouse(event{kind: evDown, button: 1, x: r.x + 10, y: r.y + 10})
		a.mouse(event{kind: evUp, button: 1, x: r.x + 10, y: r.y + 10})
		if a.treeMenu != nil || len(a.Expanded) != 0 || !slices.Equal(a.entries, top) || a.treeSelect != 1 {
			t.Fatal("did not collapse to the selected root folder", target, a.entries, a.treeSelect)
		}
		if a.doc() != d || d.root != root || d.main() != caret || !d.dirty() {
			t.Fatal("collapse changed the draft", target)
		}
	}
	a.openEntry(a.treeSelect)
	if len(a.entries) != len(top)+1 || a.entries[2].name != sub {
		t.Fatal("reopening a folder also expanded its children", a.entries)
	}
}

func TestTreeCopyPath(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	folder := "sub dir"
	file := filepath.Join(folder, "file #1.go")
	must(t, os.Mkdir(filepath.Join(a.root, folder), 0700))
	must(t, os.WriteFile(filepath.Join(a.root, file), nil, 0600))
	a.Expanded[folder] = true
	a.rebuild()
	for _, name := range []string{folder, file} {
		treeContext(t, a, name)
		m := a.treeMenu
		i := 3
		if m.item.dir {
			i++
		}
		if m.action(i).mode != "copyPath" || m.action(i).label != "Copy Path" || a.absolutePath(m.item.name) != filepath.Join(a.root, name) {
			t.Fatal("wrong path target", m.item)
		}
		if a.activeName() != "a.go" || !a.Expanded[folder] {
			t.Fatal("right click changed the active tab or folder")
		}
		press(a, "Escape", 0)
	}
	remote, err := parseSSH("ssh://dev@host/work")
	must(t, err)
	s := session{remote: remote}
	m := treeMenu{item: entry{name: folder, dir: true}, fileTree: true, remote: true}
	if m.action(4).mode != "copyPath" || m.action(2).mode != "search" || m.action(m.count()-1).mode != "collapseAll" ||
		s.absolutePath(file) != "ssh://dev@host/work/sub%20dir/file%20%231.go" {
		t.Fatal("remote tree path or menu")
	}
}

func TestEditorClipboardMenu(t *testing.T) {
	a := scrollApp()
	a.h = 300
	a.current().Name = "file.go"
	d := a.doc()
	d.root = tiny("one + two")
	d.saved = d.root
	x, y := a.codeX()+a.cw, a.editorList().origin()+a.lh/2
	for _, lsp := range []bool{false, true} {
		a.prefs.EnableLSP = lsp
		selection := cursor{3, 0}
		d.set(selection)
		a.mouse(event{kind: evDown, x: x, y: y, button: 3, clicks: 1})
		a.mouse(event{kind: evUp, x: x, y: y, button: 3})
		m := a.treeMenu
		if m == nil || m.doc != d || d.main() != selection || a.drag != "" {
			t.Fatal("right click lost the selection")
		}
		want := 3
		if lsp {
			want += len(symbolActions)
		}
		if m.count() != want {
			t.Fatal("unexpected menu size", m.count())
		}
		l := a.treeMenuLayout()
		for i, label := range []string{"Copy", "Cut", "Paste"} {
			if m.action(i).label != label || editorMenuAction(i).key != string("CXV"[i]) || m.divider(i) {
				t.Fatal("wrong clipboard action", i, m.action(i))
			}
		}
		last := l.rows[want-1]
		if last.y+last.h+6 != l.panel.y+l.panel.h || l.panel.y+l.panel.h > a.h || lsp && !m.divider(3) {
			t.Fatal("menu rows or dividers misplaced", l)
		}
		// Moving from Cut to Paste before release must do neither.
		a.mouse(event{kind: evDown, x: l.rows[1].x + 3, y: l.rows[1].y + 3, button: 1})
		a.mouse(event{kind: evUp, x: l.rows[2].x + 3, y: l.rows[2].y + 3, button: 1})
		if a.treeMenu != m || d.dirty() || d.main() != selection {
			t.Fatal("drag across clipboard actions changed the document")
		}
		press(a, "Escape", 0)
	}
}

func TestGutterSelectionMenu(t *testing.T) {
	a := scrollApp()
	a.h = 480
	d := a.doc()
	d.root = tiny("before\nfirst line\n\nlast line\nafter\n")
	d.saved = d.root
	selection := cursor{d.root.start(3) + 4, d.root.start(1) + 3}
	top := func(row int) int { return a.editorList().origin() + row*a.lh }
	click := func(x, y int) {
		a.mouse(event{kind: evDown, button: 3, x: x, y: y})
		a.mouse(event{kind: evUp, button: 3, x: x, y: y})
	}
	for _, numbers := range []bool{true, false} {
		a.prefs.LineNumbers = numbers
		for _, y := range []int{top(1), top(2) + a.lh/2, top(4) - 1} {
			d.set(selection)
			click(a.Width+6, y)
			if a.treeMenu == nil || a.treeMenu.doc != d || d.main() != selection {
				t.Fatalf("gutter lost selection at y=%d, line numbers=%v", y, numbers)
			}
			press(a, "Escape", 0)
		}
	}
	// A selection ending at column zero does not cover the next line.
	d.set(cursor{d.root.start(1), d.root.start(4)})
	click(a.Width+6, top(4))
	if d.main() != point(d.root.start(4)) {
		t.Fatal("gutter hit the exclusive endpoint")
	}
	press(a, "Escape", 0)
	d.set(selection)
	click(a.codeX()+17*a.cw, top(1))
	if !d.main().empty() {
		t.Fatal("blank space in the editor hit the selection")
	}
	press(a, "Escape", 0)

	a.git.gitStatus = parseGitStatus("# branch.head main\x001 .M N... 1 1 1 h i file\x00", "")
	a.toggleGitView()
	a.changes = diffTracker{diffKey: a.diffKey(), gitDiff: gitDiff{hunks: []gitHunk{{line: 1, added: 1}, {line: 3, removed: 1}}}}
	carets := []cursor{{d.root.start(1) + 1, d.root.start(1) + 4}, {d.root.start(3) + 4, d.root.start(3) + 1}}
	d.carets = slices.Clone(carets)
	for _, y := range []int{top(1) + a.lh/2, top(3) + 1} {
		click(a.markerX(), y)
		m := a.treeMenu
		if m == nil || m.doc != d || m.git == nil || m.action(0).label != "Stage Selection" || !slices.Equal(d.carets, carets) {
			t.Fatal("Git marker did not open the editor selection menu", y, d.carets)
		}
		press(a, "Escape", 0)
	}
	click(a.markerX(), top(3)-1)
	if a.treeMenu == nil || a.treeMenu.action(0).label != "Stage Deletion" {
		t.Fatal("unselected deletion marker lost its menu")
	}
}

func TestInlineCreationAndCancel(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	treeContext(t, a, "")
	if a.treeMenu.count() != 3 || a.treeMenu.item.name != "" {
		t.Fatal("padding selected first file")
	}
	clickTreeAction(t, a, 1)
	a.typed("src")
	press(a, "Return", 0)
	treeContext(t, a, "src")
	if a.Expanded["src"] {
		t.Fatal("right click expanded directory")
	}
	clickTreeAction(t, a, 0)
	n := a.naming
	if !a.Expanded["src"] || n.depth != 1 || n.row != 1 || a.sidebarList().count != len(a.entries)+1 {
		t.Fatal("wrong pending child row", n)
	}
	a.typed("inside.go")
	press(a, "Return", 0)
	if a.activeName() != "src/inside.go" || a.current().Preview {
		t.Fatal("new file location", a.activeName())
	}
	treeContext(t, a, "src/inside.go")
	clickTreeAction(t, a, 1)
	if row := a.naming.row; row == 0 || a.entries[row-1].name != "src/inside.go" || a.naming.depth != 1 {
		t.Fatal("sibling input moved away from the clicked file")
	}
	a.typed("sibling")
	press(a, "Return", 0)
	if a.entries[a.treeSelect].name != "src/sibling" {
		t.Fatal("created in the wrong folder")
	}
	press(a, "P", ctrl)
	a.typed("inside")
	press(a, "F2", 0)
	if a.naming == nil || a.searchMode() || a.field.text != "inside.go" {
		t.Fatal("F2 did not reveal the active file")
	}
	press(a, ",", ctrl)
	a.typed("edited")
	press(a, "Escape", 0)
	if !a.quick || a.search.text != "inside" || a.focus != "search" || a.settings != nil || a.naming != nil || a.activeName() != "src/inside.go" {
		t.Fatal("cancel lost Quick Open or changed file")
	}
}

func TestDuplicateSavedFile(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.typed("draft")
	must(t, os.WriteFile(filepath.Join(a.root, "a copy.go"), nil, 0600))
	treeContext(t, a, "a.go")
	press(a, "Up", 0)
	press(a, "Up", 0)
	press(a, "Up", 0)
	press(a, "Return", 0)
	if a.field.text != "a copy 2.go" || a.field.at != len("a copy 2") {
		t.Fatal(a.field)
	}
	a.typed("a")
	press(a, "Return", 0)
	if a.naming == nil || a.copying != nil {
		t.Fatal("collision overwrote the original")
	}
	a.field.set("copy.go")
	press(a, "Return", 0)
	press(a, "F", ctrl|shift)
	a.typed("hello")
	waitForCopy(t, a)
	data, err := os.ReadFile(filepath.Join(a.root, "copy.go"))
	must(t, err)
	if string(data) != "hello world\n" || !a.doc().dirty() || !strings.Contains(contents(a.doc().root), "draft") {
		t.Fatal("duplicate did not preserve the saved file and draft separately")
	}
	if a.focus != "search" || a.search.text != "hello" || a.startSearch.IsZero() || !a.git.requested {
		t.Fatal("completion stole focus or lost the search")
	}
}

func TestCopyDoesNotOverwriteLateArrival(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, "staging")
	must(t, os.Mkdir(stage, 0700))
	must(t, os.WriteFile(filepath.Join(root, "original"), []byte("file"), 0600))
	target := filepath.Join(root, "destination")
	must(t, os.WriteFile(target, []byte("keep"), 0600))
	job := copyJob{"original", "destination", "staging", make(chan error, 1)}
	job.run(root)
	if err := <-job.done; !os.IsExist(err) {
		t.Fatalf("publish should fail on collision, got %v", err)
	}
	data, err := os.ReadFile(target)
	must(t, err)
	if string(data) != "keep" {
		t.Fatal("overwrote a file created while copying")
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatal("staging directory survived failed publish", err)
	}
}

func waitForMove(t *testing.T, a *app) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for a.moving != nil {
		a.finishMove()
		if time.Now().After(deadline) {
			t.Fatal("rename timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestInlineRenameFolderKeepsDraft(t *testing.T) {
	a := previewApp(t)
	must(t, os.Mkdir(filepath.Join(a.root, "src"), 0755))
	must(t, os.WriteFile(filepath.Join(a.root, "src/.env"), []byte("original"), 0600))
	a.open("src/.env")
	a.typed("draft")
	d := a.doc()
	press(a, "F2", 0)
	if a.field.at != len(".env") || !a.Expanded["src"] {
		t.Fatal("hidden filename selection or expansion")
	}
	press(a, "Escape", 0)
	treeContext(t, a, "src")
	clickTreeAction(t, a, 3)
	a.typed("dest")
	press(a, "Return", 0)
	waitForMove(t, a)
	if a.doc() != d || a.activeName() != "dest/.env" || !d.dirty() || contents(d.root) != "draftoriginal" || !a.Expanded["dest"] {
		t.Fatal("rename lost folder or draft", a.activeName())
	}
}

func TestMoveJobKeepsLiveEdits(t *testing.T) {
	a := previewApp(t)
	must(t, os.Mkdir(filepath.Join(a.root, "src"), 0755))
	must(t, os.WriteFile(filepath.Join(a.root, "src/main.go"), []byte("disk"), 0600))
	a.open("src/main.go")
	a.typed("first")
	a.rebuild()
	a.rename("src")
	a.startMove("src", "lib")
	a.focus = "code"
	a.typed("second")
	if a.saveFiles(true) || a.activeName() != "src/main.go" {
		t.Fatal("changed session before receiving move result")
	}
	a.beginNaming("newFile", entry{})
	a.promptTrash(entry{name: "a.go"})
	if a.naming != nil || a.trash != nil {
		t.Fatal("tree mutation during move")
	}
	waitForMove(t, a)
	if a.activeName() != "lib/main.go" || contents(a.doc().root) != "firstseconddisk" || a.focus != "code" {
		t.Fatal(a.activeName(), contents(a.doc().root), a.focus, a.notice)
	}
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	got, err := os.ReadFile(filepath.Join(a.root, "lib/main.go"))
	must(t, err)
	if string(got) != "firstseconddisk" {
		t.Fatal("stale draft after rename")
	}
}

func TestWebLinkDocumentMenu(t *testing.T) {
	a := scrollApp()
	a.h = 500
	d := a.doc()
	const link = "https://example.org/a_(b)?x=y#here"
	d.root = tiny("See [docs](" + link + ").")
	d.saved = d.root
	if got := documentLink(d.root, 19); got != link || documentLink(d.root, 3) != "" {
		t.Fatal(got)
	}
	a.openEditorMenu(a.codeX()+19*a.cw, a.editorList().origin()+a.lh/2)
	m := a.treeMenu
	if m.count() != 5 || m.action(0).label != "Open in browser" || m.action(1).label != "Copy URL" || m.action(2).label != "Copy" || !m.divider(2) {
		t.Fatalf("wrong menu %+v", m)
	}
	a.treeMenuLayout()
}

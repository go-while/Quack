package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

type renameFile struct {
	name  string
	disk  os.FileInfo
	edits []lspbridge.TextEdit
}

func (a *app) reviewRename(s lspSnapshot, edits map[string][]lspbridge.TextEdit) {
	if len(edits) == 0 {
		a.message("No rename edits returned")
		return
	}
	var files []renameFile
	total := 0
	for name, list := range edits {
		if !a.projectFile(name) {
			a.message("Rename stopped · file outside project or missing")
			return
		}
		info, err := os.Stat(filepath.Join(a.root, name))
		if err != nil || info.Size() > lspbridge.MaxDocument {
			a.message("Cannot rename in " + name)
			return
		}
		// The server read this file itself, perhaps before another program
		// changed it. Ignore times in the future, which say nothing.
		changed := changeTime(filepath.Join(a.root, name), info)
		if _, draft := s.roots[name]; !draft && !changed.Before(s.asked) && !changed.After(time.Now()) {
			a.message("Rename stopped · " + name + " changed meanwhile")
			return
		}
		total += len(list)
		files = append(files, renameFile{name, info, list})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	items := []string{fmt.Sprintf("Apply to drafts · %d edits in %d files", total, len(files)), "Cancel"}
	for _, f := range files {
		items = append(items, fmt.Sprintf("%s · %d", f.name, len(f.edits)))
	}
	var review func()
	review = func() {
		a.choices("Rename to "+s.query.NewName+" · Review changes", items, func(i int) {
			switch i {
			case 0:
				if err := a.applyRename(s, files); err != nil {
					a.notify(iconWarning, "Rename stopped · "+err.Error())
				} else {
					a.message(fmt.Sprintf("Renamed in %d files · Drafts only", len(files)))
				}
			case 1:
				return
			default:
				f := files[i-2]
				rows := []string{"Back to rename"}
				for _, edit := range f.edits {
					p := edit.Range.Start
					rows = append(rows, fmt.Sprintf("%d:%d   →   %s", p.Line+1, p.Character+1, strings.ReplaceAll(edit.NewText, "\n", " ")))
				}
				a.choices(f.name, rows, func(int) { review() })
			}
		})
	}
	review()
}

func renameChanges(d *document, edits []lspbridge.TextEdit) ([]change, error) {
	if d.binary() || len(d.conflict) > 0 || d.root.len() > lspbridge.MaxDocument {
		return nil, errors.New("not an editable UTF-8 draft")
	}
	if d.src != nil && d.src.ready != nil {
		if err := d.installIndex(<-d.src.indexResults()); err != nil {
			return nil, err
		}
	}
	ops := make([]change, 0, len(edits))
	for _, e := range edits {
		start, ok := lspOffset(d.root, e.Range.Start)
		end, valid := lspOffset(d.root, e.Range.End)
		if !ok || !valid || start > end || strings.ContainsRune(e.NewText, 0) {
			return nil, errors.New("invalid rename range")
		}
		ops = append(ops, change{start, end, e.NewText})
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].a < ops[j].a })
	for i := 1; i < len(ops); i++ {
		if ops[i].a < ops[i-1].b || ops[i].a == ops[i-1].a {
			return nil, errors.New("overlapping edits")
		}
	}
	return ops, nil
}

// Installing a completed line index rebuilds nodes without changing their
// source ranges. A rename can still use the positions from that snapshot.
func sameRenameText(a, b *tree) bool {
	if a == b {
		return true
	}
	return a != nil && b != nil && a.size == b.size &&
		a.p.src == b.p.src && a.p.lo == b.p.lo && a.p.hi == b.p.hi &&
		sameRenameText(a.left, b.left) && sameRenameText(a.right, b.right)
}

// Stage every file before changing any document. Never write to disk or
// turn each replacement into a new cursor. Each tab gets one undo step.
func (a *app) applyRename(s lspSnapshot, files []renameFile) error {
	if !a.lspAvailable() || a.root != s.dir || a.activeName() != s.query.Name || a.moving != nil {
		return errors.New("project changed")
	}
	tabs := make(map[string]*tab)
	for _, t := range a.Tabs {
		tabs[t.Name] = t
	}
	for name, root := range s.roots {
		if t := tabs[name]; t == nil || t.doc == nil || !sameRenameText(t.doc.root, root) {
			return fmt.Errorf("%s changed", name)
		}
	}
	var added []*tab
	committed := false
	defer func() {
		if !committed {
			for _, t := range added {
				if t.doc != nil {
					t.doc.close()
				}
			}
		}
	}()
	changes := make([][]change, len(files))
	paths := map[string]bool{}
	for i, f := range files {
		path, ok := resolveProjectPath(a.root, f.name)
		if !ok || paths[path] {
			return fmt.Errorf("invalid file %s", f.name)
		}
		paths[path] = true
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || !sameFile(f.disk, info) {
			return fmt.Errorf("%s changed", f.name)
		}
		t := tabs[f.name]
		if t == nil {
			t = &tab{Name: f.name}
			added = append(added, t)
			tabs[f.name] = t
		}
		if err := a.loadTab(t); err != nil {
			return err
		}
		if _, included := s.roots[f.name]; a.busy(t) || !sameFile(t.doc.disk, info) || t.dirty() && !included {
			return fmt.Errorf("%s changed", f.name)
		}
		changes[i], err = renameChanges(t.doc, f.edits)
		if err != nil {
			return fmt.Errorf("%s · %w", f.name, err)
		}
	}
	committed = true
	a.insertTabs(added...)
	for i, f := range files {
		t := tabs[f.name]
		t.Preview = false
		t.doc.applyInPlace(changes[i])
	}
	a.editDone()
	return nil
}

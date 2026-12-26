package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"time"
)

// The historical document never enters the session. The real tab retains
// its draft, undo stack, and ordinary editor position while browsing.
type revisionPreview struct {
	scrollMarks           mapMarks
	wrap                  *wrapLayout
	commit                historyCommit
	returnTo              *tab
	caret                 int       // draft line to locate on the first comparison
	old, draft            *document // right side can also be a read-only snapshot
	picked                *gitSelection
	working               bool // compare the index with a live draft in Git Changes
	leftTitle, rightTitle string
	leftPath, rightPath   string
	snapshot              *tree
	split, right          bool
	row                   position
	hunks                 []gitHunk
	comparedLines         int
	*revisionAlignment
	open    *gitHunk
	cancel  context.CancelFunc
	result  <-chan revisionResult
	due     time.Time
	labelAt time.Time
	restore bool
	problem string
}

type revisionResult struct {
	old   *document
	hunks []gitHunk
	err   error
}

func (a *app) paneName(d *document) string {
	if p := a.revision; p != nil {
		if d == p.old {
			return p.leftPath
		}
		if d == p.draft {
			return p.rightPath
		}
	}
	return a.activeName()
}

func (a *app) closeRevision() {
	if p := a.revision; p != nil {
		if p.cancel != nil {
			p.cancel()
		}
		a.cancelScan()
		a.stopScroll()
		a.target = nil
		a.drag = ""
		a.keys.resetFocus()
		if p.working && p.draft != nil {
			p.draft.row = p.draftPosition()
		}
		a.revision = nil
		a.bindEditor()
		if a.dialog == "restoreRevision" || a.findFocused() || a.gotoOpen() {
			a.dialog, a.focus = "", "code"
		}
		a.paint = true
	}
}

// An explicit exit returns to the tab that was active before browsing.
// Switching tabs or refreshing history must never redirect focus.
func (a *app) exitHistory() {
	if a.syncUI.editor != nil {
		a.closePreview()
		return
	}
	if a.inspection() != nil {
		a.leaveInspection()
		return
	}
	if a.revision != nil && a.revision.working {
		a.closeGitView()
		return
	}
	if a.review != nil {
		a.closeReview()
		a.focus = "tree"
		return
	}
	p := a.revision
	a.closeHistory()
	a.focus = "code"
	if p != nil && p.returnTo != nil {
		if i := slices.Index(a.Tabs, p.returnTo); i >= 0 {
			a.activate(i)
		}
	}
}

func (a *app) previewRevision(c historyCommit, restore bool) {
	name := a.history.file
	if c.file == nil || c.file.blob == "" {
		a.closeRevision()
		a.message("No regular file at this revision")
		return
	}
	var prior *tab
	if a.activeName() != name || a.session.doc() == nil {
		prior = a.current()
		count := len(a.Tabs)
		a.openMode(name, false)
		if len(a.Tabs) > count {
			a.current().Preview = true
		}
	}
	d := a.session.doc()
	if d == nil || a.activeName() != name {
		return
	}
	if d.binary() || d.root.len() > maxDiffBytes {
		a.message("Choose a text file up to 32 MiB")
		return
	}
	a.blurFind()
	if a.gotoOpen() {
		a.dialogAction(dismissPanel)
	}
	a.closeHunk()
	a.endComparison()
	a.changes.stop()
	a.changes = diffTracker{}
	p := &revisionPreview{commit: c, draft: d, row: d.row, restore: restore, returnTo: prior, labelAt: gitProgressDeadline(),
		split: !a.prefs.GitGutter, leftPath: c.file.path, rightPath: name, leftTitle: c.id[:7] + " · Read-only", rightTitle: "Current draft"}
	if d.src.ready == nil {
		p.caret = d.root.prefix(d.main().Head).lines
	}
	if prev := a.revision; prev != nil {
		p.split = prev.split
		p.row = prev.draftPosition()
		p.returnTo = prev.returnTo
		if prev.old == nil {
			p.caret = prev.caret
		} else if !prev.right {
			line := prev.old.root.prefix(prev.old.main().Head).lines
			p.caret = prev.rightRows.source(prev.leftRows.view(line))
		}
	}
	a.closeRevision()
	a.cancelScan()
	a.stopScroll()
	a.revision = p
	a.hold.wait(p.labelAt)
	a.focus = "code"
	a.paint = true
	if d.src.ready == nil {
		p.start(a.root)
	}
}

func readRevision(ctx context.Context, root, blob string) (*document, error) {
	var b bytes.Buffer
	cmd := gitCommand(ctx, root, "cat-file", "blob", blob)
	cmd.Stdout = limitedBuffer{&b}
	if err := cmd.Run(); err != nil {
		if errors.Is(err, errPreviewLarge) || b.Len() >= maxDiffBytes {
			return nil, errPreviewLarge
		}
		return nil, errors.New("Revision unavailable")
	}
	return revisionDocument(b.Bytes())
}

func revisionDocument(data []byte) (*document, error) {
	if binarySample(data, false) {
		return nil, errors.New("Cannot preview a binary revision")
	}
	skip := bomSize(data)
	data = data[skip:]
	s := inserted(data)
	s.skip = skip
	t := leaf(region(s, 0, len(data)))
	d := &document{readOnly: true, src: s, root: t, saved: t, pending: -1, carets: []cursor{point(0)}, eol: "\n", bom: skip != 0, savedBOM: skip != 0}
	if t.lines() > 1 && t.at(t.start(1)-2) == '\r' {
		d.eol = "\r\n"
	}
	d.indent = d.detectIndent()
	return d, nil
}

func (p *revisionPreview) start(root string) {
	// Recomparisons start after the typing debounce. Initial loads already
	// have a deadline that includes waiting for the draft's line index.
	if p.old != nil {
		p.labelAt = gitProgressDeadline()
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan revisionResult, 1)
	p.cancel, p.result, p.due = cancel, ch, time.Time{}
	current, old, blob := p.draft.root, p.old, p.commit.file.blob
	p.snapshot = current
	go func() {
		r := revisionResult{old: old}
		if r.old == nil {
			r.old, r.err = readRevision(ctx, root, blob)
		}
		if r.err == nil {
			var diff gitDiff
			diff, r.err = compareLines(ctx, r.old.src.memory, current)
			r.hunks = diff.hunks
		}
		ch <- r
	}()
}

func (p *revisionPreview) busy() bool {
	return p != nil && (p.old == nil || p.result != nil || !p.due.IsZero())
}

func (a *app) pollRevision(now time.Time) {
	p := a.revision
	if p.draft.readOnly {
		return
	}
	if a.session.doc() != p.draft || a.history == nil || a.history.file != a.activeName() {
		a.closeRevision()
		return
	}
	// A newly opened tab can still be building its line index. Start the
	// comparison as soon as the editor installs the complete tree.
	if p.old == nil && p.result == nil {
		if p.draft.src.ready != nil {
			return
		}
		p.caret = p.draft.root.prefix(p.draft.main().Head).lines
		p.start(a.root)
	}
	if p.snapshot != p.draft.root {
		if p.cancel != nil {
			p.cancel()
		}
		if p.old == nil || p.restore {
			a.closeRevision()
			a.message(errChangeMoved.Error())
			return
		}
		p.result, p.cancel = nil, nil
		p.snapshot = p.draft.root
		p.due = now.Add(150 * time.Millisecond)
		p.problem = ""
		a.paint = true
	}
	if !p.due.IsZero() && !now.Before(p.due) {
		p.start(a.root)
	}
	select {
	case r := <-p.result:
		p.cancel()
		p.result, p.cancel = nil, nil
		a.paint = true
		if r.old == nil {
			a.closeRevision()
			a.notify(iconWarning, r.err.Error())
			return
		}
		p.install(r)
		a.bindEditor()
		if r.err != nil {
			p.problem = r.err.Error()
			a.notify(iconWarning, p.problem)
			p.restore = false
		}
		if p.restore {
			p.restore = false
			if a.dialog == "" && !a.popupOpen() && a.settings == nil {
				a.dialog, a.focus, a.closeFocus = "restoreRevision", "dialog", closeSave
			}
		}
	default:
	}
}

func (a *app) revisionCurrent(p *revisionPreview) bool {
	if p != a.revision || p.busy() || p.old == nil || p.problem != "" || p.snapshot != p.draft.root ||
		a.session.doc() != p.draft || a.history == nil || a.history.file != a.activeName() || a.history.head != a.git.head {
		return false
	}
	info, err := os.Lstat(p.draft.path)
	return err == nil && info.Mode().IsRegular() && sameFile(p.draft.disk, info)
}

// A whole-file restore always asks before replacing the draft and saving.
// The index, other tabs and the checked-out branch never participate.
func (a *app) confirmRevision(accept bool) {
	a.dialog, a.focus = "", "code"
	p := a.revision
	if !accept || p == nil {
		return
	}
	d, t := p.draft, a.current()
	if a.saving != nil || a.moving != nil || a.gitJob != nil || a.trash != nil || len(d.conflict) > 0 {
		a.notify(iconWarning, "Finish the current operation or resolve conflicts before restoring")
		return
	}
	if !a.revisionCurrent(p) {
		a.notify(iconWarning, errChangeMoved.Error())
		return
	}
	a.closeRevision()
	if len(p.hunks) > 0 {
		d.apply([]change{{0, d.root.len(), string(p.old.src.memory)}}, false)
		d.set(point(0))
		a.editDone()
	}
	a.saveForGit(t, nil)
}

func (a *app) restoreRevisionChange(p *revisionPreview, h *gitHunk) {
	if !a.revisionCurrent(p) || p.hunkAt(p.changeRow(h)) != h {
		a.message(errChangeMoved.Error())
		return
	}
	d, old := p.draft, p.old.root
	start, end := d.root.start(h.line), d.root.start(h.line+h.added)
	text := old.read(old.start(h.old), old.start(h.old+h.removed))
	if !p.split {
		p.toggleSplit()
	}
	p.right = true
	a.focus = "code"
	d.apply([]change{{start, end, string(text)}}, false)
	d.set(point(start))
	a.editDone()
}

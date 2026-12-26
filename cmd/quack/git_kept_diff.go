package main

import (
	"path/filepath"
	"slices"
	"strings"
)

// A comparison from a commit that stays open in a tab of its own. It holds
// both snapshots, so it needs neither the commit nor the file on disk. After
// a restart there is no preview until the tab is selected.
type keptDiff struct {
	*revisionPreview
	path, label string
	commit      string        // empty when the two sides can still move
	details     commitDetails // to open the commit beside it again
	ref         commitRef
	row         position        // where to start once it loads
	merge       bool            // instead of a comparison, a conflict by its path in the repository
	asked       bool            // the conflict is loading, or failed to
	page        *commitOverview // instead of a file, every change of the commit
}

// Whether the tab holds a commit's overview, not one of its files.
func (d *keptDiff) whole() bool { return d != nil && !d.merge && d.path == "" }

func (t *tab) path() string {
	if t.diff != nil {
		return t.diff.path
	}
	return t.Name
}

func (t *tab) title() string {
	if t.diff.whole() {
		return overviewTitle(t.diff.label)
	}
	if t.merges() {
		return filepath.Base(t.diff.path)
	}
	if t.diff != nil {
		return filepath.Base(t.diff.path) + " (" + t.diff.label + ")"
	}
	if t.Untitled {
		return t.label() // a slash in the text is not a folder
	}
	return filepath.Base(t.Name)
}

// Whether the comparison on screen belongs to the current tab.
func (a *app) showingKept() bool {
	t := a.current()
	if t == nil || t.diff == nil {
		return false
	}
	if t.diff.merge {
		return a.revision == nil && a.inspection() == nil && a.review == nil && (a.syncUI.editor == nil || a.syncUI.editor.tabbed())
	}
	if t.diff.revisionPreview == nil {
		v := a.inspection()
		return a.revision == nil && (v == nil && a.review == nil || v != nil && (v.restoring == t || t.diff.whole() && v.selected < 0 && v.ref.same(t.diff.ref)))
	}
	return a.revision == t.diff.revisionPreview
}

func (v *commitInspector) diffLabel() (label, commit string) {
	if v.comparison != nil || v.id == "" || v.ref.From != "" {
		return v.left + " → " + v.right, ""
	}
	label = v.id[:min(7, len(v.id))]
	if v.parent > 0 {
		label += "^" + string(rune('1'+v.parent))
	}
	return label, v.id
}

func (a *app) keptTab(v *commitInspector, path string) int {
	label, commit := v.diffLabel()
	return slices.IndexFunc(a.Tabs, func(t *tab) bool {
		return t.diff != nil && t.diff.path == path && t.diff.label == label && t.diff.commit == commit
	})
}

// Turn the file open from a commit into a tab. One that is still loading
// becomes a tab as soon as it arrives.
func (a *app) keepDiff() {
	v := a.inspection()
	if a.showingKept() {
		a.keepPreview()
		return
	}
	if v == nil {
		return
	}
	if v.selected < 0 {
		a.keepOverview(v)
		return
	}
	if a.revision == nil {
		v.keep = v.preview != nil
		return
	}
	defer a.remember(a.location())
	v.keep = false
	path := v.paths[v.selected]
	label, commit := v.diffLabel()
	d := &keptDiff{revisionPreview: a.revision, path: strings.Clone(path), label: label, commit: commit, details: v.commitDetails, ref: v.ref}
	i := a.keptTab(v, path)
	if i >= 0 {
		a.Tabs[i].diff, a.Tabs[i].Preview = d, false
	} else {
		i = len(a.Tabs)
		a.Tabs = append(a.Tabs, &tab{Name: d.path + " (" + label + ")", Untitled: true, diff: d})
	}
	a.selectKept(i)
	a.checkpointSoon()
}

// Select a kept tab without leaving the commit it came from.
func (a *app) selectKept(i int) {
	if old := a.current(); old != nil && old != a.Tabs[i] {
		a.nav.previous = old.Name
	}
	a.selectTab(i)
	// It takes over from the temporary tab in a single frame.
	a.guest, a.tabRow.guest = box{}, closingGuest{}
	a.tabRow.swapPreview, a.tabRow.follow = true, true
	a.paint = true
}

// Show the current tab's comparison again once nothing else covers it.
func (a *app) restoreKept() {
	t := a.current()
	if t == nil || t.diff == nil || t.diff.revisionPreview == nil || a.revision != nil || a.review != nil || a.inspection() != nil {
		return
	}
	a.showKept(t)
}

func (v *commitInspector) shows(d *keptDiff) bool {
	return v.loading == nil && v.ref.same(d.ref)
}

// Focusing a kept tab opens its commit in the sidebar with the file selected.
// Once the tab has loaded, it holds everything that needs.
func (a *app) openKept(t *tab) {
	d := t.diff
	if d.merge {
		d.asked, a.focus = false, "code"
		a.bindEditor()
		a.restoreMerge()
		a.paint = true
		return
	}
	if d.whole() {
		a.openKeptOverview(t)
		return
	}
	v := a.inspection()
	if d.revisionPreview == nil {
		if v != nil {
			a.restoreFile(v, t, slices.Index(v.paths, d.path))
		} else {
			a.sidebarHistory()
			a.beginInspection(d.path, 0, d.ref)
			a.inspection().restoring = t
		}
		a.focus = "code"
		return
	}
	if v == nil {
		full := a.sidebarHistory()
		v = &commitInspector{commitDetails: d.details, ref: d.ref, cancel: func() {}}
		a.history.inspect = v
		if full {
			a.graphMoved = true
			a.keepSelected(a.history)
		}
	} else if v.cancelFile != nil {
		v.cancelFile()
	}
	v.restoring, v.scroll, v.idle = nil, 0, false
	v.selected, v.preview, v.cancelFile, v.keep, v.line, v.note = slices.Index(v.paths, d.path), nil, nil, false, 0, ""
	a.showKept(t)
	a.revealRow(a.sidebarList(), v.fileRow(v.selected), 0)
}

// Make room for a commit in the sidebar. With the commit list already there,
// the commit opens over it and Back returns to it.
func (a *app) sidebarHistory() (full bool) {
	changes := a.gitView != nil
	a.closeGitView()
	if a.history != nil {
		return true
	}
	a.history = &gitHistory{head: a.git.head, branch: a.git.branch, fromBlame: true, fromPanel: !changes, returnChanges: changes}
	return false
}

// Load the comparison of a tab from an earlier session.
func (a *app) restoreFile(v *commitInspector, t *tab, i int) {
	if i < 0 {
		if v.cancelFile != nil {
			v.cancelFile()
		}
		v.selected, v.preview, v.cancelFile, v.keep, v.restoring = -1, nil, nil, false, t
		v.note = "File not in this commit"
		return
	}
	if v.cancelFile != nil {
		v.cancelFile()
	}
	v.keep, v.idle, v.line = false, false, 0
	a.loadKept(v, t, i)
}

func (a *app) loadKept(v *commitInspector, t *tab, i int) {
	a.loadFile(v, i)
	v.restoring, v.scroll = t, t.diff.row
}

func (a *app) showKept(t *tab) {
	p := t.diff.revisionPreview
	if p.split == a.prefs.GitGutter {
		p.toggleSplit()
	}
	a.revision = p
	a.bindEditor()
	a.paint = true
}

// Close the comparison on screen, along with the tab that keeps it, and
// return to the tab used before. Closing the overview leaves the commit.
func (a *app) closePreview() {
	if a.page() != nil {
		a.closePage()
	} else if a.syncUI.editor != nil && !a.mergeTabOpen() {
		a.leaveMerge()
	} else if a.showingKept() {
		a.removeTab(a.Active, false)
	} else if v := a.inspection(); v != nil && v.selected >= 0 {
		a.closeInspectedFile(v) // back to the overview
	} else {
		a.exitHistory()
	}
}

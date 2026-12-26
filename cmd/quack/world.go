package main

import (
	"path/filepath"
	"slices"
)

// Everything on screen besides the tabs and their text. Closing a project
// saves its world and opening it again brings back the same screens. Menus,
// confirmations and the settings page belong to the moment and are left out.
//
// When adding a screen, extend captureWorld and one of the restore steps.
// Names are bytes because JSON cannot hold every file name.
type world struct {
	Focus     string
	Tree      []byte              `json:",omitempty"` // selected in the file tree
	TreeTop   position            `json:",omitempty"` // of the full tree behind a folder search
	TabOffset position            `json:",omitempty"`
	Search    *savedSearch        `json:",omitempty"`
	Find      *savedFind          `json:",omitempty"`
	Finds     []string            `json:",omitempty"`
	LastFind  string              `json:",omitempty"`
	Compare   *savedCompare       `json:",omitempty"`
	Message   string              `json:",omitempty"` // for the next commit
	Amend     *amendState         `json:",omitempty"`
	Changes   *savedChanges       `json:",omitempty"`
	History   *savedHistory       `json:",omitempty"`
	Graph     *savedHistory       `json:",omitempty"` // in the panel
	Commit    *savedDiff          `json:",omitempty"`
	View      *savedExtensionView `json:",omitempty"` // of an extension
	// Back closed the commit beside a kept comparison.
	Alone                 bool         `json:",omitempty"`
	Previous              []byte       `json:",omitempty"`
	Back, Forward, Closed []savedPlace `json:",omitempty"`
	LastEdit              *savedPlace  `json:",omitempty"`
}

type savedSearch struct {
	Text     string
	Quick    bool `json:",omitempty"`
	Options  matchOptions
	Folder   []byte   `json:",omitempty"`
	Row      position `json:",omitempty"`
	Selected int
	Path     []byte `json:",omitempty"` // of the selected result
	Pos      int    `json:",omitempty"`
}

type savedFind struct {
	Kind, Text, Replacement string
}

type savedCompare struct {
	Kind string
	Name []byte `json:",omitempty"`
}

type savedEntry struct {
	Name   []byte
	Dir    bool `json:",omitempty"`
	Depth  int  `json:",omitempty"`
	Staged bool `json:",omitempty"`
}

type savedChanges struct {
	Row, StagedRow       position     `json:",omitempty"`
	Selected             *savedEntry  `json:",omitempty"`
	Collapsed            []savedEntry `json:",omitempty"`
	Review               *savedEntry  `json:",omitempty"`
	ReviewRow, ReviewCol position     `json:",omitempty"`
}

type savedHistory struct {
	File          []byte   `json:",omitempty"`
	Query         string   `json:",omitempty"`
	Selected      string   `json:",omitempty"`
	Row, Col      position `json:",omitempty"`
	ReturnChanges bool     `json:",omitempty"`
	Preview       bool     `json:",omitempty"` // the selected revision of File is open
	PreviewRow    position `json:",omitempty"`
}

type savedPlace struct {
	Name     []byte
	Caret    cursor
	Row, Col position `json:",omitempty"`
}

// A world still coming back. Git's screens wait for the first status, and
// positions wait for the rows they refer to.
type worldReturn struct {
	*world
	git, searched, reviewed, previewed, found bool
}

var compareKinds = map[commandID]string{compareSave: "save", compareTab: "tab", compareFile: "file"}

func saveEntry(e entry) *savedEntry {
	return &savedEntry{Name: []byte(e.name), Dir: e.dir, Depth: e.depth, Staged: e.staged}
}

func (e *savedEntry) entry() entry {
	if e == nil {
		return entry{}
	}
	return entry{name: string(e.Name), dir: e.Dir, depth: e.Depth, staged: e.Staged}
}

func savePlaces(list locations) (saved []savedPlace) {
	for _, p := range list {
		saved = append(saved, savedPlace{[]byte(p.name), p.caret, p.row, p.col})
	}
	return saved
}

func (p savedPlace) location() location {
	return location{name: string(p.Name), caret: p.Caret, row: p.Row, col: p.Col}
}

func (h *gitHistory) save() *savedHistory {
	s := &savedHistory{File: []byte(h.file), Row: h.row, Col: h.col, ReturnChanges: h.returnChanges}
	if h.query != nil {
		s.Query = h.query.text
	}
	if h.selected >= 0 && h.selected < len(h.rows) {
		s.Selected = h.rows[h.selected].id
	}
	return s
}

// Like set, but without selecting the text, so typing adds to it.
func (i *input) restore(s string) {
	i.set(s)
	i.anchor = i.at
}

func (a *app) captureWorld() *world {
	if r := a.returning; r != nil {
		return r.world // closed before it was all back
	}
	w := &world{Focus: a.focus, TabOffset: a.tabRow.offset, Finds: a.finder.history, LastFind: a.lastFind, Message: a.commit.text, Commit: a.openCommit(),
		Previous: []byte(a.nav.previous), Back: savePlaces(a.nav.back), Forward: savePlaces(a.nav.forward), Closed: savePlaces(a.nav.closed)}
	if a.amend.Head != "" {
		amend := a.amend
		w.Amend = &amend
	}
	if p := a.nav.lastEdit; p.name != "" {
		w.LastEdit = &savePlaces(locations{p})[0]
	}
	v := a.gitView
	entries, selected := a.entries, a.treeSelect
	if v != nil {
		entries, selected = v.normal, v.selected
	}
	if selected >= 0 && selected < len(entries) {
		w.Tree = []byte(entries[selected].name)
	}
	if t := a.folderTree; t != nil {
		w.TreeTop = t.row
	}
	if a.searchOpen() && !a.quickCompare {
		s := &savedSearch{Text: a.search.text, Quick: a.quick, Options: a.options, Folder: []byte(a.options.Folder), Row: a.resultRow, Selected: a.resultSelect}
		s.Options.Folder = ""
		if i := a.resultSelect; i >= 0 && i < len(a.results) {
			s.Path, s.Pos = []byte(a.results[i].path), a.results[i].pos
		}
		w.Search = s
	}
	if a.findOpen() {
		w.Find = &savedFind{a.findMode(), a.field.text, a.replacement.text}
	}
	if c := a.comparison; c != nil {
		w.Compare = &savedCompare{compareKinds[c.kind], []byte(c.name)}
	}
	if v != nil {
		c := &savedChanges{Row: v.row, StagedRow: v.stagedRow}
		if i := a.treeSelect; i >= 0 && i < len(a.entries) {
			c.Selected = saveEntry(a.entries[i])
		}
		for e, folded := range v.collapsed {
			if folded {
				c.Collapsed = append(c.Collapsed, *saveEntry(e))
			}
		}
		if r := a.review; r != nil {
			c.Review, c.ReviewRow, c.ReviewCol = saveEntry(r.item), r.row, r.col
			if a.revision != nil {
				c.ReviewRow = a.revision.draftPosition()
			}
		}
		w.Changes = c
	}
	if h := a.history; h != nil {
		if h.fromBlame {
			if w.Commit != nil {
				w.Commit.ReturnChanges = h.returnChanges
			}
		} else {
			w.History = h.save()
			if p := a.revision; h.file != "" && p != nil && p.commit.id != "" {
				w.History.Preview, w.History.Selected, w.History.PreviewRow = true, p.commit.id, p.draftPosition()
			}
		}
	}
	if v := a.extensions.view; v != nil {
		w.View = v.save()
	}
	if a.graph != nil {
		w.Graph = a.graph.save()
	}
	if t := a.current(); t != nil && t.diff != nil {
		w.Alone = a.inspection() == nil
	}
	return w
}

// What the world remembers without showing it.
func (a *app) recallWorld(w *world) {
	places := func(saved []savedPlace) (list locations) {
		for _, p := range saved[max(0, len(saved)-64):] {
			list = append(list, p.location())
		}
		return list
	}
	a.nav = navigation{previous: string(w.Previous), back: places(w.Back), forward: places(w.Forward), closed: places(w.Closed)}
	if w.LastEdit != nil {
		a.nav.lastEdit = w.LastEdit.location()
	}
	a.finder.history, a.lastFind = w.Finds, w.LastFind
	a.commit.input.restore(w.Message)
	if w.Amend != nil {
		a.amend = *w.Amend
	}
}

func (a *app) restoreWorld(w *world) {
	a.returning = &worldReturn{world: w}
	a.tabRow.offset, a.tabRow.follow = w.TabOffset, false
	if i := slices.IndexFunc(a.entries, func(e entry) bool { return e.name == string(w.Tree) }); i >= 0 {
		a.treeSelect = i
	}
	a.reopenCommit(w.Commit)
	a.restoreExtensionView(w.View)
	if s := w.Search; s != nil {
		a.search.restore(s.Text)
		a.quick = s.Quick
		a.options = s.Options
		if folder := string(s.Folder); folder != "" && filepath.IsLocal(folder) {
			row := a.TreeRow
			a.setSearchFolder(folder)
			a.TreeRow = row
			if a.folderTree != nil {
				a.folderTree.row = w.TreeTop
			}
		}
		a.scheduleSearch()
	}
	a.restoreFocus(w.Focus)
}

func (a *app) restoreFocus(focus string) {
	old := a.focus
	a.focus = focus
	ok := false
	switch focus {
	case "code", "tree", "search":
		ok = true
	case "graph":
		ok = a.graphPanelOpen()
	case extensionFocus:
		ok = a.viewShown()
	case "historyQuery":
		ok = a.historyField() != nil
	case "commit":
		ok = a.gitView != nil
	case "review":
		ok = a.review != nil
	case "dialog", "replacement":
		ok = a.findFocused()
	}
	if !ok {
		a.focus = old
	}
}

func (a *app) pollWorld() {
	r := a.returning
	if r == nil {
		return
	}
	if r.Alone && a.inspection() != nil {
		if a.inspection().busy() {
			return
		}
		a.closeHistory() // not like Back, which closes the commit's temporary tabs
		a.restoreKept()
	}
	if !r.git {
		if a.remote == nil && (a.git.requested || a.git.result != nil) {
			return
		}
		r.git = true
		if a.git.branch != "" {
			a.restoreGitWorld(r.world)
		}
		a.restoreFocus(r.Focus)
	}
	if !r.searched && !a.searchBusy() {
		r.searched = true
		a.restoreResult(r.Search)
	}
	if !r.reviewed && (a.review == nil || a.review.loading == nil) {
		r.reviewed = true
		if v := a.review; v != nil && r.Changes != nil {
			v.row, v.col = r.Changes.ReviewRow, r.Changes.ReviewCol
			if p := a.revision; p != nil && p.old != nil {
				p.showDraft(r.Changes.ReviewRow)
			}
		}
	}
	if h := a.history; !r.previewed && (h == nil || h.file == "" || !h.loading) {
		r.previewed = true
		if h != nil && h.file != "" && r.History != nil {
			h.selected = slices.IndexFunc(h.rows, func(c historyCommit) bool { return c.id == r.History.Selected })
			if h.selected >= 0 && r.History.Preview {
				a.previewRevision(h.rows[h.selected], false)
				if a.revision != nil {
					a.revision.row = r.History.PreviewRow
				}
			}
		}
	}
	if !r.reviewed || !r.previewed {
		return
	}
	if d := a.doc(); !r.found && !a.inspection().busy() && (a.revision == nil || a.revision.old != nil) && (d == nil || d.src.ready == nil) {
		r.found = true
		if d != nil {
			a.restoreFind(r.world)
		}
		a.restoreFocus(r.Focus)
	}
	if r.found && r.searched {
		a.returning = nil
	}
	a.paint = true
}

func (a *app) restoreGitWorld(w *world) {
	if c := w.Changes; c != nil && a.gitView == nil && a.history == nil && a.options.Folder == "" {
		v := &gitView{normal: a.entries, selected: a.treeSelect, row: c.Row, stagedRow: c.StagedRow, collapsed: make(map[entry]bool)}
		for i := range c.Collapsed {
			v.collapsed[c.Collapsed[i].entry()] = true
		}
		a.gitView = v
		a.listGit(c.Selected.entry())
		if c.Review != nil {
			a.openReview(c.Review.entry())
		}
	}
	if s := w.History; s != nil {
		h := a.startHistory(string(s.File))
		h.returnChanges = s.ReturnChanges
		if old := a.history; old != nil {
			h.inspect = old.inspect // already open above the list
		}
		a.history = h
		if s.Query != "" && h.file == "" {
			h.query.restore(s.Query)
			a.updateHistoryQuery()
			if h.pending != nil {
				h = h.pending
			}
		}
		h.keep, h.restore, h.col = s.Selected, s.Row, s.Col
	}
	if s := w.Graph; s != nil && a.graphPanelOpen() && a.panelHistory() == nil {
		a.graph = a.startHistory("")
		a.graph.keep, a.graph.restore, a.graph.col = s.Selected, s.Row, s.Col
	}
}

func (a *app) restoreResult(s *savedSearch) {
	if s == nil || len(a.results) == 0 {
		return
	}
	i := slices.IndexFunc(a.results, func(r result) bool {
		return !r.group && r.path == string(s.Path) && r.pos == s.Pos
	})
	if i < 0 {
		i = clamp(s.Selected, 0, len(a.results)-1) // the file has changed
		if a.results[i].group && i+1 < len(a.results) {
			i++
		}
	}
	a.resultSelect, a.resultRow = i, s.Row
}

func (a *app) restoreFind(w *world) {
	if c := w.Compare; c != nil && a.revision == nil {
		for kind, name := range compareKinds {
			if name == c.Kind {
				a.startCompare(compareSpec{kind, string(c.Name)})
			}
		}
	}
	if f := w.Find; f != nil && (f.Kind == "find" || f.Kind == "replace") && a.dialog == "" {
		a.prompt(f.Kind)
		if a.findOpen() {
			a.field.restore(f.Text)
			a.replacement.restore(f.Replacement)
		}
	}
}

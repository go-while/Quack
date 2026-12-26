package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	bar     = 42
	scrollW = 12
)

type entry struct {
	name   string
	dir    bool
	depth  int
	staged bool // repository-relative row in the Staged section
}

type app struct {
	handlers       *editorHandlers
	wrapWork       *wrapRequest
	syncUI         syncState
	comparison     *comparison
	lastComparison compareSpec
	quickCompare   bool
	macros         macroState
	usage          commandUsage
	options        matchOptions
	highlight      [2]matcher // the latest query and the one before it
	block          boxSelection
	resultList
	*session
	*painter
	prefs                      preferences
	unsaved                    *preferences // from before a save that failed
	keys                       keyboard
	shortcuts                  *keymap // nil until first needed
	welcome                    *welcomeScreen
	settings                   *settingsPage
	clearingCaches             <-chan error
	saving                     *saveBatch
	copying                    *copyJob
	moving                     *moveJob
	trash                      *trashRequest
	download                   *downloadRequest
	refreshing                 *remoteRefresh
	waiting                    bool    // for a remote answer, with a notice
	queued                     []event // input that arrived during such a wait
	released                   event   // pointer to replay after the release is drawn
	openResult                 chan error
	entries                    []entry
	treeSelect                 int
	folderTree                 *folderTree
	treeMenu                   *treeMenu
	naming                     *treeNaming
	search, field, replacement input
	focus, dialog              string
	quick                      bool
	quickClick                 string
	quickCommit                string // the commit the last click opened from the log
	previousResults            resultList
	searchBar                  searchScrollbar
	spinnerFrame               int
	nextSpin                   time.Time
	loading                    loadingSpinner
	output                     chan result
	cancel                     context.CancelFunc
	startSearch                time.Time
	tabs                       []tabArea
	strip                      barLayout
	pressed                    barButton
	link                       editorLink
	rootCopied                 time.Time // until when the start screen confirms it
	tip                        int       // on the start screen
	tipsLeft                   []int     // unseen tips in this shuffle
	tipCache                   tipCache
	tipMotion                  *tipTransition
	symbolHeld                 bool
	linkedSymbol               cursor
	saveHover                  barButton
	commitHint                 *commitHint
	buttonHint                 string
	buttonHintAt               time.Time
	dialogPressed, closeFocus  dialogPart
	findBottom                 bool
	tabRow                     tabStrip
	overviewTab                box // tab for every change of the open commit
	guest                      box // tab for a file shown from a commit or the index
	status                     statusBar
	git                        gitTracker
	blame                      blameTracker
	avatars                    avatarStore
	extensions                 extensionStore
	gitView                    *gitView
	history                    *gitHistory // owns the sidebar, or the part above the panel
	graph                      *gitHistory // in the panel below the file tree
	rebase                     *rebaseList
	amend                      amendState
	graphMoved                 bool // into the panel since the last single click
	revision                   *revisionPreview
	checkout                   *checkoutRequest
	review                     *gitReview
	commit                     commitField
	gitJob                     chan gitResult
	checkoutLabelAt            time.Time
	nextGitProgress            time.Time
	hold                       editorHold
	gitCancel                  context.CancelFunc
	gitCancelAt                time.Time
	pendingStage               *stageRequest
	changes                    diffTracker
	minimap                    minimap
	mx, my                     int
	myOffsetPx                 int
	drag                       string
	dragUnit                   selectionUnit
	dragStart                  cursor
	selectionFrame             time.Time
	arrow                      arrowMotion
	wheel, horizontal          wheelMotion
	sideMotion, fieldMotion    wheelMotion
	gesture                    scrollGesture
	cadence                    wheelCadence
	grab, dragButton           int
	logoX, logoY               int
	notice                     string
	noticeIcon                 symbol
	until, checkpoint          time.Time
	paint, quit, focused       bool
	closeProject, newWindow    bool
	returning                  *worldReturn
	restart                    string // executable to start after quitting
	trace                      bool
	suppressText               bool
	hexHigh                    byte // first hex digit, waiting for its pair
	opened                     time.Time
	target                     *pendingJump
	lastFind                   string
	lastHex                    bool
	finder                     findState
	kept                       *keptFind
	projectReplace             projectReplace
	saveAs                     saveAsRequest
	scanning                   *fileScan
	goTypes                    goTypeIndex
	lsp                        *lspClient
	nav                        navigation
	picker                     *commandPalette
}

func (a *app) rebuild() {
	var row entry
	if a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
		row = a.entries[a.treeSelect]
	}
	if v := a.gitView; v != nil {
		v.stale = true
		a.listGit(row)
		return
	}
	selected := row.name
	if r := a.remote; r != nil {
		list := r.initial
		r.initial = nil
		if list == nil {
			var err error
			list, err = r.list(a.Expanded)
			if err != nil {
				a.notify(iconWarning, err.Error())
				return
			}
		}
		if a.saving != nil {
			list = slices.DeleteFunc(list, uploading)
		}
		a.entries = list
		for i, item := range list {
			if item.name == selected {
				a.treeSelect = i
				break
			}
		}
	} else {
		a.listLocal(selected)
	}
	a.treeSelect = min(a.treeSelect, len(a.entries)-1)
	if a.options.Folder != "" {
		a.filterTree(selected)
	}
	if a.naming != nil {
		a.locateNaming()
	}
	a.paint = true
}

func (a *app) collapseTree() {
	if folder := a.options.Folder; folder != "" {
		for name := range a.Expanded {
			if name != folder && withinEntry(name, folder) {
				delete(a.Expanded, name)
			}
		}
		a.TreeRow, a.sideMotion = 0, wheelMotion{}
		a.rebuild()
		return
	}
	clear(a.Expanded)
	// Both local and SSH listings already contain every root entry in order.
	// Keep the selected row's top-level ancestor without another directory read.
	top := a.entries[:0]
	selected := -1
	for i, e := range a.entries {
		if e.depth == 0 {
			top = append(top, e)
			if i <= a.treeSelect {
				selected = len(top) - 1
			}
		}
	}
	clear(a.entries[len(top):])
	a.entries, a.treeSelect = top, selected
	a.TreeRow, a.sideMotion = 0, wheelMotion{}
	a.paint = true
}

func (a *app) listLocal(selected string) {
	clear(a.entries)
	a.entries = a.entries[:0]
	var list func(string, int)
	list = func(parent string, depth int) {
		items, e := os.ReadDir(filepath.Join(a.root, parent))
		if e != nil {
			a.notify(iconWarning, e.Error())
			return
		}
		// ReadDir already sorts by name. Preserve that order in both groups.
		a.entries = slices.Grow(a.entries, len(items))
		for _, dirs := range []bool{true, false} {
			for _, item := range items {
				if item.IsDir() != dirs || item.Name() == ".git" {
					continue
				}
				name := item.Name()
				if parent != "" {
					name = parent + string(filepath.Separator) + name
				}
				if a.moving != nil && strings.HasPrefix(item.Name(), ".quack-move-") {
					continue
				}
				if a.copying != nil && name == a.copying.stage {
					continue
				}
				if name == selected {
					a.treeSelect = len(a.entries)
				}
				a.entries = append(a.entries, entry{name: name, dir: dirs, depth: depth})
				if dirs && a.Expanded[name] {
					list(name, depth+1)
				}
			}
		}
	}
	list("", 0)
}

func (a *app) message(s string) { a.notify(iconInfo, s) }
func (a *app) notify(id symbol, s string) {
	a.noticeIcon, a.notice = id, s
	a.until = time.Now().Add(4 * time.Second)
	a.paint = true
}
func (a *app) activeName() string {
	if t := a.current(); t != nil {
		return t.Name
	}
	return ""
}
func (a *app) open(name string) {
	defer a.remember(a.location())
	a.openMode(name, true)
}

// Keep a batch of new tabs together, immediately after the current tab.
func (a *app) insertTabs(tabs ...*tab) int {
	at := min(a.Active+1, len(a.Tabs))
	a.Tabs = slices.Insert(a.Tabs, at, tabs...)
	return at
}

func (a *app) openMode(name string, preview bool) {
	if a.moving != nil && (withinEntry(name, a.moving.next) || withinEntry(name, a.moving.old)) {
		a.message(waitForRename)
		return
	}
	if !filepath.IsLocal(name) {
		a.message("File must be inside the project")
		return
	}
	slot := len(a.Tabs)
	for i, t := range a.Tabs {
		if t.Name == name && !a.yieldName(t) {
			a.activate(i)
			return
		}
		if preview && t.Preview && t.diff == nil && !t.Pinned && !t.dirty() && !a.busy(t) {
			slot = i
		}
	}
	// Tabs and navigation outlive the Git status output a path may slice.
	t := &tab{Name: strings.Clone(name), Preview: preview}
	a.opened = time.Now()
	if e := a.loadTab(t); e != nil {
		if t.large > 0 {
			a.askDownload(t.Name, t.large)
		} else if t.missing {
			a.notify(iconWarning, name+" · "+missingFileTitle)
		} else {
			a.notify(iconWarning, e.Error())
		}
		a.opened = time.Time{}
		return
	}
	// Load first so an unreadable file never displaces a working preview.
	if slot < len(a.Tabs) {
		a.Tabs[slot].stopDownload()
		if d := a.Tabs[slot].doc; d != nil {
			d.close()
		}
		a.tabRow.swapPreview = true
		// Reuse the active preview in place. An inactive preview may
		// be anywhere in the strip, including before the current tab.
		if slot == a.Active {
			a.Tabs[slot] = t
			a.showTab(slot)
			return
		}
		if slot < a.Active {
			a.Active--
		}
		a.Tabs = slices.Delete(a.Tabs, slot, slot+1)
	}
	a.showTab(a.insertTabs(t))
}
func (a *app) keepPreview() {
	if t := a.current(); t != nil && t.Preview {
		t.Preview = false
		a.paint = true
	}
}
func (a *app) activate(i int) {
	// A file can disappear without the window losing focus. Only check
	// the selected tab. Freshly opened files go straight to showTab.
	if i >= 0 && i < len(a.Tabs) && a.Tabs[i].doc != nil {
		a.checkTab(a.Tabs[i], false, a.stat)
	}
	a.showTab(i)
}

func (a *app) showTab(i int) {
	a.closePage()
	a.leaveMerge()
	var kept *keptDiff
	stashed := "" // the last tab on screen, if it came from a commit
	if i >= 0 && i < len(a.Tabs) {
		kept = a.Tabs[i].diff
		stashed = a.stashCommit()
	}
	if v := a.inspection(); v != nil && (kept == nil || !v.shows(kept)) {
		if a.history.fromBlame {
			a.closeHistory()
		} else {
			a.endInspection()
		}
	}
	a.closeRevision()
	a.closeReview()
	a.endComparison()
	a.lastComparison = compareSpec{}
	a.keys.resetFocus()
	a.stopMacro()
	a.macros.replay = nil
	a.cancelScan()
	if a.naming != nil {
		a.endNaming(true)
	}
	if a.notice == missingFileTitle {
		a.notice = ""
	}
	a.target = nil
	a.hexHigh = 0
	a.closeHunk()
	a.endTabDrag(false)
	a.tabRow.landing = nil
	a.status = statusBar{}
	a.stopScroll()
	a.drag = ""
	if i < 0 || i >= len(a.Tabs) {
		// Ctrl+W can close the last tab without moving the pointer.
		if a.painter != nil && a.win != nil && a.win.cursor == cursorText {
			a.startCursor()
		}
		return
	}
	if old := a.current(); old != nil && old != a.Tabs[i] {
		a.nav.previous = old.Name
		if old.doc != nil {
			old.doc.lastType = time.Time{}
			old.doc.snippet = nil
		}
	}
	if stashed != "" && stashed != a.Tabs[i].Name {
		a.nav.previous = stashed
	}
	a.selectTab(i)
	a.hold.wait(gitProgressDeadline())
	a.tabRow.follow = true
	if r := &a.tabRow; i < len(r.titles) && r.titles[i].owner == a.Tabs[i] && r.revealOffset(i) != r.offset.pixels(1) {
		r.last = time.Now()
	}
	if a.trash == nil {
		if a.gitJob == nil {
			a.checkout = nil // its question closes unanswered
		}
		a.dialog = ""
		a.focus = "code"
	}
	if a.quick {
		a.clearSearch()
	}
	t := a.Tabs[i]
	if t.diff != nil {
		a.openKept(t)
		return
	}
	err := a.loadTab(t)
	a.bindEditor()
	a.indexGoTypes(false)
	if t.missing {
		a.message(missingFileTitle)
	} else if t.large > 0 {
		a.wantDownload(t, t.doc == nil)
	} else if err != nil && t.download == nil {
		a.notify(iconWarning, err.Error())
	} else if t.doc != nil && len(t.doc.conflict) > 0 {
		a.notify(iconWarning, "Unresolved edits · Ctrl+Shift+R to review")
	}
	a.paint = true
}

// Remember the order tabs were used in, also across restarts.
func (a *app) selectTab(i int) {
	a.Active = i
	last := 0
	for _, t := range a.Tabs {
		last = max(last, t.Used)
	}
	a.Tabs[i].Used = last + 1
}

// The tab used last, other than skip. Tabs that were never selected fall back
// to the closest one to at, first to the right.
func (a *app) lastUsed(skip *tab, at int) int {
	best := -1
	distance := func(i int) int {
		if i >= at {
			return 2 * (i - at)
		}
		return 2*(at-i) - 1
	}
	for i, t := range a.Tabs {
		if t == skip {
			continue
		}
		if best < 0 || t.Used > a.Tabs[best].Used || t.Used == a.Tabs[best].Used && distance(i) < distance(best) {
			best = i
		}
	}
	return best
}

func (a *app) removeTab(i int, discard bool) {
	if i < 0 || i >= len(a.Tabs) {
		return
	}
	if a.busy(a.Tabs[i]) {
		a.message("Wait for this file to finish saving")
		return
	}
	if !discard && a.Tabs[i].dirty() {
		a.activate(i)
		a.dialog = "close"
		a.closeFocus = closeSave
		a.focus = "dialog"
		return
	}
	if i == a.Active && a.mergeTabOpen() && !a.leaveMerge() {
		return
	}
	if t := a.Tabs[i]; t.Untitled {
		a.forgetUntitled(t)
	} else {
		a.nav.closed.push(t.location())
	}
	a.Tabs[i].stopDownload()
	if d := a.Tabs[i].doc; d != nil {
		d.close()
	}
	follow := a.tabRow.follow || i == a.Active
	active, closed := i == a.Active, a.Tabs[i]
	shown := active && a.showingKept()
	if closed.diff.whole() {
		closed.diff.page.release(shown || a.inspection() == nil || a.inspection().overview != closed.diff.page)
	}
	copy(a.Tabs[i:], a.Tabs[i+1:])
	a.Tabs[len(a.Tabs)-1] = nil
	a.Tabs = a.Tabs[:len(a.Tabs)-1]
	if a.Active > i {
		a.Active--
	} else if a.Active == i {
		// Go back to the tab used before this one.
		a.Active = a.lastUsed(nil, i)
		if t := a.current(); t != nil {
			a.nav.previous = ""
			if n := a.lastUsed(t, i); n >= 0 {
				a.nav.previous = a.Tabs[n].Name
			}
		}
	}
	a.Active = max(0, a.Active)
	a.dialog = ""
	if v := a.inspection(); v != nil && closed.diff.whole() && v.ref.same(closed.diff.ref) {
		a.leaveInspection() // like Back
		if len(a.Tabs) > 0 && active {
			a.focus = "code"
			a.activate(a.Active)
		}
	} else if v != nil && (!shown || len(a.Tabs) == 0 || closed.Preview) {
		// The open commit stays when its own file is still on screen, or
		// when there is no tab to select.
		if shown {
			a.closeInspectedFile(v)
		}
		if t := a.current(); t != nil && t.diff == nil {
			a.loadTab(t)
		}
		a.paint = true
	} else {
		if v != nil {
			a.closeRevision() // the closed tab showed it
			v.selected, v.path = -1, closed.diff.path
		}
		a.focus = "code"
		a.activate(a.Active)
	}
	a.tabRow.follow = follow
	a.scheduleSearch()
	a.store()
}
func (a *app) store() bool {
	if e := a.persist(); e != nil {
		a.notify(iconWarning, "Could not save session · "+e.Error())
		return false
	}
	a.checkpoint = time.Time{}
	return true
}

// Retry a missing session tab on refresh without loading inactive buffers.
func (a *app) checkDisk() {
	a.indexGoTypes(true)
	a.recheckProblems()
	a.git.requested = true
	if a.history != nil {
		a.history.refresh = true
	}
	if a.graph != nil {
		a.graph.refresh = true
	}
	stat := a.stat
	if a.remote != nil && len(a.Tabs) > 1 {
		var err error
		stat, err = a.remote.tabStats(a.Tabs)
		if err != nil {
			a.notify(iconWarning, err.Error())
			return
		}
	}
	a.checkTabs(stat, func(*tab) bool { return true }, false)
}

func (a *app) checkTabs(stat func(string) (os.FileInfo, error), include func(*tab) bool, live bool) {
	// A live refresh does not repeat what the user already knows.
	known := live && a.current() != nil && a.current().missing
	for _, t := range a.Tabs {
		if !include(t) {
			continue
		}
		if t.doc != nil {
			a.checkTab(t, true, stat)
		} else if t.problem != "" && !t.missing && t.large == 0 && t.download == nil && t == a.current() {
			a.loadTab(t)
		} else if t.missing && !a.busy(t) {
			if t == a.current() {
				a.loadTab(t)
			} else {
				_, err := stat(t.Name)
				t.setFileError(err)
			}
		}
	}
	if t := a.current(); t != nil && t.missing {
		if !known {
			a.message(missingFileTitle)
		}
	} else if a.notice == missingFileTitle || a.notice == errRemoteStopped.Error() && (a.remote == nil || !a.remote.stopped) {
		a.notice = ""
	}
	a.paint = true
}

func (a *app) checkTab(t *tab, refresh bool, stat func(string) (os.FileInfo, error)) {
	if t.Untitled || a.busy(t) || t.download != nil || a.moving != nil && withinEntry(t.Name, a.moving.old) {
		return
	}
	old := t.doc
	info, err := stat(t.Name)
	// Switching tabs checks availability. Leave ordinary external edits
	// to the existing focus/refresh flow unless a missing file returned.
	if !refresh && !t.missing && err == nil {
		return
	}
	t.setFileError(err)
	if err != nil || sameFile(old.disk, info) {
		return
	}
	a.reloadTab(t)
	if t == a.current() {
		a.wantDownload(t, false)
	}
}

// Replace an open document with its new version, keeping edits.
func (a *app) reloadTab(t *tab) {
	old := t.doc
	if t == a.current() && a.review == nil && a.inspection() == nil {
		a.closeRevision()
		a.closeHunk()
	}
	t.capture()
	// The window can repaint while a remote file loads. Keep showing the old
	// version until the new one is ready.
	next := *t
	t.fetched, next.doc = nil, nil
	if a.loadTab(&next) != nil {
		t.problem, t.missing, t.large = next.problem, next.missing, next.large
		return
	}
	*t = next
	old.close()
	if t == a.current() {
		a.target = nil
		a.hexHigh = 0
		if old.binary() != t.doc.binary() || a.findOpen() && a.finder.selection {
			a.showTab(a.Active)
		}
	}
	a.scheduleSearch()
	if len(t.doc.conflict) > 0 {
		a.notify(iconWarning, "Unresolved edits · Ctrl+Shift+R to review")
	}
}
func (a *app) editDone() {
	a.hold.wait(time.Time{}) // typing must show up at once
	if a.comparison != nil {
		a.endComparison()
		a.message("Draft changed · Refresh Comparison")
	}
	a.closeHunk()
	a.keepPreview()
	a.reveal()
	a.nav.lastEdit = a.location()
	if a.checkpoint.IsZero() {
		a.checkpoint = time.Now().Add(450 * time.Millisecond)
	}
	a.scheduleSearch()
}
func (a *app) visibleRows() int { return max(1, (a.editorBottom()-a.barHeight()-codePad)/a.lh) }
func (a *app) gutter() int      { return a.documentGutter(a.doc()) }
func (a *app) documentGutter(doc *document) int {
	// Stacked versions line up in one gutter.
	if p := a.revision; p != nil && p.old != nil && p.split && p.stacked && (doc == p.old || doc == p.draft) {
		return a.revisionGutter(p) + stackedSign + a.stackedNumbers(p)
	}
	return a.gutterWidth(doc)
}
func (a *app) gutterWidth(doc *document) int {
	if !a.prefs.LineNumbers {
		return 16 + a.blameWidth(doc)
	}
	return 26 + a.lineDigits(doc)*a.cw + a.blameWidth(doc)
}
func (a *app) lineDigits(doc *document) int {
	digits := 3
	if doc != nil {
		n := doc.root.lines()
		if h := a.changes.open; h != nil {
			n = max(n, h.old+h.removed)
		}
		for ; n >= 1000; n /= 10 {
			digits++
		}
	}
	return digits
}
func (a *app) codeX() int {
	edge := a.Width
	if p := a.revision; p != nil {
		edge, _ = a.revisionPane(p.right)
	}
	return edge + a.gutter()
}
func (a *app) codeRight() int {
	if p := a.revision; p != nil {
		_, right := a.revisionPane(p.right)
		return right
	}
	return a.editorRight()
}
func (a *app) editorRight() int { return a.w - max(scrollW, a.mapWidth()) }
func (a *app) columns() int     { return max(1, (a.codeRight()-a.codeX())/a.cw) }

func (a *app) revealJump(row int) {
	s := a.editorList()
	visual := a.viewRow(row)
	if a.handlers == &wrappedEditor {
		if r, ok := a.wrapPosition(a.wrapGrid(), a.doc().main().Head); ok {
			visual = r
		}
	}
	a.scrollTo(s, float64((visual-s.pageRows()/3)*s.stride))
	a.reveal()
}

func (a *app) scrollViewport(row, col position) {
	s := a.editorList()
	if a.handlers == &wrappedEditor {
		row += position(a.visualRow(int(row)) - int(row))
	}
	a.scrollTo(s, float64(row)*float64(s.stride))
	if !a.doc().binary() {
		a.scrollTo(a.editorColumns(), float64(col)*float64(a.cw))
	}
}

func (a *app) plainReveal() {
	a.target = nil
	a.stopWheel()
	d := a.doc()
	if d == nil {
		return
	}
	d.cursorView = cursorIndex{}
	s := a.plainEditorList()
	if d.binary() {
		a.revealRow(s, d.hexOffset()/d.hexCols, 1)
	} else {
		x, y := d.root.xy(d.main().Head, d.indent.size())
		x = d.root.lineDirections(y, d.indent.size()).edge(x)
		a.revealRow(s, a.plainViewRow(y), 1)
		a.revealRow(a.plainEditorColumns(), x, 2)
	}
	a.paint = true
}
func (a *app) searchMode() bool { return a.quick || a.search.text != "" }

// Empty Quick Open keeps its input and close button, but leaves the tree
// in place. Compare with File still lists candidates immediately.
func (a *app) wantsResults() bool { return a.quickCompare || a.search.text != "" }

func (a *app) stopSearch() {
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	if a.scanning != nil && a.scanning.sidebar {
		a.cancelScan()
	}
	a.output = nil
	a.startSearch = time.Time{}
	if a.sideMotion.pos == &a.resultRow || a.sideMotion.pos == &a.previousResults.resultRow {
		a.sideMotion = wheelMotion{}
	}
	a.resultList = resultList{resultSelect: -1}
	a.paint = true
}
func (a *app) clearSearch() {
	a.stopSearch()
	a.previousResults = resultList{}
	a.search = input{}
	a.setSearchFolder("")
	a.quick = false
	a.quickCompare = false
	a.projectReplace.open = false
	a.focus = "code"
}
func (a *app) scheduleSearch() {
	if !a.wantsResults() {
		a.previousResults = resultList{}
		a.stopSearch()
		return
	}
	// Keep the last visible rows across successive keystrokes, but take
	// them out of the live results used by Enter, F4 and mouse clicks.
	if a.resultList.hasView() {
		a.previousResults = a.resultList
	}
	if !a.searchBusy() || !a.searchBar.hold {
		a.searchBar = searchScrollbar{hold: true, rows: len(a.entries)}
		if prev := &a.previousResults; prev.hasView() {
			a.searchBar.rows = len(prev.results)
			a.searchBar.footer = prev.searchInfo != ""
		}
	}
	a.stopSearch()
	delay := 35 * time.Millisecond
	if a.remote != nil {
		delay = 250 * time.Millisecond
	}
	a.startSearch = time.Now().Add(delay)
}
func (a *app) runSearch() {
	// Count only the search itself, excluding the local or SSH typing delay.
	a.startSearch = time.Time{}
	a.nextSpin = time.Now().Add(100 * time.Millisecond)
	a.spinnerFrame = 0
	if a.quick && !a.quickCompare && strings.HasPrefix(a.search.text, "@") {
		a.showSymbols()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.output = make(chan result, 128)
	if a.quick {
		go quickSearch(ctx, a.root, quickPattern(a.search.text), a.output, a.remote)
		return
	}
	drafts := map[string]*tree{}
	for _, t := range a.Tabs {
		if a.options.scoped(t.Name) && t.dirty() && a.loadTab(t) == nil {
			// Suppress stale disk results without scanning large binary
			// drafts on each project search. Find still searches this tab.
			if t.doc.binary() {
				drafts[t.Name] = nil
			} else {
				drafts[t.Name] = t.doc.root
			}
		}
	}
	go searchProject(ctx, a.root, a.search.text, drafts, a.output, a.remote, a.options)
}
func (a *app) drain() {
	for i := 0; i < 200; i++ {
		select {
		case v, ok := <-a.output:
			a.paint = true
			if !ok {
				if len(a.results) == 0 {
					a.showCurrentResults()
				}
				a.output = nil
				if a.cancel != nil {
					a.cancel()
					a.cancel = nil
				}
				return
			}
			if v.problem != "" {
				a.searchInfo = v.problem
				continue
			}
			if len(a.results) == 0 {
				a.showCurrentResults()
			}
			a.addResult(v)
			if !a.quick {
				a.matchCount++
			}
		default:
			return
		}
	}
}
func (a *app) jump(i int) {
	if i < 0 || i >= len(a.results) {
		return
	}
	if a.results[i].group {
		i++
		if i == len(a.results) {
			return
		}
	}
	v := a.results[i]
	a.resultSelect = i
	if a.quickCompare {
		a.clearSearch()
		a.startCompare(compareSpec{compareFile, v.path})
		return
	}
	if a.quick && v.preview != "" {
		if v.path == a.activeName() && a.doc() != nil && a.doc().symbols != nil {
			a.clearSearch()
			a.goTo(jumpTarget{at: v.pos}, a.location())
		} else {
			a.scheduleSearch()
		}
		return
	}
	if a.quick && v.path != a.search.text {
		if _, target, ok := parseLocation(a.search.text); ok && target.line > 0 {
			from := a.location()
			a.openMode(v.path, true)
			if d := a.doc(); d != nil && a.activeName() == v.path {
				if d.binary() {
					a.remember(from)
					a.message("Line numbers require a text file")
				} else {
					a.goTo(target, from)
				}
			}
			return
		}
	}
	defer a.remember(a.location())
	a.openMode(v.path, true)
	d := a.doc()
	if d == nil || a.activeName() != v.path || v.pos < 0 {
		return
	}
	selection := v.selection(a.search.text)
	if !a.searchMatcher().matches(d.root, selection) {
		a.scheduleSearch()
		a.message("Match changed · refreshing")
		return
	}
	if a.handlers == &wrappedEditor && a.deferWrap(selection.Head, nil, nil) {
		a.wrapWork.selection = &selection
		return
	}
	d.rememberSelection()
	d.set(selection)
	if d.binary() {
		a.reveal()
		return
	}
	if d.src.ready != nil && v.pos >= initialPages*pageSize {
		d.pending = v.pos
	}
	a.revealJump(d.root.prefix(v.pos).lines)
}
func (a *app) openEntry(i int) {
	if i < 0 || i >= len(a.entries) {
		return
	}
	a.treeSelect = i
	e := a.entries[i]
	if e.dir {
		if v := a.gitView; v != nil {
			if v.collapsed[e] {
				delete(v.collapsed, e)
			} else {
				v.collapsed[e] = true
			}
			a.listGit(e)
		} else {
			a.Expanded[e.name] = !a.Expanded[e.name]
			a.rebuild()
		}
		a.focus = "tree"
	} else if e.staged || a.gitView != nil && a.git.mark(e.name).work == gitDeleted {
		a.openReview(e)
		a.focus = "tree"
	} else if a.gitView != nil && a.git.mark(e.name).kind == gitConflict {
		a.openConflictFile(a.git.prefix + e.name)
	} else {
		a.open(e.name)
	}
}
func (a *app) rename(name string) {
	if name != "" {
		a.beginNaming("rename", entry{name: name})
	}
}
func (a *app) finishRename() error {
	if a.saving != nil {
		return errors.New("Wait for the save to finish before renaming")
	}
	old, name := a.naming.path, a.field.text
	if a.copying != nil && withinEntry(a.copying.source, old) {
		return errors.New("Wait for the copy to finish before renaming this item")
	}
	if err := a.checkName(filepath.Dir(old), name); err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(old), name)
	if a.remote == nil && (runtime.GOOS == "netbsd" || runtime.GOOS == "openbsd") && a.naming.dir && path != old {
		if a.copying != nil {
			return errors.New("Wait for the copy to finish before renaming")
		}
		a.startMove(old, path)
		return nil
	}
	if err := a.session.rename(old, name); err != nil {
		return err
	}
	a.nav.rename(old, path)
	a.git.requested = true
	a.endNaming(false)
	a.revealEntry(path)
	return nil
}

const waitForRename = "Wait for the folder rename to finish"

type moveJob struct {
	old, next string
	done      chan error
}

// On systems without exclusive directory rename, scanning and moving a
// folder is proportional to the tree size. Only the UI updates live drafts.
func (a *app) startMove(old, next string) {
	j := &moveJob{old, next, make(chan error, 1)}
	a.moving = j
	a.endNaming(false)
	a.selectEntry(old)
	src, dst := filepath.Join(a.root, old), filepath.Join(a.root, next)
	go func() { j.done <- renameExclusive(src, dst) }()
}

func (a *app) finishMove() {
	j := a.moving
	var err error
	select {
	case err = <-j.done:
	default:
		return
	}
	a.moving = nil
	a.git.requested = true
	reveal := a.focus == "tree" && a.treeMenu == nil && a.treeSelect >= 0 && a.entries[a.treeSelect].name == j.old
	if err != nil {
		a.notify(iconWarning, "Could not rename "+j.old+" · "+err.Error())
	} else {
		a.nav.rename(j.old, j.next)
		if err := a.session.renamed(j.old, j.next); err != nil {
			a.notify(iconWarning, "Renamed, but could not save session · "+err.Error())
		}
		if reveal {
			a.revealEntry(j.next)
			return
		}
	}
	a.rebuild()
	if a.searchMode() {
		a.scheduleSearch()
	}
}

func (a *app) tick() {
	if a.macros.replay != nil {
		a.advanceMacro()
	}
	if a.scanning != nil {
		a.pollScan()
	}
	if a.moving != nil {
		a.finishMove()
	}
	if a.saving != nil {
		a.finishSave(false)
	}
	if a.copying != nil {
		a.finishCopy()
	}
	if a.trashing() {
		a.finishTrash()
	}
	now := time.Now()
	if !a.buttonHintAt.IsZero() && !now.Before(a.buttonHintAt) {
		a.buttonHintAt = time.Time{}
		a.paint = true
	}
	a.pollDownloads()
	a.pollRefresh()
	if a.slowSaving() && !a.saving.slow {
		a.saving.slow, a.paint = true, true
	}
	a.pollGitJob()
	a.pollGit(now)
	a.pollSync(now)
	a.pollMerge(now)
	a.restoreMerge()
	a.pollWorld()
	a.pollHistory()
	if a.clearingCaches != nil {
		a.pollClearCaches()
	}
	a.pollAvatars()
	a.pollReview()
	a.restoreKept()
	a.pollOverview(a.overview())
	a.pollDiff(now)
	a.pollGitProgress(now)
	a.animateScroll(now)
	if a.goTypes.pending != nil {
		a.pollGoTypes()
	}
	if a.prefs.FileBlame || a.prefs.LineBlame || a.blame.key.root != nil {
		a.tickBlame(now)
	}
	if a.prefs.EnableLSP {
		a.tickDiagnostics(now)
	}
	if a.commitHint != nil {
		a.tickCommitHint(now)
	}
	a.tickInspector(a.inspection(), now)
	a.tickRootCopy(now)
	a.animateTip(now)
	if a.lsp != nil {
		a.tickHover(now)
		if a.lsp.semantic != nil {
			a.tickSemantic(now)
		}
	}
	a.animateTabs(now)
	if !a.startSearch.IsZero() && now.After(a.startSearch) {
		a.runSearch()
	}
	if a.output != nil {
		a.drain()
	}
	a.animateSearch(now)
	a.animateLoading(now)
	if a.notice != "" && now.After(a.until) {
		a.notice = ""
		a.paint = true
	}
	select {
	case err := <-a.openResult:
		a.openResult = nil
		if err != nil {
			a.notify(iconWarning, "Could not open in the default app · "+err.Error())
		}
	case err := <-a.writing:
		a.writing = nil
		if err != nil {
			a.notify(iconWarning, "Draft checkpoint failed · "+err.Error())
			a.checkpoint = now.Add(5 * time.Second)
		}
	default:
	}
	if a.writing == nil && !a.checkpoint.IsZero() && now.After(a.checkpoint) {
		a.startCheckpoint()
		a.checkpoint = time.Time{}
	}
	for _, t := range a.Tabs {
		d := t.doc
		if d == nil || d.src.ready == nil {
			continue
		}
		if !d.src.indexStarted && a.paint && a.win != nil && d == a.doc() {
			continue // render starts this one after the first swap
		}
		if done, e := d.pollIndex(); done {
			a.paint = true
			if e != nil {
				if a.revision != nil && d == a.revision.draft {
					a.closeRevision()
				}
				a.notify(iconWarning, e.Error())
			}
			if d.pending >= 0 {
				if d == a.doc() {
					a.scrollTo(a.editorColumns(), 0)
					a.revealJump(d.root.prefix(d.pending).lines)
				}
				d.pending = -1
			}
			a.finishJump(d, e)
		}
	}
	if a.wrapWork != nil {
		a.advanceWrap()
	}
	a.pollMinimap(now)
	a.pollWatch()
	a.pollExtensions(now)
}

// These animations share the display's frame clock.
func (a *app) animating() bool {
	return a.scrolling() || !a.tabRow.last.IsZero() || a.tipMotion != nil
}

func (a *app) wait() int {
	if a.paint || a.macros.replay != nil {
		return 0
	}
	if a.wrapWork != nil || a.animating() {
		return 1
	}
	if !a.rootCopied.IsZero() {
		return 16
	}
	if h := a.commitHint; h != nil && (!h.leave.IsZero() || !h.copiedUntil.IsZero()) {
		return 16
	}
	if v := a.inspection(); v != nil && (!v.copiedUntil.IsZero() || !v.picked.copied.IsZero()) {
		return 16
	}
	if a.lsp != nil {
		if a.lsp.hover.busy() {
			return 16
		}
		if !a.lsp.diagnostics.due.IsZero() || a.lsp.diagnostics.pending != nil || a.lsp.semantic.busy() {
			return 32
		}
	}
	if a.clearingCaches != nil || a.goTypes.pending != nil || a.scanning != nil || a.saving != nil || a.copying != nil || a.moving != nil || a.trashing() || a.output != nil || !a.startSearch.IsZero() || a.minimap.result != nil {
		return 8
	}
	for _, t := range a.Tabs {
		if t.doc != nil && t.doc.src.ready != nil {
			return 12
		}
	}
	if a.avatars.pending > 0 || a.syncUI.busy != nil || a.blame.pending != nil || !a.blame.due.IsZero() || a.revision.busy() || a.overview().busy() || a.history.busy() || a.graph.busy() || a.gitJob != nil || a.review != nil && a.review.loading != nil || a.git.result != nil || a.changes.result != nil || !a.changes.due.IsZero() || !a.minimap.due.IsZero() {
		return 32
	}
	if a.loading.shown && a.focused {
		return 32
	}
	if n := a.extensionWait(); n < 500 {
		return n
	}
	if c := a.syncUI.editor; c != nil && !c.saveAt.IsZero() {
		return 80
	}
	if !a.checkpoint.IsZero() || a.notice != "" || a.downloading() || a.refreshing != nil {
		return 80
	}
	// Keep checking asynchronous completions that don't post SDL events.
	if a.writing != nil || a.openResult != nil || a.lsp != nil || a.syncUI.peer != nil || !a.buttonHintAt.IsZero() || a.git.requested && a.remote == nil {
		return 500
	}
	if !a.focused || a.git.next.IsZero() {
		return 30000
	}
	// An unrelated input event must not postpone a scheduled Git refresh.
	now := time.Now()
	wait := 30000
	if a.settings == nil {
		wait = clamp(int((a.git.next.Sub(now)+time.Millisecond-1)/time.Millisecond), 0, wait)
	}
	for _, due := range [...]time.Time{a.syncUI.next, a.syncUI.auto} {
		if due.After(now) {
			wait = min(wait, int((due.Sub(now)+time.Millisecond-1)/time.Millisecond))
		}
	}
	return wait
}

package main

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const (
	defaultProblemsShare = .25
	problemsBar          = 26
	problemStep          = 24
	minEditorAbove       = 120 // left for the text when the panel is at its tallest
)

// Problems in the whole project, as far as its language servers report them.
// The last report of a file stays until the next one, so the list doesn't blink
// while a server checks an edit, or go away with an idle server.
type projectProblems struct {
	owner            map[string]string                            // the group that reported each of files
	files            map[string][]lspbridge.Diagnostic            // errors first
	published        map[string]map[string][]lspbridge.Diagnostic // by extension, then like files
	muted            bool                                         // leave out files, since servers are off
	shown            map[string][]lspbridge.Diagnostic            // all of them
	folded           map[string]bool
	tabs             map[string]bool // whose server only checks open files
	row              position
	rows             []problemRow // nil after a change
	errors, warnings int
}

// A heading for each file, then its problems.
type problemRow struct {
	name             string
	item             *lspbridge.Diagnostic // nil in a heading
	errors, warnings int                   // in a heading
}

// Reports arrive faster than frames while a server loads the project.
type problemInbox struct {
	mu      sync.Mutex
	pending *lspbridge.ProjectReport
}

func (b *problemInbox) add(r *lspbridge.ProjectReport) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pending == nil || r.Reset || r.Group != b.pending.Group {
		b.pending = r
		return
	}
	if b.pending.Files == nil {
		b.pending.Files = r.Files
		return
	}
	for name, items := range r.Files {
		b.pending.Files[name] = items
	}
}

func (b *problemInbox) take() *lspbridge.ProjectReport {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.pending
	b.pending = nil
	return r
}

func (a *app) pollProblems() {
	if r := a.lsp.project.take(); r != nil {
		a.session.problems.update(r)
		if !r.Reset {
			a.closeEmptyProblems()
		}
		a.paint = true
	}
}

// Fixing the last problem closes the panel for good, so it doesn't pop up again
// with the next typo. A server that is still loading the project only hides it.
func (a *app) closeEmptyProblems() {
	a.muteProblems()
	if len(a.session.problems.shown) == 0 {
		a.ProblemsPanel = false
	}
}

func (p *projectProblems) update(r *lspbridge.ProjectReport) {
	if p.files == nil {
		p.files, p.folded = make(map[string][]lspbridge.Diagnostic), make(map[string]bool)
		p.owner = make(map[string]string)
	}
	if r.Reset {
		for name := range p.files {
			if p.owner[name] == r.Group {
				delete(p.files, name)
			}
		}
	}
	for name, items := range r.Files {
		if items = sortProblems(items); len(items) > 0 {
			p.files[name], p.owner[name] = items, r.Group
		} else {
			delete(p.files, name)
			delete(p.folded, name)
		}
	}
	p.layout()
}

// Replace what an extension has published. This never changes what servers say.
func (p *projectProblems) publish(id string, files map[string][]lspbridge.Diagnostic) (had bool) {
	if p.published == nil {
		p.published = make(map[string]map[string][]lspbridge.Diagnostic)
	}
	if p.folded == nil {
		p.folded = make(map[string]bool)
	}
	had = p.published[id] != nil
	delete(p.published, id)
	if len(files) > 0 {
		p.published[id] = files
	}
	p.layout()
	return had
}

// Forget the problems of extensions that are gone.
func (p *projectProblems) keep(installed func(string) bool) (changed bool) {
	n := len(p.published)
	maps.DeleteFunc(p.published, func(id string, _ map[string][]lspbridge.Diagnostic) bool { return !installed(id) })
	if changed = len(p.published) != n; changed {
		p.layout()
	}
	return changed
}

// A compiler often repeats what its language server says. Show that once.
func (p *projectProblems) merge() {
	p.shown = p.files
	if p.muted {
		p.shown = nil
	}
	if len(p.published) == 0 {
		return
	}
	if p.shown = maps.Clone(p.shown); p.shown == nil {
		p.shown = make(map[string][]lspbridge.Diagnostic)
	}
	type key struct {
		at      lspbridge.Position
		message string
	}
	for _, id := range slices.Sorted(maps.Keys(p.published)) {
		for name, items := range p.published[id] {
			list, seen := slices.Clone(p.shown[name]), make(map[key]bool)
			for _, v := range list {
				seen[key{v.Range.Start, v.Message}] = true
			}
			for _, v := range items {
				if k := (key{v.Range.Start, v.Message}); !seen[k] {
					seen[k] = true
					list = append(list, v)
				}
			}
			p.shown[name] = sortProblems(list)
		}
	}
}

// Files with errors come before those that only have warnings.
func (p *projectProblems) layout() {
	p.merge()
	p.rows, p.errors, p.warnings = nil, 0, 0
	var heads []problemRow
	for name, items := range p.shown {
		h := problemRow{name: name}
		h.errors, h.warnings = countProblems(items)
		p.errors += h.errors
		p.warnings += h.warnings
		heads = append(heads, h)
	}
	slices.SortFunc(heads, func(a, b problemRow) int {
		if (a.errors > 0) != (b.errors > 0) {
			if a.errors > 0 {
				return -1
			}
			return 1
		}
		return comparePaths(a.name, b.name)
	})
	for _, h := range heads {
		p.rows = append(p.rows, h)
		if p.folded[h.name] {
			continue
		}
		items := p.shown[h.name]
		for i := range items {
			p.rows = append(p.rows, problemRow{name: h.name, item: &items[i]})
		}
	}
}

// Whether problems in this tab depend on it being open.
func (a *app) reportsOpen(t *tab, group string) bool {
	if t.Untitled || t.Binary || t.missing || t.diff != nil || !lspbridge.NeedsOpenFiles(group) {
		return false
	}
	_, g := a.language(t.Name)
	return g == group
}

// Closing a tab closes its file in a server that only checks open files. Its
// problems go away with it, even while another language is active.
func (a *app) dropClosedProblems() {
	p, open, same := &a.session.problems, 0, true
	each := func(visit func(string)) {
		for _, t := range a.Tabs {
			if _, group := a.language(t.Name); a.reportsOpen(t, group) {
				visit(t.Name)
			}
		}
	}
	each(func(name string) {
		open++
		same = same && p.tabs[name]
	})
	if same && open == len(p.tabs) {
		return
	}
	prior := p.tabs
	p.tabs = make(map[string]bool, open)
	each(func(name string) { p.tabs[name] = true })
	if maps.Equal(prior, p.tabs) {
		return // two tabs share a name
	}
	for name := range prior {
		if !p.tabs[name] && p.files[name] != nil {
			delete(p.files, name)
			delete(p.folded, name)
			p.layout()
			a.closeEmptyProblems()
			a.paint = true
		}
	}
	a.recheckProblems()
}

// Ask again after files change outside the editor. The helper looks for them
// before it answers. Leave an idle one alone.
func (a *app) recheckProblems() {
	if c := a.lsp; c != nil && c.ctx.Err() == nil && c.diagnostics.doc != nil && c.diagnostics.due.IsZero() {
		c.diagnostics.due = time.Now()
	}
}

// Errors come first, then file order. Leave out hints, as the editor does.
func sortProblems(items []lspbridge.Diagnostic) []lspbridge.Diagnostic {
	var list []lspbridge.Diagnostic
	for _, item := range items {
		if item.Severity == lspbridge.Error || item.Severity == lspbridge.Warning {
			list = append(list, item)
		}
	}
	slices.SortStableFunc(list, func(a, b lspbridge.Diagnostic) int {
		if a.Severity != b.Severity {
			return cmp.Compare(a.Severity, b.Severity)
		}
		if a.Range.Start.Line != b.Range.Start.Line {
			return cmp.Compare(a.Range.Start.Line, b.Range.Start.Line)
		}
		return cmp.Compare(a.Range.Start.Character, b.Range.Start.Character)
	})
	return list
}

// The panel stays up in files without a language server, such as a README.
func (a *app) showsProblems() bool {
	if a.session == nil {
		return false
	}
	servers := a.muteProblems()
	if a.settings != nil || a.remote != nil || a.doc() == nil || a.doc().readOnly {
		return false
	}
	return servers || len(a.session.problems.published) > 0
}

// Leave out what servers said before the user turned them off.
func (a *app) muteProblems() (servers bool) {
	p := &a.session.problems
	if servers = a.prefs.EnableLSP && a.TrustLSP; p.muted == servers {
		p.muted = !servers
		p.layout()
	}
	return servers
}

func (a *app) problemRows() []problemRow {
	if !a.showsProblems() {
		return nil
	}
	return a.session.problems.rows
}

func (a *app) problemCounts() (errors, warnings int) {
	if !a.showsProblems() {
		return 0, 0
	}
	return a.session.problems.errors, a.session.problems.warnings
}

func countProblems(items []lspbridge.Diagnostic) (errors, warnings int) {
	for i := range items {
		if items[i].Severity == lspbridge.Error {
			errors++
		} else {
			warnings++
		}
	}
	return errors, warnings
}

func plural(n int, name string) string {
	if n != 1 {
		name += "s"
	}
	return strconv.Itoa(n) + " " + name
}

func problemIcon(severity int) symbol {
	if severity == lspbridge.Warning {
		return iconWarning
	}
	return iconSmallClose
}

func (a *app) toggleProblems() {
	if !a.showsProblems() {
		a.message("Turn on LSP in this project to see problems")
		return
	}
	if len(a.session.problems.shown) == 0 {
		a.message("No problems found")
		return
	}
	a.ProblemsPanel = !a.ProblemsPanel
	a.paint = true
}

func (a *app) problemsLimits() (space, least, most int) {
	space = a.contentBottom() - a.barHeight()
	least = problemsBar + 2*treePad + 2*problemStep
	return space, least, max(least, space-minEditorAbove)
}

func (a *app) problemsHeight() int {
	if a.session == nil || !a.ProblemsPanel || !a.showsProblems() || len(a.session.problems.shown) == 0 {
		return 0
	}
	share := a.ProblemsShare
	if share <= 0 || share >= 1 {
		share = defaultProblemsShare
	}
	space, least, most := a.problemsLimits()
	return clamp(int(math.Round(share*float64(space))), least, most)
}

func (a *app) resizeProblems(height int) {
	space, least, most := a.problemsLimits()
	a.ProblemsShare = float64(clamp(height, least, most)) / float64(max(1, space))
}

// The text, its scrollbar and the Find bar end here. The sidebar goes on down
// to contentBottom.
func (a *app) editorBottom() int { return a.contentBottom() - a.problemsHeight() }

func (a *app) problemsPanel() box {
	if h := a.problemsHeight(); h > 0 {
		return box{a.Width, a.contentBottom() - h, a.w - a.Width, h}
	}
	return box{}
}

// Dragging the panel's top edge resizes it, and so does the rest of its header.
func (a *app) problemsHandle() box {
	if b := a.problemsPanel(); b.h > 0 {
		return box{b.x + splitGrab + 1, b.y - splitGrab, b.w - splitGrab - 1, 2*splitGrab + 1}
	}
	return box{}
}

func (a *app) problemsHeader() box {
	b := a.problemsPanel()
	b.h = min(b.h, problemsBar)
	return b
}

func (a *app) problemsClose() box {
	if b := a.problemsPanel(); b.h > 0 {
		return box{a.w - 31, b.y + 1, 24, problemsBar - 1}
	}
	return box{}
}

func (a *app) problemsList() scrollList {
	b := a.problemsPanel()
	if b.h == 0 {
		return scrollList{}
	}
	return scrollList{
		header: b.y, inset: problemsBar, pos: &a.session.problems.row, stride: problemStep, pad: treePad,
		height: b.h - problemsBar, count: len(a.problemRows()), motion: &a.sideMotion,
	}
}

func (a *app) problemsTrack(s scrollList) box {
	if s.pos == nil || s.limit() == 0 {
		return box{}
	}
	return box{a.w - scrollW, s.top(), scrollW, s.height}
}

// The row at a point, or -1 over the heading, the scrollbar and empty space.
func (a *app) problemAt(x, y int) int {
	s := a.problemsList()
	if s.pos == nil || x <= a.Width+splitGrab || x >= a.w || y < max(s.top(), s.origin()) || y >= s.top()+s.height ||
		a.problemsHandle().has(x, y) || a.problemsTrack(s).has(x, y) {
		return -1
	}
	if i := s.index(y); i < s.count {
		return i
	}
	return -1
}

// The row of the problem that the caret is at or just past on its line.
func (a *app) currentProblem(rows []problemRow) int {
	d, name := a.doc(), a.activeName()
	if d.binary() {
		return -1
	}
	head := d.main().Head
	line := d.root.prefix(head).lines
	found, last := -1, -1
	for i, r := range rows {
		if r.item == nil || r.name != name || r.item.Range.Start.Line != line {
			continue
		}
		if at, ok := lspOffset(d.root, r.item.Range.Start); ok && at <= head && at > last {
			found, last = i, at
		}
	}
	return found
}

// Fold a file or go to a problem.
func (a *app) openProblem(i int) {
	rows := a.problemRows()
	if i < 0 || i >= len(rows) {
		return
	}
	r := rows[i]
	if r.item == nil {
		p := &a.session.problems
		p.folded[r.name] = !p.folded[r.name]
		p.layout()
		return
	}
	from, start := a.location(), r.item.Range.Start
	if r.name != a.activeName() {
		if !a.projectFile(r.name) {
			a.message("This file is outside the project or missing")
			return
		}
		a.openMode(r.name, true)
		if a.doc() == nil || a.activeName() != r.name {
			return
		}
	}
	// The line can be gone or shorter if the server hasn't seen an edit yet.
	a.goTo(jumpTarget{line: start.Line + 1, column: 1, symbol: &start}, from)
	a.focus = "code"
}

// Returns whether the panel took the press. The caller clears any scroll
// motion before it calls after.
func (a *app) problemsPress(e event, doubleClick bool) (after func(), ok bool) {
	if a.problemsHandle().has(e.x, e.y) || a.problemsHeader().has(e.x, e.y) && !a.problemsClose().has(e.x, e.y) {
		if e.button == 1 && doubleClick {
			a.ProblemsShare = defaultProblemsShare
		} else if e.button == 1 {
			a.drag, a.grab = "problemSplit", e.y-a.problemsPanel().y
		}
		return nil, true
	}
	if !a.problemsPanel().has(e.x, e.y) {
		return nil, false
	}
	if e.button != 1 {
		return nil, true
	}
	s := a.problemsList()
	switch {
	case a.problemsClose().has(e.x, e.y):
		a.toggleProblems()
	case a.problemsTrack(s).has(e.x, e.y):
		return func() { a.startDrag(s, e.y, "problemScroll") }, true
	default:
		if i := a.problemAt(e.x, e.y); i >= 0 {
			return func() { a.openProblem(i) }, true
		}
	}
	return nil, true
}

func (a *app) drawProblems() {
	b := a.problemsPanel()
	if b.h == 0 {
		return
	}
	rows := a.problemRows()
	a.full()
	a.fillBox(b, a.pane)
	a.fill(b.x, b.y, b.w, problemsBar, a.top)
	a.fill(b.x, b.y, b.w, 1, a.thumb)
	a.fill(b.x, b.y+problemsBar-1, b.w, 1, a.border)
	mid := b.y + problemsBar/2
	closing := a.problemsClose()
	a.clip = box{b.x, b.y, closing.x - b.x, problemsBar}
	x := a.note(b.x+14, mid+4, "Problems", a.fg) + 16
	x = a.drawProblemCounts(x, mid, a.session.problems.errors, a.session.problems.warnings)
	if n := len(a.session.problems.shown); n > 0 {
		a.note(x, mid+4, "in "+plural(n, "file"), a.dim)
	}
	a.full()
	a.closeButton(closing, a.overTool(closing))

	s := a.problemsList()
	s.bound()
	track := a.problemsTrack(s)
	free := a.drag == "" && !a.popupOpen() && !a.confirming()
	hovered := -1
	if free {
		hovered = a.problemAt(a.mx, a.my)
	}
	current := a.currentProblem(rows)
	right := a.w
	if track.w > 0 {
		right = track.x
	}
	pane := box{b.x, s.top(), right - b.x, s.height}
	a.clip = pane
	a.shiftY = s.shift(a.scale)
	for i := s.index(s.top() - 1); i < s.count; i++ {
		y := s.origin() + i*s.stride
		if y >= s.top()+s.height {
			break
		}
		row := box{b.x, y, right - b.x, s.stride}
		if rows[i].item == nil {
			a.drawProblemFile(rows[i], row, i == hovered)
		} else {
			a.drawProblem(rows[i].item, row, i == current, i == hovered)
		}
	}
	a.shiftY = scrollShift{}
	a.full()
	a.drawScrollbar(s, a.w, a.drag == "problemScroll" || free && track.has(a.mx, a.my))
}

func (a *app) drawProblemCounts(x, mid, errors, warnings int) int {
	for _, n := range []struct{ severity, count int }{{lspbridge.Error, errors}, {lspbridge.Warning, warnings}} {
		if n.count > 0 {
			color := a.diagnosticColor(n.severity)
			a.badge(x+7, mid, 7, problemIcon(n.severity), color)
			x = a.note(x+19, mid+4, strconv.Itoa(n.count), color) + 14
		}
	}
	return x
}

func (a *app) drawProblemFile(r problemRow, row box, over bool) {
	if over {
		a.fillBox(row, a.hover)
	}
	mid := row.y + row.h/2
	a.icon(foldIcon(!a.session.problems.folded[r.name]), row.x+15, mid, a.dim)
	a.fileIcon(row.x+28, mid, r.name)
	left := row.x + 28 + tabLabel - tabIcon
	counts := 0
	for _, n := range []int{r.errors, r.warnings} {
		if n > 0 {
			counts += 33 + a.width(&a.small, strconv.Itoa(n))
		}
	}
	room := max(0, row.x+row.w-12-counts-14-left)
	base := a.fitName(&a.small, filepath.Base(r.name), room)
	end := a.note(left, mid+4, base, a.fg)
	if dir := filepath.Dir(r.name); dir != "." {
		if space := left + room - end - 8; space > 30 {
			end = a.note(end+8, mid+4, a.fitName(&a.small, filepath.ToSlash(dir), space), a.dim)
		}
	}
	a.drawProblemCounts(end+14, mid, r.errors, r.warnings)
}

func (a *app) drawProblem(item *lspbridge.Diagnostic, row box, current, over bool) {
	color := a.diagnosticColor(item.Severity)
	if current {
		a.fillBox(row, a.active)
		a.fill(row.x, row.y, 2, row.h, a.blue)
	} else if over {
		a.fillBox(row, a.hover)
	}
	mid := row.y + row.h/2
	a.badge(row.x+36, mid, 7, problemIcon(item.Severity), color)
	where := fmt.Sprintf("Ln %d", item.Range.Start.Line+1)
	right := row.x + row.w - 12
	right -= a.width(&a.small, where)
	a.note(right, mid+4, where, a.dim)
	left := row.x + 53
	room := right - 16 - left
	message := strings.Join(strings.Fields(item.Message), " ")
	origin := item.Source
	if item.Code != "" {
		origin = strings.TrimSpace(origin + " " + item.Code)
	}
	// The message matters more than the tool that reported it.
	if w := a.width(&a.small, origin); origin != "" && w <= room/3 && a.width(&a.small, message)+w+12 <= room {
		end := a.note(left, mid+4, message, color)
		a.note(end+12, mid+4, origin, a.dim)
		return
	}
	a.note(left, mid+4, a.fitLabel(&a.small, message, max(0, room), ellipsisEnd), color)
}

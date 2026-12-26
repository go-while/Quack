package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The second field of the project search. Its text outlives the row.
type projectReplace struct {
	open  bool
	field input
}

const replaceFocus = "projectReplacement"

func (a *app) searchFocused() bool { return a.focus == "search" || a.focus == replaceFocus }

func (a *app) replacingProject() bool {
	return a.projectReplace.open && !a.quick && a.historyField() == nil
}

func (a *app) replaceRowHeight() int {
	if !a.replacingProject() {
		return 0
	}
	return max(28, a.fieldLine()+4) + 12
}

// Between the search field and its options.
func (a *app) replaceRow() (field, button box) {
	row := a.searchFilters()
	h := a.replaceRowHeight()
	if row.h == 0 || h == 0 {
		return box{}, box{}
	}
	width := a.width(&a.ui, a.replaceAllLabel()) + 20
	button = box{row.w - width - 7, row.y + 6, width, h - 12}
	return box{7, row.y + 6, button.x - 13, h - 12}, button
}

// A narrow sidebar needs the room for the field.
func (a *app) replaceAllLabel() string {
	const label = "Replace all"
	if a.Width-a.width(&a.ui, label) < 150 {
		return "All"
	}
	return label
}

func (b box) fieldText() box { return box{b.x + 9, b.y + 2, b.w - 18, b.h - 4} }

func (a *app) drawReplaceRow() {
	b, button := a.replaceRow()
	if b.w <= 0 {
		return
	}
	focused := a.focus == replaceFocus
	edge := a.thumb
	if focused {
		edge = a.blue
	}
	a.well(b, 6, edge, focused)
	a.inputBox(&a.projectReplace.field, b.fieldText(), "Replace with", focused)
	kind := primaryAction
	if a.matchCount == 0 || a.searchBusy() {
		kind = disabledAction
	}
	a.actionButton(button, a.replaceAllLabel(), kind, kind != disabledAction && a.overSidebar(button), false)
}

func (a *app) pressReplaceRow(e event) bool {
	b, button := a.replaceRow()
	switch {
	case b.w <= 0:
		return false
	case b.has(e.x, e.y):
		a.blurFind()
		a.focus = replaceFocus
		a.clickInput(&a.projectReplace.field, b.fieldText(), e)
	case button.has(e.x, e.y):
		a.blurFind()
		a.focus = replaceFocus
		a.confirmProjectReplace()
	default:
		return false
	}
	a.paint = true
	return true
}

func (a *app) openProjectReplace() {
	query := a.search.text
	if a.quick {
		query = ""
	}
	if a.findFocused() {
		if !a.finder.hex && a.field.text != "" {
			query = a.field.text
		}
		a.blurFind()
	} else if a.focus == "code" {
		if s := a.querySelection(); s != "" {
			query = s
		}
	}
	a.quick, a.quickCompare = false, false
	a.projectReplace.open = true
	a.search.set(query)
	a.search.selectAll()
	a.focus = "search"
	if query != "" {
		// The query is ready, so go on with its replacement.
		a.focus = replaceFocus
		a.projectReplace.field.selectAll()
	}
	a.scheduleSearch()
}

// Handle the keys that differ from those of the search field.
func (a *app) projectReplaceKey(e event) bool {
	if !a.searchFocused() {
		return false
	}
	if row, _ := a.replaceRow(); row.w <= 0 {
		if a.focus == replaceFocus {
			a.focus = "search"
		}
		return false
	}
	if e.key == "Tab" && !e.ctrl && !e.alt {
		a.form().lastType = time.Time{}
		if a.focus == "search" {
			a.focus = replaceFocus
		} else {
			a.focus = "search"
		}
		a.form().selectAll()
		return true
	}
	enter := e.key == "Return" || e.key == "Keypad Enter"
	if enter && (e.ctrl || a.focus == replaceFocus) {
		a.confirmProjectReplace()
		return true
	}
	if a.focus != replaceFocus || e.key == "Up" || e.key == "Down" {
		return false
	}
	a.projectReplace.field.key(e)
	return true
}

func countLabel(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (a *app) confirmProjectReplace() {
	switch {
	case a.search.text == "":
		a.message("Enter text to search for first")
		return
	case a.searchBusy():
		a.message("Wait for the search to finish")
		return
	case a.matchCount == 0:
		a.message("No matches to replace")
		return
	case a.matchCount >= maxResults:
		// The list is incomplete, and so would be the replacement.
		a.message("Too many matches to replace at once · refine search")
		return
	}
	job := projectReplacement{root: a.root, text: a.projectReplace.field.text, matcher: a.searchMatcher()}
	total := 0
	for _, r := range a.results {
		if r.group {
			job.files = append(job.files, fileHits{name: r.path})
			continue
		}
		f := &job.files[len(job.files)-1]
		f.hits = append(f.hits, r.selection(a.search.text))
		total++
	}
	verb := "Replace "
	if job.text == "" {
		verb = "Delete "
	}
	label := verb + countLabel(total, "match", "matches") + " in " + countLabel(len(job.files), "file", "files")
	a.choices("Edits open as unsaved drafts", []string{label, "Cancel"}, func(i int) {
		if i != 0 {
			return
		}
		if err := a.replaceInProject(job); err != nil {
			a.notify(iconWarning, "Nothing replaced · "+err.Error())
			a.scheduleSearch()
		}
	})
}

type fileHits struct {
	name string
	hits []cursor
}

type projectReplacement struct {
	root, text string
	matcher    matcher
	files      []fileHits
}

var (
	errChanged     = errors.New("changed since the search")
	errNotEditable = errors.New("not an editable text file")
)

// The edits for the listed matches, once each of them is still there.
func (r projectReplacement) changes(d *document, hits []cursor) ([]change, error) {
	if d.binary() || d.readOnly || len(d.conflict) > 0 {
		return nil, errNotEditable
	}
	if d.src != nil && d.src.ready != nil {
		if err := d.installIndex(<-d.src.indexResults()); err != nil {
			return nil, err
		}
	}
	ops := make([]change, 0, len(hits))
	for _, c := range hits {
		if !r.matcher.matches(d.root, c) {
			return nil, errChanged
		}
		text := r.text
		if r.matcher.options.Regexp {
			text = r.matcher.expand(d.root, c, text)
		}
		ops = append(ops, change{c.lo(), c.hi(), text})
	}
	return ops, nil
}

// Prepare every file before changing any. Like an LSP rename, this only edits
// drafts, with one undo step per file.
func (a *app) replaceInProject(r projectReplacement) error {
	if a.root != r.root || a.moving != nil {
		return errors.New("project changed")
	}
	tabs := make(map[string]*tab)
	for _, t := range a.Tabs {
		if t.diff == nil && !t.Untitled {
			tabs[t.Name] = t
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
	changes, skipped := make([][]change, len(r.files)), 0
	for i, f := range r.files {
		t := tabs[f.name]
		if t == nil {
			t = &tab{Name: strings.Clone(f.name)}
			added = append(added, t)
			tabs[f.name] = t
		}
		if a.busy(t) {
			return fmt.Errorf("%s is still saving", f.name)
		}
		err := a.loadTab(t)
		if err == nil {
			changes[i], err = r.changes(t.doc, f.hits)
		}
		if errors.Is(err, errNotEditable) {
			skipped++
			if n := len(added); n > 0 && added[n-1] == t {
				added = added[:n-1]
				t.doc.close()
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("%s · %w", f.name, err)
		}
	}
	if skipped == len(r.files) {
		return errors.New("none of the files is editable text")
	}
	committed = true
	empty := len(a.Tabs) == 0
	at := a.insertTabs(added...)
	total := 0
	for i, f := range r.files {
		if changes[i] == nil {
			continue
		}
		t := tabs[f.name]
		t.Preview = false
		t.doc.applyInPlace(changes[i])
		total += len(changes[i])
	}
	if empty {
		focus := a.focus
		a.showTab(at)
		a.focus = focus
	}
	if a.doc() != nil {
		a.editDone()
	} else {
		if a.checkpoint.IsZero() {
			a.checkpoint = time.Now().Add(450 * time.Millisecond)
		}
		a.scheduleSearch()
	}
	done := "Replaced " + countLabel(total, "match", "matches") + " in " + countLabel(len(r.files)-skipped, "file", "files")
	if skipped > 0 {
		a.notify(iconWarning, done+" · Skipped "+countLabel(skipped, "file", "files")+" that can't be edited")
	} else {
		a.message(done + " · Save All to write them")
	}
	return nil
}

// Apply sorted edits from elsewhere, leaving the caret where it was.
func (d *document) applyInPlace(ops []change) {
	at, delta := d.main().Head, 0
	for _, op := range ops {
		if at < op.a {
			break
		}
		if at <= op.b {
			at = op.a + len(op.text)
			break
		}
		delta += len(op.text) - (op.b - op.a)
	}
	d.snippet = nil
	d.apply(ops, false)
	d.set(point(d.boundary(at + delta)))
}

// Fill in $1 and ${name} from the match at c.
func (m matcher) expand(t *tree, c cursor, text string) string {
	if m.lines == nil || !strings.Contains(text, "$") {
		return text
	}
	b, at := lineAround(t, c)
	b = []byte(strings.TrimRight(string(b), "\r"))
	return m.lines.expand(b, at, text)
}

// The compiled patterns wrap the expression in a group of its own.
func (p *linePattern) expand(b []byte, at int, text string) string {
	x, base := p.submatch(b, at)
	re, err := regexp.Compile(p.tree.String())
	if x == nil || err != nil {
		return text
	}
	return string(re.Expand(nil, []byte(text), b[base:], x[2:2+2*(re.NumSubexp()+1)]))
}

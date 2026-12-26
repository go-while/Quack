package main

import (
	"context"
	"encoding/hex"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Keep the raw hex string in the input and the actual bytes in the search
// and highlight paths. No decoding while scrolling an unchanged query.
type findState struct {
	hex, selection       bool
	encoded, decoded     string
	history, byteHistory []string
	index                int
	pending              string
	summary              findSummary
}

func (a *app) findQuery() string {
	f := &a.finder
	s := a.field.text
	if !f.hex {
		return s
	}
	if f.encoded != s {
		f.encoded, f.decoded = s, ""
		if b, err := hex.DecodeString(strings.Join(strings.Fields(s), "")); err == nil {
			f.decoded = string(b)
		}
	}
	return f.decoded
}

func (f *findState) list() *[]string {
	if f.hex {
		return &f.byteHistory
	}
	return &f.history
}

func (a *app) rememberFind() {
	q := a.findQuery()
	if q == "" {
		return
	}
	f := &a.finder
	a.lastFind, a.lastHex = q, f.hex
	s := a.field.text
	if len(s) > 4096 {
		return
	}
	list := f.list()
	f.index = 0
	if n := len(*list); n > 0 && (*list)[n-1] == s {
		return
	}
	if i := slices.Index(*list, s); i >= 0 {
		*list = slices.Delete(*list, i, i+1)
	}
	if len(*list) >= 32 {
		*list = slices.Delete(*list, 0, 1)
	}
	*list = append(*list, strings.Clone(s))
}

func (a *app) recallFind(older bool) {
	f := &a.finder
	list := *f.list()
	if f.index == 0 {
		f.pending = a.field.text
	}
	if older {
		f.index = min(len(list), f.index+1)
	} else {
		f.index = max(0, f.index-1)
	}
	s := f.pending
	if f.index > 0 {
		s = list[len(list)-f.index]
	}
	a.field.set(s)
}

// Only long scans need a worker. It reads a snapshot with ReadAt. All
// changes to the document, selection and UI stay on the event thread.
type fileScan struct {
	sidebar bool
	labelAt time.Time
	cancel  context.CancelFunc
	done    chan func()
	doc     *document
	version uint64
	caret   cursor
}

func (a *app) cancelScan() {
	if s := a.scanning; s != nil {
		s.cancel()
		a.scanning = nil
		a.paint = true
	}
}

func (a *app) scanFile(size int, work func(context.Context) func()) {
	a.cancelScan()
	if size <= 1<<20 {
		work(context.Background())()
		return
	}
	a.asyncScan(work)
}
func (a *app) asyncScan(work func(context.Context) func()) {
	a.cancelScan()
	ctx, cancel := context.WithCancel(context.Background())
	d := a.doc()
	s := &fileScan{cancel: cancel, done: make(chan func(), 1), doc: d, version: d.version, caret: d.main()}
	a.scanning = s
	a.notice = ""
	a.paint = true
	go func() { s.done <- work(ctx) }()
}

func (a *app) pollScan() {
	s := a.scanning
	if d := a.doc(); d != s.doc || d.version != s.version || d.main() != s.caret {
		a.cancelScan()
		return
	}
	select {
	case apply := <-s.done:
		a.cancelScan()
		apply()
	default:
	}
}

func (a *app) searchFile(query string, reverse bool) {
	d := a.doc()
	c := d.main()
	// A Normal-mode search lands on the start of the match. Start the
	// next forward search one character later to avoid finding it again.
	vim := a.prefs.KeyboardMode == vimMode && !a.findFocused() && !d.binary()
	if vim && !reverse && c.empty() {
		c = point(d.root.next(c.Head))
	}
	a.searchFrom(query, reverse, c, func(hit cursor) {
		defer a.remember(a.location())
		if vim {
			hit = point(hit.Anchor)
		}
		d.rememberSelection()
		d.set(hit)
	})
}

// Incremental search reuses the same cancellable scan, but only records
// the accepted destination in navigation history.
func (a *app) searchFrom(query string, reverse bool, from cursor, selectHit func(cursor)) {
	root := a.doc().root
	m := a.textMatcher(query)
	if a.doc().binary() {
		m = matcher{query: query}
	}
	a.scanFile(root.len(), func(ctx context.Context) func() {
		hit := m.find(ctx, root, from, reverse)
		return func() {
			if hit.Anchor < 0 {
				a.message("No match")
				return
			}
			a.notice = ""
			a.closeHunk()
			a.hexHigh = 0
			selectHit(hit)
			a.reveal()
			if a.findOpen() {
				a.uncoverMatch()
			}
		}
	})
}

func (a *app) selectOccurrence(skip bool) {
	d := a.doc()
	c := d.main()
	if !skip && (c.empty() || d.root.len() <= 1<<20 && !a.options.WholeWord && !a.options.IgnoreCase) {
		count := len(d.carets)
		d.rememberSelection()
		err := d.nextOccurrence()
		if err != nil {
			a.notify(iconWarning, err.Error())
		}
		if c.empty() || err != nil || len(d.carets) > count {
			a.reveal()
			return
		}
		// The nearest match is already selected. Look for a free one below.
	}
	if c.empty() {
		if s := a.shortcutLabel("Ctrl+D"); s != "" {
			a.message("Select text with " + s + " first")
		} else {
			a.message("Run Select Next Occurrence first")
		}
		return
	}
	if skip && c.hi()-c.lo() > 1<<20 {
		a.message("Select a shorter match")
		return
	}
	root := d.root
	m := a.textMatcher(string(root.read(c.lo(), c.hi())))
	taken := slices.Clone(d.carets)
	a.scanFile(root.len(), func(ctx context.Context) func() {
		sort.Slice(taken, func(i, j int) bool { return taken[i].lo() < taken[j].lo() })
		// Merge overlapping selections before testing candidates. This also
		// avoids a linear walk of the cursor set for every match after wrapping.
		var ranges []cursor
		for _, v := range taken {
			if n := len(ranges); n > 0 && ranges[n-1].Head >= v.lo() {
				ranges[n-1].Head = max(ranges[n-1].Head, v.hi())
			} else {
				ranges = append(ranges, cursor{v.lo(), v.hi()})
			}
		}
		hit := point(-1)
		accept := func(i, j int) bool {
			n := sort.Search(len(ranges), func(n int) bool { return ranges[n].Head > i })
			if n < len(ranges) && ranges[n].Anchor < j {
				return true
			}
			hit = oriented(c, i, j)
			return false
		}
		err := m.scan(ctx, root, c.hi(), root.len(), accept)
		if err == nil && hit.Head < 0 {
			err = m.scan(ctx, root, 0, c.lo(), accept)
		}
		return func() {
			if err != nil {
				a.message(err.Error())
				return
			}
			if hit.Head < 0 {
				a.message("No other match")
				return
			}
			d.rememberSelection()
			if skip {
				d.carets[len(d.carets)-1] = hit
			} else {
				d.carets = append(d.carets, hit)
			}
			a.reveal()
		}
	})
}

func (a *app) replaceMatches(query string) {
	d := a.doc()
	root, c := d.root, d.main()
	lo, hi := 0, root.len()
	scoped := a.finder.selection
	if scoped {
		lo, hi = c.lo(), c.hi()
	}
	replacement := a.replacement.text
	m := a.textMatcher(query)
	a.scanFile(hi-lo, func(ctx context.Context) func() {
		var ops []change
		limit := 100000
		// Avoid multiplying a large replacement by thousands of matches.
		if len(replacement) > 0 {
			limit = min(limit, (32<<20)/len(replacement))
		}
		delta := 0
		err := m.scan(ctx, root, lo, hi, func(i, j int) bool {
			delta += len(replacement) - (j - i)
			ops = append(ops, change{i, j, replacement})
			return len(ops) <= limit
		})
		return func() {
			if err != nil {
				a.message(err.Error())
				return
			}
			if len(ops) > limit {
				a.message("Too many matches to replace at once")
				return
			}
			if len(ops) > 0 {
				d.apply(ops, false)
				if !scoped {
					d.set(d.main())
				} else {
					d.set(oriented(c, lo, hi+delta))
					a.dialog, a.focus = "", "code"
					a.finder.selection = false
				}
				a.editDone()
			}
			a.notify(iconCheck, strconv.Itoa(len(ops))+" replacements")
		}
	})
}

// Cache the bounded count across repaints. Larger searches stay on the
// existing cancellable worker path, without a second full-file scan.
type findScope struct {
	doc       *document
	version   uint64
	selection cursor
	scoped    bool
	query     string
	word      bool
	fold      bool
}
type findSummary struct {
	findScope
	label     string
	target    cursor
	noMatches bool // true only for a completed count
}

// A preview points to the next hit without moving the document's caret.
func (f findSummary) preview() bool {
	return !f.target.empty() && f.target != (cursor{f.selection.lo(), f.selection.hi()})
}

// Use the replacement operation's test even when a file is too large to
// count matches, or the selection overlaps a previous match.
func (a *app) replaceOneLabel() string {
	d, q := a.doc(), a.findQuery()
	if q != "" && !a.textMatcher(q).matches(d.root, d.main()) {
		return "Find next"
	}
	return "Replace"
}

func (a *app) matchSummary() findSummary {
	d, q := a.doc(), a.findQuery()
	if d == nil || q == "" || d.binary() {
		return findSummary{}
	}
	c := d.main()
	lo, hi := 0, d.root.len()
	if a.finder.selection {
		lo, hi = c.lo(), c.hi()
	}
	if hi-lo > 1<<20 {
		return findSummary{}
	}
	scope := findScope{doc: d, version: d.version, selection: c, scoped: a.finder.selection, query: q, word: a.options.WholeWord, fold: a.options.IgnoreCase}
	if prev := a.finder.summary; scope == prev.findScope {
		return prev
	}
	result := findSummary{findScope: scope}
	m := a.textMatcher(q)
	if !result.scoped {
		// Overlapping matches make this differ from the numbered list. Always
		// point to the one that Find next selects.
		result.target = m.find(context.Background(), d.root, c, false)
		if result.target.Anchor < 0 {
			result.target = cursor{}
		}
	}
	total, current, next := 0, 0, 0
	err := m.scan(context.Background(), d.root, lo, hi, func(i, j int) bool {
		total++
		if result.target == (cursor{i, j}) {
			next = total
		}
		if !result.scoped && c.lo() == i && c.hi() == j {
			current = total
		}
		return total <= 10000
	})
	switch {
	case err != nil:
		result.label, result.target = "", cursor{}
	case total > 10000:
		result.label = "10,000+ matches"
	case current > 0:
		result.target = cursor{c.lo(), c.hi()}
		result.label = strconv.Itoa(current) + " of " + strconv.Itoa(total)
	case !result.scoped && m.matches(d.root, c):
		// A manually selected overlapping match has no ordinal in the
		// non-overlapping scan used by Replace all.
		result.target = cursor{c.lo(), c.hi()}
		result.label = matchLabel(total)
	case next > 0 && total > 1:
		result.label = strconv.Itoa(next) + " of " + strconv.Itoa(total)
	default:
		result.label = matchLabel(total)
	}
	result.noMatches = err == nil && total == 0
	a.finder.summary = result
	return result
}

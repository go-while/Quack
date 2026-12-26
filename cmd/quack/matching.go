package main

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"unicode/utf8"
)

type matchOptions struct {
	IgnoreCase bool
	WholeWord  bool
	Regexp     bool // project search only
	Folder     string
}

func (o matchOptions) scoped(name string) bool { return o.Folder == "" || withinEntry(name, o.Folder) }

type matcher struct {
	query  string
	word   bool
	folded *regexp.Regexp
	lines  *linePattern
	err    error
	// The options it was compiled with, without the folder.
	options matchOptions
}

func (o matchOptions) compile(query string) matcher {
	o.Folder = ""
	m := matcher{query: query, word: o.WholeWord, options: o}
	if o.Regexp {
		m.lines, m.err = compilePattern(query, o)
		return m
	}
	if o.IgnoreCase && query != "" && utf8.ValidString(query) {
		m.folded, _ = regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	}
	return m
}

// A comparison can highlight the project search in one pane and Find in
// the other. Keep both compiled across frames.
func (a *app) textMatcher(query string) matcher {
	o := a.options
	o.Regexp = false
	return a.matcherFor(query, o)
}

// Only the project search reads its query as a regular expression.
func (a *app) searchMatcher() matcher {
	if a.quick {
		return matcher{}
	}
	return a.matcherFor(a.search.text, a.options)
}

func (a *app) matcherFor(query string, o matchOptions) matcher {
	o.Folder = ""
	if query == "" {
		return matcher{}
	}
	for _, m := range a.highlight {
		if m.query == query && m.options == o {
			return m
		}
	}
	m := o.compile(query)
	a.highlight = [2]matcher{m, a.highlight[0]}
	return m
}
func (m matcher) plain() bool { return !m.word && m.folded == nil && !m.options.Regexp }
func (m matcher) span() int {
	if m.options.Regexp {
		return regexpLine
	}
	if m.folded != nil {
		return len(m.query) * utf8.UTFMax
	}
	return len(m.query)
}

// Return byte coordinates in the original text. Unicode simple folding can
// change the UTF-8 width of a match, for example K and the Kelvin sign.
func (m matcher) next(b []byte, from int) (int, int) {
	if m.options.Regexp {
		if m.lines == nil {
			return -1, -1
		}
		b = bytes.TrimRight(b, "\r\n")
	}
	for from < len(b) && m.query != "" {
		var lo, hi int
		if m.lines != nil {
			if lo, hi = m.lines.next(b, from); lo < 0 {
				break
			}
		} else if m.folded != nil {
			x := m.folded.FindIndex(b[from:])
			if x == nil {
				break
			}
			lo, hi = from+x[0], from+x[1]
		} else {
			i := bytes.Index(b[from:], []byte(m.query))
			if i < 0 {
				break
			}
			lo, hi = from+i, from+i+len(m.query)
		}
		if !m.word {
			return lo, hi
		}
		left, _ := utf8.DecodeLastRune(b[:lo])
		right, _ := utf8.DecodeRune(b[hi:])
		if !word(left) && !word(right) {
			return lo, hi
		}
		_, n := utf8.DecodeRune(b[lo:])
		from = lo + n
	}
	return -1, -1
}
func (m matcher) matches(t *tree, c cursor) bool {
	// Offsets of remote results come from the server. Don't trust them.
	if c.empty() || c.lo() < 0 || c.hi() > t.len() || c.hi()-c.lo() > m.span() {
		return false
	}
	if m.options.Regexp {
		return m.matchesLine(t, c)
	}
	start := max(0, c.lo()-utf8.UTFMax)
	i, j := m.next(t.read(start, min(t.len(), c.hi()+utf8.UTFMax)), c.lo()-start)
	return start+i == c.lo() && start+j == c.hi()
}
func (m matcher) scan(ctx context.Context, t *tree, from, to int, hit func(int, int) bool) error {
	if m.plain() {
		return scan(ctx, t, []byte(m.query), from, to, func(i int) bool { return hit(i, i+len(m.query)) })
	}
	return m.scanWindows(ctx, t, from, to, nil, hit)
}

// Project searches can read unindexed snapshots. Count newlines in the
// windows already being scanned, excluding overlap from adjacent windows.
func (m matcher) scanWindows(ctx context.Context, t *tree, from, to int, line *int, hit func(int, int) bool) error {
	const block = 128 << 10
	extra := m.span() + utf8.UTFMax
	buf := make([]byte, min(t.len(), block+extra+utf8.UTFMax))
	for at := from; at < to; {
		if err := ctx.Err(); err != nil {
			return err
		}
		left, end := max(0, at-utf8.UTFMax), min(at+block, to)
		b := buf[:min(t.len(), end+extra)-left]
		if err := readWindow(t, left, b); err != nil {
			return err
		}
		counted := at - left
		for at < end {
			lo, hi := m.next(b, at-left)
			if lo < 0 || left+lo >= end || left+hi > to {
				break
			}
			if line != nil {
				*line += bytes.Count(b[counted:lo], []byte{'\n'})
				counted = lo
			}
			if !hit(left+lo, left+hi) {
				return nil
			}
			at = left + hi
		}
		at = max(at, end)
		if line != nil {
			*line += bytes.Count(b[counted:at-left], []byte{'\n'})
		}
	}
	return nil
}
func (m matcher) find(ctx context.Context, t *tree, from cursor, back bool) cursor {
	if m.plain() {
		q := []byte(m.query)
		var n int
		if back {
			n = previousMatch(ctx, t, q, from.lo())
		} else {
			n = nextFileMatch(ctx, t, q, from.hi(), nil)
		}
		return cursor{n, n + len(q)}
	}
	result := point(-1)
	hit := func(i, j int) bool { result = cursor{i, j}; return back }
	if back {
		m.scan(ctx, t, 0, from.lo(), hit)
	} else {
		m.scan(ctx, t, from.hi(), t.len(), hit)
	}
	if result.Head < 0 {
		m.scan(ctx, t, 0, t.len(), hit)
	}
	return result
}
func (v result) selection(query string) cursor {
	n := v.length
	if n == 0 {
		n = len(query)
	}
	return cursor{v.pos, v.pos + n}
}

func (a *app) toggleSearch(id commandID) {
	a.cancelScan()
	switch id {
	case matchCase:
		a.options.IgnoreCase = !a.options.IgnoreCase
	case wholeWord:
		a.options.WholeWord = !a.options.WholeWord
	case regularExpression:
		a.options.Regexp = !a.options.Regexp
	}
	if !a.quick {
		a.scheduleSearch()
	}
	if !a.findOpen() && !a.searchFocused() {
		label := "Case sensitive"
		if a.options.IgnoreCase {
			label = "Ignore case"
		}
		if a.options.WholeWord {
			label += " · Whole words"
		}
		if id == regularExpression {
			label = "Project search: plain text"
			if a.options.Regexp {
				label = "Project search: regular expressions"
			}
		}
		a.message(label)
	}
	a.paint = true
}

const searchControlsHeight = 29

func (a *app) searchFilters() box {
	// Opening the first preview adds a status bar. Keep the results under the pointer.
	if a.quick || a.search.text == "" && !a.replacingProject() || a.h-statusHeight-a.barHeight() < 135 {
		return box{}
	}
	row := a.searchRow()
	return box{0, row.y + row.h + a.changesHeader(), a.Width - 1, a.replaceRowHeight() + searchControlsHeight}
}

// The options below the replacement field.
func (a *app) searchStrip() box {
	row := a.searchFilters()
	if row.h > 0 {
		row.y += row.h - searchControlsHeight
		row.h = searchControlsHeight
	}
	return row
}

type searchFilter struct {
	box
	id   commandID
	icon symbol
	on   bool
}

// Use the same boxes for drawing, hover and clicks. Fill the row down to
// the line below it, like the buttons above a comparison.
func (a *app) searchFilterButtons() [3]searchFilter {
	row := a.searchStrip()
	filters := [3]searchFilter{
		{id: matchCase, icon: iconMatchCase, on: !a.options.IgnoreCase},
		{id: wholeWord, icon: iconWholeWord, on: a.options.WholeWord},
		{id: regularExpression, icon: iconRegexp, on: a.options.Regexp},
	}
	if row.h > 0 {
		for i := range filters {
			filters[i].box = box{row.w - (len(filters)-i)*32, row.y, 32, row.h - 1}
		}
	}
	return filters
}

// Up and down arrows beside the options, while there are matches to visit.
func (a *app) searchSteps() box {
	row := a.searchStrip()
	if row.h == 0 || a.sidebarResults() != &a.resultList || a.quickResults || a.matchCount == 0 {
		return box{}
	}
	const width = 56
	x := a.searchFilterButtons()[0].x - width
	if x < 0 {
		return box{}
	}
	return box{x, row.y, width, row.h - 1}
}

func (a *app) searchFooterHeight() int {
	_, detail := a.searchDetail()
	return detail
}
func (a *app) drawSearchOptions() {
	row := a.searchFilters()
	if row.h == 0 {
		return
	}
	y := a.searchStrip().y
	if v, h := a.searchDetail(); h > 0 {
		a.drawSearchDetail(v, a.contentBottom()-h, h)
	}
	a.clip = row
	a.fill(0, row.y, a.Width-1, row.h, a.top)
	a.drawReplaceRow()
	a.clip = row
	a.fill(0, y+searchControlsHeight-1, a.Width-1, 1, a.border)
	filters := a.searchFilterButtons()
	for _, f := range filters {
		a.toolIcon(f.box, f.icon, a.overSidebar(f.box), f.on)
	}
	right := filters[0].x
	if steps := a.searchSteps(); steps.w > 0 {
		right = steps.x
		for i, symbol := range []symbol{iconUp, iconDown} {
			b := box{steps.x + i*steps.w/2, steps.y, steps.w / 2, steps.h}
			a.toolIcon(b, symbol, a.overSidebar(b), false)
		}
	}
	if view := a.sidebarResults(); view != nil && !view.quickResults && !a.searchBusy() {
		total := matchLabel(view.matchCount)
		if 12+a.width(&a.small, total)+10 > right {
			total = strconv.Itoa(view.matchCount)
		}
		if 12+a.width(&a.small, total)+10 <= right {
			a.note(12, y+19, total, a.dim)
		}
	}
	a.full()
}

func matchLabel(n int) string {
	if n == 1 {
		return "1 match"
	}
	return strconv.Itoa(n) + " matches"
}

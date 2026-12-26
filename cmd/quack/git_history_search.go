package main

import (
	"context"
	"path/filepath"
	"strings"
	"time"
)

// All queries use the graph's tip snapshot, even if a fetch completes
// between pages. The loader publishes it once before it starts the walk.
type historySource struct {
	ready chan struct{}
	refs  map[string][]historyRef
	err   error
}

type historyQuery struct{ author, path, text string }

func parseHistoryQuery(s string) historyQuery {
	var q historyQuery
	var words []string
	for len(s) > 0 {
		quoted := false
		end := len(s)
		for i, r := range s {
			if r == '"' {
				quoted = !quoted
			}
			if !quoted && (r == ' ' || r == '\t' || r == '\n') {
				end = i
				break
			}
		}
		part := s[:end]
		s = strings.TrimSpace(s[end:])
		if part == "" {
			continue
		}
		value := strings.ReplaceAll(part, "\"", "")
		switch {
		case strings.HasPrefix(value, "author:"):
			q.author = strings.ToLower(value[7:])
		case strings.HasPrefix(value, "file:"):
			q.path = filepath.ToSlash(value[5:])
		default:
			words = append(words, value)
		}
	}
	q.text = strings.ToLower(strings.Join(words, " "))
	return q
}
func (q historyQuery) matches(c historyCommit, message string) bool {
	author := strings.ToLower(c.author)
	return strings.Contains(author, q.author) && (q.text == "" || strings.HasPrefix(c.id, q.text) || strings.Contains(author, q.text) || strings.Contains(strings.ToLower(message), q.text))
}

func (a *app) historyField() *input {
	h := a.history
	if h == nil || h.file != "" || h.inspect != nil || a.searchMode() || a.searchFocused() {
		return nil
	}
	return h.query
}

func (a *app) updateHistoryQuery() {
	h := a.history
	graph := h.root()
	graph.base = h.base
	if h != graph {
		h.cancel()
	}
	if p := h.pending; p != nil && p != graph {
		p.cancel()
	}
	h.pending = nil
	a.stopScroll()
	a.paint = true
	next := graph
	if strings.TrimSpace(h.query.text) != "" {
		next = a.searchHistory(graph)
	}
	if !next.loading || len(next.rows) > 0 {
		a.showHistory(h, next)
	} else if next != h {
		next.labelAt = time.Now().Add(historyHold)
		h.pending = next
	}
}

// The X clears the text first. With nothing to clear it closes the history
// and returns to the view the search covered.
func (a *app) clearHistorySearch() {
	h := a.history
	if h.query.text != "" {
		h.query.set("")
		a.updateHistoryQuery()
		return
	}
	a.closeHistory()
	if h.returnChanges {
		a.toggleGitView()
		return
	}
	a.focus = "code"
	if a.graphPanelOpen() {
		a.focus = "graph"
	}
}

func (a *app) searchHistory(graph *gitHistory) *gitHistory {
	query := strings.TrimSpace(graph.query.text)
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan historyBatch)
	next := make(chan struct{}, 1)
	start := time.Now().Add(100 * time.Millisecond) // debounce typing before the search
	go func(root string) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(start)):
		}
		last, err := streamHistory(ctx, root, graph.head, next, ch, nil, graph.source, query)
		last.err, last.done = err, true
		select {
		case ch <- last:
		case <-ctx.Done():
		}
	}(a.root)
	return &gitHistory{match: matchOptions{IgnoreCase: true}.compile(parseHistoryQuery(query).text), graph: graph, source: graph.source, query: graph.query, base: graph.base, branch: graph.branch, head: graph.head,
		selected: -1, total: -1, cancel: cancel, loading: true, labelAt: time.Now().Add(historyHold), result: ch, next: next}
}

func (a *app) historyFieldKey(e event) bool {
	if e.ctrl && !e.shift && !e.alt && e.key == "F" && a.focus == "graph" {
		a.openHistorySearch()
		return true
	}
	f := a.historyField()
	if f == nil {
		return false
	}
	if e.ctrl && !e.shift && e.key == "F" && (a.focus == "tree" || a.focus == "historyQuery") {
		a.focus = "historyQuery"
		f.selectAll()
		return true
	}
	if e.key == "Escape" && (a.focus == "historyQuery" || a.focus == "tree" && (a.history.graph != nil || a.history.pending != nil)) {
		f.set("")
		a.updateHistoryQuery()
		a.focus = "tree"
		return true
	}
	if a.focus != "historyQuery" {
		return false
	}
	if e.ctrl && (e.key == "Q" || e.key == "P" || e.key == "Tab" || e.key == "R" || e.shift && (e.key == "G" || e.key == "F" || e.key == "H")) {
		return false
	}
	switch e.key {
	case "Up", "Down", "PageDown", "PageUp", "Return", "Keypad Enter":
		a.historyKey(e)
	case "Tab":
		a.focus = "tree"
	default:
		before := f.text
		f.key(e)
		a.fieldChanged(f, before)
	}
	return true
}

func (a *app) drawHistorySearch(row box, f *input) {
	field := a.searchBox()
	mid := row.y + row.h/2
	if a.showSearchIcon() {
		a.icon(iconSearch, row.x+18, mid, a.blue)
	}
	a.drawSearchClear(mid, a.hoverSearchClear())
	a.inputBox(f, field, "Search history", a.focus == "historyQuery")
	a.fill(0, row.y+row.h-1, a.Width, 1, a.border)
	if a.focus == "historyQuery" {
		a.fill(row.x, row.y+row.h-2, row.w, 2, a.blue)
	}
}

package main

// Paint only visible segments. Lex a short line with its full context so
// a wrap in a string, identifier, or comment never starts a new token.
func (a *app) wrappedDrawCodePane(list scrollList, d *document, edge, right int) {
	w := a.wrapGrid()
	side := 0
	p := a.revision
	if p != nil && d == p.draft {
		side = 1
	}
	t := d.root
	active := d == a.doc()
	act := t.prefix(d.main().Head).lines
	x0 := edge + a.documentGutter(d)
	pane := box{edge + 1, list.top(), right - edge - 1, list.height}
	a.shiftY = list.shift(a.scale)
	origin := list.origin()
	first, last := list.index(list.top()-1), min(list.count-1, list.index(list.top()+list.height))
	kind, _ := d.languageFor(a.paneName(d))
	var problems map[int]*diagnosticRow
	var colors map[int]*semanticLine
	if a.lsp != nil && a.lsp.diagnostics.doc == d && a.lsp.diagnostics.version == d.version {
		lo, _ := w.index.source(first)
		hi, _ := w.index.source(last)
		problems = a.lsp.diagnostics.visible(a.plainSourceLine(lo), a.plainSourceLine(hi), d.indent.size())
		if sem := a.lsp.semantic; sem != nil && a.lsp.diagnostics.name == a.activeName() {
			colors = sem.rows
		}
	}
	q := a.search.text
	if a.quick {
		q = ""
	}
	find := a.findOpen() && active
	var target, selected cursor
	if find {
		target = a.matchSummary().target
		selected = cursor{d.main().lo(), d.main().hi()}
		if a.findFocused() && !target.empty() {
			act = t.prefix(target.lo()).lines
		}
		q = a.field.text
	}
	m := a.textMatcher(q)
	if !find {
		m = a.searchMatcher()
	}
	var guides guideRun
	var selection selectionRun
	var state syntax
	var full []byte
	previousLine := -1
	for row := first; row <= last; row++ {
		s := w.segment(row, side)
		y := origin + row*a.lh
		baseline := y + a.codeBaseline(a.Font)
		a.clip = pane
		if p != nil && p.hides(side == 1, s.base) {
			continue
		}
		if !s.valid {
			if p != nil {
				a.drawRevisionGap(p, s.base, y, baseline, pane, x0, scrollShift{})
			} else if w.open != nil {
				a.hunkRow(s.base, y, baseline, scrollShift{})
			}
			continue
		}
		x := x0 + s.indent*a.cw
		if s.virtual {
			color, icon, num := a.red, iconMinus, w.open.old+s.base-w.open.line-1
			if p != nil {
				color, icon, num = a.gitNew, iconPlus, s.line
			}
			a.fill(pane.x, y, pane.w, a.lh, color.opacity(33))
			if p == nil && a.changes.pick.selected(s.base) {
				a.fill(pane.x, y, pane.w, a.lh, a.selection)
			}
			if s.sub == 0 {
				a.icon(icon, x0-8, y+a.lh/2, color)
				if a.prefs.LineNumbers {
					a.lineNumberAt(x0, num, baseline, color, false)
				}
			}
			rowKind := kind
			if p != nil {
				rowKind, _ = p.draft.languageFor(p.rightPath)
			}
			a.codeText(s.t.read(s.from, s.to), x, x, baseline, s.size, syntax{kind: rowKind}, s.sub == 0)
			continue
		}
		line := s.line
		num := a.muted
		if active && line == act {
			num = a.fg
			if a.prefs.HighlightLine && !(find && a.findFocused()) && (p == nil || p.hunkAt(s.base) == nil) {
				a.fill(pane.x, y, pane.w, a.lh, a.lineBG)
			}
		}
		var replacement cursor
		if p != nil {
			if h := p.hunkAt(s.base); h != nil {
				num = a.drawRevisionMark(p, h, side == 1, y, pane, x0, s.sub == 0)
				replacement = p.replacement(h, side == 1)
				if p.picked != nil && p.picked.side(side == 1)[line] {
					a.fill(pane.x, y, pane.w, a.lh, a.selection)
				}
			}
		} else if h := w.open; h != nil && line >= h.line && line < h.line+h.added {
			a.fill(pane.x, y, pane.w, a.lh, a.gitNew.opacity(33))
			if a.changes.pick.selected(s.base) {
				a.fill(pane.x, y, pane.w, a.lh, a.selection)
			}
			if s.sub == 0 {
				a.icon(iconPlus, x0-8, y+a.lh/2, a.gitNew)
			}
			num = a.gitNew
		}
		issues := problems[line]
		if issues != nil {
			num = a.diagnosticColor(issues.spans[0].item.Severity)
			a.fill(pane.x, y, pane.w, a.lh, num.opacity(20))
		}
		if s.sub == 0 && a.prefs.LineNumbers {
			if p != nil && p.split && p.stacked {
				a.drawStackedNumbers(p, x0, s.base, baseline, num)
			} else {
				a.lineNumberAt(x0, line, baseline, num, line == t.lines()-1 && d.src != nil && d.src.ready != nil)
			}
		}
		if previousLine != line {
			previousLine = line
			state = a.codeSyntax(d, kind, line)
			full = nil
			if s.end-s.left <= syntaxLineLimit {
				full = t.read(s.left, s.end)
			}
		}
		var b []byte
		if full != nil {
			// The line can be shorter on disk than when it was measured.
			b = full[min(len(full), s.from-s.left):min(len(full), s.to-s.left)]
		} else {
			b = t.read(s.from, s.to)
		}
		rtl := hebrewLayout(b, s.size)
		cs := d.visibleCursors(s.from, s.to)
		width := s.cells(s.to)
		a.clip = box{x0 - 2, pane.y, right - x0 + 2, pane.h}
		if !replacement.empty() {
			a.drawReplacement(s.selection(replacement).shifted(-s.indent), rtl, x, y, num)
		}
		for _, c := range cs {
			if c.empty() || c.hi() <= s.from || c.lo() > s.to {
				continue
			}
			above, span, below := selection.wrappedSpans(w, side, row, s, c)
			rtl.spans(span, func(part selectionSpan) { a.drawSelection(x, y, above, part, below) })
		}
		if a.prefs.IndentGuides {
			if s.sub == 0 {
				a.drawGuides(x0, y, s.size, guides.levels(t, s.left, s.from, s.size, b))
			} else {
				a.drawGuides(x0, y, s.size, s.indent/s.size)
			}
		}
		if q != "" {
			from, buf := s.left, full
			if buf == nil {
				// A hit can begin or end on another row.
				reach := min(m.span(), 4<<10)
				from = max(s.left, s.from-reach)
				buf = t.read(from, min(s.end, s.to+reach))
			}
			j, limit := 0, len(buf)
			if find && a.finder.selection {
				j = max(0, d.main().lo()-from)
				limit = min(limit, d.main().hi()-from)
			}
			for j < limit {
				k, end := m.next(buf, j)
				if k < 0 || end > limit {
					break
				}
				j = end
				hit := cursor{from + k, from + end}
				if hit.lo() >= s.to {
					break
				}
				if hit.hi() <= s.from || (m.word || m.options.Regexp && full == nil) && !m.matches(t, hit) {
					continue
				}
				rtl.spans(selectionSpan{s.cells(max(s.from, hit.lo())), s.cells(min(s.to, hit.hi()))}, func(part selectionSpan) {
					start, length := x+part.left*a.cw, (part.right-part.left)*a.cw
					a.drawMatch(start, y, length, hit == selected, hit == target)
				})
			}
		}
		if active && !a.linkedSymbol.empty() {
			a.underlineSymbol(x, baseline, s.selection(a.linkedSymbol).shifted(-s.indent), rtl)
		}
		shift := -s.cells(s.left)
		start, buf, offset := x, b, s.from-s.left
		originCol := 0
		if full != nil {
			// Lex from the start of the source line, but reflect only
			// the visible fragment of a phrase crossing a soft edge.
			start, buf, offset = x-shift*a.cw, full, 0
			originCol = shift
			for i := range rtl {
				rtl[i].left += shift
				rtl[i].right += shift
			}
		}
		a.clip = box{x, pane.y, max(0, min(right-x, width*a.cw)), pane.h}
		glyphs := len(a.list)
		next := a.drawCodeRow(row*2+side, buf, start, x, baseline, s.size, state, offset, colors[line], rtl)
		a.colorMatches(glyphs)
		if d.syntax != nil && full != nil && s.to == s.end {
			d.syntax.remember(line+1, next)
		}
		if issues != nil {
			endX := right
			if s.to < s.end {
				endX = min(right, x+width*a.cw)
			}
			a.clip.w = max(0, endX-x)
			a.drawDiagnostics(issues, line, x-shift*a.cw, endX, y, s.cells(s.end)+shift)
		}
		a.clip = pane
		if active && a.focus == "code" && a.caretFocused() {
			for _, c := range cs {
				if s.contains(c.Head, w.previous[c.Head]) {
					a.drawCaret(x+(rtl.edge(originCol+s.cells(c.Head))-originCol)*a.cw, y, a.lh, c == d.main())
				}
			}
		}
		if !d.readOnly && (a.prefs.FileBlame && s.sub == 0 || a.prefs.LineBlame && active && line == act && s.to == s.end) {
			inline := a.prefs.LineBlame && active && line == act && issues == nil && s.to == s.end
			a.drawBlame(d, line, y, edge, x+width*a.cw, right, inline)
		}
	}
	if p == nil {
		a.drawMarkers(list)
	}
	a.shiftY = scrollShift{}
	a.full()
}

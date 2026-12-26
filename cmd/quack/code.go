package main

import (
	"bytes"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var keywords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("if else for while do loop return switch case default break continue goto in of as import from export package namespace using use include require let var const type struct interface class extends implements enum new delete void function func fn def async await yield throw throws try catch finally except raise then end local match select range go defer chan map pub public private protected static union operator sizeof template abstract override this self super mut impl where trait mod pass lambda with elif None true false null nil undefined True False not and or is typeof instanceof string bool int int64 uint byte float32 float64 number char double auto") {
		m[w] = true
	}
	return m
}()

func ident(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '$' || c >= 128
}
func digit(c byte) bool { return c >= '0' && c <= '9' }

// Line-local tokens intentionally tolerate incomplete code. Work is bounded
// to the visible columns, even on a minified bundle.
func (a *palette) token(b []byte) (int, ink) {
	c := b[0]
	if c == '#' || c == '/' && len(b) > 1 && (b[1] == '/' || b[1] == '*') {
		return len(b), a.muted
	}
	if c == '\'' || c == '"' || c == 96 {
		for i := 1; i < len(b); i++ {
			if b[i] == '\\' {
				i++
			} else if b[i] == c {
				return i + 1, a.green
			}
		}
		return len(b), a.green
	}
	if ident(c) {
		i := 1
		for i < len(b) && (ident(b[i]) || digit(b[i])) {
			i++
		}
		if keywords[string(b[:i])] {
			return i, a.purple
		}
		if i < len(b) && b[i] == '(' {
			return i, a.function
		}
		if c >= 'A' && c <= 'Z' {
			return i, a.teal
		}
		return i, a.fg
	}
	if digit(c) {
		i := 1
		for i < len(b) && (digit(b[i]) || b[i] == '.' || ident(b[i])) {
			i++
		}
		return i, a.gold
	}
	if bytes.IndexByte([]byte("+-*/%!=&|:<>?"), c) >= 0 {
		return 1, a.teal
	}
	return 1, a.dim
}

// Keep the duck and its click target centered even when the Git status
// bar appears after the first frame.
func (a *app) projectDuckArea() box {
	x := a.Width + (a.w-a.Width)/2
	y, _ := a.startTop()
	return box{x - projectDuckSize/2, y, projectDuckSize, projectDuckSize}
}

// The top of the duck, moved up if that makes room for a tip at the end.
func (a *app) startTop() (y int, tip bool) {
	bottom := a.h - statusHeight
	y = (a.barHeight()+bottom)/2 - 52 - projectDuckSize/2
	high := bottom - tipMargin - tipRows*tipRow - keyRow - a.startActionsTop() - len(startActions)*keyRow
	if high < a.barHeight()+8 {
		return y, false
	}
	return min(y, high), true
}

// Where a tip goes, one empty row below the actions.
func (a *app) startTip() (box, bool) {
	_, show := a.startTop()
	w := min(480, a.w-a.Width-24)
	last := a.startActionBox(len(startActions) - 1)
	return box{last.x + (last.w-w)/2, last.y + 2*keyRow, w, tipRows * tipRow}, show && w > 0
}

// The actions below the duck, while no file is open.
var startActions = [...]struct {
	region     editorRegion
	label, key string
}{
	{editorOpenFile, "Open file", "Ctrl+P"},
	{editorSearchProject, "Search project", "Ctrl+Shift+F"},
	{editorCommands, "Command palette", "Ctrl+Shift+P"},
}

// A short window has no room for the project name and path above them.
func (a *app) startHeadings() (name, path bool) {
	h := a.h - a.barHeight()
	return a.root != "" && h > 330, a.root != "" && h > 410
}

// Room for the copy icon beside the path, which stays centered without it.
const startCopyWidth = 24

// The project path below its name, and its click target. The target covers the
// icon too, so moving onto the icon keeps it on screen.
func (a *app) startPath() (string, box) {
	if _, show := a.startHeadings(); !show {
		return "", box{}
	}
	duck := a.projectDuckArea()
	path := a.fitName(&a.ui, a.root, min(480, a.w-a.Width-2*startCopyWidth-8))
	w := a.width(&a.ui, path)
	return path, box{duck.x + duck.w/2 - w/2, duck.y + duck.h + 41, w + startCopyWidth, 24}
}

func (a *app) drawStartPath(over bool) {
	path, b := a.startPath()
	copied := !a.rootCopied.IsZero()
	color := a.dim
	if over {
		color = a.fg
	}
	a.text(b.x, b.y+16, path, color)
	if !over && !copied {
		return
	}
	icon, color := a.copyIcon(over, copied)
	right := b.x + b.w
	a.icon(icon, right-startCopyWidth/2+2, b.y+b.h/2, color)
	// A narrow window only has room for the check.
	if copied && right+4+a.width(&a.small, "Copied") <= a.w-8 {
		a.note(right+4, b.y+16, "Copied", color)
	}
}

func (a *app) copyRoot() {
	if !copyText(a.root) {
		a.copyFailed("path")
		return
	}
	a.rootCopied = time.Now().Add(time.Second)
	a.paint = true
}

func (a *app) tickRootCopy(now time.Time) {
	if !a.rootCopied.IsZero() && !now.Before(a.rootCopied) {
		a.rootCopied = time.Time{}
		a.paint = true
	}
}

// How far the actions start below the top of the duck.
func (a *app) startActionsTop() int {
	y := projectDuckSize + 10
	name, path := a.startHeadings()
	if name {
		y += 37
	}
	if path {
		y += 32
	}
	return y
}

func (a *app) startActionBox(i int) box {
	duck := a.projectDuckArea()
	w := min(300, a.w-a.Width-20)
	return box{duck.x + (duck.w-w)/2, duck.y + a.startActionsTop() + i*keyRow, w, keyRow}
}

func (a *app) codeView() {
	a.refreshSymbolLink()
	a.blame.hits = a.blame.hits[:0]
	if p := a.page(); p != nil {
		a.drawPage(p)
		return
	}
	if o := a.overview(); o != nil {
		a.drawOverview(o)
		return
	}
	if v := a.inspection(); v != nil && a.revision == nil {
		if v.busy() {
			if v.labelAt.IsZero() {
				a.drawEditorLoading()
			}
		} else {
			a.note(a.Width+14, a.barHeight()+28, a.fitName(&a.small, v.note, a.w-a.Width-25), a.dim)
		}
		return
	}
	topBar := a.barHeight()
	d := a.doc()
	if p := a.revision; p != nil && p.old == nil {
		if p.labelAt.IsZero() {
			a.drawEditorLoading()
		}
		return
	}
	if d == nil {
		if t := a.current(); t != nil {
			if t.merges() {
				if a.loading.merge && a.loading.mergeAt.IsZero() {
					a.drawEditorLoading()
				}
			} else if t.diff != nil {
				a.note(a.Width+14, topBar+28, a.fitName(&a.small, "Select this tab again to load its changes", a.w-a.Width-25), a.dim)
			} else if t.missing {
				a.missingFilePanel(t, a.editorBottom())
			}
			return
		}
		duck := a.projectDuckArea()
		x := duck.x + duck.w/2
		a.logo(iconProjectDuck, x, duck.y+duck.h/2)
		y := duck.y + duck.h
		showName, showPath := a.startHeadings()
		if showName {
			name := a.fitName(&a.heading, filepath.Base(a.root), min(380, a.w-a.Width-40))
			a.label(&a.heading, x-a.width(&a.heading, name)/2, y+34, name, a.fg)
		}
		region := outsideEditor
		if a.focused && a.drag == "" && !a.confirming() {
			region = a.editorRegion(a.mx, a.my)
		}
		if showPath {
			a.drawStartPath(region == editorRootPath)
		}
		for i, v := range startActions {
			b := a.startActionBox(i)
			over := region == v.region
			a.commandRow(b, b.x+10, v.label, a.shortcutLabel(v.key), over, false, over && a.link.start == v.region)
		}
		a.drawTip()
		return
	}
	if d.binary() {
		a.hexView(d)
		return
	}
	s := a.editorList()
	if d.src.ready == nil {
		s.bound()
	}
	if p := a.revision; p != nil {
		a.drawRevisionBar(p)
		edge, right := a.revisionPane(false)
		a.drawCodePane(s, p.old, edge, right)
		if p.split {
			edge, right = a.revisionPane(true)
			a.drawCodePane(s, p.draft, edge, right)
		}
		if p.split && !p.stacked {
			mid := edge
			a.full()
			a.fill(mid, topBar, 1, a.editorBottom()-topBar, a.border)
		}
	} else {
		if a.workBar() {
			a.drawWorkBar()
		}
		if a.changes.open != nil {
			d.row = a.changes.sourceRow()
		}
		a.drawCodePane(s, d, a.Width, a.codeRight())
	}
	a.finishEditor(s)
}

func (a *app) plainDrawCodePane(s scrollList, d *document, edge, right int) {
	t := d.root
	size := d.indent.size()
	topBar := s.top()
	x0 := edge + a.documentGutter(d)
	columns := a.documentColumns(d, right-x0)
	if d.src.ready == nil {
		columns.bound()
	}
	active := d == a.doc()
	p := a.revision
	var gaps lineGaps
	if p != nil {
		gaps = p.gaps(d == p.draft)
	}
	a.shiftY = s.shift(a.scale)
	origin := s.origin()
	horizontal := columns.shift(a.scale)
	scrollX := horizontal.logical
	leftCol := max(0, scrollX/a.cw)
	cols := (right-x0)/a.cw + 2
	pane := box{edge + 1, topBar, right - edge - 1, s.height}
	textPane := box{x0 - 2, topBar, right - x0 + 2, s.height}
	a.clip = pane
	q := a.search.text
	if a.quick {
		q = ""
	}
	find := a.findOpen() && active
	var target, selected cursor
	at := d.main().Head
	if find {
		target = a.matchSummary().target
		selected = cursor{d.main().lo(), d.main().hi()}
		if a.findFocused() && !target.empty() {
			at = target.lo()
		}
		q = a.field.text
	}
	m := a.textMatcher(q)
	if !find {
		m = a.searchMatcher()
	}
	act := t.prefix(at).lines
	// Allow one pixel either side for fractional scroll at the clip edge.
	h := a.changes.open
	sourceLine := h.sourceLine
	if p != nil {
		sourceLine = gaps.source
	}
	firstRow := s.index(topBar - 1)
	var problems map[int]*diagnosticRow
	var colors map[int]*semanticLine
	if a.lsp != nil && a.lsp.diagnostics.doc == d && a.lsp.diagnostics.version == d.version {
		problems = a.lsp.diagnostics.visible(sourceLine(firstRow), sourceLine(s.index(topBar+s.height)), size)
		if semantic := a.lsp.semantic; semantic != nil && a.lsp.diagnostics.name == a.activeName() {
			colors = semantic.rows
		}
	}
	kind, _ := d.languageFor(a.paneName(d))
	state := a.codeSyntax(d, kind, sourceLine(firstRow))
	var guides guideRun
	var selection selectionRun
	showGuides := a.prefs.IndentGuides && leftCol < guideLevels*size
	for row := firstRow; row < s.count; row++ {
		y := origin + row*a.lh
		if y > topBar+s.height {
			break
		}
		baseline := y + a.codeBaseline(a.Font)
		line := sourceLine(row)
		if p != nil && p.hides(d == p.draft, row) {
			continue
		}
		if p != nil && (gaps.view(line) != row || line >= t.lines()) {
			a.drawRevisionGap(p, row, y, baseline, pane, x0, horizontal)
			continue
		}
		if p == nil && row != h.viewRow(line) {
			a.hunkRow(row, y, baseline, horizontal)
			continue
		}
		num := a.muted
		if active && line == act {
			num = a.fg
			// While typing in Find the target is the place to look.
			// Changed lines keep one fill per kind of change.
			if a.prefs.HighlightLine && !(find && a.findFocused()) && (p == nil || p.hunkAt(row) == nil) {
				a.fill(pane.x, y, pane.w, a.lh, a.lineBG)
			}
		}
		if h != nil && line >= h.line && line < h.line+h.added {
			a.fill(a.Width+1, y, a.w-a.Width, a.lh, a.gitNew.opacity(33))
			if a.changes.pick.selected(row) {
				a.fill(a.Width+1, y, a.w-a.Width, a.lh, a.selection)
			}
			a.icon(iconPlus, a.markerX(), y+a.lh/2, a.gitNew)
			num = a.gitNew
		}
		var replacement cursor
		if p != nil {
			if change := p.hunkAt(row); change != nil {
				num = a.drawRevisionMark(p, change, d == p.draft, y, pane, x0, true)
				replacement = p.replacement(change, d == p.draft)
				if p.picked != nil && p.picked.side(d == p.draft)[line] {
					a.fill(pane.x, y, pane.w, a.lh, a.selection)
				}
			}
		}
		var issues *diagnosticRow
		if problems != nil {
			issues = problems[line]
		}
		if issues != nil {
			num = a.diagnosticColor(issues.spans[0].item.Severity)
			a.fill(a.Width+1, y, right-a.Width-1, a.lh, num.opacity(20))
		}
		if a.prefs.LineNumbers {
			if p != nil && p.split && p.stacked {
				a.drawStackedNumbers(p, x0, row, baseline, num)
			} else {
				a.lineNumberAt(x0, line, baseline, num, line == t.lines()-1 && d.src.ready != nil)
			}
		}
		left := t.start(line)
		end := t.end(line)
		startCol := t.prefix(left).cells(size)
		a.shiftX = horizontal
		a.clip = textPane
		// Finish short lines even when partially hidden, so horizontal
		// scrolling cannot change the syntax of the next row.
		context := d.syntax != nil && end-left <= syntaxLineLimit
		from := left
		var b []byte
		var rtl hebrewRuns
		if context || t != nil && t.widths.mayHaveUnicode && end-left <= maxDirectionalLine {
			b = t.read(left, end)
			rtl = hebrewLayout(b, size)
		} else {
			from, b = t.visibleText(line, left, end, leftCol, cols, size)
		}
		if !replacement.empty() {
			a.drawReplacement(t.selectedCells(replacement, left, end, size), rtl, x0-scrollX, y, num)
		}
		cs := d.visibleCursors(from, from+len(b))
		for _, c := range cs {
			if c.empty() || c.hi() <= left || c.lo() > end {
				continue
			}
			above, span, below := selection.spans(t, h, c, line, left, end, size)
			rtl.spans(span, func(part selectionSpan) {
				a.drawSelection(x0-scrollX, y, above, part, below)
			})
		}
		if showGuides {
			depth := guides.levels(t, left, from, size, b)
			a.drawGuides(x0-scrollX, y, size, depth)
		}
		x := x0 + (t.prefix(from).cells(size)-startCol)*a.cw - scrollX
		if len(q) > 0 {
			j, limit := 0, len(b)
			if find && a.finder.selection {
				j = max(0, d.main().lo()-from)
				limit = min(limit, d.main().hi()-from)
			}
			measured, first := 0, 0
			for j < limit {
				k, after := m.next(b, j)
				if k < 0 || after > limit {
					break
				}
				if m.options.Regexp && (from > left || from+len(b) < end) && !m.matches(t, cursor{from + k, from + after}) {
					j = after
					continue
				}
				if m.word && (k == 0 && from > left || after == len(b) && from+after < end) && !m.matches(t, cursor{from + k, from + after}) {
					j = after
					continue
				}
				first += measure(b[measured:k]).cells(size)
				width := measure(b[k:after]).cells(size)
				rtl.spans(selectionSpan{first, first + width}, func(part selectionSpan) {
					start, w := x+part.left*a.cw, (part.right-part.left)*a.cw
					hit := cursor{from + k, from + after}
					a.drawMatch(start, y, w, hit == selected, hit == target)
				})
				first += width
				measured, j = after, after
			}
		}
		if active && !a.linkedSymbol.empty() {
			a.underlineSymbol(x0-scrollX, baseline, t.selectedCells(a.linkedSymbol, left, end, size), rtl)
		}
		glyphs := len(a.list)
		next := a.drawCodeRow(line, b, x, x0, baseline, size, state, from-left, colors[line], rtl)
		a.colorMatches(glyphs)
		if issues != nil {
			a.drawDiagnostics(issues, line, x0-scrollX, right, y, t.prefix(end).cells(size)-startCol)
		}
		if d.syntax != nil {
			if context {
				state = next
			}
			d.syntax.remember(line+1, state)
		}
		if active && a.focus == "code" && a.caretFocused() {
			for _, c := range cs {
				if c.Head >= left && c.Head <= end {
					a.drawCaret(x0+rtl.edge(t.prefix(c.Head).cells(size)-startCol)*a.cw-scrollX, y, a.lh, c == d.main())
				}
			}
		}
		a.shiftX = scrollShift{}
		a.clip = pane
		if !d.readOnly && (a.prefs.FileBlame || a.prefs.LineBlame && active && line == act) {
			inline := a.prefs.LineBlame && active && line == act && issues == nil
			endX := 0
			if inline {
				endX = x0 - scrollX + (t.prefix(end).cells(size)-startCol)*a.cw
			}
			a.drawBlame(d, line, y, edge, endX, right, inline)
		}
	}
	if p == nil {
		a.drawMarkers(s)
	}
	a.shiftY = scrollShift{}
	if horizontal.physical > 0 {
		fade := min(1, float64(horizontal.physical)/float64(a.px(24)))
		a.editorShadow(textPane, 1, fade)
	}
	a.full()
}

// Cast a shadow from the text clip to the right or from the minimap to
// the left. Work in physical pixels for a smooth falloff at fractional DPI.
func (p *painter) editorShadow(edge box, dx int, fade float64) {
	b := p.rect(edge)
	if dx < 0 {
		b.x--
	}
	w, strength := p.px(12), 108
	if p.bg > 0x808080 {
		strength = 40
	}
	strength = int(float64(strength)*fade + 0.5)
	for i := w; i > 0; i-- {
		alpha := uint8((strength*i*i + w*w/2) / (w * w))
		p.emit(b.x, b.y, 1, b.h, -1, 0, ink(0).opacity(alpha))
		b.x += dx
	}
}

func (a *app) finishEditor(s scrollList) {
	a.shiftY = scrollShift{}
	a.full()
	if s.minimap {
		a.drawMinimap(s)
	} else {
		active := a.editorRegion(a.mx, a.my) == editorScrollbar || a.drag == "scroll"
		a.drawScrollbar(s, a.w, active)
		if p := a.revision; p != nil && p.split && a.prefs.Minimap {
			a.drawSplitMarks(s, p)
		}
	}
}

func (a *app) editorThumbColor(active bool) ink {
	if active {
		return a.muted
	}
	return a.border
}

// Allow some syntax context to the left of the viewport. Four bytes per
// cell cover ordinary UTF-8 but joined emoji can exceed that budget.
func (t *tree) visibleText(line, start, end, leftCol, cols, size int) (int, []byte) {
	if leftCol > 24 {
		start = t.offset(line, leftCol-24, size)
	}
	to := min(end, start+4*(cols+32))
	b := t.read(start, to)
	if to < end && !asciiOnly(b) {
		if stop := t.offset(line, leftCol+cols+8, size); stop > to {
			b = t.read(start, stop)
		}
	}
	return start, b
}

func (a *app) lineNumber(line, baseline int, color ink, indexing bool) {
	a.lineNumberAt(a.codeX(), line, baseline, color, indexing)
}
func (a *app) lineNumberAt(x0, line, baseline int, color ink, indexing bool) {
	var digits [24]byte
	str := string(strconv.AppendInt(digits[:0], int64(line+1), 10))
	if indexing {
		str = "…"
	}
	x := x0 - 18 - len(str)*a.cw
	for _, c := range str {
		a.char(&a.code, c, x, baseline, color)
		x += a.cw
	}
}

func (a *app) codeText(b []byte, x, x0, baseline, size int, state syntax, lineStart bool) syntax {
	return a.styledCodeText(b, x, x0, baseline, size, state, lineStart, 0, nil, hebrewLayout(b, size))
}

func (a *app) styledCodeText(b []byte, x, x0, baseline, size int, state syntax, lineStart bool, offset int, colors *semanticLine, rtl hebrewRuns) syntax {
	// Shape across token boundaries (for example '-' and '>') without
	// skipping any lexer transitions. Only drawing consumes the extra bytes.
	i := 0
	span := 0
	end := offset + len(b)
	origin, right := x, a.clip.x+a.clip.w
	// A phrase can start offscreen. Draw through its logical end when
	// the last letters are visible at the left of the phrase.
	for _, run := range rtl {
		if origin+run.left*a.cw < right {
			right = max(right, origin+run.right*a.cw)
		}
	}
	for len(b) > 0 && (x < right || state.kind != plainCode || state.fence != 0) {
		n, color := state.next(a.palette, b, lineStart)
		if colors != nil && state.kind != plainCode {
			at := end - len(b)
			for span < len(colors.spans) && colors.spans[span].Start < at {
				span++
			}
			if span < len(colors.spans) {
				s := colors.spans[span]
				// Only replace complete identifiers. The lexer still owns
				// comments, quoted text, keywords and multiline transitions.
				if s.Start == at && s.End == at+n && ident(b[0]) && (color == a.fg || color == a.teal || color == a.function) {
					if !s.Function {
						color = a.teal
					} else if color != a.function && state.semanticCall(b[n:], color == a.teal) {
						color = a.function
					}
				}
			}
		}
		lineStart = false
		for i < n && x < right {
			rest := b[i:]
			l, cells, emoji := displayUnit(rest)
			if emoji {
				if x+2*a.cw > x0 && !a.drawEmoji(string(rest[:l]), x, a.drawY(baseline), a.px(2*a.cw), a.fontPx, color) {
					r, _ := utf8.DecodeRune(rest)
					a.char(&a.code, r, x, baseline, color)
				}
				i += l
				x += 2 * a.cw
				continue
			}
			if a.prefs.FontLigatures && !ident(rest[0]) {
				if l := operatorLen(rest); l > 0 && x+l*a.cw > x0 && a.drawOperator(rest[:l], x, baseline, color) {
					x += l * a.cw
					i += l
					continue
				}
			}
			r, runeLen := utf8.DecodeRune(rest)
			i += l
			if r == '\t' {
				x += size * a.cw
				continue
			}
			glyphX := x
			if len(rtl) > 0 {
				col := (x - origin) / a.cw
				for len(rtl) > 0 && rtl[0].right <= col {
					rtl = rtl[1:]
				}
				glyphX = origin + rtl.cell(col)*a.cw
			}
			if (r > 32 || r == 32 && l > 1) && glyphX >= x0-cells*a.cw {
				if l == runeLen && cells == 1 || !a.drawCluster(rest[:l], cells, glyphX, baseline, color) {
					a.char(&a.code, r, glyphX, baseline, color)
				}
			}
			x += cells * a.cw
		}
		i = max(0, i-n)
		b = b[n:]
	}
	return state
}

// matchInk recolors the text over a match once its row is drawn. Syntax
// colors, muted comments above all, cannot stay legible on a strong fill.
type matchInk struct {
	left, right int // physical pixels
	color       ink
}

// The outlined preview is where Find will land. Only the solid selection
// can be replaced immediately. Other hits keep their underline.
func (a *app) drawMatch(x, y, w int, selected, target bool) {
	if w <= 0 {
		return
	}
	text := a.fg
	switch {
	case selected:
		a.fill(x, y, w, a.lh, a.blue)
		text = a.bg
	case target:
		a.fill(x-2, y, w+4, a.lh, a.blue)
		a.fill(x, y+2, w, a.lh-4, a.previewFill())
	default:
		a.fill(x, y, w, a.lh, a.match)
		a.fill(x, y+a.lh-2, w, 2, a.gold)
	}
	a.matchInks = append(a.matchInks, matchInk{a.drawX(x), a.drawX(x + w), text})
}

// Work on the frame's glyphs, not the row cache, which keeps its syntax
// colors for when Find closes. Ligatures take the color under their center.
func (a *app) colorMatches(from int) {
	if len(a.matchInks) == 0 {
		return
	}
	// Filling the atlas can flush the frame partway through a row.
	for i := min(from, len(a.list)); i < len(a.list); i++ {
		q := &a.list[i]
		mid := int(q.x) + int(q.w)/2
		// The last fill is on top. A Find hit can cover a changed word.
		for j := len(a.matchInks) - 1; j >= 0; j-- {
			m := a.matchInks[j]
			if mid >= m.left && mid < m.right {
				q.color = m.color
				break
			}
		}
	}
	a.matchInks = a.matchInks[:0]
}

package main

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// The compact patch and the two read-only snapshots share a loader.
// Neither puts a document in the session or changes an open draft.
type reviewLine struct {
	sign byte
	line int
	text string
}

type reviewData struct {
	lines   []reviewLine
	info    string
	width   int
	added   int
	removed int
	preview *revisionPreview
}

type gitReview struct {
	wrap    *wrapLayout
	sub     int
	item    entry
	file    stagedFile
	loading chan reviewData
	labelAt time.Time
	cancel  context.CancelFunc
	reviewData
	row, col position
	diffPick
}

func makeReview(d gitDelta) reviewData {
	var data reviewData
	appendRow := func(sign byte, line int, s string) {
		s = strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")
		data.lines = append(data.lines, reviewLine{sign, line, s})
		switch sign {
		case '+':
			data.added++
		case '-':
			data.removed++
		}
		data.width = max(data.width, len(s)+3*strings.Count(s, "\t"))
	}
	// Keep three context lines on each side, joining overlapping ranges.
	end := 0
	for i, h := range d.hunks {
		if h.old+h.removed > len(d.before) || h.line+h.added > len(d.after) {
			return reviewData{info: errChangeMoved.Error()}
		}
		start := max(0, h.line-3)
		if start > end {
			appendRow('@', 0, "⋯")
			end = start
		}
		for ; end < h.line; end++ {
			appendRow(' ', end, d.after[end])
		}
		for n := h.old; n < h.old+h.removed; n++ {
			appendRow('-', n, d.before[n])
		}
		for n := h.line; n < h.line+h.added; n++ {
			appendRow('+', n, d.after[n])
		}
		end = h.line + h.added
		stop := min(len(d.after), end+3)
		if i+1 < len(d.hunks) {
			stop = min(stop, d.hunks[i+1].line)
		}
		for ; end < stop; end++ {
			appendRow(' ', end, d.after[end])
		}
	}
	if len(data.lines) == 0 {
		data.info = "No changed text lines"
	}
	return data
}

func (a *app) gitPreviewOpen() bool {
	return a.page() != nil || a.revision != nil || a.inspection() != nil || a.review != nil || a.syncUI.editor != nil
}

// Hide the underlying document from editor commands while the diff owns the pane.
func (a *app) doc() *document {
	if a.syncUI.editor != nil || a.page() != nil {
		return nil
	}
	if p := a.revision; p != nil {
		if p.right {
			return p.draft
		}
		return p.old
	}
	if a.review != nil || a.inspection() != nil {
		return nil
	}
	return a.session.doc()
}

func (a *app) reviewFile(e entry) (stagedFile, bool) {
	if e.staged {
		f, ok := a.git.staged[e.name]
		return f, ok
	}
	m := a.git.paths[e.name]
	return stagedFile{before: m.index, oldMode: m.indexMode, kind: gitDeleted}, m.work == gitDeleted
}

func (a *app) closeReview() {
	if r := a.review; r != nil {
		r.cancel()
		a.closeRevision()
		a.review = nil
		a.bindEditor()
		a.stopScroll()
		if a.focus == "review" || a.focus == "code" {
			a.focus = "tree"
		}
		if a.drag == "reviewSelect" || a.drag == "reviewScroll" {
			a.drag = ""
		}
		a.paint = true
	}
}

func (a *app) refreshReview() {
	if r := a.review; r != nil {
		if f, ok := a.reviewFile(r.item); !ok {
			a.closeReview()
		} else if f != r.file {
			reading := a.focus == "review" || a.focus == "code"
			a.openReview(r.item)
			if reading {
				a.focus = "review"
			}
		}
	}
}

func (a *app) openReview(e entry) {
	if !a.leaveMerge() {
		return
	}
	a.closeReview()
	a.closeRevision()
	a.endComparison()
	a.closeHunk()
	a.changes.stop()
	a.changes = diffTracker{}
	if a.lsp != nil {
		a.dismissHover()
	}
	f, ok := a.reviewFile(e)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	ch := make(chan reviewData, 1)
	a.review = &gitReview{item: e, file: f, loading: ch, labelAt: gitProgressDeadline(), cancel: cancel, diffPick: diffPick{anchor: -1, head: -1}}
	a.hold.wait(a.review.labelAt)
	a.paint = true
	split := !a.prefs.GitGutter
	go func(root string) {
		defer cancel()
		d, err := stagedDelta(ctx, root, f)
		if err != nil {
			ch <- reviewData{info: err.Error()}
			return
		}
		if !split || len(d.hunks) == 0 {
			ch <- makeReview(d)
			return
		}
		left, right := "HEAD", "Staged"
		if !e.staged {
			left, right = "Staged", "Deleted"
		}
		p, err := snapshotComparison(f, d, e.name, left, right)
		if err != nil {
			ch <- reviewData{info: err.Error()}
			return
		}
		ch <- reviewData{preview: p}
	}(a.root)
}

// Both snapshots stay outside the session. Use Git's hunk boundaries so the
// exact same lines can be selected here and in the compact staged view.
func snapshotComparison(f stagedFile, d gitDelta, name, left, right string) (*revisionPreview, error) {
	old, err := revisionDocument([]byte(strings.Join(d.before, "")))
	if err != nil {
		return nil, err
	}
	next, err := revisionDocument([]byte(strings.Join(d.after, "")))
	if err != nil {
		return nil, err
	}
	from := f.from
	if from == "" {
		from = name
	}
	p := &revisionPreview{draft: next, snapshot: next.root, split: true, leftTitle: left + " · " + from, rightTitle: right + " · " + name, leftPath: from, rightPath: name}
	p.install(revisionResult{old: old, hunks: d.hunks})
	if len(d.hunks) > 0 {
		// Start navigation at the change already shown in the viewport.
		h := &p.hunks[0]
		p.row = position(max(0, p.changeRow(h)-3))
		p.right = h.removed == 0
		old.set(point(old.root.start(h.old)))
		next.set(point(next.root.start(h.line)))
	}
	return p, nil
}

func (a *app) reviewFocus() string {
	if a.revision != nil {
		return "code"
	}
	return "review"
}

func (a *app) compactReview() bool { return a.review != nil && a.revision == nil }

func (a *app) pollReview() {
	if r := a.review; r != nil {
		select {
		case data := <-r.loading:
			r.reviewData, r.loading = data, nil
			if data.preview != nil {
				a.revision = data.preview
				a.bindEditor()
				if a.focus == "review" {
					a.focus = "code"
				}
			}
			a.paint = true
		default:
		}
	}
}

func (a *app) reviewList() scrollList {
	top := a.barHeight() + revisionBar
	s := scrollList{header: top, pos: &a.review.row, stride: a.lh, height: a.contentBottom() - top, count: len(a.review.lines), pad: codePad, motion: &a.wheel}
	if a.wrapEnabled(a.review.item.name) {
		return a.wrapPatch(s)
	}
	return s
}
func (a *app) reviewColumns() scrollList {
	return scrollList{pos: &a.review.col, stride: a.cw, height: a.w - a.Width - 100, count: a.review.width, motion: &a.horizontal}
}
func (r *gitReview) selection() *gitSelection {
	s := newGitSelection()
	for i, line := range r.lines {
		if !r.selected(i) {
			continue
		}
		switch line.sign {
		case '-':
			s.removed[line.line] = true
		case '+':
			s.added[line.line] = true
		}
	}
	if len(s.removed)+len(s.added) == 0 {
		return nil
	}
	return s
}

func (a *app) drawReview() {
	r := a.review
	s := a.reviewList()
	s.bound()
	top := a.barHeight()
	x := a.Width + 1
	w := a.w - x
	mid := (top + s.header) / 2
	a.drawComparisonHeading()
	label := "Staged · HEAD → Index"
	if !r.item.staged {
		label = "Unstaged · Deleted"
	}
	path := r.item.name
	if r.file.from != "" {
		path = r.file.from + " → " + path
	}
	a.icon(iconGitDiff, x+18, mid, a.dim)
	right := a.note(x+34, mid+4, label, a.blue) + 14
	a.note(right, mid+4, a.fitName(&a.small, path, max(0, a.diffViewBar().x-right-8)), a.fg)
	if len(r.lines) > 0 {
		a.drawDiffViews()
	}
	a.drawRevisionClose()
	a.clip = box{x, s.header, w, s.height}
	if r.loading != nil && r.labelAt.IsZero() {
		a.drawEditorLoading()
	} else if r.info != "" {
		info := r.info
		if len(r.lines) == 0 && r.file.oldMode != r.file.mode && r.file.oldMode != "" && r.file.mode != "" {
			info += " · " + r.file.oldMode + " → " + r.file.mode
		}
		a.note(x+18, s.header+26, info, a.dim)
	}
	a.shiftY = s.shift(a.scale)
	horizontal := a.reviewColumns()
	horizontal.bound()
	shift := horizontal.shift(a.scale)
	if r.wrap != nil {
		shift = scrollShift{}
	}
	kind := syntaxFor(r.item.name)
	for row := s.index(s.header - 1); row < s.count; row++ {
		y := s.origin() + row*s.stride
		i, sub := r.source(row)
		if y >= a.contentBottom() {
			break
		}
		line := r.lines[i]
		color := a.dim
		switch line.sign {
		case '-':
			color = a.red
		case '+':
			color = a.gitNew
		}
		if line.sign == '-' || line.sign == '+' {
			a.fill(x, y, w, s.stride, color.opacity(32))
		}
		if r.selected(i) {
			a.fill(x, y, w, s.stride, a.selection)
		}
		if line.sign == '@' {
			a.note(x+38, y+a.lh/2+4, "⋯", a.dim)
			continue
		}
		if sub == 0 {
			num := strconv.Itoa(line.line + 1)
			a.noteRight(x+54, y+a.lh/2+4, num, color)
			if line.sign != ' ' {
				a.note(x+63, y+a.lh/2+4, string(line.sign), color)
			}
		}
		left := x + 82
		if r.wrap != nil {
			if l := r.wrap.breaks(i, 0); l != nil {
				line.text = line.text[l.at(nil, 0, sub):l.at(nil, 0, sub+1)]
				left += l.pad(sub) * a.cw
			}
		}
		a.clip.x, a.clip.w = left, a.w-left-scrollW
		a.shiftX = shift
		a.codeText([]byte(line.text), left-shift.logical, left, y+a.codeBaseline(a.Font), 4, syntax{kind: kind}, true)
		a.shiftX = scrollShift{}
		a.clip.x, a.clip.w = x, w
	}
	a.shiftY = scrollShift{}
	a.drawScrollbar(s, a.w, a.drag == "reviewScroll" || a.mx >= a.w-scrollW)
	a.full()
}

func (a *app) reviewMouse(e event) bool {
	r := a.review
	if !a.compactReview() || a.drag != "" && a.drag != "reviewSelect" {
		return false
	}
	s := a.reviewList()
	row := min(s.index(e.y), s.count-1)
	i, sub := r.source(row)
	if a.drag == "reviewSelect" {
		if e.kind == evUp {
			a.drag = ""
		}
		if e.kind == evMouse && i >= 0 {
			r.head, r.sub = i, sub
			a.revealRow(s, row, 0)
			a.paint = true
		}
		return e.kind != evWheel
	}
	if e.x <= a.Width+splitGrab || e.y < a.barHeight() || e.y >= a.contentBottom() || e.kind == evWheel {
		return false
	}
	if e.kind == evMouse {
		if a.win != nil {
			icon := cursorArrow
			if a.overHeadingButton(e.x, e.y) {
				icon = cursorHand
			}
			a.win.pointer(icon)
		}
		a.paint = true
		return true
	}
	if e.kind != evDown {
		return false
	}
	a.focus, a.paint = "review", true
	if e.y < s.header {
		if view, ok := a.diffViewAt(e.x, e.y); ok && e.button == 1 && len(r.lines) > 0 {
			a.setDiffView(view)
		} else if a.revisionClose().has(e.x, e.y) && e.button == 1 {
			a.closeReview()
		}
		return true
	}
	if e.x >= a.w-scrollW && e.button == 1 {
		a.startDrag(s, e.y, "reviewScroll")
		return true
	}
	if s.index(e.y) >= s.count || e.y < s.origin() {
		return true
	}
	if e.ctrl && e.button == 1 {
		r.toggle(i)
		return true
	}
	if !(e.button == 3 && r.selected(i)) && (!e.shift || r.anchor < 0) {
		r.diffPick = diffPick{anchor: i, head: i}
	}
	if e.button == 1 {
		a.drag = "reviewSelect"
		r.head, r.sub = i, sub
	}
	if e.button == 3 {
		sel := r.selection()
		if sel != nil {
			a.gitMenu(e, r.item, sel, "")
		}
	}
	return true
}

func (a *app) reviewKey(e event) bool {
	r := a.review
	if !a.compactReview() || a.focus != "review" && a.focus != "code" {
		return false
	}
	if e.ctrl && (e.key == "Q" || e.key == "Tab" || e.key == "G" && e.shift || e.key == "P") || e.key == "F8" {
		return false
	}
	if e.key == "Escape" || e.ctrl && e.key == "W" {
		a.closeReview()
		return true
	}
	if len(r.lines) == 0 {
		return true
	}
	s := a.reviewList()
	i := r.head
	if r.wrap != nil && i >= 0 {
		i = r.wrap.index.view(i) + r.sub
	}
	switch e.key {
	case "A":
		if e.ctrl {
			r.diffPick = diffPick{anchor: 0, head: len(r.lines) - 1}
		}
		return true
	case "C":
		if e.ctrl && (r.head >= 0 || len(r.extra) > 0) {
			var text strings.Builder
			for j := range r.lines {
				if r.selected(j) && r.lines[j].sign != '@' {
					text.WriteString(r.lines[j].text + "\n")
				}
			}
			if !copyText(text.String()) {
				a.copyFailed("the text")
			}
		}
		return true
	case "Up":
		i--
	case "Down":
		i++
	case "Home":
		i = 0
	case "End":
		i = s.count - 1
	case "PageUp":
		i -= max(1, s.height/s.stride)
	case "PageDown":
		i += max(1, s.height/s.stride)
	case "Left", "Right":
		if r.wrap != nil {
			return true
		}
		step := 8
		if e.key == "Left" {
			step = -step
		}
		cols := a.reviewColumns()
		a.scrollTo(cols, cols.destination()+float64(step*a.cw))
		return true
	default:
		return true
	}
	i = clamp(i, 0, s.count-1)
	r.head, r.sub = r.source(i)
	if !e.shift || r.anchor < 0 {
		r.extra = nil
		r.anchor = r.head
	}
	a.revealRow(s, i, 1)
	return true
}

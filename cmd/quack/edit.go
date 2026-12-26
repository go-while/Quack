package main

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type cursor struct{ Anchor, Head int }

func point(p int) cursor     { return cursor{p, p} }
func (c cursor) lo() int     { return min(c.Anchor, c.Head) }
func (c cursor) hi() int     { return max(c.Anchor, c.Head) }
func (c cursor) empty() bool { return c.Head == c.Anchor }

type change struct {
	a, b int
	text string
}
type revision struct {
	packed []byte
	root   *tree
	carets []cursor
}
type document struct {
	wrap        *wrapLayout
	readOnly    bool // temporary Git revision, never a session tab
	capture     *macroState
	snippet     *snippetSession
	symbols     *symbolCache
	movements   []cursorStep
	autoPair    int
	cursorView  cursorIndex
	path        string
	src         *source
	disk        os.FileInfo
	root, saved *tree
	bom         bool // write a UTF-8 signature on the next save
	savedBOM    bool // the file on disk starts with one
	syntax      *syntaxCache
	language    detectedLanguage
	mapEdits    *mapEdits
	carets      []cursor
	undo, redo  []revision
	eol         string
	indent      indentation
	row, col    position
	hexCols     int // bytes per row, zero for text
	asciiColumn bool
	lastType    time.Time
	typedRun    cursor // contiguous insertion within the current undo group
	joinUndo    bool
	conflict    []delta
	version     uint64
	serial      uint64 // names the document in revisions for extensions
	pending     int
}

// The source keeps skipping the signature it was opened with, whatever
// the next save writes.
func (d *document) hasBOM() bool { return d.bom }

// Report whether the draft would write different bytes than the last save.
func (d *document) modified() bool { return d.root != d.saved || d.bom != d.savedBOM }

// Only whole-file operations include the signature. Selection, search and
// language-server offsets all start at the first editable byte.
func (t *tree) fileTree(bom bool) *tree {
	if !bom {
		return t
	}
	return join(leaf(region(inserted([]byte(utf8BOM)), 0, len(utf8BOM))), t)
}

func fileBytes(t *tree, bom bool) []byte {
	data := t.fileTree(bom)
	return data.read(0, data.len())
}

func (d *document) dirty() bool  { return d.modified() || len(d.conflict) > 0 }
func (d *document) binary() bool { return d != nil && d.hexCols != 0 }
func (d *document) close() {
	if d.src != nil && d.src.file != nil {
		d.src.file.close()
	}
}
func loadDoc(path string) (*document, error) {
	return loadDocument(path, false)
}
func loadDocument(path string, forceBinary bool) (*document, error) {
	return loadNamedDocument(path, path, forceBinary)
}
func loadNamedDocument(path, name string, forceBinary bool) (*document, error) {
	s, info, e := openSource(path, forceBinary)
	if e != nil {
		return nil, e
	}
	openReaders.Store(s.file, info)
	d := &document{path: name, src: s, disk: info, carets: []cursor{point(0)}, pending: -1}
	if s.binary {
		// A single raw piece supports byte reads and Find without line metadata.
		d.root = leaf(region(s, 0, s.size))
		d.saved, d.hexCols = d.root, hexRowSize
		return d, nil
	}
	t := leaf(region(s, 0, s.size))
	d.root, d.saved, d.eol = t, t, "\n"
	d.bom, d.savedBOM = s.skip != 0, s.skip != 0
	if t.lines() > 1 && t.at(t.start(1)-2) == '\r' {
		d.eol = "\r\n"
	}
	d.indent = d.detectIndent()
	return d, nil
}
func (d *document) pollIndex() (bool, error) {
	select {
	case res := <-d.src.indexResults():
		return true, d.installIndex(res)
	default:
		return false, nil
	}
}

func (d *document) installIndex(res indexResult) error {
	d.src.ready = nil
	if res.err != nil {
		return res.err
	}
	d.src.pageIndex = res.pageIndex
	cache := make(map[*tree]*tree)
	// Undo revisions share most of their subtrees. Only pieces reaching
	// the newly indexed tail need new measurements.
	var fix func(*tree) *tree
	fix = func(t *tree) *tree {
		if t == nil {
			return nil
		}
		if v := cache[t]; v != nil {
			return v
		}
		left, right := fix(t.left), fix(t.right)
		p := t.p
		v := t
		if p.src == d.src && p.hi > initialPages*pageSize {
			p = region(p.src, p.lo, p.hi)
			v = node(left, p, right, t.priority)
		} else if left != t.left || right != t.right {
			v = node(left, p, right, t.priority)
		}
		cache[t] = v
		return v
	}
	d.root = fix(d.root)
	d.saved = fix(d.saved)
	for _, stack := range [][]revision{d.undo, d.redo} {
		for i := range stack {
			stack[i].root = fix(stack[i].root)
		}
	}
	// The editor bounds the restored scroll position on the next draw,
	// including any fractional row used to align the last line.
	return nil
}

func (d *document) main() cursor { return d.carets[len(d.carets)-1] }
func (d *document) set(c cursor) {
	d.cursorView = cursorIndex{}
	d.carets = []cursor{c}
	d.lastType = time.Time{}
}
func (d *document) snapshot() revision {
	if len(d.carets) >= 256 {
		return revision{root: d.root, packed: packCursors(d.carets)}
	}
	return revision{root: d.root, carets: append([]cursor(nil), d.carets...)}
}

const undoDebounce = 500 * time.Millisecond

// History stores the state before each step. The live document holds the
// end of the current step until the next edit or undo snapshots it. Check
// the rolling deadline on edits so idle editors never need a timer.
func debounceUndo(last *time.Time, local bool) bool {
	if !local {
		*last = time.Time{}
		return false
	}
	now := time.Now()
	join := now.Sub(*last) < undoDebounce
	*last = now
	return join
}

func (d *document) history(redo bool) {
	if d.readOnly {
		return
	}
	from, to := &d.undo, &d.redo
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	*to = append(*to, d.snapshot())
	prev := (*from)[len(*from)-1]
	// A new edit can discard redo while this backing array stays live.
	(*from)[len(*from)-1] = revision{}
	*from = (*from)[:len(*from)-1]
	d.root = prev.root
	d.snippet = nil
	d.mapEdits = nil
	d.carets = prev.carets
	if len(prev.packed) > 0 {
		d.carets = unpackCursors(prev.packed)
	}
	d.cursorView = cursorIndex{}
	d.autoPair = 0
	d.movements = nil
	d.symbols = nil
	d.version++
	d.lastType = time.Time{}
}
func (d *document) apply(ops []change, typing bool) {
	if d.readOnly || len(ops) == 0 {
		return
	}
	for i := 1; i < len(ops); i++ {
		if ops[i].a < ops[i-1].a {
			sort.SliceStable(ops, func(i, j int) bool { return ops[i].a < ops[j].a })
			break
		}
	}
	valid := ops[:0]
	for _, o := range ops {
		if o.a < 0 || o.a > o.b || o.b > d.root.len() {
			continue
		}
		if d.binary() && o.b-o.a != len(o.text) {
			continue
		}
		if len(valid) > 0 {
			q := &valid[len(valid)-1]
			if o.a < q.b || o.a == q.a {
				if !d.binary() {
					q.b = max(q.b, o.b)
				}
				continue
			}
		}
		valid = append(valid, o)
	}
	if len(valid) == 0 {
		return
	}
	continuing := debounceUndo(&d.lastType, typing) && len(valid) == len(d.carets)
	if !d.joinUndo && !continuing {
		d.undo = append(d.undo, d.snapshot())
		if len(d.undo) > 1500 {
			d.undo = slices.Delete(d.undo, 0, 200)
		}
	}
	d.redo = nil
	next := make([]cursor, len(valid))
	shift := 0
	for i, o := range valid {
		next[i] = point(o.a + shift + len(o.text))
		shift += len(o.text) - (o.b - o.a)
	}
	if d.capture != nil && len(valid) == 1 {
		d.recordEdit(valid[0])
	}
	if d.snippet != nil && !d.snippet.update(valid) {
		d.snippet = nil
	}
	old := d.root
	if typing && len(valid) == 1 && valid[0].a == valid[0].b && len(valid[0].text) == 1 && valid[0].text[0] < utf8.RuneSelf {
		d.appendKey(valid[0], continuing)
	} else {
		d.typedRun = cursor{}
		d.root = old.replaceMany(valid)
	}
	d.cursorView = cursorIndex{}
	d.trackMapEdit(old, valid)
	if d.wrap != nil {
		d.wrap.edited(old, d.root, valid)
	}
	d.carets = next
	d.autoPair = 0
	d.movements = nil
	d.symbols = nil
	d.version++
}

// Keep a short run of typing in one piece instead of retaining a source
// and tree node for every byte. Older snapshots must stay immutable.
func (d *document) appendKey(op change, continuing bool) {
	run := d.typedRun
	n := run.Head - run.Anchor
	if continuing && run.Head == op.a && n > 0 && n < 128 && d.root.asciiRange(run.Anchor, op.a) {
		b := make([]byte, n+1)
		copy(b, d.root.read(run.Anchor, run.Head))
		b[n] = op.text[0]
		d.root = d.root.replaceBytes(run.Anchor, run.Head, b)
		d.typedRun.Head++
		return
	}
	d.root = d.root.replace(op.a, op.b, op.text)
	d.typedRun = cursor{op.a, op.a + 1}
}

// apply sorts by byte position. Preserve insertion order for cursors
// added above an existing one, including when Ctrl+U follows typing.
func (d *document) applyCarets(ops []change, typing bool) {
	var order map[int]int
	for i := 1; i < len(ops); i++ {
		if ops[i].a < ops[i-1].a {
			order = make(map[int]int, len(ops))
			for j, op := range ops {
				order[op.a] = j
			}
			break
		}
	}
	d.apply(ops, typing)
	if order != nil && len(d.carets) == len(ops) {
		next := make([]cursor, len(ops))
		for i, op := range ops {
			next[order[op.a]] = d.carets[i]
		}
		d.carets = next
	}
}

func (d *document) typeText(s string, typing bool) {
	if d.binary() {
		return
	}
	t := d.root
	ops := make([]change, 0, len(d.carets))
	back := 0
	auto := false
	const openers, closers = "([{'\"\x60", ")]}'\"\x60"
	pair := typing && len(s) == 1 && d.canPair(s[0])
	if pair && len(d.carets) > 1 {
		if i := strings.Index(openers, s); i >= 0 {
			end := string(closers[i])
			// apply keeps one text where selections overlap, so each of
			// them gets the pair around their whole range.
			ops = ops[:len(d.carets)]
			for _, r := range d.editRanges(uppercase) {
				lo, hi := r.first, r.last+1
				text := s + string(t.read(lo, hi)) + end
				for _, i := range r.indices {
					ops[i] = change{lo, hi, text}
				}
			}
			d.applyCarets(ops, true)
			for j, c := range d.carets {
				d.carets[j] = point(c.Head - 1)
			}
			return
		}
	}
	if pair && len(d.carets) == 1 {
		c := d.main()
		if c.empty() && strings.Contains(closers, s) && t.at(c.Head) == s[0] {
			d.cursorView = cursorIndex{}
			d.carets[0] = point(c.Head + 1)
			return
		}
		if i := strings.Index(openers, s); i >= 0 {
			end := string(closers[i])
			if !c.empty() || c.Head == t.len() || strings.ContainsRune(" \t\r\n)}],;", rune(t.at(c.Head))) {
				auto = c.empty()
				s += string(t.read(c.lo(), c.hi())) + end
				back = 1
			}
		}
	}
	for _, c := range d.carets {
		text := s
		if s == "\n" {
			start := t.start(t.prefix(c.lo()).lines)
			line := t.read(start, min(c.lo(), start+4096))
			n := len(line) - len(bytes.TrimLeft(line, " \t"))
			indent := d.indent.leading(string(line[:n]))
			text = d.eol + indent
			if strings.ContainsRune("{[(", rune(t.at(c.lo()-1))) {
				text += d.indent.unit()
				if len(d.carets) == 1 && strings.ContainsRune("}])", rune(t.at(c.hi()))) {
					text += d.eol + indent
					back = len(d.eol) + len(indent)
				}
			}
		}
		ops = append(ops, change{c.lo(), c.hi(), text})
	}
	d.applyCarets(ops, typing)
	if back > 0 {
		d.carets[0] = point(d.main().Head - back)
		if auto {
			d.autoPair = d.main().Head
		}
	}
}
func word(c rune) bool { return c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c) }
func (t *tree) kind(i int) int {
	r, _ := utf8.DecodeRune(t.read(i, i+4))
	return wordKind(r)
}

func wordKind(r rune) int {
	if word(r) {
		return 1
	}
	if unicode.IsSpace(r) {
		return 0
	}
	return 2
}

// Word selection, deletion and navigation use the same boundaries in both the
// piece tree and the small, single-line input buffers.
type wordText interface {
	len() int
	kind(int) int
	prev(int) int
	next(int) int
}

// A run contains only whitespace, word characters or punctuation.
// Deletion stops at its edge. Navigation also skips adjacent whitespace.
func runStart(t wordText, i, start int) int {
	k := t.kind(i)
	for i > start {
		p := t.prev(i)
		if t.kind(p) != k {
			break
		}
		i = p
	}
	return i
}
func runEnd(t wordText, i, end int) int {
	k := t.kind(i)
	for i < end && t.kind(i) == k {
		i = t.next(i)
	}
	return i
}
func wordLeft(t wordText, i int) int {
	for i > 0 && t.kind(t.prev(i)) == 0 {
		i = t.prev(i)
	}
	return runStart(t, t.prev(i), 0)
}
func wordRight(t wordText, i int) int {
	i = runEnd(t, i, t.len())
	for i < t.len() && t.kind(i) == 0 {
		i = t.next(i)
	}
	return i
}
func wordAt(t wordText, i int) cursor {
	if i == t.len() || (t.kind(i) != 1 && t.kind(t.prev(i)) == 1) {
		i = t.prev(i)
	}
	return cursor{runStart(t, i, 0), runEnd(t, i, t.len())}
}
func (d *document) erase(back, byWord bool) {
	var ops []change
	changed := false
	t := d.root
	if byWord {
		name := macroWordRight
		if back {
			name = macroWordLeft
		}
		defer d.recordCommand(name)()
	}
	for _, c := range d.carets {
		a, b := c.lo(), c.hi()
		if a == b {
			if back {
				if byWord {
					a = runStart(t, t.prev(a), 0)
				} else {
					if a != 0 && a == d.autoPair && len(d.carets) == 1 {
						b = t.next(b)
					}
					a = t.prev(a)
				}
			} else if byWord {
				b = runEnd(t, b, t.len())
			} else {
				b = t.next(b)
			}
		}
		changed = changed || a != b
		// Keep a cursor with nothing to delete next to the ones that have.
		ops = append(ops, change{a, b, ""})
	}
	if changed && !d.binary() {
		d.applyCarets(ops, true)
	}
}
func (d *document) selection() string {
	var ss []string
	for _, c := range d.carets {
		if !c.empty() {
			ss = append(ss, string(d.root.read(c.lo(), c.hi())))
		}
	}
	return strings.Join(ss, d.eol)
}
func (d *document) commentMarkers() (string, string) {
	kind, _ := d.languageFor(d.path)
	switch kind {
	case htmlCode, markdown:
		return "<!-- ", " -->"
	case cssCode:
		return "/* ", " */"
	case plainCode:
		if strings.HasSuffix(strings.ToLower(d.path), ".conf") {
			return "# ", ""
		}
		return "// ", ""
	case jsCode, tsCode, jsxCode, tsxCode:
		return "// ", ""
	case jsonCode:
		path := strings.ToLower(d.path)
		if !strings.HasSuffix(path, ".jsonc") && !strings.HasSuffix(path, ".json5") {
			return "", ""
		}
	}
	m := languages[kind].comments
	if m.line != "" {
		return m.line + " ", ""
	}
	if m.open != "" {
		return m.open + " ", " " + m.close
	}
	return "", ""
}

func (d *document) lineEdit(unindent, comment bool) error {
	t := d.root
	if !comment && !unindent {
		selected := false
		for _, c := range d.carets {
			selected = selected || !c.empty()
		}
		if !selected {
			d.typeText(d.indent.unit(), true)
			return nil
		}
	}
	prefix, suffix := d.indent.unit(), ""
	name := macroIndent
	if unindent {
		name = macroUnindent
	}
	if comment {
		name = macroComment
		prefix, suffix = d.commentMarkers()
		if prefix == "" {
			return errors.New("No comment syntax for this file")
		}
	}
	defer d.recordCommand(name)()
	// Line commands wait for the index too when they reach its open end.
	if d.src != nil && d.src.ready != nil {
		for _, c := range d.carets {
			if _, last := t.touchedLines(c); last >= t.lines()-1 {
				if err := d.installIndex(<-d.src.indexResults()); err != nil {
					return err
				}
				t = d.root
				break
			}
		}
	}
	var starts, ends []int
	seen := map[int]bool{}
	remove := comment
	for _, c := range d.carets {
		first, last := t.touchedLines(c)
		for line := first; line <= last; line++ {
			if seen[line] {
				continue
			}
			seen[line] = true
			a := t.start(line)
			if comment {
				for t.at(a) == ' ' || t.at(a) == '\t' {
					a++
				}
				end := t.end(line)
				if suffix != "" {
					if a == end {
						continue
					}
					ends = append(ends, end)
				}
				if end-a < len(prefix)+len(suffix) || string(t.read(a, a+len(prefix))) != prefix || suffix != "" && string(t.read(end-len(suffix), end)) != suffix {
					remove = false
				}
			}
			starts = append(starts, a)
		}
	}
	var ops []change
	for i, a := range starts {
		if remove {
			ops = append(ops, change{a, a + len(prefix), ""})
		} else if unindent {
			b := a
			if t.at(a) == '\t' {
				b++
			} else {
				for b < a+d.indent.size() && t.at(b) == ' ' {
					b++
				}
			}
			if b > a {
				ops = append(ops, change{a, b, ""})
			}
		} else {
			ops = append(ops, change{a, a, prefix})
		}
		if suffix != "" {
			end := ends[i]
			if remove {
				ops = append(ops, change{end - len(suffix), end, ""})
			} else {
				ops = append(ops, change{end, end, suffix})
			}
		}
	}
	d.applyLineEdits(ops)
	return nil
}

func (d *document) applyLineEdits(ops []change) {
	old := d.carets
	d.apply(ops, false)
	shifts := make([]int, len(ops)+1)
	for i, o := range ops {
		shifts[i+1] = shifts[i] + len(o.text) - (o.b - o.a)
	}
	translate := func(pos int) int {
		i := sort.Search(len(ops), func(i int) bool { return ops[i].a > pos })
		n := pos + shifts[i]
		if i > 0 && pos < ops[i-1].b {
			n += ops[i-1].b - pos
		}
		return n
	}
	for i, c := range old {
		old[i] = cursor{translate(c.Anchor), translate(c.Head)}
	}
	d.carets = old
}
func (d *document) nextOccurrence() error {
	c := d.main()
	if c.empty() {
		d.set(wordAt(d.root, c.Head))
		return nil
	}
	pattern := d.root.read(c.lo(), c.hi())
	hit := findNext(d.root, pattern, c.hi())
	if hit < 0 {
		return errors.New("no match")
	}
	for _, other := range d.carets {
		if other.lo() == hit {
			return nil
		}
	}
	d.carets = append(d.carets, cursor{hit, hit + len(pattern)})
	d.lastType = time.Time{}
	return nil
}

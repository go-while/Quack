package main

import (
	"slices"
	"strconv"
	"strings"
)

// An action of a context menu or a Git menu in the palette.
type menuAction struct {
	icon  symbol
	label string
	run   func()
	refs  []menuRef

	section  string    // heading of a group in the palette, a divider in a context menu
	note     string    // in the palette, at the right, like the time of the last fetch
	noteRefs []menuRef // inside the note
	opens    bool      // another menu or a question
	danger   bool      // loses work, here or on a server
	whole    string    // the full text, if the label is only one line of it
	rest     bool      // a line below the first one
}

// A branch, tag or commit ID inside a label, drawn as in the graph.
type menuRef struct {
	start, end      int
	color           ink
	commit, current bool
}

func choice(icon symbol, label string, run func()) menuAction {
	return menuAction{icon: icon, label: label, run: run}
}

func cancelChoice() menuAction { return choice(iconBack, "Cancel", nil) }
func closeChoice() menuAction  { return choice(iconBack, "Close", nil) }

// A box to tick. Choosing it opens the menu again with the new state.
func checkChoice(on bool, label string, run func()) menuAction {
	if on {
		return choice(iconChecked, label, run)
	}
	return choice(iconUnchecked, label, run)
}

func (v menuAction) checkbox() bool { return v.icon == iconChecked || v.icon == iconUnchecked }

func (v menuAction) noted(note string) menuAction {
	v.note, v.noteRefs = note, nil
	return v
}

// Use the label of another action as the note.
func (v menuAction) notedRef(note menuAction) menuAction {
	v.note, v.noteRefs = note.label, note.refs
	return v
}

func (v menuAction) more() menuAction {
	v.opens = true
	return v
}

func (v menuAction) risky() menuAction {
	v.danger = true
	return v
}

func section(name string, list ...menuAction) []menuAction {
	for i := range list {
		list[i].section = name
	}
	return list
}

// What typing in the palette searches.
func (v menuAction) text() string {
	if v.whole != "" {
		return v.whole
	}
	if v.note == "" {
		return v.label
	}
	return v.label + " · " + v.note
}

// The start of a text that counts most when typing: a branch in a list of
// remote ones is mostly looked up without the name of its remote.
func (v menuAction) name() string {
	if v.whole != "" {
		return v.whole
	}
	if v.icon == iconRemote && len(v.refs) == 1 && v.refs[0].end == len(v.label) {
		if _, branch, ok := strings.Cut(v.label, "/"); ok {
			return branch
		}
	}
	return v.label
}

// The room that the backgrounds of branches and tags add to a label.
func (v menuAction) badges() (width int) {
	for _, ref := range v.refs {
		if !ref.commit {
			width += 2 * historyBadgePad
		}
	}
	return width
}

// Text from a file, commit or server takes the place of a %s unchanged.
func plain(text string) string { return "=" + text }

// The name of a branch or tag, or the start of a commit ID.
func shortRef(ref string) string {
	if !strings.HasPrefix(ref, "refs/") {
		return ref[:min(7, len(ref))]
	}
	for _, prefix := range []string{"refs/heads/", "refs/remotes/", "refs/tags/"} {
		ref = strings.TrimPrefix(ref, prefix)
	}
	return ref
}

// The current branch, or the commit of a detached HEAD.
func (s syncSnapshot) current() string {
	switch {
	case s.Branch != "":
		return "refs/heads/" + s.Branch
	case s.Head != "":
		return s.Head
	}
	return plain("HEAD")
}

// Find what a short name stands for.
func (s syncSnapshot) named(name string) string {
	for _, prefix := range []string{"refs/heads/", "refs/remotes/", "refs/tags/"} {
		if s.Refs[prefix+name] != "" {
			return prefix + name
		}
	}
	return plain(name)
}

// Each %s in the label takes the short form of the next branch, tag or
// commit ID, or a plain text.
func (a *app) refAction(s syncSnapshot, icon symbol, label string, run func(), refs ...string) menuAction {
	return refChoice(s, func(ref string) ink { return a.graphColor(s, ref) }, icon, label, run, refs...)
}

// Long lists look up all the colors in one pass over the graph.
func (a *app) refChoices(s syncSnapshot) func(icon symbol, label string, run func(), refs ...string) menuAction {
	lanes := map[string]ink{}
	for _, list := range a.graphLists() {
		for h := list; h != nil; h = h.graph {
			for i := range h.rows {
				if id := h.rows[i].id; lanes[id] == 0 {
					lanes[id] = a.laneColor(h.rows[i].lane)
				}
			}
		}
	}
	color := func(ref string) ink {
		if strings.HasPrefix(ref, "refs/tags/") {
			return a.gold
		}
		if tint, ok := lanes[s.commit(ref)]; ok {
			return tint
		}
		return a.blue
	}
	return func(icon symbol, label string, run func(), refs ...string) menuAction {
		return refChoice(s, color, icon, label, run, refs...)
	}
}

func refChoice(s syncSnapshot, color func(string) ink, icon symbol, label string, run func(), refs ...string) menuAction {
	v := menuAction{icon: icon, run: run}
	for i, text := range strings.Split(label, "%s") {
		if i > 0 {
			name := refs[i-1]
			if text, ok := strings.CutPrefix(name, "="); ok {
				v.label += text
			} else {
				ref := menuRef{start: len(v.label), color: color(name), commit: !strings.HasPrefix(name, "refs/"), current: name == "refs/heads/"+s.Branch}
				v.label += shortRef(name)
				ref.end = len(v.label)
				v.refs = append(v.refs, ref)
			}
		}
		v.label += text
	}
	return v
}

func (s syncSnapshot) commit(ref string) string {
	if strings.HasPrefix(ref, "refs/") {
		return s.Refs[ref]
	}
	return ref
}

// The list on screen comes first. The others can be behind Git Changes or
// an open commit.
func (a *app) graphLists() []*gitHistory { return []*gitHistory{a.commits(), a.history, a.graph} }

// Branches and commit IDs take the color of the commit's lane. Those not
// loaded yet get the color of the first lane.
func (a *app) graphColor(s syncSnapshot, ref string) ink {
	if strings.HasPrefix(ref, "refs/tags/") {
		return a.gold
	}
	id := s.commit(ref)
	for _, list := range a.graphLists() {
		for h := list; h != nil; h = h.graph {
			for i := range h.rows {
				if h.rows[i].id == id {
					return a.laneColor(h.rows[i].lane)
				}
			}
		}
	}
	return a.blue
}

func (a *app) actionWidth(font *face, v menuAction) int { return a.width(font, v.label) + v.badges() }

// Shorten the widest parts first, so that a long commit message or branch
// leaves room for the names beside it.
func (a *app) fitAction(font *face, v menuAction, width int) menuAction {
	const least = 40
	if a.actionWidth(font, v) <= width {
		return v
	}
	if len(v.refs) == 0 { // mostly a path, which ends in what tells it apart
		v.label = a.fitName(font, v.label, width)
		return v
	}
	type part struct {
		text string
		ref  *menuRef
	}
	var parts []part
	at := 0
	for i := range v.refs {
		ref := &v.refs[i]
		parts = append(parts, part{v.label[at:ref.start], nil}, part{v.label[ref.start:ref.end], ref})
		at = ref.end
	}
	parts = append(parts, part{v.label[at:], nil})
	join := func() menuAction {
		w := v
		w.label, w.refs = "", nil
		for _, p := range parts {
			if p.ref != nil {
				ref := *p.ref
				ref.start, ref.end = len(w.label), len(w.label)+len(p.text)
				w.refs = append(w.refs, ref)
			}
			w.label += p.text
		}
		return w
	}
	for n := 0; n < 8; n++ {
		over := a.actionWidth(font, join()) - width
		if over <= 0 {
			break
		}
		widest, size := -1, least
		for i, p := range parts {
			if w := a.width(font, p.text); w > size && (p.ref == nil || !p.ref.commit) {
				widest, size = i, w
			}
		}
		if widest < 0 {
			break
		}
		p := &parts[widest]
		if p.ref == nil {
			p.text = a.fitLabel(font, p.text, max(least, size-over), ellipsisEnd)
		} else {
			p.text = a.fitName(font, p.text, max(least, size-over, size/2))
		}
	}
	if w := join(); a.actionWidth(font, w) <= width {
		return w
	}
	v.label, v.refs = a.fitName(font, v.label, width), nil
	return v
}

// Draw a label with its branches, tags and commit IDs, and return its end.
func (a *app) drawAction(font *face, v menuAction, x, mid, width int, fg ink) int {
	v = a.fitAction(font, v, width)
	baseline, height := mid+5, 20
	if font == &a.small {
		baseline, height = mid+4, 18
	}
	at, shift := 0, 0
	left := func(i int) int { return x + shift + a.width(font, v.label[:i]) }
	part := func(end int, color ink) {
		a.label(font, left(at), baseline, v.label[at:end], color)
		at = end
	}
	for _, ref := range v.refs {
		part(ref.start, fg)
		if ref.commit {
			part(ref.end, ref.color)
			continue
		}
		w := a.width(font, v.label[ref.start:ref.end]) + 2*historyBadgePad
		a.historyBadge(left(ref.start), mid, w, height, a.bg.mix(a.fg, 5), ref.color, ref.current)
		shift += historyBadgePad
		part(ref.end, ref.color)
		shift += historyBadgePad
	}
	part(len(v.label), fg)
	return left(at)
}

// Badges need more color to stand out from the selected row.
func strongRefs(refs []menuRef) []menuRef {
	refs = slices.Clone(refs)
	for i := range refs {
		refs[i].current = true
	}
	return refs
}

// A menu in the palette. The title stays above the list while typing
// filters it.
func (a *app) newMenu(title menuAction) *commandPalette {
	return &commandPalette{focus: a.focus, hint: title.label, title: title, prompt: "Type to filter"}
}

func (p *commandPalette) setMenu(items []menuAction) {
	p.menu, p.all = items, make([]command, len(items))
	for i, v := range items {
		p.all[i] = command{name: v.text(), key: strconv.Itoa(i), id: pickerChoice}
	}
}

// A question about rights or about what is sent. Lines of any length wrap, as
// nobody should agree to a text that they can't read.
func (a *app) askMenu(title menuAction, items ...menuAction) {
	a.syncMenu(title, items...)
	p := a.picker
	p.wraps, p.brief = items, false
	p.choose = func(i int) {
		if run := p.menu[i].run; run != nil {
			run()
		}
	}
}

// Wrap again when the window or its text changes size.
func (a *app) wrapMenu() {
	p := a.picker
	if p == nil || p.wraps == nil {
		return
	}
	// More lines can bring a scrollbar, which makes the rows narrower.
	key := [2]float64{float64(a.commandLayout().panel.w - 16 - commandTrack - menuText - 4), float64(a.scale)}
	if p.wrapped == key {
		return
	}
	p.wrapped = key
	item := func(row int) (n int) { // the item that a row belongs to
		if row < 0 || row >= len(p.matches) {
			return -1
		}
		at, _ := strconv.Atoi(p.matches[row].key)
		for _, v := range p.menu[:at+1] {
			if !v.rest {
				n++
			}
		}
		return n
	}
	was := item(p.selected)
	var list []menuAction
	for _, v := range p.wraps {
		text := v.label
		lines := a.wrapLabel(&a.ui, text, int(key[0]))
		for i, line := range lines {
			v.label, v.rest = line, i > 0
			if len(lines) > 1 {
				v.whole = text
			}
			list = append(list, v)
		}
	}
	p.setMenu(list)
	a.filterCommands()
	for i := range p.matches {
		if !p.heading(i) && item(i) == was {
			p.selected = i
			break
		}
	}
}

// Break at spaces, and inside a word that is wider than a line.
func (a *app) wrapLabel(font *face, text string, width int) (lines []string) {
	// Long README paragraphs must not remeasure the entire remainder for
	// each line. Keep the same fractional advances as the painted label.
	for len(text) > 0 {
		end, space, advance := 0, 0, 0
		for end < len(text) {
			n, w := a.labelUnit(font, text[end:])
			if text[end] == ' ' {
				space = end
			}
			if end > 0 && (advance+w+32)/64 > width {
				break
			}
			end += n
			advance += w
		}
		if end == len(text) {
			break
		}
		if space > 0 {
			end = space
		}
		lines = append(lines, text[:end])
		text = strings.TrimLeft(text[end:], " ")
	}
	if text != "" || lines == nil {
		lines = append(lines, text)
	}
	return lines
}

func (a *app) syncMenu(title menuAction, items ...menuAction) {
	if len(items) == 0 {
		a.message("No results")
		return
	}
	p := a.newMenu(title)
	// Typing brings back the field of a short menu.
	p.brief = len(items) < 8
	p.setMenu(items)
	p.choose = func(i int) {
		if items[i].run == nil {
			return
		}
		items[i].run()
		if next := a.picker; next != nil && next != p && items[i].checkbox() {
			// The box can add or remove rows above it.
			next.selected = max(next.selected, slices.IndexFunc(next.matches, func(c command) bool {
				v := next.action(c)
				return c.id == pickerChoice && v != nil && v.checkbox() && v.label == items[i].label
			}))
		}
	}
	a.showPicker(p)
}

func (a *app) syncInput(title menuAction, prompt, initial string, done func(string)) {
	p := a.newMenu(title)
	p.prompt, p.submit = prompt, done
	p.field.set(initial)
	p.field.selectAll()
	a.showPicker(p)
}

func (a *app) syncConfirm(action menuAction, ok func()) {
	action.run = ok
	a.syncMenu(choice(iconWarning, "Confirm", nil), cancelChoice(), action)
}

func (a *app) confirmName(action menuAction, name string, ok func()) {
	a.syncInput(action, "Type "+name+" to confirm", "", func(text string) {
		if text != name {
			a.message("Name does not match · canceled")
			return
		}
		ok()
	})
}

// List branches and tags in groups. Notes say more about some of them.
func (a *app) refMenu(s syncSnapshot, refs []string, note func(int) string, pick func(int)) []menuAction {
	add := a.refChoices(s)
	list := make([]menuAction, len(refs))
	for i, ref := range refs {
		i := i
		icon, group := iconBranch, "Local branches"
		if strings.HasPrefix(ref, "refs/remotes/") {
			icon, group = iconRemote, "Remote branches"
		} else if strings.HasPrefix(ref, "refs/tags/") {
			icon, group = iconTag, "Tags"
		}
		v := add(icon, "%s", func() { pick(i) }, ref)
		if note != nil {
			v.note = note(i)
		}
		v.section = group
		list[i] = v
	}
	return list
}

// Commits listed as "ID subject". Other lines are skipped.
func (a *app) commitMenu(s syncSnapshot, group string, lines []string) (list []menuAction) {
	add := a.refChoices(s)
	for _, line := range lines {
		id, subject, _ := strings.Cut(line, " ")
		if len(id) < 7 {
			continue
		}
		v := add(iconCommit, "%s  %s", func() {
			a.syncHistory(s)
			a.inspectCommit(id, 0, "", 0)
		}, id, plain(subject))
		v.section = group
		list = append(list, v)
	}
	return list
}

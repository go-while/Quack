package main

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// The list of an interactive rebase takes the place of the file tree until
// the rebase starts. Nothing changes in the repository before that.
type rebaseList struct {
	s                syncSnapshot
	base, onto, name string // name is empty when the commits stay in place
	rows             []*rebaseRow
	order            []*rebaseRow // as in the history
	selected         int
	row              position
	field            commitField
	text             *rebaseText // in the field
	inspected        string
}

type rebaseRow struct {
	rebaseCommit
	action string
	reword rebaseText
	squash rebaseText // for the commit and the ones squashed into it
}

type rebaseText struct {
	text   string
	edited bool
	from   []string // the commits whose messages it has
}

// rebaseRows marks the list among the sidebar panes.
const rebaseRows = -3

const (
	rebaseFocus   = "rebase"
	rebaseMessage = "rebaseMessage"
	rebaseNote    = 20
)

var rebaseActions = []struct {
	key, name, label string
	icon             symbol
}{
	{"P", "pick", "Pick · keep the commit", iconCheck},
	{"R", "reword", "Reword · change the message", iconRename},
	{"E", "edit", "Edit · stop to change the files", iconPencil},
	{"S", "squash", "Squash · join the commit above", iconMerge},
	{"F", "fixup", "Fixup · join, without the message", iconArrowUp},
	{"D", "drop", "Drop · remove the commit", iconTrash},
}

func newRebaseList(s syncSnapshot, base, onto, name string, commits []rebaseCommit) *rebaseList {
	if onto == base {
		name = ""
	}
	e := &rebaseList{s: s, base: base, onto: onto, name: name}
	for _, c := range commits {
		e.rows = append(e.rows, &rebaseRow{rebaseCommit: c, action: "pick", reword: rebaseText{text: c.message}})
	}
	e.order = slices.Clone(e.rows)
	return e
}

// The commit that a row is folded into, and the last row folded into that.
// Git asks for one message when any of them is squashed.
func (e *rebaseList) group(i int) (head, last int, squash bool) {
	if i < 0 || i >= len(e.rows) || e.rows[i].action == "drop" {
		return -1, -1, false
	}
	head = i
	for head >= 0 && (e.rows[head].action == "drop" || folds(e.rows[head].action)) {
		head--
	}
	if head < 0 {
		return -1, -1, false
	}
	last = head
	for j := head + 1; j < len(e.rows); j++ {
		switch action := e.rows[j].action; {
		case action == "drop":
			continue
		case !folds(action):
			return head, last, squash
		case action == "squash":
			squash = true
		}
		last = j
	}
	return head, last, squash
}

// Join the messages of a group. Once edited, only add the ones of commits
// that joined since.
func (e *rebaseList) joined(head, last int) *rebaseText {
	h := e.rows[head]
	first := h.message
	if h.action == "reword" {
		first = h.reword.text
	}
	texts, from := []string{first}, []string{h.id}
	for _, r := range e.rows[head+1 : last+1] {
		if r.action == "squash" {
			texts, from = append(texts, r.message), append(from, r.id)
		}
	}
	t := &h.squash
	if t.edited {
		// Take back what was added for a commit that left again.
		for i := len(t.from) - 1; i > 0; i-- {
			at := slices.IndexFunc(e.rows, func(r *rebaseRow) bool { return r.id == t.from[i] })
			if rest, ok := strings.CutSuffix(t.text, "\n\n"+e.rows[at].message); ok && !slices.Contains(from, t.from[i]) {
				t.text, t.from = rest, slices.Delete(t.from, i, i+1)
			}
		}
		for i, id := range from {
			if !slices.Contains(t.from, id) {
				t.text = strings.TrimSpace(t.text + "\n\n" + texts[i])
				t.from = append(t.from, id)
			}
		}
		return t
	}
	t.text, t.from = strings.Join(texts, "\n\n"), from
	return t
}

// The message that goes with the selected row, if it has one to write.
func (e *rebaseList) message() *rebaseText {
	head, last, squash := e.group(e.selected)
	switch {
	case head < 0:
		return nil
	case squash:
		return e.joined(head, last)
	case e.rows[e.selected].action == "reword":
		return &e.rows[e.selected].reword
	}
	return nil
}

func (e *rebaseList) keep() {
	if t := e.text; t != nil && t.text != e.field.text {
		t.text, t.edited = e.field.text, true
	}
}

// Every change to the rows can bring up another message.
func (e *rebaseList) change(fn func()) {
	e.keep()
	fn()
	t := e.message()
	if t != nil && (t != e.text || t.text != e.field.text) {
		e.field = commitField{}
		e.field.restore(t.text)
		e.field.multiline = true
	}
	e.text = t
}

func (e *rebaseList) steps() ([]rebaseStep, error) {
	e.keep()
	steps := make([]rebaseStep, len(e.rows))
	for i, r := range e.rows {
		steps[i] = rebaseStep{Action: r.action, ID: r.id}
	}
	if err := checkSteps(steps); err != nil {
		return nil, err
	}
	for i, r := range e.rows {
		if folds(r.action) || r.action == "drop" {
			continue
		}
		at, text := i, ""
		if _, last, squash := e.group(i); squash {
			at, text = last, e.joined(i, last).text
		} else if r.action == "reword" {
			text = r.reword.text
		} else {
			continue
		}
		if steps[at].Message = strings.TrimSpace(text); steps[at].Message == "" {
			return nil, errors.New("Write a message for " + r.id[:7])
		}
	}
	return steps, nil
}

// The first row that differs from the history. Everything from there on
// gets a new commit.
func (e *rebaseList) changed() int {
	e.keep()
	for i, r := range e.rows {
		if r != e.order[i] || r.action != "pick" {
			return i
		}
	}
	return len(e.rows)
}

func (e *rebaseList) published() (n int) {
	first := e.changed()
	if e.name != "" {
		first = 0
	}
	for _, r := range e.order[first:] {
		if r.published {
			n++
		}
	}
	return n
}

var errNothingToRebase = errors.New("Choose an action or change the order")

func (a *app) rebaseSteps() ([]rebaseStep, error) {
	e := a.rebase
	steps, err := e.steps()
	switch {
	case a.git.head != e.s.Head || a.git.branch != e.s.Branch:
		return nil, errors.New("The branch moved · start again")
	case err != nil:
		return nil, err
	case e.name == "" && e.changed() == len(e.rows):
		return nil, errNothingToRebase
	}
	return steps, nil
}

// Git Changes, search results and conflicts cover the list, like they cover
// the file tree.
func (a *app) rebaseShown() bool {
	return a.rebase != nil && a.settings == nil && a.gitView == nil && a.sidebarResults() == nil && !a.conflictsShown()
}

// Whether something else is on screen in place of the tree or a commit.
func (a *app) sidebarCovered() bool {
	return a.sidebarResults() != nil || a.rebaseShown() || a.viewShown()
}

func (a *app) openRebase(s syncSnapshot, name string, read func(context.Context) (base, onto string, err error), ready func()) {
	if e := a.rebase; e != nil && e.changed() < len(e.rows) {
		a.showRebase()
		a.message("Start or cancel this rebase first")
		return
	}
	if a.syncUI.recovery || s.Operation != "" {
		a.recoverMenu(s)
		return
	}
	if s.Branch == "" || s.Head == "" {
		a.message("Checkout a local branch first")
		return
	}
	a.syncTask("Reading commits", func(ctx context.Context) (func(), error) {
		base, onto, err := read(ctx)
		if err != nil {
			return nil, err
		}
		commits, err := readRebase(ctx, s, base)
		if err != nil {
			return nil, err
		}
		return func() {
			a.rebase = newRebaseList(s, base, onto, name, commits)
			a.showRebase()
			if ready != nil {
				ready()
			}
		}, nil
	})
}

func (a *app) showRebase() {
	a.closeGitView()
	a.clearSearch()
	a.stopScroll()
	a.focus, a.paint = rebaseFocus, true
}

// Go back to the parent of a commit and list everything since.
func (a *app) rebaseFrom(s syncSnapshot, id string) { a.rebaseCommit(s, id, "") }

// The same with an action already chosen for the commit. Squashing needs its
// parent in the list too, and so does dropping the last commit.
func (a *app) rebaseCommit(s syncSnapshot, id, action string) {
	a.openRebase(s, "", func(ctx context.Context) (string, string, error) {
		from, last := id, action == "drop" && id == s.Head
		if action == "squash" || last {
			from += "^"
		}
		out, err := gitRun(ctx, s.Root, "", "rev-list", "--parents", "-n1", from, "--")
		if err != nil && last && ctx.Err() == nil {
			err = errors.New("Keep at least one commit")
		}
		if err != nil {
			return "", "", err
		}
		ids := strings.Fields(out)
		if last && len(ids) > 2 {
			return "", "", errors.New("Reset to merge " + ids[0][:7] + " instead")
		}
		switch len(ids) {
		case 1:
			return "", "", nil
		case 2:
			return ids[1], ids[1], nil
		}
		return "", "", errors.New("Choose a commit after merge " + ids[0][:7])
	}, func() {
		e := a.rebase
		if i := slices.IndexFunc(e.rows, func(r *rebaseRow) bool { return r.id == id }); i >= 0 && action != "" {
			a.selectRebase(i)
			a.chooseRebase(action)
			a.inspectRebase()
		}
	})
}

// List the commits that a branch doesn't have, to replay them onto it.
func (a *app) rebaseSince(s syncSnapshot, g gitGoal) {
	a.openRebase(s, g.Name, func(ctx context.Context) (string, string, error) {
		base, err := gitRun(ctx, s.Root, "", "merge-base", s.Head, g.ID)
		if err != nil {
			return "", "", errors.New("Cannot find a common ancestor")
		}
		return base, g.ID, nil
	}, nil)
}

const recentCommits = 10

// Without a commit to start from, offer the ones that aren't pushed yet, or
// a few recent ones. Stop at a merge either way.
func (a *app) rebaseRecent(s syncSnapshot) {
	a.openRebase(s, "", func(ctx context.Context) (string, string, error) {
		out, err := gitRun(ctx, s.Root, "", "rev-list", "--first-parent", "--parents", "-n"+strconv.Itoa(maxRebase), s.Head, "--")
		if err != nil {
			return "", "", err
		}
		local, err := gitRun(ctx, s.Root, "", "rev-list", s.Head, "--not", "--remotes")
		if err != nil {
			return "", "", err
		}
		unpublished := map[string]bool{}
		for _, id := range strings.Fields(local) {
			unpublished[id] = true
		}
		base, some := s.Head, unpublished[s.Head] && len(s.Remotes) > 0
		for i, line := range strings.Split(out, "\n") {
			ids := strings.Fields(line)
			if len(ids) > 2 || some && !unpublished[ids[0]] || !some && i == recentCommits {
				break
			}
			if base = ""; len(ids) == 2 {
				base = ids[1]
			}
		}
		if base == s.Head {
			return "", "", errors.New("The last commit is a merge · nothing to rebase")
		}
		return base, base, nil
	}, nil)
}

func (a *app) startRebase() {
	e := a.rebase
	steps, err := a.rebaseSteps()
	if err != nil {
		a.message(err.Error())
		return
	}
	messages := make([]string, len(steps))
	for i, v := range steps {
		messages[i] = v.Message
	}
	for _, r := range e.rows {
		messages = append(messages, r.message)
	}
	g := gitGoal{Kind: "interactive", ID: e.onto, Name: e.name, Base: e.base, Steps: steps, Comment: commentChar(messages)}
	a.whenSynced(func() {
		a.planGoal(e.s, g, func(p pullPlan, _ rewrite) { a.applyPlan(p, p.strategy) })
	})
}

func (a *app) cancelRebase() {
	e := a.rebase
	if a.syncCanCancel() {
		a.syncUI.cancel()
		return
	}
	if e.changed() == len(e.rows) {
		a.closeRebase()
		return
	}
	a.syncConfirm(choice(iconTrash, "Discard this rebase list", nil).risky(), a.closeRebase)
}

func (a *app) closeRebase() {
	e := a.rebase
	if e == nil {
		return
	}
	focused := a.focus == rebaseFocus || a.focus == rebaseMessage
	a.rebase, a.paint = nil, true
	a.stopScroll()
	if v := a.inspection(); v != nil && v.ref.ID == e.inspected {
		a.leaveInspection()
	}
	if focused {
		a.focus = "tree"
	}
}

// Show the commit of the selected row in the editor.
func (a *app) inspectRebase() {
	e := a.rebase
	id := e.rows[e.selected].id
	e.inspected = id
	if v := a.inspection(); v != nil && v.ref.ID == id && v.selected < 0 {
		return
	}
	if a.history == nil {
		a.history = &gitHistory{head: a.git.head, branch: a.git.branch, fromBlame: true, fromPanel: true}
	}
	focus := a.focus
	a.inspectCommit(id, 0, "", 0)
	a.focus = focus
}

func (a *app) selectRebase(i int) {
	e := a.rebase
	e.change(func() { e.selected = clamp(i, 0, len(e.rows)-1) })
	a.paint = true
	a.revealRow(a.rebasePane().scrollList, e.selected, 0)
}

func (a *app) moveRebase(to int) {
	e := a.rebase
	from := e.selected
	if to = clamp(to, 0, len(e.rows)-1); to == from {
		return
	}
	e.change(func() {
		r := e.rows[from]
		e.rows = slices.Insert(slices.Delete(e.rows, from, from+1), to, r)
		e.selected = to
	})
	a.paint = true
	a.revealRow(a.rebasePane().scrollList, to, 0)
}

func (a *app) setRebase(action string) {
	e := a.rebase
	e.change(func() { e.rows[e.selected].action = action })
	a.paint = true
	a.revealRow(a.rebasePane().scrollList, e.selected, 0) // the message can cover it
}

// Go on with the message if the action needs one.
func (a *app) chooseRebase(action string) {
	a.setRebase(action)
	a.focus = rebaseFocus
	if (action == "reword" || action == "squash") && a.rebase.text != nil {
		a.focus = rebaseMessage
	}
}

type rebaseLayout struct {
	area, start, cancel box
	list                scrollList
	message             commitLayout
	note                int
}

func (a *app) rebaseLayout() rebaseLayout {
	e, row := a.rebase, a.searchRow()
	top, bottom := row.y+row.h+a.searchFilters().h, a.contentBottom()
	l := rebaseLayout{area: box{0, top, a.Width - 1, bottom - top}}
	y, w := bottom-conflictFooter+4, a.Width-1-14
	side := min(w*2/5, a.width(&a.small, "Cancel")+36)
	l.start, l.cancel = box{7, y, w - side - 4, toolHeight + 1}, box{7 + w - side, y, side, toolHeight + 1}
	bottom -= conflictFooter + rebaseNote
	l.note = bottom + rebaseNote/2 + 4
	if e.text != nil {
		room := bottom - top - gitHeaderHeight - 3*a.sidebarStride() - 26
		l.message = a.messageLayout(&e.field, bottom, room, a.Width-33)
		bottom -= l.message.height - 6
	}
	l.list = scrollList{pos: &e.row, stride: a.sidebarStride(), header: top, inset: gitHeaderHeight, pad: conflictPad, height: max(0, bottom-top-gitHeaderHeight), count: len(e.rows), motion: &a.sideMotion}
	return l
}

func (a *app) rebasePane() sidebarPane { return sidebarPane{a.rebaseLayout().list, rebaseRows} }

func (a *app) rebaseAt(x, y int) int {
	if !a.rebaseShown() {
		return -1
	}
	s := a.rebaseLayout().list
	if x < 0 || x >= a.Width-splitGrab || y < s.top()+s.pad || y >= s.top()+s.height || a.sidebarTrack(s).has(x, y) {
		return -1
	}
	if i := s.index(y); i < s.count {
		return i
	}
	return -1
}

// Room for the longest action and its arrow.
func (a *app) rebaseActionWidth() int {
	w := 0
	for _, v := range rebaseActions {
		w = max(w, a.width(&a.small, v.name))
	}
	return 12 + w + 18
}

func (a *app) rebasePointer(x, y int) (int, bool) {
	if !a.rebaseShown() || x >= a.Width-splitGrab {
		return cursorArrow, false
	}
	l := a.rebaseLayout()
	switch {
	case !l.area.has(x, y):
		return cursorArrow, false
	case l.message.frame.has(x, y):
		return cursorText, true
	case a.rebaseAt(x, y) >= 0, l.start.has(x, y), l.cancel.has(x, y):
		return cursorHand, true
	}
	return cursorArrow, true
}

func (a *app) pressRebase(e event) bool {
	if !a.rebaseShown() {
		return false
	}
	l, list := a.rebaseLayout(), a.rebase
	if !l.area.has(e.x, e.y) || a.sidebarTrack(l.list).has(e.x, e.y) {
		return false // the sidebar's scrollbars share their code
	}
	a.paint = true
	if i := a.rebaseAt(e.x, e.y); i >= 0 {
		a.focus = rebaseFocus
		a.selectRebase(i)
		switch {
		case e.button == 3:
			a.rebaseMenu(e, true)
		case e.button != 1:
		case e.x < a.rebaseActionWidth():
			a.rebaseMenu(e, false)
		default:
			a.inspectRebase()
			a.drag = "rebaseRow"
		}
		return true
	}
	switch {
	case e.button != 1:
	case l.message.frame.has(e.x, e.y):
		a.focus, a.drag = rebaseMessage, "rebaseText"
		a.clickMessage(&list.field, l.message, e)
	case l.start.has(e.x, e.y):
		a.startRebase()
	case l.cancel.has(e.x, e.y):
		a.cancelRebase()
	default:
		a.focus = rebaseFocus
	}
	return true
}

func (a *app) dragRebase(e event) {
	if !a.rebaseShown() {
		a.drag = ""
		return
	}
	l := a.rebaseLayout()
	if a.drag == "rebaseText" {
		if a.rebase.text != nil {
			a.dragMessage(&a.rebase.field, l.message, e)
		}
		return
	}
	s := l.list
	// Past either end, bring in one more row at a time.
	switch {
	case e.y < s.top():
		a.moveRebase(min(a.rebase.selected, s.index(s.top())) - 1)
	case e.y >= s.top()+s.height:
		a.moveRebase(max(a.rebase.selected, s.index(s.top()+s.height-1)) + 1)
	default:
		a.moveRebase(s.index(e.y))
	}
}

func (a *app) scrollRebase(e event) bool {
	if !a.rebaseShown() || a.drag != "" || e.dy == 0 {
		return false
	}
	l, f := a.rebaseLayout(), &a.rebase.field
	if !l.message.frame.has(e.x, e.y) || len(f.lines) <= l.message.visible {
		return false
	}
	f.top = clamp(f.top-int(e.dy), 0, len(f.lines)-l.message.visible)
	a.paint = true
	return true
}

func (a *app) rebaseMenu(e event, all bool) {
	list := a.rebase
	r := list.rows[list.selected]
	var actions []menuAction
	for _, v := range rebaseActions {
		v := v
		actions = append(actions, menuAction{icon: v.icon, label: v.label, run: func() {
			if a.rebase != list || list.rows[list.selected] != r {
				return
			}
			a.chooseRebase(v.name)
		}})
	}
	if all {
		actions = append(actions, section("copy", a.copyID(r.id))...)
	}
	a.showRevisionMenu(e, actions...)
}

func (a *app) rebaseKey(e event) bool {
	if a.focus != rebaseFocus && a.focus != rebaseMessage || !a.rebaseShown() {
		return false
	}
	list, enter := a.rebase, e.key == "Return" || e.key == "Keypad Enter"
	a.paint = true
	if e.ctrl && enter {
		a.startRebase()
		return true
	}
	if a.focus == rebaseMessage {
		if e.key != "Escape" && e.key != "Tab" && list.text != nil {
			return a.messageKey(&list.field, func() commitLayout { return a.rebaseLayout().message }, e)
		}
		a.focus = rebaseFocus
		return true
	}
	if e.ctrl {
		return false
	}
	delta := 1
	if e.key == "Up" {
		delta = -1
	}
	switch {
	case (e.key == "Up" || e.key == "Down") && e.alt:
		a.moveRebase(list.selected + delta)
	case e.key == "Up" || e.key == "Down":
		a.selectRebase(list.selected + delta)
		a.inspectRebase()
	case e.alt:
		return false
	case e.key == "Escape":
		a.cancelRebase()
	case (enter || e.key == "Tab") && list.text != nil:
		a.focus = rebaseMessage
	case enter:
		s := a.rebaseLayout().list
		a.rebaseMenu(event{x: 12, y: s.origin() + (list.selected+1)*s.stride}, false)
	default:
		for _, v := range rebaseActions {
			if e.key == v.key {
				a.setRebase(v.name)
				return true
			}
		}
		return false
	}
	return true
}

func (a *app) drawRebase() {
	e, l := a.rebase, a.rebaseLayout()
	s, hover := l.list, a.sidebarHover()
	a.clip = l.area
	a.fillBox(l.area, a.pane)
	a.fill(0, l.area.y, l.area.w, gitHeaderHeight, a.top)
	mid := l.area.y + gitHeaderHeight/2
	a.icon(iconBranch, 19, mid, a.blue)
	title, order := "Rebase "+plural(len(e.rows), "commit"), "oldest first"
	if e.name != "" {
		title += " onto " + e.name
	}
	right := a.Width - 12
	if x := right - a.width(&a.small, order); x > 34+a.width(&a.small, title)+10 {
		a.note(x, mid+4, order, a.muted)
		right = x - 10
	}
	a.note(34, mid+4, a.fitName(&a.small, title, right-34), a.fg)

	s.bound()
	a.clip = box{0, s.top(), l.area.w, s.height}
	if track := a.sidebarTrack(s); track.w > 0 {
		a.clip.w = track.x
	}
	a.shiftY = s.shift(a.scale)
	over := -1
	if hover {
		over = a.rebaseAt(a.mx, a.my)
	}
	for i := max(0, s.index(s.top()-1)); i < s.count; i++ {
		y := s.origin() + i*s.stride
		if y > s.top()+s.height {
			break
		}
		a.drawRebaseRow(i, y, s.stride, i == over)
	}
	a.shiftY = scrollShift{}
	a.clip = l.area
	a.drawScrollbar(a.sidebarScrollbar(s), a.Width, a.drag == "rebaseScroll" || hover && a.sidebarTrack(s).has(a.mx, a.my))

	if e.text != nil {
		a.drawMessage(&e.field, l.message, "Commit message…", a.focus == rebaseMessage)
		a.clip = l.area
	}
	_, err := a.rebaseSteps()
	note, tint, kind := "Alt+Up and Alt+Down change the order", a.muted, primaryAction
	if n := e.published(); n > 0 {
		note, tint = "Rewrites "+plural(n, "commit")+" already pushed", a.gitChanged
	}
	if err != nil {
		note, kind = err.Error(), disabledAction
		if tint = a.red; err == errNothingToRebase {
			tint = a.muted
		}
	}
	if label := a.syncUI.visibleLabel(); a.syncUI.busy != nil && label != "" {
		note, tint, kind = label, a.dim, disabledAction
	}
	a.note(12, l.note, a.fitName(&a.small, note, a.Width-24), tint)
	a.panelButton(l.start, iconCheck, kind, false, "Start rebase", "Start")
	a.panelButton(l.cancel, iconClose, plainAction, false, "Cancel")
	a.full()
}

func (a *app) rebaseInk(action string) ink {
	switch action {
	case "reword", "edit":
		return a.blue
	case "squash", "fixup":
		return a.gitChanged
	case "drop":
		return a.red
	}
	return a.dim
}

func (a *app) drawRebaseRow(i, y, h int, over bool) {
	e := a.rebase
	r, mid := e.rows[i], y+h/2
	if i == e.selected {
		a.fill(0, y, a.Width, h, a.active)
		if a.focus == rebaseFocus {
			a.fill(0, y, 2, h, a.blue)
		}
	} else if over {
		a.fill(0, y, a.Width, h, a.hover)
	}
	x := a.rebaseActionWidth()
	end := a.note(12, mid+4, r.action, a.rebaseInk(r.action))
	if over || i == e.selected {
		a.icon(iconDown, end+9, mid, a.dim)
	}
	if folds(r.action) {
		x += 10 // under the commit it joins
	}
	right := a.Width - 12
	if right-x > 150 {
		a.note(x, mid+4, r.id[:7], a.muted)
		x += a.width(&a.small, "0000000") + 10
	}
	fg := a.fg
	if r.action == "drop" {
		fg = a.muted
	}
	subject := r.subject()
	if r.action == "reword" {
		text := r.reword.text
		if i == e.selected && e.text == &r.reword {
			text = e.field.text
		}
		subject, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	}
	name := a.fitName(&a.files, subject, right-x)
	end = a.label(&a.files, x, mid+a.fileBaseline, name, fg)
	if r.action == "drop" {
		a.fill(x, mid, end-x, 1, a.muted)
	}
}

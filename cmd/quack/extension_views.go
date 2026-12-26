package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// A view of an extension takes the place of the file tree. Its rows arrive
// whenever the extension has them, and the old ones stay until then.
type extensionView struct {
	extension, id, title string
	ext                  *installedExtension // nil until the scan has found it
	top                  viewNode
	rows                 []viewRow
	expanded             map[string]bool // by item
	selected             string
	at                   int // of the selected item in rows
	row                  position
	due                  time.Time // when a restored view loads
	loadedAt             time.Time
	refreshAt            time.Time
	opening              uint64 // the run that opens an item
}

type viewNode struct {
	extbridge.Item
	children []*viewNode
	loaded   bool
	load     uint64 // the call that lists the children
	again    bool   // list them once more after that
	problem  string
}

// A row holds an item, or only a note about its parent.
type viewRow struct {
	node  *viewNode
	depth int
	note  string
	bad   bool
}

type viewLoad struct {
	view *extensionView
	node *viewNode
	at   int // depth of the children
}

type savedExtensionView struct {
	Extension, View, Title string
	Expanded               []string `json:",omitempty"`
	Selected               string   `json:",omitempty"`
	Row                    position `json:",omitempty"`
}

const (
	extensionFocus = "extension"
	viewRows       = -4 // marks the view among the sidebar panes
	viewDepth      = 10
	maxViewRows    = 10000
	viewRefresh    = 250 * time.Millisecond
	viewFocus      = time.Minute // between two refreshes for the window's focus
	viewQuiet      = time.Second // without input, before a restored view loads
)

var viewIcons = map[string]symbol{
	"branch": iconBranch, "check": iconCheck, "clock": iconClock, "close": iconClose, "commit": iconCommit, "dot": iconDot,
	"download": iconDownload, "file": iconFile, "folder": iconFolder, "info": iconInfo, "merge": iconMerge, "pencil": iconPencil,
	"plus": iconPlus, "search": iconSearch, "tag": iconTag, "upload": iconUpload, "warning": iconWarning,
}

func (a *app) viewInk(color string) ink {
	switch color {
	case "blue":
		return a.blue
	case "green":
		return a.gitNew
	case "purple":
		return a.purple
	case "red":
		return a.red
	case "yellow":
		return a.gold
	}
	return a.dim
}

// Whatever else the sidebar can show covers the view.
func (a *app) viewShown() bool {
	return a.extensions.view != nil && a.settings == nil && a.gitView == nil && a.history == nil && !a.rebaseShown() && !a.conflictsShown() && a.sidebarResults() == nil
}

func (a *app) openExtensionView(ext *installedExtension, id string) {
	if a.rebase != nil {
		a.showRebase()
		a.message("Start or cancel this rebase first")
		return
	}
	a.closeGitView()
	a.clearSearch()
	if a.history != nil {
		a.closeHistory()
	}
	a.stopScroll()
	a.focus, a.paint = extensionFocus, true
	v := a.extensions.view
	if v == nil || v.extension != ext.ID || v.id != id {
		a.closeExtensionView()
		v = &extensionView{extension: ext.ID, id: id, title: ext.Views[id].Title, expanded: make(map[string]bool)}
		a.extensions.view = v
		a.focus = extensionFocus
		a.checkpointSoon()
	}
	v.ext, v.due = ext, time.Time{}
	a.loadView(v, &v.top, 0)
}

func (a *app) closeExtensionView() {
	v := a.extensions.view
	if v == nil {
		return
	}
	a.cancelOpening(v)
	for id, l := range a.extensions.loads {
		if l.view == v {
			a.cancelExtension(id)
			delete(a.extensions.loads, id)
		}
	}
	a.extensions.view, a.paint = nil, true
	a.stopScroll()
	if a.focus == extensionFocus {
		a.focus = "tree"
	}
	a.checkpointSoon()
}

func (a *app) cancelExtension(id uint64) {
	if c := a.extensions.client; c != nil && !c.send(extbridge.Message{ID: id, Kind: extbridge.Cancel}) {
		a.stopExtensions() // it no longer reads
	}
}

func (a *app) cancelOpening(v *extensionView) {
	if id := v.opening; id != 0 && a.extensions.runs[id] != nil {
		a.cancelExtension(id)
		delete(a.extensions.runs, id) // whatever it still asks for comes too late
	}
	v.opening = 0
}

func (a *app) loadView(v *extensionView, n *viewNode, depth int) {
	defer v.layout()
	a.paint = true
	if v.ext == nil {
		return
	}
	if n.load != 0 {
		n.again = true
		return
	}
	n.problem = ""
	id, err := a.callExtension(v.ext, extbridge.ListItems, extbridge.Run{View: v.id, Item: n.ID})
	if err != nil {
		n.problem = err.Error()
		return
	}
	n.load, n.again = id, false
	if n == &v.top {
		v.loadedAt = time.Now()
	}
	a.extensions.loads[id] = viewLoad{v, n, depth}
}

func (a *app) finishView(l viewLoad, items []extbridge.Item, err *extbridge.Error) {
	v, n := l.view, l.node
	n.load = 0
	a.paint = true
	if v != a.extensions.view {
		return
	}
	if err != nil {
		if err.Code != extbridge.Cancelled {
			first, _, _ := strings.Cut(err.Message, "\n")
			n.problem = extensionText(first, 200)
		}
		v.layout()
		return
	}
	// Keep what is known about items that stay, such as their children.
	old := make(map[string]*viewNode, len(n.children))
	for _, c := range n.children {
		old[c.ID] = c
	}
	n.children, n.loaded = make([]*viewNode, len(items)), true
	for i, item := range items {
		c := old[item.ID]
		if c == nil {
			c = new(viewNode)
		}
		c.Item = item
		n.children[i] = c
	}
	for _, c := range n.children {
		if c.Expandable && v.expanded[c.ID] && l.at < viewDepth {
			a.loadView(v, c, l.at+1)
		}
	}
	if n.again {
		n.again = false
		a.loadView(v, n, l.at)
	}
	v.layout()
}

// List the visible rows again and find the selected one.
func (v *extensionView) layout() {
	v.rows = v.rows[:0]
	var add func(n *viewNode, depth int)
	add = func(n *viewNode, depth int) {
		if n.problem != "" {
			v.rows = append(v.rows, viewRow{depth: depth, note: n.problem, bad: true})
		}
		switch {
		case len(n.children) > 0:
		case n.load != 0:
			v.rows = append(v.rows, viewRow{depth: depth, note: "Loading…"})
		case n.loaded:
			v.rows = append(v.rows, viewRow{depth: depth, note: "Nothing here"})
		}
		for _, c := range n.children {
			if len(v.rows) >= maxViewRows {
				return
			}
			v.rows = append(v.rows, viewRow{node: c, depth: depth})
			if c.Expandable && v.expanded[c.ID] && depth < viewDepth {
				add(c, depth+1)
			}
		}
	}
	if v.ext == nil || !v.due.IsZero() {
		v.rows = append(v.rows, viewRow{note: "Loading…"})
	} else {
		add(&v.top, 0)
	}
	at := slices.IndexFunc(v.rows, func(r viewRow) bool { return r.node != nil && r.node.ID == v.selected })
	if at < 0 {
		at = clamp(v.at, 0, max(0, len(v.rows)-1))
	}
	v.at = at
}

func (a *app) refreshView(v *extensionView) {
	if v.ext == nil {
		return
	}
	v.due, v.refreshAt = time.Time{}, time.Time{}
	a.loadView(v, &v.top, 0) // expanded items follow
}

// An extension can ask for this from its own list of items, so slow it down.
func (a *app) refreshSoon(ext, id string) {
	if v := a.extensions.view; v != nil && v.extension == ext && v.id == id && v.refreshAt.IsZero() && v.due.IsZero() {
		v.refreshAt = v.loadedAt.Add(viewRefresh)
	}
}

// The user may have changed something in the browser. This never starts a host.
func (a *app) focusView(now time.Time) {
	v, c := a.extensions.view, a.extensions.client
	if c == nil || c.ctx.Err() != nil || !a.viewShown() || v.ext == nil || !v.ext.Views[v.id].RefreshOnFocus || now.Sub(v.loadedAt) < viewFocus {
		return
	}
	v.refreshAt = now
}

func (a *app) pollView(now time.Time) {
	v := a.extensions.view
	if v == nil || v.ext == nil {
		return
	}
	if !v.refreshAt.IsZero() && !now.Before(v.refreshAt) || !v.due.IsZero() && !now.Before(a.viewDue(v)) {
		a.refreshView(v)
	}
}

func (a *app) viewDue(v *extensionView) time.Time {
	if quiet := a.extensions.input.Add(viewQuiet); quiet.After(v.due) {
		return quiet
	}
	return v.due
}

// The view of the last time shows its place at once. It loads when the
// extension is known and the user pauses.
func (a *app) restoreExtensionView(s *savedExtensionView) {
	if s == nil || a.remote != nil {
		return
	}
	v := &extensionView{extension: s.Extension, id: s.View, title: extensionText(s.Title, 40), selected: s.Selected, row: s.Row, expanded: make(map[string]bool)}
	for _, id := range s.Expanded {
		v.expanded[id] = true
	}
	v.layout()
	a.extensions.view = v
}

func (v *extensionView) save() *savedExtensionView {
	s := &savedExtensionView{Extension: v.extension, View: v.id, Title: v.title, Selected: v.selected, Row: v.row}
	for id := range v.expanded {
		s.Expanded = append(s.Expanded, id)
	}
	slices.Sort(s.Expanded)
	s.Expanded = s.Expanded[:min(len(s.Expanded), 1000)]
	return s
}

// The installed extensions have changed.
func (a *app) resolveView(installed []*installedExtension) {
	v := a.extensions.view
	if v == nil {
		return
	}
	for _, x := range installed {
		if view, ok := x.Views[v.id]; ok && x.ID == v.extension && a.Extensions[x.ID] == x.Permissions.Digest() {
			restored := v.ext == nil
			v.ext, v.title = x, view.Title
			if restored {
				v.due = time.Now().Add(viewQuiet)
			} else {
				a.refreshView(v)
			}
			v.layout()
			a.paint = true
			return
		}
	}
	a.closeExtensionView()
}

// The host ended, so nothing arrives anymore.
func (a *app) stopView(why string) {
	v := a.extensions.view
	if v == nil {
		return
	}
	v.opening = 0
	loading := false
	var clear func(n *viewNode)
	clear = func(n *viewNode) {
		loading = loading || n.load != 0
		n.load, n.again = 0, false
		for _, c := range n.children {
			clear(c)
		}
	}
	clear(&v.top)
	if loading && why != "" {
		v.top.problem = why
	}
	v.layout()
	a.paint = true
}

func (a *app) selectView(v *extensionView, i int) {
	i = clamp(i, 0, max(0, len(v.rows)-1))
	if i >= len(v.rows) {
		return
	}
	v.at, v.selected = i, ""
	if n := v.rows[i].node; n != nil {
		v.selected = n.ID
	}
	a.paint = true
	a.revealRow(a.viewPane().scrollList, i, 0)
}

func (a *app) expandView(v *extensionView, i int, open bool) {
	r := v.rows[i]
	if r.node == nil || !r.node.Expandable || r.depth >= viewDepth {
		return
	}
	if open {
		v.expanded[r.node.ID] = true
	} else {
		delete(v.expanded, r.node.ID)
	}
	if open && !r.node.loaded {
		a.loadView(v, r.node, r.depth+1)
	}
	v.layout()
	a.paint = true
	a.checkpointSoon()
}

func (a *app) openViewRow(v *extensionView, i int) {
	if i < 0 || i >= len(v.rows) || v.ext == nil {
		return
	}
	n := v.rows[i].node
	switch {
	case n == nil:
		if v.rows[i].bad {
			a.refreshView(v)
		}
	case n.Expandable:
		a.expandView(v, i, !v.expanded[n.ID])
	default:
		a.cancelOpening(v)
		v.opening = a.launchExtension(v.ext, n.Label, extbridge.OpenItem, extbridge.Run{View: v.id, Item: n.ID})
	}
}

func (a *app) viewMenu(v *extensionView, i int, e event) {
	if i < 0 || i >= len(v.rows) || v.rows[i].node == nil || v.ext == nil {
		return
	}
	n := v.rows[i].node
	item, ext, view := n.ID, v.ext, v.id
	var list []menuAction
	for _, m := range n.Menu {
		list = append(list, choice(iconRight, m.Label, func() {
			a.launchExtension(ext, m.Label, extbridge.RunAction, extbridge.Run{View: view, Item: item, Action: m.ID})
		}))
	}
	a.showRevisionMenu(e, list...)
}

type viewLayout struct {
	area, refresh, close box
	list                 scrollList
}

func (a *app) viewLayout() viewLayout {
	v, row := a.extensions.view, a.searchRow()
	top, bottom := row.y+row.h+a.searchFilters().h, a.contentBottom()
	l := viewLayout{area: box{0, top, a.Width - 1, bottom - top}}
	l.close = box{a.Width - 28, top + 1, 24, gitHeaderHeight - 1}
	l.refresh = l.close
	l.refresh.x -= 26
	l.list = scrollList{pos: &v.row, stride: a.sidebarStride(), header: top, inset: gitHeaderHeight, pad: treePad, height: max(0, bottom-top-gitHeaderHeight), count: len(v.rows), motion: &a.sideMotion}
	return l
}

func (a *app) viewPane() sidebarPane { return sidebarPane{a.viewLayout().list, viewRows} }

func (a *app) viewAt(x, y int) int {
	if !a.viewShown() {
		return -1
	}
	s := a.viewPane().scrollList
	if x < 0 || x >= a.Width-splitGrab || y < max(s.top(), s.origin()) || y >= s.top()+s.height || a.sidebarTrack(s).has(x, y) {
		return -1
	}
	if i := s.index(y); i < s.count {
		return i
	}
	return -1
}

func (a *app) overView(x, y int) bool {
	if !a.viewShown() {
		return false
	}
	l := a.viewLayout()
	return a.viewAt(x, y) >= 0 || l.close.has(x, y) || l.refresh.has(x, y)
}

func (a *app) pressView(e event) bool {
	if !a.viewShown() {
		return false
	}
	l, v := a.viewLayout(), a.extensions.view
	if !l.area.has(e.x, e.y) || a.sidebarTrack(l.list).has(e.x, e.y) {
		return false // the sidebar's scrollbars share their code
	}
	a.paint = true
	i := a.viewAt(e.x, e.y)
	switch {
	case e.button == 1 && l.close.has(e.x, e.y):
		a.closeExtensionView()
	case e.button == 1 && l.refresh.has(e.x, e.y):
		a.refreshView(v)
	case i < 0:
		a.focus = extensionFocus
	default:
		a.focus = extensionFocus
		a.selectView(v, i)
		if e.button == 3 {
			a.viewMenu(v, i, e)
		} else if e.button == 1 && e.clicks < 2 {
			a.openViewRow(v, i)
		}
	}
	return true
}

func (a *app) viewKey(e event) bool {
	if a.focus == "tree" && a.viewShown() && a.treeMenu == nil && a.naming == nil {
		a.focus = extensionFocus // what covered it is gone
	}
	if a.focus != extensionFocus {
		return false
	}
	if !a.viewShown() {
		a.focus = "code" // something covers it
		return false
	}
	v, s := a.extensions.view, a.viewPane().scrollList
	if e.ctrl || e.alt {
		if e.ctrl && !e.alt && !e.shift && e.key == "R" {
			a.refreshView(v)
			return true
		}
		return false
	}
	a.paint = true
	switch e.key {
	case "Escape":
		if a.page() != nil {
			a.closePage()
		} else {
			a.closeExtensionView()
		}
	case "Up":
		a.selectView(v, v.at-1)
	case "Down":
		a.selectView(v, v.at+1)
	case "PageUp", "PageDown":
		a.selectView(v, v.at+e.pageDirection()*s.pageStep())
	case "Home":
		a.selectView(v, 0)
	case "End":
		a.selectView(v, len(v.rows)-1)
	case "Right", "Left":
		if v.at >= len(v.rows) {
			break
		}
		r := v.rows[v.at]
		if open := r.node != nil && r.node.Expandable && v.expanded[r.node.ID]; open != (e.key == "Right") && r.node != nil && r.node.Expandable {
			a.expandView(v, v.at, !open)
		} else if e.key == "Left" {
			for i := v.at - 1; i >= 0; i-- {
				if v.rows[i].depth < r.depth {
					a.selectView(v, i)
					break
				}
			}
		}
	case "Return", "Keypad Enter":
		if !e.repeat && e.shift {
			a.viewMenu(v, v.at, event{x: 12, y: s.origin() + (v.at+1)*s.stride})
		} else if !e.repeat {
			a.openViewRow(v, v.at)
		}
	case "Tab":
		a.focus = "code"
	default:
		// Leave function keys to commands. Everything else would edit the file.
		return len(e.key) < 2 || e.key[0] != 'F'
	}
	return true
}

func (a *app) drawView() {
	v, l := a.extensions.view, a.viewLayout()
	s, hover := l.list, a.sidebarHover()
	a.clip = l.area
	a.fillBox(l.area, a.pane)
	a.fill(0, l.area.y, l.area.w, gitHeaderHeight, a.top)
	mid := l.area.y + gitHeaderHeight/2
	a.icon(iconExtension, 19, mid, a.blue)
	a.note(34, mid+4, a.fitName(&a.small, v.title, l.refresh.x-40), a.fg)
	a.toolIcon(l.refresh, iconReset, hover && l.refresh.has(a.mx, a.my), v.top.load != 0 && len(v.top.children) > 0)
	a.closeButton(l.close, hover && l.close.has(a.mx, a.my))

	s.bound()
	a.clip = box{0, s.top(), l.area.w, s.height}
	if track := a.sidebarTrack(s); track.w > 0 {
		a.clip.w = track.x
	}
	a.shiftY = s.shift(a.scale)
	over := -1
	if hover {
		over = a.viewAt(a.mx, a.my)
	}
	for i := max(0, s.index(s.top()-1)); i < s.count; i++ {
		y := s.origin() + i*s.stride
		if y > s.top()+s.height {
			break
		}
		a.drawViewRow(v, i, y, s.stride, i == over)
	}
	a.shiftY = scrollShift{}
	a.clip = l.area
	a.drawScrollbar(a.sidebarScrollbar(s), a.Width, a.drag == "viewScroll" || hover && a.sidebarTrack(s).has(a.mx, a.my))
	a.full()
}

func (a *app) drawViewRow(v *extensionView, i, y, h int, over bool) {
	r, mid := v.rows[i], y+h/2
	if i == v.at && (r.node != nil || r.bad) {
		a.fill(0, y, a.Width, h, a.active)
		if a.focus == extensionFocus {
			a.fill(0, y, 2, h, a.blue)
		}
	} else if over && (r.node != nil || r.bad) {
		a.fill(0, y, a.Width, h, a.hover)
	}
	x, right := 15+14*r.depth, a.clip.x+a.clip.w-10
	if r.node == nil {
		tint := a.dim
		if r.bad {
			a.badge(x+6, mid, 7, iconWarning, a.red)
			x, tint = x+18, a.red
		}
		a.note(x, mid+4, a.fitName(&a.small, r.note, right-x), tint)
		return
	}
	n := r.node
	if n.Expandable {
		a.icon(foldIcon(v.expanded[n.ID]), x, mid, a.dim)
	}
	x += 15
	if icon, ok := viewIcons[n.Icon]; ok {
		a.icon(icon, x+3, mid, a.viewInk(n.Color))
		x += 18
	}
	// The label matters more, so a long note gives way.
	if w := a.width(&a.small, n.Note); n.Note != "" && w < (right-x)/2 {
		right -= w
		a.note(right, mid+4, n.Note, a.dim)
		right -= 8
	}
	a.label(&a.files, x, mid+a.fileBaseline, a.fitName(&a.files, n.Label, max(0, right-x)), a.fg)
}

// Check the rows in the reader and shorten their texts to one line.
func extensionItems(list []extbridge.Item) ([]extbridge.Item, *extbridge.Error) {
	if len(list) > maxExtensionChoices {
		return nil, extbridge.Errorf(extbridge.TooLarge, "A list can have at most 1,000 items")
	}
	seen := make(map[string]bool, len(list))
	for i := range list {
		v := &list[i]
		if v.ID == "" || len(v.ID) > 800 || seen[v.ID] || len(v.Menu) > 20 {
			return nil, extbridge.Errorf(extbridge.InvalidArgument, fmt.Sprintf("Item %d is not valid", i+1))
		}
		seen[v.ID] = true
		v.Label, v.Note = extensionText(v.Label, 300), extensionText(v.Note, 40)
		for j := range v.Menu {
			v.Menu[j].Label = extensionText(v.Menu[j].Label, 60)
		}
	}
	return list, nil
}

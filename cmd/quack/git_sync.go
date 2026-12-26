package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Resolve full refs independently of the graph, which folds matching labels.
type syncTarget struct {
	Remote, Branch, ID string
	Count              int
}

func (t syncTarget) name() string {
	if t.Remote == "" {
		return "Unset"
	}
	return t.Remote + "/" + t.Branch
}
func (t syncTarget) ref() string { return "refs/remotes/" + t.name() }

type syncSnapshot struct {
	Root, Common, Dir, Branch, Head, Operation string
	RebaseStep                                 string
	Pull, Push                                 syncTarget
	Remotes                                    []string
	Refs                                       map[string]string
	Config                                     map[string]string
	URLs                                       string
}

func (s syncSnapshot) target(remote, name string) syncTarget {
	t := syncTarget{Remote: remote, Branch: name, Count: -1}
	t.ID = s.Refs[t.ref()]
	return t
}

// Where Git pulls a local branch from and pushes it to.
func (s syncSnapshot) targets(name string) (pull, push syncTarget) {
	prefix := "branch." + name + "."
	r := s.Config[prefix+"remote"]
	b := strings.TrimPrefix(s.Config[prefix+"merge"], "refs/heads/")
	pr := s.Config[prefix+"pushremote"]
	if pr == "" {
		pr = s.Config["remote.pushdefault"]
	}
	if pr == "" {
		pr = r
	}
	pb := s.Config[prefix+"quackpushbranch"]
	if pb == "" {
		pb = name
		if pr == r && b != "" && s.Config["push.default"] == "upstream" {
			pb = b
		}
	}
	return s.target(r, b), s.target(pr, pb)
}

func syncRead(ctx context.Context, root string, prev syncSnapshot) (syncSnapshot, error) {
	var s syncSnapshot
	out, err := gitRun(ctx, root, "", "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir", "--git-dir")
	paths := strings.Split(out, "\n")
	if err != nil || len(paths) != 3 {
		return s, errors.New("Cannot locate Git working tree")
	}
	s.Root, s.Common, s.Dir = filepath.Clean(paths[0]), filepath.Clean(paths[1]), filepath.Clean(paths[2])
	// A rebase that stopped can have the head of a cherry-pick too.
	for _, op := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "sequencer"} {
		if _, err := os.Stat(filepath.Join(s.Dir, op)); err == nil {
			switch op {
			case "MERGE_HEAD":
				s.Operation = "Merge"
			case "CHERRY_PICK_HEAD":
				s.Operation = "Cherry-pick"
			case "REVERT_HEAD":
				s.Operation = "Revert"
			case "sequencer":
				// Between two commits of a longer series.
				todo, _ := os.ReadFile(filepath.Join(s.Dir, op, "todo"))
				if strings.HasPrefix(string(todo), "pick ") {
					s.Operation = "Cherry-pick"
				} else if strings.HasPrefix(string(todo), "revert ") {
					s.Operation = "Revert"
				}
			default:
				s.Operation = "Rebase"
				current, total := "msgnum", "end"
				if op == "rebase-apply" {
					current, total = "next", "last"
				}
				step := func(name string) int {
					b, _ := os.ReadFile(filepath.Join(s.Dir, op, name))
					n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
					return n
				}
				if i, n := step(current), step(total); i > 0 && i <= n {
					s.RebaseStep = strconv.Itoa(i) + " of " + strconv.Itoa(n)
				}
			}
			break
		}
	}
	s.Branch, _ = gitRun(ctx, root, "", "symbolic-ref", "-q", "HEAD")
	s.Branch = strings.TrimPrefix(s.Branch, "refs/heads/")
	refs, err := readRefs(ctx, root)
	if err != nil {
		return s, err
	}
	s.Refs = map[string]string{}
	for _, r := range refs {
		s.Refs[r.name] = r.id
	}
	s.Head = s.Refs["refs/heads/"+s.Branch]
	if s.Branch == "" {
		s.Head, _ = gitRun(ctx, root, "", "rev-parse", "--verify", "HEAD")
	}
	out, err = gitRun(ctx, root, "", "remote")
	if err != nil {
		return s, err
	}
	s.Remotes = strings.Fields(out)
	s.Config = map[string]string{}
	cfg, _ := gitRun(ctx, root, "", "config", "-z", "--get-regexp", `^(branch\..*\.(merge|remote|pushremote|quackpushbranch)|remote\.pushdefault|push\.default|remote\..*\.url)$`)
	for _, rec := range strings.Split(cfg, "\x00") {
		k, v, ok := strings.Cut(rec, "\n")
		if strings.HasSuffix(k, ".url") {
			s.URLs += rec + "\x00"
		} else if ok {
			s.Config[k] = v
		}
	}
	s.Pull, s.Push = s.targets(s.Branch)
	for i, t := range []*syncTarget{&s.Pull, &s.Push} {
		if t.ID == "" || s.Head == "" || s.Branch == "" {
			continue
		}
		old := []syncTarget{prev.Pull, prev.Push}[i]
		if s.Head == prev.Head && old.ID == t.ID && old.Count >= 0 {
			t.Count = old.Count
			continue
		}
		left, right := s.Head, t.ID
		if i == 1 {
			left, right = right, left
		}
		n, e := gitRun(ctx, root, "", "rev-list", "--count", left+".."+right, "--")
		if e == nil {
			t.Count, _ = strconv.Atoi(n)
		}
	}
	return s, ctx.Err()
}

type syncState struct {
	editor     *mergeEditor
	mergeShare float64 // of the height, for the versions above the result
	conflicts  conflictSection
	fields     map[string]input // for Undo when a conflict's tab is selected again
	keep       string           // the conflict to give a permanent tab when it opens
	resolved   *tab             // the next conflict takes its place
	then       func()           // waits for a silent refresh
	buttons    []box            // where the last frame drew them
	recovery   bool
	prompts    chan authPrompt
	progress   chan string
	auto       time.Time
	paused     bool
	fetched    map[string]time.Time
	urls       string // remotes at the last refresh
	peer       <-chan struct{}
	writing    bool
	snap       syncSnapshot
	next       time.Time
	busy       chan func()
	cancel     context.CancelFunc
	label      string
	labelAt    time.Time
}

func (u *syncState) visibleLabel() string {
	if !u.labelAt.IsZero() {
		return ""
	}
	return u.label
}

func (a *app) syncVisible() bool {
	return a.remote == nil && a.git.branch != "" && (a.gitView != nil || a.history != nil && a.history.file == "" || a.graphPanelOpen()) && !a.sidebarCovered()
}

// Group remote actions when there is no remote to sync with. A branch that
// was never pushed still gets the controls. Keep sync progress and recovery controls visible.
func (a *app) compactGitActions() bool {
	s := a.syncUI.snap
	return len(s.Remotes) == 0 && s.Push.Remote == "" && s.Pull.Remote == "" &&
		!a.syncUI.recovery && !a.git.conflicts && s.Operation == ""
}

// Preserved local work gets a button. Conflicts have their own section.
func (a *app) resumable() bool { return a.syncUI.recovery && !a.conflictsShown() }

func (a *app) syncReady() bool {
	return a.syncVisible() && a.syncUI.snap.Root != "" && (a.inspection() == nil || a.graphPanelOpen())
}

const syncRow = toolHeight + 9 // a button with the space above and below it

// The controls stay folded behind the gear in the header above them, except
// when local work needs attention. A project without a remote has just a menu.
func (a *app) syncHeight() int {
	u := &a.syncUI
	resume := a.resumable()
	if !a.syncReady() || a.compactGitActions() || !resume && (a.gitView != nil || !a.GitControls) {
		return 0
	}
	if a.gitView != nil {
		return syncRow
	}
	height := syncRow
	if u.snap.Push.Remote != "" || u.snap.Pull.Remote != "" {
		height += 23
	}
	if resume {
		height += syncRow - 4
	}
	return height
}

// Git Changes leaves the Git controls to the branch panel. It gets a single
// button, only while local work needs attention.
func (a *app) changesHeader() int {
	if a.gitView == nil {
		return 0
	}
	return a.syncHeight() + a.conflictHeight()
}

// The header with the gear is the panel's or the first row of the sidebar.
func (a *app) syncHeader() int {
	if b := a.graphBar(); b.h > 0 {
		return b.y
	}
	row := a.searchRow()
	return row.y + row.h
}

func (a *app) syncGear() box {
	if a.gitView != nil || !a.syncReady() {
		return box{}
	}
	return box{4, a.syncHeader() + 1, 24, gitHeaderHeight - 1}
}

// Header text starts after the gear, even before the gear can appear.
func (a *app) syncTextX() int {
	if a.syncVisible() {
		return 34
	}
	return 10
}

// The gear turns into a Cancel button once an operation shows its progress.
func (a *app) syncCanCancel() bool {
	u := &a.syncUI
	return u.busy != nil && u.visibleLabel() != "" && !u.writing && u.cancel != nil
}

func (a *app) pressSyncGear() {
	u := &a.syncUI
	switch {
	case a.syncCanCancel():
		u.cancel()
	case !a.compactGitActions():
		a.GitControls = !a.GitControls
	case u.busy == nil:
		s := u.snap
		a.moreGitActions(s, choice(iconDownload, "Fetch", func() { a.fetchMenu(s) }).more())
	}
	a.paint = true
}

func (a *app) drawSyncGear() {
	b := a.syncGear()
	if b.w == 0 {
		return
	}
	icon := iconGear
	if a.syncCanCancel() {
		icon = iconClose
	}
	a.toolIcon(b, icon, a.overSidebar(b), a.syncHeight() > 0)
}

// The download icon stands for "Fetched" in front of the time.
const fetchedIcon = 16

// Say what the header has room for, or nothing at all.
func (a *app) syncStatus(space int) (label string, tint ink, fetched bool) {
	if !a.syncReady() || space < 24 {
		return "", a.dim, false
	}
	u := &a.syncUI
	s := u.snap
	if label := u.visibleLabel(); u.busy != nil && label != "" {
		return a.fitName(&a.small, label, space), a.fg, false
	}
	var labels []string
	switch stamp := u.fetched[s.Pull.Remote]; {
	case s.RebaseStep != "":
		labels = []string{"Rebase " + s.RebaseStep}
	case s.Branch == "":
		labels = []string{"Detached HEAD", "Detached"}
	case s.Pull.Remote == "" && s.Push.Remote == "":
		labels = []string{"Local only", "Local"}
	case s.Pull.Remote == "":
		labels = []string{"No upstream"}
	case u.paused:
		labels = []string{"Auto-fetch paused · Retry Fetch", "Auto-fetch paused", "Paused"}
	case !stamp.IsZero():
		short := stamp.Format("Jan 2")
		if short == time.Now().Format("Jan 2") {
			short = stamp.Format("15:04")
		}
		labels = []string{stamp.Format("Jan 2 15:04"), short}
		fetched = true
		space -= fetchedIcon
	default:
		labels = []string{"Local refs · Fetch to refresh", "Local refs", "Local"}
	}
	for _, label := range labels {
		if a.width(&a.small, label) <= space {
			return label, a.dim, fetched
		}
	}
	return "", a.dim, false
}

func (a *app) drawSyncStatus(x, y int, label string, tint ink, fetched bool) int {
	if fetched {
		a.icon(iconDownload, x+6, y-4, tint)
		x += fetchedIcon
	}
	return a.note(x, y, label, tint)
}

func (a *app) syncTask(label string, work func(context.Context) (func(), error)) bool {
	u := &a.syncUI
	if u.busy != nil || a.gitJob != nil || a.saving != nil {
		a.message("Wait for the current operation to finish")
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan func(), 1)
	// A silent refresh only affects the display if it disables Commit.
	a.paint = a.paint || label != "" || a.canCommit()
	u.busy, u.cancel, u.label = ch, cancel, label
	if label != "" {
		u.labelAt = gitProgressDeadline()
	}
	go func() {
		defer cancel()
		done, err := work(ctx)
		ch <- func() {
			if err != nil {
				a.notify(iconWarning, err.Error())
			} else if done != nil {
				done()
			}
		}
	}()
	return true
}
func (a *app) pollSync(now time.Time) {
	a.pollPeer()
	a.pollCredentials()
	if a.syncUI.peer != nil {
		return
	}
	u := &a.syncUI
	if u.busy != nil {
		select {
		case progress := <-u.progress:
			u.label = progress
			a.paint = a.paint || u.labelAt.IsZero()
		default:
		}
		select {
		case done := <-u.busy:
			u.progress = nil
			u.prompts = nil
			u.busy = nil
			u.cancel = nil
			a.paint = a.paint || u.label != "" || a.canCommit()
			u.label = ""
			u.labelAt = time.Time{}
			done()
		default:
		}
		return
	}
	if fn := u.then; fn != nil {
		u.then = nil
		fn()
		return
	}
	if u.editor != nil {
		return
	}
	due := a.autoFetch(now)

	// A refresh would make requestCheckout refuse a branch picked meanwhile.
	confirming := a.dialog == "switch" || a.dialog == "keepBranch"
	if !due && (!a.syncVisible() && !a.followsConflicts() && !a.hasMergeTabs() || a.picker != nil || !u.next.IsZero() && (!a.focused || now.Before(u.next))) || confirming || a.gitJob != nil || a.saving != nil {
		return
	}
	root, old, unmerged := a.root, u.snap, a.git.conflicts
	u.next = now.Add(10 * time.Second)
	a.syncTask("", func(ctx context.Context) (func(), error) {
		next, err := syncRead(ctx, root, old)
		var conflicts []conflictFile
		var listed error
		if err == nil && (unmerged || next.Operation != "") {
			conflicts, listed = readConflictFiles(ctx, next)
		}
		hasRecovery := false
		fetched := map[string]time.Time{}
		if home, e := stateHome(); e == nil {
			base := syncDir(home)
			_, e = os.Stat(filepath.Join(base, sessionID(next.Root), "recovery.json"))
			hasRecovery = e == nil
			for _, remote := range next.Remotes {
				if st, e := os.Stat(filepath.Join(base, sessionID(next.Common), "fetch-"+sessionID(remote))); e == nil {
					fetched[remote] = st.ModTime()
				}
			}
		}
		return func() {
			// Check the values shown in the sync bar before replacing them.
			if old.Root != next.Root || old.Branch != next.Branch || old.Head != next.Head ||
				old.Operation != next.Operation || old.RebaseStep != next.RebaseStep ||
				old.Pull != next.Pull || old.Push != next.Push || u.recovery != hasRecovery ||
				!maps.Equal(u.fetched, fetched) || !maps.Equal(old.Refs, next.Refs) {
				a.paint = true
			}
			// Avatar lookups remember the host repository they started with.
			if err == nil && u.urls != next.URLs {
				u.urls = next.URLs
				if a.avatars.ctx != nil {
					a.avatars.stop()
					clear(a.avatarTiles)
					a.paint = true
				}
			}
			u.snap = next
			if err == nil && listed == nil {
				if u.conflicts.update(next, conflicts) {
					a.paint = true
				}
				a.pruneMergeTabs()
			}
			u.recovery = hasRecovery
			u.fetched = fetched
			if due {
				u.auto = now.Add(time.Duration(clamp(a.prefs.FetchMinutes, 1, 120)) * time.Minute)
				if len(next.Remotes) > 0 {
					a.fetchSync(next, next.Remotes, true, nil)
				}
			}
			if old.Root != "" && !maps.Equal(old.Refs, next.Refs) {
				if h := a.history; h != nil && a.commits() == h && h.graph == nil && h.file == "" {
					a.refreshHistory(h)
				}
				if a.graph != nil {
					a.graph.refresh = true
				}
			}
		}, err
	})
}

// Fetch, Pull, Push and the others do nothing while one of them runs.
func (a *app) overSyncButton(x, y int) bool {
	u := &a.syncUI
	return u.busy == nil && a.syncHeight() > 0 && x < a.Width-splitGrab && slices.ContainsFunc(u.buttons, func(b box) bool { return b.has(x, y) })
}

func (a *app) syncBar(x, y int, click bool) bool {
	h := a.syncHeight()
	if h == 0 {
		return false
	}
	top := a.syncHeader()
	if a.gitView == nil {
		top += gitHeaderHeight
	}
	if click && (y < top || y >= top+h) {
		return false
	}
	u := &a.syncUI
	s := u.snap
	button := func(b box, icon symbol, label string, menu bool, fn func()) {
		if click {
			if b.has(x, y) && u.busy == nil {
				fn()
			}
			return
		}
		u.buttons = append(u.buttons, b)
		// Clicks reach the gaps between buttons.
		a.panelButton(box{b.x + 2, b.y, b.w - 4, b.h}, icon, plainAction, menu, label)
	}
	if !click {
		u.buttons = u.buttons[:0]
		a.fill(0, top, a.Width-1, h, a.top)
		a.fill(0, top+h-1, a.Width-1, 1, a.border)
	}
	if a.resumable() {
		button(box{5, top + h - toolHeight - 5, a.Width - 11, toolHeight + 1}, iconClock, "Resume local work…", false, func() { a.recoverMenu(s) })
	}
	if a.gitView != nil {
		return true
	}
	w := (a.Width - 4) / 2
	if s.Push.Remote != "" || s.Pull.Remote != "" {
		for i, t := range []syncTarget{s.Push, s.Pull} {
			i, t := i, t
			n := "–"
			if t.Count >= 0 {
				n = strconv.Itoa(t.Count)
			}
			target := t.name()
			if a.Width < 215 && t.Branch != "" && s.Pull.Remote == s.Push.Remote {
				target = t.Branch
			}
			label := n + "  " + target
			if t.Remote == "" {
				label = []string{"No push target", "No upstream"}[i]
			}
			b := box{2 + w*i, top + syncRow - 2, w, 23}
			if click {
				button(b, iconDot, label, false, func() { a.previewSync(s, t, i == 1) })
				continue
			}
			u.buttons = append(u.buttons, b)
			// These report how far the branches are apart, so stay flat.
			over := a.overSidebar(b)
			a.toolFace(box{b.x + 2, b.y, b.w - 4, b.h - 2}, over, false)
			a.icon([]symbol{iconArrowUp, iconArrowDown}[i], b.x+13, b.y+11, a.toolInk(over, false))
			a.note(b.x+24, b.y+15, a.fitName(&a.small, label, b.w-29), a.toolInk(over || t.Count > 0, false))
		}
	}
	n := 4
	if a.Width < 215 {
		n = 2
	}
	place := func(i int) box {
		x, w := 5+(a.Width-11)*i/n, 5+(a.Width-11)*(i+1)/n
		return box{x, top + 4, w - x, toolHeight + 1}
	}
	button(place(0), iconDownload, "Fetch", true, func() { a.fetchMenu(s) })
	if n == 2 {
		button(place(1), iconBranch, "More", true, func() { a.moreGitActions(s) })
		return true
	}
	button(place(1), iconArrowDown, "Pull", false, func() { a.pullCurrent(s) })
	button(place(2), iconArrowUp, "Push", false, func() { a.pushCurrent(s) })
	button(place(3), iconBranch, "More", true, func() { a.syncMenu(a.gitMenuTitle(s), a.branchMenu(s)...) })
	return true
}

func (a *app) gitMenuTitle(s syncSnapshot) menuAction {
	return a.refAction(s, iconBranch, "Git · %s", nil, s.current())
}

// Show the branch on the remote beside an action that uses it.
func (a *app) noteTarget(s syncSnapshot, t syncTarget, v menuAction) menuAction {
	if t.Remote == "" {
		return v
	}
	return v.notedRef(a.refAction(s, iconRemote, "%s", nil, t.ref()))
}

// Narrow sidebars and projects without a remote have no Pull and Push.
func (a *app) moreGitActions(s syncSnapshot, first ...menuAction) {
	list := section("Sync", append(first,
		a.noteTarget(s, s.Pull, choice(iconArrowDown, "Pull", func() { a.pullCurrent(s) })),
		a.noteTarget(s, s.Push, choice(iconArrowUp, "Push", func() { a.pushCurrent(s) })))...)
	a.syncMenu(a.gitMenuTitle(s), append(list, a.branchMenu(s)...)...)
}

func (a *app) syncHistory(s syncSnapshot) {
	if a.history == nil {
		changes := a.gitView != nil // otherwise from the graph panel's menu
		a.closeGitView()
		a.leaveMerge()
		a.history = &gitHistory{head: s.Head, branch: s.Branch, fromBlame: true, fromPanel: !changes, returnChanges: changes}
	}
}

func (a *app) previewSync(s syncSnapshot, t syncTarget, incoming bool) {
	if t.ID == "" || s.Head == "" {
		a.message("Choose a branch and fetch the remote first")
		return
	}
	if incoming {
		a.previewCommits(s, s.current(), s.Head, t.ref(), t.ID)
	} else {
		a.previewCommits(s, t.ref(), t.ID, s.current(), s.Head)
	}
}

// List what one branch or commit has and the other one doesn't. Both sides
// take a full reference or a commit ID.
func (a *app) previewCommits(s syncSnapshot, left, from, right, to string) {
	a.syncTask("Reading commits", func(ctx context.Context) (func(), error) {
		list, err := gitRun(ctx, s.Root, "", "log", "--no-show-signature", "--format=%H %s", from+".."+to, "--")
		return func() {
			from, to := historyTarget{id: from}, historyTarget{id: to}
			from.branch, to.branch = shortRef(left), shortRef(right)
			title := a.refAction(s, iconCompare, "%s → %s", nil, left, right)
			items := []menuAction{choice(iconGitDiff, "All changed files", func() {
				a.syncHistory(s)
				a.compareHistory(historyRange{base: from, target: to}, "")
			})}
			a.syncMenu(title, append(items, a.commitMenu(s, "Commits", strings.Split(list, "\n"))...)...)
		}, err
	})
}

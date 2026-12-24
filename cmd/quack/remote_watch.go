package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// The server reports that something on screen changed. The usual background
// refresh then finds out what. Without a watch, regaining focus still does.
type remoteWatch struct {
	cancel  context.CancelFunc
	quit    <-chan struct{}
	workers sync.WaitGroup
	sets    chan sshRequest // what to watch, only the newest one counts
	changed atomic.Bool     // waits for a refresh

	// After a refresh that failed.
	retrying atomic.Bool
	delay    time.Duration

	// The last request, for the window thread.
	sent     bool
	files    []string
	expanded map[string]bool
}

// Wait longer after each failure, up to the limit.
var watchRetry = 2 * time.Second

const watchRetryLimit = 5 * time.Minute

// Changed files up to this size arrive with the refresh. A larger one, such
// as a busy log, waits for the user to ask.
const liveReload = 1 << 20

type liveFile struct {
	reply sshReply
	data  []byte
}

func (r *sshProject) startWatch() {
	ctx, cancel := context.WithCancel(context.Background())
	r.watch = &remoteWatch{cancel: cancel, quit: ctx.Done(), sets: make(chan sshRequest, 1)}
	r.watch.workers.Add(1)
	go r.watch.run(ctx, r)
}

func (w *remoteWatch) stop() {
	w.cancel()
	w.workers.Wait()
}

func (w *remoteWatch) report() {
	if !w.changed.Swap(true) {
		postWake()
	}
}

// The server reports a change only once, so repeat a refresh that failed.
func (w *remoteWatch) refreshed(err error) {
	if w == nil {
		return
	}
	if err == nil {
		w.delay = 0
		return
	}
	if w.retrying.Swap(true) {
		return
	}
	w.delay = min(max(2*w.delay, watchRetry), watchRetryLimit)
	later := time.After(w.delay)
	w.workers.Add(1)
	go func() {
		defer w.workers.Done()
		select {
		case <-later:
			w.retrying.Store(false)
			w.report()
		case <-w.quit:
		}
	}()
}

func (w *remoteWatch) run(ctx context.Context, r *sshProject) {
	defer w.workers.Done()
	var q sshRequest
	select {
	case q = <-w.sets:
	case <-ctx.Done():
	}
	for delay := watchRetry; ctx.Err() == nil; delay = min(2*delay, watchRetryLimit) {
		begin := time.Now()
		q = w.follow(ctx, r, q)
		if time.Since(begin) > time.Minute {
			delay = watchRetry
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
		}
	}
}

// Report changes until the connection ends. Return the newest request, so the
// next connection can continue with it.
func (w *remoteWatch) follow(ctx context.Context, r *sshProject, q sshRequest) sshRequest {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := r.connect(ctx, false)
	if err != nil {
		return q
	}
	lost := make(chan struct{})
	go func() {
		defer close(lost)
		for c.watched() {
			w.report()
		}
	}()
	defer func() { cancel(); c.close(); <-lost }()
	for out := json.NewEncoder(c.in); out.Encode(q) == nil; {
		select {
		case q = <-w.sets:
		case <-lost:
			return q
		case <-ctx.Done():
			return q
		}
	}
	return q
}

// Wait for the next report. It is short, so a line that does not fit the
// buffer is not from our helper.
func (c *sshConn) watched() bool {
	line, err := c.out.ReadSlice('\n')
	var v sshReply
	return err == nil && json.Unmarshal(line, &v) == nil && v.Changed
}

// Tell the server what is on screen, and refresh after it reported a change.
// This comes last in tick, because a wait for the server earlier in the tick
// uses up the wake event. The change stays pending while it cannot be handled.
func (a *app) pollWatch() {
	if a.remote == nil || a.remote.watch == nil {
		return
	}
	w := a.remote.watch
	files := statsRequest(a.Tabs).Files
	if !w.sent || !slices.Equal(files, w.files) || !maps.Equal(a.Expanded, w.expanded) {
		w.sent, w.files, w.expanded = true, files, maps.Clone(a.Expanded)
		q := listRequest(a.Expanded)
		q.Op, q.Root, q.Files = "watch", a.remote.root, files
		select {
		case <-w.sets:
		default:
		}
		w.sets <- q
	}
	if a.refreshing == nil && a.saving == nil && w.changed.Swap(false) {
		a.startRefresh(true)
	}
}

// Download the open files that changed, so that the window does not wait.
func (r *sshProject) readChanged(ctx context.Context, stat func(string) (os.FileInfo, error), open map[*tab]tabRevision) map[*tab]liveFile {
	files := map[*tab]liveFile{}
	for t, old := range open {
		info, err := stat(old.name)
		if err != nil || sameFile(old.disk, info) {
			continue
		}
		var b bytes.Buffer
		v, err := r.exchange(ctx, &r.checks, sshRequest{Op: "read", Name: filepath.ToSlash(old.name), Limit: liveReload}, &b, nil)
		if err == nil {
			files[t] = liveFile{v, b.Bytes()}
		}
	}
	return files
}

// A live refresh can come while the user is typing. It leaves unsaved edits
// alone and only says that the file changed. Report whether the tab still
// needs the checks of any other refresh.
func (a *app) checkLive(t *tab, s *remoteState) bool {
	info, err := s.stat(t.Name)
	if err != nil {
		return t.doc != nil
	}
	if t.doc == nil || a.busy(t) || t.download != nil || sameFile(t.doc.disk, info) {
		return true
	}
	if t.large == 0 {
		t.setFileError(nil) // it may have been missing
	}
	if f, ok := s.files[t]; ok && !t.dirty() && t.doc.root.len() <= liveReload {
		if t.fetched, err = f.store(); err == nil {
			a.reloadInPlace(t)
			return false
		}
	}
	if t.noticed != t.doc.disk {
		t.noticed = t.doc.disk
		s.outdated = append(s.outdated, t)
	}
	return false
}

func (a *app) announce(tabs []*tab) {
	if len(tabs) == 0 {
		return
	}
	notice := filepath.Base(tabs[0].Name)
	if n := len(tabs) - 1; n > 0 {
		notice += " and " + strconv.Itoa(n) + " more"
	}
	notice += " changed on the server · Ctrl+R to reload"
	if slices.ContainsFunc(tabs, (*tab).dirty) {
		notice += " and recover edits"
	}
	a.notify(iconWarning, notice)
}

// Reload a tab without edits. The cursors and the view stay with their text,
// since the next key must not land somewhere else.
func (a *app) reloadInPlace(t *tab) {
	old := t.doc
	// The reload closes the old file, so keep its text.
	before := old.root.read(0, old.root.len())
	text := leaf(region(inserted(before), 0, len(before)))
	top := text.start(int(old.row))
	line := text.prefix(top).lines
	a.reloadTab(t)
	d := t.doc
	if d == old || old.binary() || d.binary() {
		return
	}
	// Only the first pages of a file have line numbers at first. This one is
	// small enough to wait for the rest.
	if d.src.ready != nil {
		if err := d.installIndex(<-d.src.indexResults()); err != nil {
			t.setFileError(err)
			return
		}
	}
	after := d.root.read(0, d.root.len())
	follow := followLines(text, d.root)
	cs := slices.Clone(old.carets)
	for i, c := range cs {
		cs[i] = cursor{d.boundary(follow(c.Anchor)), d.boundary(follow(c.Head))}
		// Typing would replace what someone else just wrote.
		if !bytes.Equal(before[c.lo():c.hi()], after[cs[i].lo():cs[i].hi()]) {
			cs[i].Anchor = cs[i].Head
		}
	}
	d.carets, d.cursorView = uniqueCarets(cs), cursorIndex{}
	d.row = max(0, old.row+position(d.root.prefix(follow(top)).lines-line))
	if k := &a.keys; k.focus.doc == old && k.vim.mode == insert {
		k.focus.doc = d // or Vim would take the next letter as a command
	}
}

// Map offsets of the old text to the new one. A caret on a line that changed
// stays before or after the part of it that did.
func followLines(old, new *tree) func(int) int {
	before := old.read(0, old.len())
	g, err := compareLines(context.Background(), before, new)
	if err != nil { // too many lines
		g.hunks = []gitHunk{{added: new.lines(), removed: old.lines()}}
	}
	// Many carets can share one long line, so compare it only once.
	last, from, to, same, end := -1, 0, 0, 0, 0
	return func(at int) int {
		line := old.prefix(at).lines
		i := sort.Search(len(g.hunks), func(i int) bool { return g.hunks[i].old+g.hunks[i].removed > line })
		if i == len(g.hunks) || g.hunks[i].old > line {
			now := line
			if i > 0 {
				h := g.hunks[i-1]
				now += h.line + h.added - h.old - h.removed
			}
			return min(new.start(now)+at-old.start(line), new.len())
		}
		h := g.hunks[i]
		now := h.line + min(line-h.old, h.added)
		if line-h.old >= h.added {
			return new.start(now)
		}
		if line != last {
			last, from, to, same, end = line, old.start(line), new.start(now), 0, 0
			a, b := before[from:old.start(line+1)], new.read(to, new.start(now+1))
			for same < min(len(a), len(b)) && a[same] == b[same] {
				same++
			}
			for end < min(len(a), len(b))-same && a[len(a)-1-end] == b[len(b)-1-end] {
				end++
			}
		}
		if at-from <= same {
			return to + at - from
		}
		return max(to+same, new.start(now+1)-min(end, old.start(line+1)-at))
	}
}

func (f liveFile) store() (*sshDownload, error) {
	tmp, err := os.CreateTemp("", "quack-ssh-*")
	if err != nil {
		return nil, err
	}
	_, err = tmp.Write(f.data)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	return &sshDownload{tmp.Name(), f.reply}, nil
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// No relative names from a Git subprocess or a recovered record may escape
// this worktree. A symlink is a versioned object, never a path to follow.
func syncPath(root, name string) (string, error) {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || strings.EqualFold(strings.Split(filepath.ToSlash(name), "/")[0], ".git") {
		return "", errors.New("Invalid repository path")
	}
	path := filepath.Join(root, name)
	for p := filepath.Dir(path); p != root; p = filepath.Dir(p) {
		if filepath.Dir(p) == p {
			return "", errors.New("Outside working tree")
		}
		st, e := os.Lstat(p)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return "", e
		}
		if !st.IsDir() {
			return "", fmt.Errorf("Check path collision at %s", p)
		}
	}
	return path, nil
}

type syncFile struct {
	Mode string
	Data []byte
}

func (v syncFile) same(w syncFile) bool { return v.Mode == w.Mode && bytes.Equal(v.Data, w.Data) }
func diskVersion(root, name string) (syncFile, error) {
	path, e := syncPath(root, name)
	if e != nil {
		return syncFile{}, e
	}
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return syncFile{}, nil
	}
	if e != nil {
		return syncFile{}, e
	}
	if st.Mode()&os.ModeSymlink != 0 {
		link, e := os.Readlink(path)
		return syncFile{"120000", []byte(link)}, e
	}
	if !st.Mode().IsRegular() {
		return syncFile{}, fmt.Errorf("Resolve directory or special file %s first", name)
	}
	mode := "100644"
	if st.Mode()&0111 != 0 {
		mode = "100755"
	}
	data, e := os.ReadFile(path)
	return syncFile{mode, data}, e
}
func putVersion(root, name string, before, after syncFile) error {
	path, err := syncPath(root, name)
	if err != nil {
		return err
	}
	check := func() error {
		old, e := diskVersion(root, name)
		if e != nil {
			return e
		}
		if !old.same(before) {
			return fmt.Errorf("%s changed outside Quack · review again", name)
		}
		return nil
	}
	if err = check(); err != nil {
		return err
	}
	if before.same(after) {
		return nil
	}
	if after.Mode == "" {
		return os.Remove(path)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if after.Mode == "120000" {
		tmp, e := os.MkdirTemp(filepath.Dir(path), ".quack-link-")
		if e != nil {
			return e
		}
		defer os.RemoveAll(tmp)
		link := filepath.Join(tmp, "link")
		if e = os.Symlink(string(after.Data), link); e != nil {
			return e
		}
		if e = check(); e != nil {
			return e
		}
		return replaceFile(link, path)
	}
	if after.Mode != "100644" && after.Mode != "100755" {
		return errors.New("Resolve this file type externally")
	}
	mode := os.FileMode(0644)
	if st, e := os.Lstat(path); e == nil && st.Mode().IsRegular() {
		mode = st.Mode().Perm()
	}
	if after.Mode == "100755" {
		mode |= 0100
	} else {
		mode &^= 0111
	}
	return atomicWrite(path, mode, func(w io.Writer) error { _, e := w.Write(after.Data); return e }, check)
}

type restoreItem struct {
	Staged, Saved, NewDraft  syncFile
	Path, Destination        string
	RawPath, RawDestination  []byte `json:",omitempty"` // when JSON cannot hold the name
	Base, Index, Disk, Draft syncFile
	Untracked, HasDraft      bool
	Step                     int
}
type syncIntent struct {
	Layer, Path   string
	Before, After syncFile
}

func (i syncIntent) check(actual syncFile) (bool, error) {
	if actual.same(i.After) {
		return true, nil
	}
	if actual.same(i.Before) {
		return false, nil
	}
	return false, fmt.Errorf("%s changed since interruption · keep backup and review", i.Path)
}

type syncRecord struct {
	Selected                                                             map[string]bool
	Note                                                                 string
	Unfinished                                                           map[string]*conflictDraft
	Replaced                                                             []*conflictDraft // results whose file or conflict changed since
	Root, Project, Branch, Head, Target, Strategy, Phase, Stash, Updated string
	RawRoot, RawProject, RawPending                                      []byte `json:",omitempty"`
	Items                                                                []restoreItem
	Pending                                                              *syncIntent
	Conflict                                                             *conflictDraft
	Goal                                                                 gitGoal
	editing                                                              bool // stopped at a commit on request
}
type conflictDraft struct {
	Rename                             *renameConflict
	Name, Stage, Signature             string
	RawName                            []byte `json:",omitempty"`
	Left, Right, Result, Before        syncFile
	Cursor, Anchor, Scroll, Horizontal int
	WrapSub                            int      `json:",omitempty"`
	Base                               syncFile `json:"-"` // for highlighting, read again when needed
}

// Visit each file and folder name with the field for its raw form.
func (r *syncRecord) eachName(visit func(name *string, raw *[]byte)) {
	visit(&r.Root, &r.RawRoot)
	visit(&r.Project, &r.RawProject)
	if r.Pending != nil {
		visit(&r.Pending.Path, &r.RawPending)
	}
	for i := range r.Items {
		v := &r.Items[i]
		visit(&v.Path, &v.RawPath)
		visit(&v.Destination, &v.RawDestination)
	}
	drafts := append([]*conflictDraft{r.Conflict}, r.Replaced...)
	for _, d := range r.Unfinished {
		drafts = append(drafts, d)
	}
	for _, d := range drafts {
		if d != nil {
			visit(&d.Name, &d.RawName)
		}
	}
}

// Names that differ only in bytes JSON cannot hold need keys of their own.
func unfinishedKey(name string) string {
	if utf8.ValidString(name) {
		return name
	}
	return strconv.Quote(name)
}

// A draft can be resumed only on the versions and the choice it was made from.
func (d *conflictDraft) matches(next *conflictDraft) bool {
	if d.Signature != next.Signature || !d.Before.same(next.Before) {
		return false
	}
	g, h := d.Rename, next.Rename
	if g == nil || h == nil {
		return g == h
	}
	return g.KeepBoth == h.KeepBoth && maps.Equal(g.Stages, h.Stages) && maps.EqualFunc(g.Versions, h.Versions, syncFile.same)
}

// Keep pending recovery records and repository locks together across upgrades.
func syncDir(base string) string {
	legacy := filepath.Join(base, "qe", "git-sync")
	if st, err := os.Stat(legacy); err == nil && st.IsDir() {
		return legacy
	}
	return filepath.Join(base, "quack", "git-sync")
}

func syncHome(key string) (string, error) {
	base, e := stateHome()
	if e != nil {
		return "", e
	}
	dir := filepath.Join(syncDir(base), sessionID(key))
	return dir, os.MkdirAll(dir, 0700)
}
func (r *syncRecord) save() error {
	dir, e := syncHome(r.Root)
	if e != nil {
		return e
	}
	r.eachName(func(name *string, raw *[]byte) {
		*raw = nil
		if !utf8.ValidString(*name) {
			*raw = []byte(*name)
		}
	})
	return atomicWrite(filepath.Join(dir, "recovery.json"), 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(r) }, nil)
}
func loadSyncRecord(root string) (*syncRecord, error) {
	base, e := stateHome()
	if e != nil {
		return nil, e
	}
	path := filepath.Join(syncDir(base), sessionID(root), "recovery.json")
	file, e := os.Open(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	defer file.Close()
	var r syncRecord
	if e = json.NewDecoder(file).Decode(&r); e != nil {
		return nil, e
	}
	r.eachName(func(name *string, raw *[]byte) {
		if len(*raw) > 0 {
			*name = string(*raw)
		}
	})
	if r.Root != root {
		return nil, errors.New("Recovery belongs to another working tree")
	}
	return &r, nil
}
func (r *syncRecord) clear() error {
	dir, e := syncHome(r.Root)
	if e != nil {
		return e
	}
	e = os.Remove(filepath.Join(dir, "recovery.json"))
	if os.IsNotExist(e) {
		return nil
	}
	return e
}

type syncPeer struct {
	reply    chan bool
	released chan struct{}
}

const syncHandshake = "\x01qe-sync-v1/"

func (a *app) pollPeer() {
	u := &a.syncUI
	if u.peer != nil {
		select {
		case <-u.peer:
			u.peer = nil
			a.checkDisk()
			a.rebuild()
		default:
		}
		return
	}
	if a.session == nil {
		return
	}
	select {
	case p := <-a.peers:
		ok := u.busy == nil && a.gitJob == nil && a.saving == nil && a.moving == nil && a.copying == nil && !a.trashing()
		for _, t := range a.Tabs {
			if !t.Untitled && t.dirty() {
				ok = false
				break
			}
		}
		if ok {
			u.peer = p.released
		}
		p.reply <- ok
	default:
	}
}
func (s *session) holdWindow(ctx context.Context, conn net.Conn) {
	p := syncPeer{make(chan bool, 1), make(chan struct{})}
	defer close(p.released)
	select {
	case s.peers <- p:
		postWake()
	case <-time.After(time.Second):
		return
	}
	select {
	case ok := <-p.reply:
		if !ok {
			return
		}
	case <-time.After(time.Second):
		return
	}
	// A checkout can take any amount of time. The connection closes when the
	// other window finishes or exits, or when this window closes.
	conn.SetDeadline(time.Time{})
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if _, err := conn.Write([]byte{3}); err == nil {
		var b [1]byte
		conn.Read(b[:])
	}
}

// Session locks cover a project folder. Git's write boundary is larger.
// Hold each other open project in this worktree until the writer disconnects.
func holdProjects(ctx context.Context, root, project string) (func(), error) {
	base, e := stateHome()
	if e != nil {
		return nil, e
	}
	var peers []net.Conn
	release := func() {
		for _, c := range peers {
			c.Close()
		}
	}
	for _, prefix := range stateNames {
		parent := filepath.Join(base, prefix)
		entries, e := os.ReadDir(parent)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			release()
			return nil, e
		}
		for _, d := range entries {
			if !d.IsDir() || len(d.Name()) != sessionIDLength {
				continue
			}
			dir := filepath.Join(parent, d.Name())
			data, e := os.ReadFile(filepath.Join(dir, "open-project"))
			if e != nil {
				continue
			}
			other := string(data)
			rel, e := filepath.Rel(root, other)
			if other == project || e != nil || !filepath.IsLocal(rel) {
				continue
			}
			f, e := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR, 0)
			if e != nil {
				release()
				return nil, e
			}
			if lockSession(f) == nil {
				f.Close()
				continue
			}
			owner := windowOwner(f)
			f.Close()
			dial := net.Dialer{Timeout: time.Second}
			c, e := dial.DialContext(ctx, "unix", string(owner))
			if e == nil {
				peers = append(peers, c)
				c.SetDeadline(time.Now().Add(2 * time.Second))
				_, e = io.WriteString(c, syncHandshake+"\x00")
				if e == nil {
					var ok [1]byte
					_, e = io.ReadFull(c, ok[:])
					if e == nil && ok[0] == 3 {
						continue
					}
				}
			}
			release()
			return nil, fmt.Errorf("Another Quack window has drafts or is busy · check %s", other)
		}
	}
	return release, nil
}
func withRepo(ctx context.Context, s syncSnapshot, project string, work func() error) error {
	dir, e := syncHome(s.Common)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(filepath.Join(dir, "writer"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if lockSession(f) != nil {
		return errors.New("Another Git operation is running")
	}
	if project != "" {
		release, e := holdProjects(ctx, s.Root, project)
		if e != nil {
			return e
		}
		defer release()
		if rec, e := loadSyncRecord(s.Root); e != nil {
			return e
		} else if rec != nil && rec.Project != "" && rec.Project != project {
			return fmt.Errorf("Resume in %s", rec.Project)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return work()
}

// Capture the snapshot and project on the UI thread, then validate them
// again under the repository lock before running any mutation.
func (a *app) syncChange(s syncSnapshot, label string, files bool, work func(context.Context) error, finish func(error)) bool {
	u := &a.syncUI
	if u.busy != nil || u.peer != nil || a.gitJob != nil || a.saving != nil || a.moving != nil || a.copying != nil || a.trashing() {
		a.message("Wait for the current operation to finish")
		return false
	}
	project := ""
	if files {
		project = a.root
	}
	u.writing = files
	return a.syncTask(label, func(ctx context.Context) (func(), error) {
		ctx = context.WithValue(ctx, gitJobKey{}, true)
		err := withRepo(ctx, s, project, func() error {
			now, e := syncRead(ctx, s.Root, s)
			if e != nil {
				return e
			}
			if now.Head != s.Head || now.Branch != s.Branch || now.Operation != s.Operation || now.Root != s.Root || now.Common != s.Common {
				return errCheckoutMoved
			}
			return work(ctx)
		})
		return func() {
			u.writing = false
			u.next = time.Time{}
			a.git.requested = true
			if h := a.history; h != nil && a.commits() == h {
				h.refresh = true
			}
			if a.graph != nil {
				a.graph.refresh = true
			}
			if finish != nil {
				finish(err)
			} else if err != nil {
				a.notify(iconWarning, err.Error())
			} else {
				a.notify(iconCheck, label+" complete")
			}
			if files {
				a.checkDisk()
				a.rebuild()
				a.scheduleSearch()
			}
		}, nil
	})
}

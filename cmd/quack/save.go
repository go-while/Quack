package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// The worker reads an immutable tree snapshot. The editor keeps its own
// cursor, undo stack and live root while the kernel writes and syncs files.
type saveItem struct {
	tab      *tab
	snapshot document
	err      error
	indexing bool
}
type saveBatch struct {
	labelAt    time.Time
	then       func() // a Git operation that waits for its drafts
	items      []saveItem
	pending    map[*tab]saveItem
	failures   []string
	count      int
	closeAfter *tab
	stage      *stageRequest
	checkout   *checkoutRequest
	done       chan struct{}
	started    time.Time
	slow       bool // offers to stop
}

func (a *app) busy(t *tab) bool {
	if a.saving != nil {
		if _, ok := a.saving.pending[t]; ok {
			return true
		}
		for i := range a.saving.items {
			if a.saving.items[i].tab == t {
				return true
			}
		}
	}
	return false
}
func (a *app) saveFiles(all bool) bool {
	if all {
		return a.saveTab(nil)
	}
	if a.current() == nil {
		return false
	}
	if a.current().Untitled {
		a.promptSaveAs(false)
		return false
	}
	return a.saveTab(a.current())
}

// A nil target saves all dirty tabs that have a file. Staging can save a specific background tab.
func (a *app) saveTab(target *tab) bool { return a.saveSelected(target, nil) }
func (a *app) saveSelected(target *tab, include func(*tab) bool) bool {
	if a.moving != nil {
		a.message(waitForRename)
		return false
	}
	batch := a.saving
	if batch == nil {
		batch = &saveBatch{}
	}
	requested := false
	for _, t := range a.Tabs {
		if t.Untitled || target != nil && target != t || include != nil && !include(t) || !t.dirty() && !a.busy(t) {
			continue
		}
		item := saveItem{tab: t, err: a.loadTab(t)}
		if item.err == nil {
			item.snapshot = *t.doc
			item.indexing = t.doc.src.ready != nil
			t.doc.lastType = time.Time{}
		}
		requested = true
		if a.saving == nil {
			batch.items = append(batch.items, item)
		} else {
			// Freeze the revision at the keypress. A newer request for the
			// same tab supersedes any write that hasn't started yet.
			if batch.pending == nil {
				batch.pending = make(map[*tab]saveItem)
			}
			batch.pending[t] = item
		}
	}
	if !requested {
		return false
	}
	if a.saving == nil {
		a.saving = batch
		if a.remote != nil {
			a.remote.allowSaves()
		}
		batch.start()
	}
	a.notice = ""
	return true
}

func (batch *saveBatch) start() {
	batch.done = make(chan struct{})
	batch.started, batch.slow = time.Now(), false
	go func() {
		defer close(batch.done)
		for i := range batch.items {
			item := &batch.items[i]
			if item.err == nil {
				item.err = item.snapshot.save()
			}
		}
	}()
}

func (a *app) finishSave(wait bool) bool {
	batch := a.saving
	for {
		if wait {
			<-batch.done
		} else {
			select {
			case <-batch.done:
			default:
				return false
			}
		}
		batch.reconcile(a)
		if a.extensions.client != nil {
			for i := range batch.items {
				if batch.items[i].err == nil {
					a.extensionEvent("save", batch.items[i].tab.Name)
				}
			}
		}
		if len(batch.pending) == 0 {
			break
		}
		batch.items = batch.items[:0]
		for _, t := range a.Tabs {
			if item, ok := batch.pending[t]; ok {
				batch.items = append(batch.items, item)
			}
		}
		batch.pending = nil
		batch.start()
	}
	a.saving = nil
	a.indexGoTypes(true)
	a.git.requested = true
	failures := batch.failures
	a.extensions.programs.saved(len(failures) == 0)
	a.scheduleSearch()
	if len(failures) != 0 {
		a.notify(iconWarning, strings.Join(failures, " · "))
	} else if batch.count == 1 {
		a.notify(iconCheck, "Saved")
	} else {
		a.notify(iconCheck, fmt.Sprintf("Saved %d files", batch.count))
	}
	if r := batch.stage; r != nil && len(failures) == 0 {
		if r.tab.doc != nil && r.tab.doc.root == r.snapshot && r.tab.Name == r.item.name && !r.tab.dirty() {
			r.disk = r.tab.doc.disk
			a.applyStage(r)
		} else {
			a.message(errChangeMoved.Error())
		}
	}
	if t := batch.closeAfter; t != nil && !t.dirty() && t == a.current() {
		a.removeTab(a.Active, true)
		return true
	}
	ok := a.store() && len(failures) == 0
	if ok && batch.then != nil && !a.quit && !a.closeProject {
		batch.then()
	}
	if r := batch.checkout; ok && r != nil && !a.quit && !a.closeProject {
		if a.hasDrafts() {
			a.message("New edits remain in drafts · Switch cancelled")
		} else {
			a.requestCheckout(*r)
		}
	}
	return ok
}

func (batch *saveBatch) reconcile(a *app) {
	for _, item := range batch.items {
		t := item.tab
		if item.err != nil {
			delete(batch.pending, t) // Never retry an ambiguous or failed write automatically.
			if errors.Is(item.err, os.ErrNotExist) {
				t.setFileError(item.err)
				batch.failures = append(batch.failures, t.Name+" · "+missingFileTitle)
			} else {
				batch.failures = append(batch.failures, fmt.Sprintf("%s · %v", t.Name, item.err))
			}
			continue
		}
		t.setFileError(nil)
		d := t.doc
		d.disk, d.savedBOM = item.snapshot.disk, item.snapshot.bom
		if d.version == item.snapshot.version {
			d.saved = d.root
			if a.lsp != nil && a.lsp.diagnostics.doc == d {
				a.lsp.diagnostics.saved = true
				a.lsp.diagnostics.due = time.Now()
			}
		} else if item.indexing && d.src.ready == nil {
			// Line indexing may have completed while the snapshot was on disk.
			d.saved = item.snapshot.root.reindex()
		} else {
			d.saved = item.snapshot.root
		}
		if next, ok := batch.pending[t]; ok {
			// Rebase only against our own successful write. The next worker
			// must still reject any intervening external change.
			next.snapshot.disk, next.snapshot.saved, next.snapshot.savedBOM = d.disk, d.saved, d.savedBOM
			batch.pending[t] = next
		} else {
			batch.count++
		}
		t.logged = nil
	}
}

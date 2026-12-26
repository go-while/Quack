package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/markdown"
)

// The host serves one window. It reads calls from quack until its input ends.
type host struct {
	mu       sync.Mutex
	out      io.Writer
	next     uint64
	waiting  map[uint64]chan extbridge.Message
	machines map[string]*machine
	runs     map[uint64]*machine
}

func newHost(out io.Writer) *host {
	return &host{out: out, waiting: make(map[uint64]chan extbridge.Message), machines: make(map[string]*machine), runs: make(map[uint64]*machine)}
}

func (h *host) send(m extbridge.Message) error {
	b, err := extbridge.Encode(m)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err = h.out.Write(b)
	return err
}

func (h *host) serve(in io.Reader) error {
	r := extbridge.NewReader(in)
	for {
		m, err := r.Next()
		if err != nil {
			if err == io.EOF {
				err = nil
			}
			return err
		}
		switch m.Kind {
		case extbridge.Call:
			var q extbridge.Run
			known := m.Method == extbridge.RunCommand || m.Method == extbridge.ListItems || m.Method == extbridge.OpenItem || m.Method == extbridge.RunAction
			if !known || json.Unmarshal(m.Data, &q) != nil {
				h.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply, Error: extbridge.Errorf(extbridge.InvalidArgument, "unknown call "+m.Method)})
				continue
			}
			h.run(m.ID, m.Extension, m.Method, q)
		case extbridge.Cancel:
			h.mu.Lock()
			x := h.runs[m.ID]
			h.mu.Unlock()
			if x != nil {
				go x.post(func() { x.abort(m.ID) })
			}
		case extbridge.Event:
			h.mu.Lock()
			for _, x := range h.machines {
				if x.manifest.Permissions.Documents != "" {
					x.offer(func() { x.event(m.Method, m.Data) })
				}
			}
			h.mu.Unlock()
		case extbridge.Reply:
			h.mu.Lock()
			reply := h.waiting[m.ID]
			delete(h.waiting, m.ID)
			h.mu.Unlock()
			if reply != nil {
				reply <- m
			}
		}
	}
}

// Ask quack. The answer to a picker can take as long as the user likes.
func (h *host) ask(ctx context.Context, id, method string, data json.RawMessage) (any, error) {
	reply := make(chan extbridge.Message, 1)
	h.mu.Lock()
	h.next++
	n := h.next
	h.waiting[n] = reply
	h.mu.Unlock()
	if err := h.send(extbridge.Message{ID: n, Kind: extbridge.Call, Extension: id, Method: method, Data: data}); err != nil {
		h.mu.Lock()
		delete(h.waiting, n)
		h.mu.Unlock()
		return nil, err
	}
	select {
	case m := <-reply:
		if m.Error != nil {
			return nil, m.Error
		}
		if m.Data == nil {
			return json.RawMessage("null"), nil
		}
		return m.Data, nil
	case <-ctx.Done():
		h.mu.Lock()
		delete(h.waiting, n)
		h.mu.Unlock()
		h.send(extbridge.Message{ID: n, Kind: extbridge.Cancel, Extension: id})
		return nil, ctx.Err()
	}
}

func (h *host) run(id uint64, ext, method string, q extbridge.Run) {
	h.mu.Lock()
	x := h.machines[ext]
	fresh := x == nil || x.ctx.Err() != nil
	if fresh {
		log := newLog(ext)
		x = newMachine(nil, filepath.Base(q.Root), nil, log.write)
		// Events can't reach it before its first job, which loads it.
		x.manifest = &extbridge.Manifest{ID: ext}
		h.machines[ext] = x
	}
	h.runs[id] = x
	h.mu.Unlock()
	done := func(data json.RawMessage, err error) {
		h.mu.Lock()
		delete(h.runs, id)
		h.mu.Unlock()
		h.send(extbridge.Message{ID: id, Kind: extbridge.Reply, Data: data, Error: extbridge.AsError(err)})
	}
	if !fresh {
		go func() {
			select {
			case x.jobs <- func() { x.run(id, method, q, done) }:
			case <-x.ctx.Done():
				done(nil, extbridge.Errorf(extbridge.Cancelled, "The extension was stopped"))
			}
		}()
		return
	}
	go func() {
		err := h.load(x, ext, q)
		if err != nil {
			x.log("error", describe(err))
			h.mu.Lock()
			if h.machines[ext] == x {
				delete(h.machines, ext)
			}
			h.mu.Unlock()
			x.broken = err
			x.stop()
			done(nil, err)
			x.loop() // fails the runs that arrived meanwhile
			return
		}
		x.run(id, method, q, done)
		x.loop()
	}()
}

func (h *host) load(x *machine, ext string, q extbridge.Run) error {
	m, err := extbridge.ReadManifest(q.Dir)
	if err != nil {
		return err
	}
	if m.ID != ext {
		return fmt.Errorf("%s now has the id %s", q.Dir, m.ID)
	}
	// Another window can update it after this one asked the user.
	if q.Allowed != "" && q.Allowed != m.Permissions.Digest() {
		return errors.New("The extension wants other permissions now. Choose Extensions: Reload")
	}
	bundle, err := cachedBundle(x.ctx, q.Dir, m)
	if err != nil {
		return err
	}
	accounts := &accountStore{ext: ext, root: q.Root, manifest: m, tokens: make(map[string]signedIn)}
	accounts.ask = func(ctx context.Context, method string, v any) (json.RawMessage, error) {
		r, err := h.ask(ctx, ext, method, extbridge.Data(v))
		if err != nil {
			return nil, err
		}
		return r.(json.RawMessage), nil
	}
	h.mu.Lock()
	x.manifest = m
	x.backend = func(ctx context.Context, method string, data json.RawMessage) (any, error) {
		switch {
		case method == "http.fetch":
			var q fetchRequest
			if err := json.Unmarshal(data, &q); err != nil {
				return nil, extbridge.Errorf(extbridge.InvalidArgument, err.Error())
			}
			if q.Account != "" {
				return accounts.read(ctx, q)
			}
			return fetch(ctx, m, q)
		case method == "http.send" || strings.HasPrefix(method, "accounts."):
			return accounts.serve(ctx, method, data)
		case method == "project.readFile":
			return readProjectFile(q.Root, data)
		case method == "ui.showPage":
			page, err := renderPage(data)
			if err != nil {
				return nil, err
			}
			data = page
		case strings.HasPrefix(method, "storage."):
			return store(ext, method, data)
		}
		return h.ask(ctx, ext, method, data)
	}
	h.mu.Unlock()
	return x.load(bundle, nil)
}

func renderPage(data json.RawMessage) (json.RawMessage, error) {
	var q struct {
		Run             uint64
		Title, Markdown string
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, err.Error())
	}
	if len(q.Markdown) > extbridge.MaxPage {
		return nil, extbridge.Errorf(extbridge.TooLarge, "A page can have at most 256 KiB")
	}
	c := markdown.Page(q.Markdown)
	return extbridge.Data(extbridge.Page{Run: q.Run, Title: q.Title, Text: c.Hover, Runs: c.Runs}), nil
}

// Compiling needs far more memory than running, so another process does it.
var compileApart = func(ctx context.Context, dir, entry, out string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "bundle", dir, entry, out)
	configure(cmd)
	b, err := cmd.CombinedOutput()
	if text := strings.TrimSpace(string(b)); err != nil && text != "" {
		return errors.New(text)
	}
	return err
}

func cachedBundle(ctx context.Context, dir string, m *extbridge.Manifest) ([]byte, error) {
	key, err := sourceKey(dir)
	if err != nil {
		return nil, err
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	cache := filepath.Join(base, "quack", "extensions")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(cache, m.ID+"@"+key+".js")
	if b, err := os.ReadFile(path); err == nil {
		return b, nil
	}
	if err := compileApart(ctx, dir, m.Main, path); err != nil {
		return nil, err
	}
	old, _ := filepath.Glob(filepath.Join(cache, m.ID+"@*.js"))
	for _, p := range old {
		if p != path {
			os.Remove(p)
		}
	}
	return os.ReadFile(path)
}

// A log that a person or an agent can read. It starts over at 1 MiB.
type extensionLog struct {
	mu   sync.Mutex
	path string
}

func newLog(id string) *extensionLog {
	dir, err := stateDir(id)
	if err != nil {
		return &extensionLog{}
	}
	return &extensionLog{path: filepath.Join(dir, "log.txt")}
}

func (l *extensionLog) write(level, text string) {
	if l.path == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(l.path); err == nil && info.Size() > 1<<20 {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(l.path, flags, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	if len(text) > 16<<10 {
		text = text[:16<<10] + "…"
	}
	fmt.Fprintf(f, "%s %-5s %s\n", time.Now().Format(time.RFC3339), level, text)
}

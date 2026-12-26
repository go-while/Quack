package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/metrics"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

//go:embed runtime.js
var runtimeSource string

//go:embed testing.js
var testingSource string

const (
	callbackLimit = time.Second // of JavaScript without a break
	memoryLimit   = 256 << 20   // for all extensions of a window
	maxCalls      = 64          // without an answer, per extension
	maxTimers     = 1000
)

// Memory of the whole process. Variables so that tests can replace them.
var (
	overLimit = func() bool {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(s)
		return s[0].Value.Uint64() > memoryLimit
	}
	outOfMemory = func() { fatal("The extensions used over 256 MiB of memory") }
)

type backend func(ctx context.Context, method string, data json.RawMessage) (any, error)

// One extension with its own JavaScript engine. Only the goroutine of loop
// may touch vm and the maps.
type machine struct {
	manifest *extbridge.Manifest
	project  string
	backend  backend
	log      func(level, text string)

	ctx     context.Context
	stop    context.CancelFunc
	jobs    chan func()
	vm      *goja.Runtime
	api     *goja.Object // what runtime.js returns
	testing *goja.Object // what testing.js returns, in a test
	calls   map[uint64]context.CancelFunc
	timers  map[uint64]*time.Timer
	runs    map[uint64]func(json.RawMessage, error)
	next    uint64
	broken  error
}

func newMachine(m *extbridge.Manifest, project string, b backend, log func(level, text string)) *machine {
	ctx, stop := context.WithCancel(context.Background())
	return &machine{
		manifest: m, project: project, backend: b, log: log, ctx: ctx, stop: stop,
		jobs: make(chan func(), 256), vm: goja.New(),
		calls: make(map[uint64]context.CancelFunc), timers: make(map[uint64]*time.Timer), runs: make(map[uint64]func(json.RawMessage, error)),
	}
}

func (m *machine) loop() {
	defer func() {
		for _, t := range m.timers {
			t.Stop()
		}
		err := m.broken
		if err == nil {
			err = extbridge.Errorf(extbridge.Cancelled, "The extension was stopped")
		}
		for id, done := range m.runs {
			delete(m.runs, id)
			done(nil, err)
		}
	}()
	for {
		select {
		case <-m.ctx.Done():
			return
		case job := <-m.jobs:
			if m.ctx.Err() != nil {
				return
			}
			job()
		}
	}
}

func (m *machine) post(job func()) {
	select {
	case m.jobs <- job:
	case <-m.ctx.Done():
	}
}

// Events are only hints, so a busy extension misses some.
func (m *machine) offer(job func()) {
	select {
	case m.jobs <- job:
	default:
	}
}

// Run JavaScript with a limit on its time and memory. The engine can't be
// trusted after an interruption, so that ends the extension.
func (m *machine) guard(f func() error) error {
	var mu sync.Mutex
	finished := false
	started := time.Now()
	var check *time.Timer
	mu.Lock()
	check = time.AfterFunc(25*time.Millisecond, func() {
		mu.Lock()
		defer mu.Unlock()
		if finished {
			return
		}
		if overLimit() {
			outOfMemory()
			return
		}
		if time.Since(started) > callbackLimit {
			m.vm.Interrupt("limit")
			return
		}
		check.Reset(25 * time.Millisecond)
	})
	mu.Unlock()
	err := f()
	mu.Lock()
	finished = true
	mu.Unlock()
	check.Stop()
	var interrupted *goja.InterruptedError
	var overflow *goja.StackOverflowError
	if errors.As(err, &interrupted) {
		err = extbridge.Errorf(extbridge.Failed, "The extension ran for over a second without a break")
	} else if !errors.As(err, &overflow) {
		return err
	}
	if m.broken == nil {
		m.broken = err
	}
	m.log("error", err.Error())
	m.stop()
	return err
}

func (m *machine) function(o *goja.Object, name string) func(...any) (goja.Value, error) {
	f, ok := goja.AssertFunction(o.Get(name))
	return func(args ...any) (goja.Value, error) {
		if !ok {
			return nil, fmt.Errorf("%s is not a function", name)
		}
		list := make([]goja.Value, len(args))
		for i, v := range args {
			list[i] = m.vm.ToValue(v)
		}
		return f(goja.Undefined(), list...)
	}
}

func (m *machine) reject(err error) goja.Value {
	e := extbridge.AsError(err)
	o := m.vm.NewObject()
	o.Set("quack", true)
	o.Set("code", e.Code)
	o.Set("message", e.Message)
	return o
}

func (m *machine) native() *goja.Object {
	vm := m.vm
	n := vm.NewObject()
	n.Set("project", m.project)
	n.Set("next", func() uint64 { m.next++; return m.next })
	n.Set("log", func(level, text string) { m.log(level, text) })
	n.Set("declared", func(id string) bool { _, ok := m.manifest.Commands[id]; return ok })
	n.Set("declaredView", func(id string) bool { _, ok := m.manifest.Views[id]; return ok })
	n.Set("permitted", func(method string) string {
		if err := m.allowed(method); err != nil {
			return err.Error()
		}
		return ""
	})
	n.Set("quackCommand", func(id string) *goja.Object {
		if err := m.manifest.Permissions.CheckCommand(id); err != nil {
			return m.reject(err).ToObject(vm)
		}
		return nil
	})
	n.Set("program", func(id string) *goja.Object {
		if err := m.manifest.Permissions.CheckExec(id); err != nil {
			return m.reject(err).ToObject(vm)
		}
		return nil
	})
	n.Set("hostPermitted", func(raw string) string {
		if _, err := allowedURL(m.manifest, raw); err != nil {
			return err.Error()
		}
		return ""
	})
	n.Set("accountRequest", func(server, data string) string {
		var q fetchRequest
		if err := json.Unmarshal([]byte(data), &q); err != nil {
			return err.Error()
		}
		if _, err := accountRequest(m.manifest, q, server); err != nil {
			return err.Error()
		}
		return ""
	})
	n.Set("account", func(id string) map[string]any {
		v, ok := m.manifest.Permissions.Accounts[id]
		if !ok {
			return nil
		}
		return map[string]any{"server": v.Server, "write": v.Write}
	})
	n.Set("cancel", func(id uint64) {
		if cancel := m.calls[id]; cancel != nil {
			cancel()
		}
	})
	n.Set("call", func(id uint64, method, data string) *goja.Promise {
		p, resolve, reject := vm.NewPromise()
		if err := m.allowed(method); err != nil {
			reject(m.reject(err))
			return p
		}
		if len(m.calls) >= maxCalls {
			reject(m.reject(extbridge.Errorf(extbridge.Busy, "Too many calls are waiting for an answer")))
			return p
		}
		ctx, cancel := context.WithCancel(m.ctx)
		m.calls[id] = cancel
		go func() {
			v, err := m.backend(ctx, method, json.RawMessage(data))
			if ctx.Err() != nil {
				err = extbridge.Errorf(extbridge.Cancelled, "The operation was cancelled")
			}
			cancel()
			text := ""
			if err == nil {
				if raw, ok := v.(json.RawMessage); ok {
					text = string(raw)
				} else {
					text = string(extbridge.Data(v))
				}
			}
			m.post(func() {
				delete(m.calls, id)
				m.guard(func() error {
					if err != nil {
						return reject(m.reject(err))
					}
					return resolve(text)
				})
			})
		}()
		return p
	})
	n.Set("setTimeout", func(f goja.Callable, ms float64) uint64 {
		if len(m.timers) >= maxTimers {
			panic(vm.NewTypeError("Too many timers"))
		}
		m.next++
		id := m.next
		m.timers[id] = time.AfterFunc(time.Duration(min(ms, 1<<31)*float64(time.Millisecond)), func() {
			m.post(func() {
				if m.timers[id] == nil {
					return
				}
				delete(m.timers, id)
				if err := m.guard(func() error { _, err := f(goja.Undefined()); return err }); err != nil && m.broken == nil {
					m.log("error", describe(err))
				}
			})
		})
		return id
	})
	n.Set("clearTimeout", func(id uint64) {
		if t := m.timers[id]; t != nil {
			t.Stop()
			delete(m.timers, id)
		}
	})
	return n
}

func (m *machine) allowed(method string) error {
	p := m.manifest.Permissions
	need := ""
	switch method {
	case "documents", "documents.active", "documents.read", "documents.select":
		if p.Documents == "" {
			need = `"documents": "read"`
		}
	case "documents.edit":
		if p.Documents != "edit" {
			need = `"documents": "edit"`
		}
	case "project.readFile":
		if p.Project == "" {
			need = `"project": "read"`
		}
	case "git.status":
		if p.Git == "" {
			need = `"git": "read"`
		}
	case "git.checkout", "git.reviewPush":
		if p.Git != "checkout" {
			need = `"git": "checkout"`
		}
	}
	if strings.HasPrefix(method, extbridge.HostPrefix) {
		return extbridge.Errorf(extbridge.PermissionDenied, "An extension can't call this")
	}
	if need == "" {
		return nil
	}
	return extbridge.Errorf(extbridge.PermissionDenied, "Add "+need+" to permissions in quack.json")
}

// The JavaScript stack uses the lines of the TypeScript source.
func describe(err error) string {
	var e *goja.Exception
	if errors.As(err, &e) {
		return e.String()
	}
	return err.Error()
}

func (m *machine) body(name, source string, args ...any) (*goja.Object, error) {
	v, err := m.vm.RunScript(name, "(function(native){"+source+"\n})")
	if err != nil {
		return nil, err
	}
	f, _ := goja.AssertFunction(v)
	list := make([]goja.Value, len(args))
	for i, a := range args {
		list[i] = m.vm.ToValue(a)
	}
	if v, err = f(goja.Undefined(), list...); err != nil {
		return nil, err
	}
	return v.ToObject(m.vm), nil
}

// Load has to run on the loop, or before it starts.
func (m *machine) load(bundle []byte, tests []byte) error {
	return m.guard(func() error {
		// Without this the engine would read files named by a source map.
		m.vm.SetParserOptions(parser.WithSourceMapLoader(func(path string) ([]byte, error) {
			return nil, errors.New("only inline source maps")
		}))
		m.vm.SetMaxCallStackSize(10000)
		rejected := make(map[*goja.Promise]bool)
		m.vm.SetPromiseRejectionTracker(func(p *goja.Promise, op goja.PromiseRejectionOperation) {
			if op == goja.PromiseRejectionHandle {
				delete(rejected, p)
				return
			}
			// A handler often follows within the same callback.
			rejected[p] = true
			go m.offer(func() {
				if rejected[p] {
					delete(rejected, p)
					m.log("error", "Unhandled rejection: "+m.text(p.Result()))
				}
			})
		})
		native := m.native()
		var err error
		if tests != nil {
			if m.testing, err = m.body("quack:testing", testingSource, native); err != nil {
				return err
			}
			native = m.testing.Get("native").ToObject(m.vm)
		}
		if m.api, err = m.body("quack:runtime", runtimeSource, native); err != nil {
			return err
		}
		globals := m.api.Get("globals").ToObject(m.vm)
		for _, k := range globals.Keys() {
			m.vm.Set(k, globals.Get(k))
		}
		if tests != nil {
			if _, err := m.function(m.testing, "connect")(m.api); err != nil {
				return err
			}
		}
		exports, err := m.module("extension.js", bundle, tests != nil)
		if err != nil {
			return err
		}
		activate, ok := goja.AssertFunction(exports.Get("activate"))
		if !ok {
			return fmt.Errorf("%s must export a function named activate", m.manifest.Main)
		}
		v, err := activate(goja.Undefined())
		if err != nil {
			return err
		}
		if _, ok := v.Export().(*goja.Promise); ok {
			return errors.New("activate must not be async. Register commands in it and do the work when they run")
		}
		if tests != nil {
			_, err = m.module("tests.js", tests, true)
		}
		return err
	})
}

func (m *machine) module(name string, source []byte, tests bool) (*goja.Object, error) {
	v, err := m.vm.RunScript(name, "(function(module,exports,require){"+string(source)+"\n})")
	if err != nil {
		return nil, err
	}
	f, _ := goja.AssertFunction(v)
	mod, exports := m.vm.NewObject(), m.vm.NewObject()
	mod.Set("exports", exports)
	require := func(name string) goja.Value {
		if name == "quack" {
			return m.api.Get("modules").ToObject(m.vm).Get("quack")
		}
		if name == "quack/test" && tests {
			return m.testing.Get("module")
		}
		panic(m.vm.NewTypeError("There is no module " + name))
	}
	if _, err := f(goja.Undefined(), mod, exports, m.vm.ToValue(require)); err != nil {
		return nil, err
	}
	return mod.Get("exports").ToObject(m.vm), nil
}

func (m *machine) text(v goja.Value) string {
	if v == nil {
		return "undefined"
	}
	if o, ok := v.(*goja.Object); ok {
		if s := o.Get("stack"); s != nil && !goja.IsUndefined(s) {
			return s.String()
		}
	}
	return v.String()
}

// Call done with the result of a promise, on the loop.
func (m *machine) settle(v goja.Value, done func(json.RawMessage, error)) {
	then, ok := goja.AssertFunction(v.ToObject(m.vm).Get("then"))
	if !ok {
		done(nil, nil)
		return
	}
	then(v, m.vm.ToValue(func(v goja.Value) {
		if s, ok := v.Export().(string); ok && s != "" {
			done(json.RawMessage(s), nil)
			return
		}
		done(nil, nil)
	}), m.vm.ToValue(func(e goja.Value) {
		code := extbridge.Failed
		text := m.text(e)
		if o, ok := e.(*goja.Object); ok {
			if c := o.Get("code"); c != nil && o.Get("name") != nil && o.Get("name").String() == "QuackError" {
				code, text = c.String(), o.Get("message").String()
			}
		}
		done(nil, extbridge.Errorf(code, text))
	}))
}

// Run a command or a handler of a view. done is called once, also when the
// extension breaks.
func (m *machine) run(id uint64, method string, q extbridge.Run, done func(json.RawMessage, error)) {
	m.runs[id] = done
	finish := func(data json.RawMessage, err error) {
		if m.runs[id] != nil {
			delete(m.runs, id)
			done(data, err)
		}
	}
	err := m.guard(func() error {
		v, err := m.function(m.api, "run")(id, method, string(extbridge.Data(q)))
		if err == nil {
			m.settle(v, finish)
		}
		return err
	})
	if err != nil {
		finish(nil, err)
	}
}

func (m *machine) abort(id uint64) {
	m.guard(func() error { _, err := m.function(m.api, "abort")(id); return err })
}

func (m *machine) event(name string, data json.RawMessage) {
	m.guard(func() error {
		v, err := m.vm.RunString("JSON.parse")
		if err != nil {
			return err
		}
		parse, _ := goja.AssertFunction(v)
		if v, err = parse(goja.Undefined(), m.vm.ToValue(string(data))); err != nil {
			return err
		}
		_, err = m.function(m.api, "event")(name, v)
		return err
	})
}

// Commands or views that quack.json declares but activate doesn't register.
func (m *machine) missing(kind string) (list []string) {
	var ids []string
	if kind == "command" {
		for id := range m.manifest.Commands {
			ids = append(ids, id)
		}
	} else {
		for id := range m.manifest.Views {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		v, err := m.function(m.api, "missing")(kind, m.vm.NewArray(id))
		if err == nil && v.ToObject(m.vm).Get("length").ToInteger() > 0 {
			list = append(list, id)
		}
	}
	return list
}

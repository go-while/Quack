package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Programs that extensions run, such as compilers. They belong to quack, so
// that they don't share the memory limit of the host. The window only starts
// a worker for each of them and tells it to stop.
const (
	maxRunningPrograms = 4
	programGrace       = 2 * time.Second // to end by itself after a cancel
	programQuitGrace   = 150 * time.Millisecond
)

var programLimit = 10 * time.Minute

type extensionProgram struct {
	ext, name string
	call      uint64
	run       *extensionRun
	args      []string
	dir       string
	older     []*extensionProgram // end these first
	ready     chan bool           // whether saves have worked
	halt      chan struct{}
	done      chan struct{}
	mu        sync.Mutex
	stopped   bool
	cmd       *exec.Cmd // while it runs
}

type programSet struct {
	mu   sync.Mutex
	list map[*extensionProgram]bool // whether it still waits for a save
}

func (s *programSet) pick(match func(*extensionProgram) bool) (list []*extensionProgram) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.list {
		if match == nil || match(p) {
			list = append(list, p)
		}
	}
	return list
}

func (s *programSet) add(p *extensionProgram, waits bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.list == nil {
		s.list = make(map[*extensionProgram]bool)
	}
	s.list[p] = waits
	if !waits {
		p.ready <- true
	}
}

func (s *programSet) remove(p *extensionProgram) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.list, p)
}

func (s *programSet) saved(ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p, waits := range s.list {
		if waits {
			s.list[p] = false
			p.ready <- ok
		}
	}
}

// Never blocks. A nil match stops all of them.
func (s *programSet) stop(match func(*extensionProgram) bool) {
	for _, p := range s.pick(match) {
		go p.stop(programGrace)
	}
}

// The window is gone, so nothing may stay behind.
func (s *programSet) end() {
	var wait sync.WaitGroup
	for _, p := range s.pick(nil) {
		wait.Add(1)
		go func() { defer wait.Done(); p.stop(programQuitGrace) }()
	}
	wait.Wait()
}

func (p *extensionProgram) signal(force bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.stopped {
		p.stopped = true
		close(p.halt)
	}
	if p.cmd == nil {
		return false
	}
	stopProgram(p.cmd, force)
	return true
}

func (p *extensionProgram) stop(grace time.Duration) {
	if !p.signal(false) {
		return
	}
	select {
	case <-p.done:
	case <-time.After(grace):
		p.signal(true)
	}
}

var terminalCodes = regexp.MustCompile("\x1b(\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(\x07|\x1b\\\\))")

// Keeps the start, since the first errors of a compiler matter most.
type programOutput struct {
	text  []byte
	extra bool
}

func (o *programOutput) Write(b []byte) (int, error) {
	n := min(len(b), extbridge.MaxOutput-len(o.text))
	o.text = append(o.text, b[:n]...)
	o.extra = o.extra || n < len(b)
	return len(b), nil
}

func (o *programOutput) String() string {
	s := strings.ToValidUTF8(string(o.text), "\uFFFD")
	return strings.ReplaceAll(terminalCodes.ReplaceAllString(s, ""), "\r\n", "\n")
}

func (p *extensionProgram) work() (any, error) {
	defer close(p.done)
	cancelled := extbridge.Errorf(extbridge.Cancelled, "The program was stopped")
	for _, old := range p.older {
		<-old.done
	}
	select {
	case ok := <-p.ready:
		if !ok {
			return nil, extbridge.Errorf(extbridge.Failed, p.args[0]+" didn’t run, since a file could not be saved")
		}
	case <-p.halt:
		return nil, cancelled
	}
	name := p.args[0]
	if name = filepath.FromSlash(name); filepath.Base(name) != name && !filepath.IsAbs(name) {
		name = filepath.Join(p.dir, name)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, extbridge.Errorf(extbridge.NotFound, "Could not run "+p.args[0]+". Check that it is installed and on PATH")
	}
	var output programOutput
	cmd := backgroundCommand(context.Background(), path, p.args[1:]...)
	programGroup(cmd)
	cmd.Dir, cmd.Env = p.dir, append(os.Environ(), "NO_COLOR=1")
	cmd.Stdout, cmd.Stderr = &output, &output // the same, so the order stays
	cmd.WaitDelay = time.Second               // for a child that keeps the pipe

	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil, cancelled
	}
	if err = cmd.Start(); err == nil {
		p.cmd = cmd
	}
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var late atomic.Bool
	timer := time.AfterFunc(programLimit, func() { late.Store(true); p.stop(programGrace) })
	err = cmd.Wait()
	timer.Stop()
	p.mu.Lock()
	stopLeftovers(cmd)
	p.cmd = nil
	stopped := p.stopped
	p.mu.Unlock()
	var exit *exec.ExitError
	switch {
	case late.Load():
		return nil, extbridge.Errorf(extbridge.Failed, fmt.Sprintf("%s was stopped after %v", p.args[0], programLimit))
	case stopped:
		return nil, cancelled
	case err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay):
		return nil, err
	}
	return extbridge.ExecResult{Code: cmd.ProcessState.ExitCode(), Output: output.String(), Truncated: output.extra}, nil
}

// The user can go on typing, since a program doesn't take the focus.
func (c *extensionClient) runOf(a *app, m extbridge.Message, id uint64) *extensionRun {
	r := a.extensions.runs[id]
	if r == nil || r.ext.ID != m.Extension {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The command has finished"))
		return nil
	}
	return r
}

func programKey(ext, name string) string { return ext + " " + name }

func (c *extensionClient) execFor(a *app, m extbridge.Message, q extbridge.Exec) {
	r := c.runOf(a, m, q.Run)
	if r == nil {
		return
	}
	if err := r.ext.Permissions.CheckExec(q.Program); err != nil {
		c.reply(m.ID, nil, err)
		return
	}
	args := r.ext.Permissions.Programs[q.Program]
	if args == nil {
		line := a.Programs[programKey(r.ext.ID, q.Program)]
		var err error
		if args, err = splitCommand(line); err != nil {
			if c.running(a, m, q.Run) == nil {
				return
			}
			r.ask = m.ID
			a.askProgram(r.ext, q.Program, line, "Run it, and remember it for this project",
				func(p *commandPalette) { r.picker, p.cancel = p, func() { c.answer(a, r, nil) } },
				func(args []string) {
					r.ask, r.picker = 0, nil
					r.origin = a.extensionOrigin()
					c.start(a, r, m.ID, q.Program, args)
				})
			return
		}
	}
	c.start(a, r, m.ID, q.Program, args)
}

func (c *extensionClient) start(a *app, r *extensionRun, call uint64, name string, args []string) {
	set := &a.extensions.programs
	p := &extensionProgram{
		ext: r.ext.ID, name: name, call: call, run: r, args: args, dir: a.root,
		ready: make(chan bool, 1), halt: make(chan struct{}), done: make(chan struct{}),
	}
	// Running it again means that the user wants a new result.
	p.older = set.pick(func(v *extensionProgram) bool { return v.ext == p.ext && v.name == name })
	if len(p.older) == 0 && len(set.pick(nil)) >= maxRunningPrograms {
		c.reply(call, nil, extbridge.Errorf(extbridge.Busy, "Too many programs are running"))
		return
	}
	for _, old := range p.older {
		go old.stop(programGrace)
	}
	set.add(p, a.saving != nil)
	go func() {
		// Without the host, nothing can use the result.
		detach := context.AfterFunc(c.ctx, func() { p.stop(programGrace) })
		v, err := p.work()
		detach()
		set.remove(p)
		c.reply(call, v, err)
	}()
}

func splitCommand(line string) ([]string, error) {
	return extbridge.SplitCommand(line, runtime.GOOS != "windows")
}

// Quack asks, so an extension can neither suggest a command nor see it.
// opened gets each of the two pickers.
func (a *app) askProgram(ext *installedExtension, name, line, verb string, opened func(*commandPalette), done func([]string)) {
	title := ext.Permissions.CustomPrograms[name]
	a.askText(ext.Name+" · "+title, line, func(line string) {
		line = strings.TrimSpace(line)
		args, err := splitCommand(line)
		if err != nil {
			a.notify(iconWarning, err.Error())
			a.askProgram(ext, name, line, verb, opened, done)
			return
		}
		list := []menuAction{cancelChoice(), choice(iconCheck, verb, func() {
			if a.Programs == nil {
				a.Programs = make(map[string]string)
			}
			a.Programs[programKey(ext.ID, name)] = line
			a.checkpointSoon()
			done(args)
		})}
		list = append(list, section("Runs with your full access", choice(iconRight, extbridge.CommandLine(args), nil))...)
		list = append(list, section("In", choice(iconFolder, a.root, nil))...)
		a.askMenu(choice(iconWarning, title+" for "+ext.Name, nil), list...)
		opened(a.picker)
	})
	opened(a.picker)
}

func (a *app) changePrograms() {
	list := []menuAction{closeChoice()}
	for _, key := range slices.Sorted(maps.Keys(a.Programs)) {
		id, name, _ := strings.Cut(key, " ")
		forget := func() {
			delete(a.Programs, key)
			a.checkpointSoon()
			a.message("The command is forgotten")
		}
		ext := a.extensions.byID(id)
		if ext == nil || ext.Permissions.CustomPrograms[name] == "" {
			list = append(list, section(id+" · no longer used", choice(iconClose, "Forget "+a.Programs[key], forget))...)
			continue
		}
		heading := ext.Name + " · " + ext.Permissions.CustomPrograms[name]
		list = append(list, section(heading, choice(iconPencil, a.Programs[key], func() {
			a.askProgram(ext, name, a.Programs[key], "Use it for this project", func(*commandPalette) {}, func([]string) { a.message("The command is changed") })
		}))...)
		list = append(list, section(heading, choice(iconClose, "Forget it", forget))...)
	}
	a.askMenu(choice(iconExtension, "Commands of this project", nil), list...)
}

// This needs no command, as the user may have gone on when a build ends. Only a
// command opens the panel, so that nothing opens it in the background.
func (c *extensionClient) setProblems(a *app, m extbridge.Message, q extbridge.SetProblems) {
	ext := a.extensions.byID(m.Extension)
	if ext == nil {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The extension is no longer installed"))
		return
	}
	files := make(map[string][]lspbridge.Diagnostic)
	for _, v := range q.Problems {
		name := problemFile(a.root, v.Path)
		d := lspbridge.Diagnostic{Severity: lspbridge.Error, Message: v.Message, Source: ext.Name, Code: v.Code}
		if v.Severity == "warning" {
			d.Severity = lspbridge.Warning
		}
		d.Range.Start = lspbridge.Position{Line: max(0, v.Position.Line), Character: max(0, v.Position.Character)}
		d.Range.End = d.Range.Start
		files[name] = append(files[name], d)
	}
	had := a.session.problems.publish(ext.ID, files)
	if len(files) > 0 {
		for _, r := range a.extensions.runs {
			a.ProblemsPanel = a.ProblemsPanel || r.ext.ID == ext.ID
		}
	} else if had {
		a.closeEmptyProblems()
	}
	a.paint = true
	c.reply(m.ID, nil, nil)
}

// Compilers print paths in many ways. A file outside of the project keeps its
// full path, and can't be opened.
func problemFile(root, path string) string {
	name := filepath.FromSlash(path)
	if !filepath.IsAbs(name) {
		name = filepath.Join(root, name)
	}
	if rel, err := filepath.Rel(root, name); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	return filepath.Clean(name)
}

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/QuackEditor/Quack/internal/registry"
)

const appName = "Quack"

// Make sets this to the commit and release builds to the version with the Go linker's -X flag.
var appVersion = "dev"

var traceOut = os.Stderr

func run(ready *os.File) (err error) {
	begin := time.Now()
	version := flag.Bool("version", false, "print the Quack version and exit")
	restart := flag.Bool("restart", false, "restart every open window with this executable and exit")
	wait := flag.Bool("wait", false, "stay in the foreground until the window closes")
	trace := flag.Bool("trace", false, "stay in the foreground and report renderer and first-frame timings")
	traceFile := flag.String("trace-file", "", "append trace output to a file and run in the foreground")
	fullscreen := flag.Bool("fullscreen", false, "use the full desktop")
	maximized := flag.Bool("maximized", false, "start maximized")
	var desktop bool
	if runtime.GOOS == "windows" {
		flag.BoolVar(&desktop, "install-protocol", false, "register quack:// extension links for this user")
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		flag.BoolVar(&desktop, "install-desktop", false, "install the Linux/BSD desktop launcher and icons for this executable")
	}
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: quack [options] [folder | file | ssh://[user@]host[:port]/folder | quack://extensions/install?url=…]")
		fmt.Fprintln(os.Stderr, "Run quack to choose a project or quack . to open the current folder.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *version {
		fmt.Println(appName, appVersion)
		return nil
	}
	if *restart {
		return restartWindows()
	}
	if desktop {
		if runtime.GOOS == "windows" {
			return registerProtocol()
		}
		return installLauncher()
	}
	if flag.NArg() > 1 {
		flag.Usage()
		return fmt.Errorf("open one project at a time")
	}
	if *traceFile != "" {
		f, err := os.OpenFile(*traceFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return err
		}
		defer f.Close()
		traceOut = f
		*trace = true
	}
	if *trace {
		traceStart = begin
	}
	if runtime.GOOS != "windows" && !(runtime.GOOS == "darwin" && os.Getppid() == 1) && ready == nil && !*wait && !*trace {
		return launchDetached(os.Args[1:])
	}
	detached, restored := ready != nil, restartedView()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reportReady := func() {
		if ready != nil {
			ready.WriteString(startupOK)
			ready.Close()
			ready = nil
		}
	}
	s := &session{}
	var file, link string
	if strings.HasPrefix(flag.Arg(0), "quack:") {
		link = flag.Arg(0)
		if _, err := registry.ParseInstall(link); err != nil {
			return err
		}
		if forwardInstall(ctx, link) {
			reportReady()
			return nil
		}
	} else if flag.NArg() != 0 {
		arg, err := desktopPath(flag.Arg(0))
		if err != nil {
			return err
		}
		result := launchProject(ctx, arg)
		if result.raised {
			reportReady()
			return nil
		}
		if result.err == nil {
			s, file = result.session, result.file
		} else if restored == nil {
			return result.err
		} else {
			// The old window is gone. Report a lost SSH connection in a new one.
			restored.failed = result.err
		}
	}
	a, e := newApp(s, file, *maximized, *fullscreen)
	if e != nil {
		if s.root != "" {
			s.close()
		}
		return e
	}
	win := a.win
	var next *relaunch
	defer func() {
		if next != nil {
			err = next.start()
		}
	}()
	defer win.close()
	defer a.textRuns.close()
	a.trace = *trace
	a.restoreView(restored)
	if link != "" {
		a.receiveInstall(link)
	}
	a.render()
	restored.minimize(win)
	traceStart = time.Time{}
	if *trace {
		fmt.Fprintf(traceOut, "%s · %s · %dx%d · %.2fx scale · first frame %s\n", appName, win.renderer, win.pixelW, win.pixelH, win.pixelScale, time.Since(begin))
	}
	stop, restarts, stopListening := quitSignals()
	defer stopListening()
	if stopRestarts, err := listenForRestart(restarts); err == nil {
		defer stopRestarts()
	} else {
		fmt.Fprintln(os.Stderr, "quack: window restart:", err)
	}
	for {
		if a.welcome != nil {
			reportReady()
			if !a.waitForProject(ctx, cancel, stop) {
				next = a.relaunch(detached)
				return nil
			}
			a.render()
		}
		a.runProject(stop, reportReady)
		if a.quit {
			next = a.relaunch(detached)
			return nil
		}
		a = a.returnToWelcome()
		a.render()
	}
}

// Queue the signal before waking SDL so the UI cannot go back to sleep
// between the notification and delivery. Stop posting before teardown.
// Restart requests share the signal queue.
func quitSignals() (<-chan os.Signal, chan<- os.Signal, func()) {
	signals := make(chan os.Signal, 1)
	stop := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(signals, syscall.SIGTERM, os.Interrupt)
	go func() {
		defer close(done)
		for s := range signals {
			select {
			case stop <- s:
				postWake()
			default:
			}
		}
	}()
	return stop, signals, func() {
		signal.Stop(signals)
		close(signals)
		<-done
	}
}

// Release the project lock and its workers before the welcome screen can
// offer the same folder again.
func (a *app) runProject(stop <-chan os.Signal, reportReady func()) {
	s, win := a.session, a.win
	defer a.watchRedraw()()
	defer s.close()
	defer a.git.stop()
	defer a.blame.stop()
	defer a.avatars.stop()
	defer a.closeHistory()
	defer a.closeGraph()
	defer a.closeReview()
	defer a.changes.stop()
	defer a.minimap.stop()
	defer a.goTypes.stop()
	defer a.stopLSP()
	defer a.stopExtensions()
	defer a.extensions.programs.end()
	defer a.stopChoosing()
	defer a.extensions.catalog.stop()
	defer a.cancelScan()
	a.git.requested = true
	if s.remote == nil {
		s.peers = make(chan syncPeer, 1)
		p := filepath.Join(filepath.Dir(s.state), "open-project")
		if os.WriteFile(p, []byte(s.root), 0600) == nil {
			defer os.Remove(p)
		}
	}
	if stopListening, err := s.listenForRaise(postRaise); err == nil {
		defer stopListening()
	} else {
		fmt.Fprintln(os.Stderr, "quack: window activation:", err)
	}
	reportReady()
	var launching chan error
	recentSaved := make(chan error, 1)
	go func() { recentSaved <- rememberProject(s.root) }()
	if r := s.remote; r != nil {
		defer a.stopRefresh()
		defer func() { r.wait = nil }()
		r.wait = func(done <-chan struct{}, cancel func()) { a.waitRemote(done, cancel, stop, win.next) }
		r.startWatch()
	}
	for {
		if s.remote != nil {
			s.remote.stopped = false
		}
		a.tick()
		select {
		case sig := <-stop:
			a.quitFor(sig)
		case err := <-launching:
			launching = nil
			if err != nil {
				a.notify(iconWarning, "Could not open a new window · "+err.Error())
			}
		case err := <-recentSaved:
			recentSaved = nil
			if err != nil {
				a.notify(iconWarning, "Could not update recent projects · "+err.Error())
			}
		default:
		}
		if (a.quit || a.closeProject) && a.syncUI.cancel != nil {
			a.syncUI.cancel()
		}
		if (a.quit || a.closeProject) && a.syncUI.busy == nil && a.saving == nil && a.copying == nil && a.moving == nil && !a.trashing() && a.gitJob == nil && a.clearingCaches == nil {
			if a.cancel != nil {
				a.cancel()
			}
			win.rememberWindow(s)
			if (a.syncUI.editor == nil || a.syncUI.editor.save()) && a.store() {
				if recentSaved != nil {
					<-recentSaved
				}
				return
			}
			a.quit, a.closeProject, a.restart = false, false, ""
		}
		now := time.Now()
		if win.scrollClock.ready(now, a.scrolling() || !a.tabRow.last.IsZero()) {
			a.paintFrame(now)
			if e, ok := a.settleRelease(); ok {
				a.queued = slices.Insert(a.queued, 0, e)
			}
		}
		now = time.Now()
		wait := a.wait()
		if launching != nil || recentSaved != nil {
			wait = min(wait, 500)
		}
		timeout := a.inputTimeout(win.scrollClock.timeout(wait, now), now)
		if len(a.queued) > 0 {
			timeout = 0
		}
		for i := 0; i < 64; i++ {
			ev, ok := a.nextEvent(timeout)
			if !ok {
				break
			}
			timeout = 0
			if !ev.settled {
				a.trackRelease(ev)
			}
			if ev.kind == evRaise && strings.HasPrefix(ev.file, "quack://") {
				win.raise()
				a.receiveInstall(ev.file)
				continue
			}
			if (a.syncUI.peer != nil || a.syncUI.writing) && ev.kind != evWindow && ev.kind != evQuit {
				continue
			}
			if a.mergeEvent(ev) {
				continue
			}
			switch ev.kind {
			case evRaise:
				win.raise()
				if ev.file != "" {
					a.returning = nil
					a.openRequestedFile(ev.file)
				}
			case evQuit:
				a.quit = true
			case evWindow:
				if !(a.hoverDrag() && (ev.button == mouseLeave || ev.button == mouseEnter)) {
					a.dismissCommitHint()
					a.dismissHover()
				}
				a.arrow.input(ev)
				a.paint = true
				switch ev.button {
				case windowResized, windowMoved:
					win.rememberWindow(s)
				case windowHitTest:
					// SDL consumes presses on native title bar and resize regions.
					a.blurSearch()
				case focusGained:
					a.gainFocus()
				case focusLost:
					a.keys.cancelPending()
					a.keys.stroke = ""
					a.focused = false
					a.setSymbolModifier(event{})
					a.treeMenu = nil
					a.endTabDrag(false)
					a.status.menu, a.status.pressed = 0, 0
					if a.picker != nil {
						a.picker.pressed = 0
					}
					a.drag = ""
					a.pressed = noButton
					a.link = editorLink{}
					a.dialogPressed = noPart
					if a.settings != nil {
						a.settings.pressed = 0
					}
				case mouseLeave:
					a.status.copied = false
					if a.tabRow.drag == nil && a.drag != "select" && a.drag != messageDrag && !a.hoverDrag() {
						a.mx, a.my = -1, -1
					}
				case windowClose:
					a.quit = true
				}
			case evKey, evKeyUp:
				a.setSymbolModifier(ev)
				if ev.kind == evKey {
					a.returning = nil // the user has moved on
					a.keyboardInput()
					a.key(ev)
				}
			case evText:
				a.returning = nil
				a.keyboardInput()
				a.typed(ev.key)
			case evMouse, evDown, evUp, evWheel:
				if ev.kind == evDown || ev.kind == evWheel {
					a.returning = nil // but not the release that opened the project
				}
				if ev.kind != evMouse {
					a.blink.restart()
				}
				a.mouse(ev)
			}
			if a.newWindow {
				a.newWindow = false
				if launching == nil {
					// Wait for the new welcome frame off the UI thread.
					done := make(chan error, 1)
					launching = done
					go func() { done <- launchDetached(nil) }()
				}
			}
			if a.quit || a.closeProject {
				break
			}
		}
	}
}

func (a *app) gainFocus() {
	a.syncUI.next = time.Time{}
	a.blink.restart()
	if !a.focused && a.checkout == nil && a.syncUI.peer == nil && !a.syncUI.writing {
		if a.remote != nil {
			a.refreshRemote()
		} else {
			a.checkDisk()
			a.rebuild()
		}
		a.focusView(time.Now())
	}
	a.focused = true
}

// SDL ignores some X11 focus changes but still delivers the keys. Getting
// one means the window has focus, or the caret would stay hidden.
func (a *app) keyboardInput() {
	if !a.focused {
		a.gainFocus()
	}
	a.blink.restart()
	a.paint = true
}

type projectResult struct {
	session *session
	file    string
	raised  bool
	err     error
}

func launchProject(ctx context.Context, arg string) projectResult {
	return openProjectContext(ctx, arg, true)
}

func openProject(arg string) (*session, string, error) {
	result := launchProject(context.Background(), arg)
	return result.session, result.file, result.err
}

func openProjectContext(ctx context.Context, arg string, allowFile bool) projectResult {
	var remote *sshProject
	var root string
	if strings.HasPrefix(arg, "ssh:") {
		r, err := parseSSH(arg)
		if err != nil {
			return projectResult{err: err}
		}
		remote, root = r, r.url
	} else {
		path, err := filepath.Abs(arg)
		if err != nil {
			return projectResult{err: err}
		}
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return projectResult{err: err}
		}
		info, err := os.Stat(path)
		if err != nil {
			return projectResult{err: err}
		}
		if !info.IsDir() {
			if !allowFile {
				return projectResult{err: fmt.Errorf("That project is no longer a folder")}
			}
			if forwardFile(ctx, path) {
				return projectResult{raised: true}
			}
			s, err := openSession(filepath.Dir(path))
			return projectResult{session: s, file: filepath.Base(path), err: err}
		}
		root = path
	}

	s, err := openSession(root)
	if owner, ok := err.(projectInUse); ok && owner.raise(ctx, "") {
		return projectResult{raised: true}
	}
	if err != nil {
		return projectResult{err: err}
	}
	if remote != nil {
		s.remote = remote
		remote.multiplex()
		// Without a window yet, there is nobody to cancel.
		limit, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var v sshReply
		v, err = remote.exchange(limit, &remote.sshChannel, listRequest(s.Expanded), nil, nil)
		remote.initial = v.entries()
		if err != nil {
			s.close()
			return projectResult{err: &os.PathError{Op: "open", Path: root, Err: err}}
		}
	}
	return projectResult{session: s}
}

func (s *session) title() string {
	if s.remote != nil {
		return s.remote.title
	}
	if s.root == "" {
		return appName
	}
	return filepath.Base(s.root)
}

func (a *app) openRequestedFile(name string) {
	if a.settings != nil {
		a.toggleSettings()
	}
	if a.picker != nil {
		a.finishCommands(false)
	}
	a.treeMenu = nil
	defer a.remember(a.location())
	a.openMode(name, false)
	if a.activeName() == name {
		a.keepPreview()
		a.blink.restart()
	}
}

func (a *app) loadProject(file string) {
	a.pickTip()
	if a.session != nil {
		a.session.capture = a.captureWorld
		if a.World != nil {
			a.recallWorld(a.World)
		}
	}
	a.setFontBase(a.prefs.FontSize)
	a.rebuild()
	if file != "" {
		a.open(file)
	} else {
		a.activate(a.Active)
		if a.dialog == "" {
			a.focus = "search"
			if a.World != nil {
				a.restoreWorld(a.World)
			}
		}
	}
	if a.session != nil && len(a.recovered) != 0 {
		a.notify(iconWarning, strings.Join(a.recovered, " · "))
		a.recovered = nil
	}
	a.opened = time.Time{}
}

func initialApp(s *session) *app {
	return &app{session: s, focus: "code", focused: true, treeSelect: -1, resultList: resultList{resultSelect: -1}}
}

func (a *app) loadWelcome() {
	a.setFontBase(a.prefs.FontSize)
	a.mx, a.my = -1, -1
	a.welcome = newWelcome()
}

func (a *app) returnToWelcome() *app {
	next := initialApp(&session{})
	next.painter, next.prefs, next.shortcuts, next.unsaved, next.trace = a.painter, a.prefs, a.shortcuts, a.unsaved, a.trace
	next.loadWelcome()
	next.rows = nil
	if a.settings == nil && next.Font != a.Font {
		next.fonts()
	}
	next.win.showWelcome()
	return next
}

// SDL and GL stay on the locked main thread. The loader owns the session
// until it hands it off, so the first directory scan overlaps driver startup.
func newApp(s *session, file string, maximized, fullscreen bool) (*app, error) {
	var fonts systemFonts
	var fontErr error
	loaded := make(chan *app, 1)
	prefs, prefsErr := loadPreferences() // the window needs its scale
	go func() {
		a := initialApp(s)
		a.prefs = prefs
		if prefsErr != nil {
			a.notify(iconWarning, "Could not read settings · "+prefsErr.Error())
		}
		if err := a.loadShortcuts(); err != nil {
			a.notify(iconWarning, "Could not read "+shortcutsFile+" · "+err.Error())
		}
		fonts, fontErr = editorFonts(a.prefs.FontFile, a.prefs.InterfaceFont)
		if a.prefs.FontFile != fonts.path {
			a.prefs.FontFile = ""
		}
		a.prefs.InterfaceFont = fonts.sansPath
		if s.root == "" {
			a.loadWelcome()
		} else {
			a.loadProject(file)
		}
		loaded <- a
	}()
	win, err := newWindow(s.title(), s.Window, prefs.Scale, maximized, fullscreen, s.root == "")
	a := <-loaded
	if err != nil {
		return nil, err
	}
	if fontErr != nil {
		win.close()
		return nil, fontErr
	}
	a.painter = &painter{win: win, systemFonts: fonts, palette: themeFor(a.prefs.Theme)}
	a.w, a.h = win.size()
	a.fonts()
	startup("ready")
	return a, nil
}

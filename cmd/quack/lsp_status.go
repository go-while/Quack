package main

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Transport errors can happen before the helper ever names a server.
func (c *lspClient) helperError(q lspbridge.Request, err error) {
	if q.Name == "" || errors.Is(err, context.Canceled) {
		return
	}
	_, group := q.Server.Language(q.Name)
	status := &lspbridge.ServerStatus{Group: group, Name: "quack-lsp", State: lspbridge.Failed, Reason: err.Error()}
	if s := c.latest.Load(); s != nil && s.Group == group {
		status.Name, status.Path, status.Args = s.Name, s.Path, s.Args
	}
	if errors.Is(err, context.DeadlineExceeded) {
		status.Reason = "No response within 90 seconds"
	} else if errors.Is(err, io.EOF) {
		status.Reason = "quack-lsp stopped unexpectedly"
	}
	c.latest.Store(status)
}

func (c *lspClient) helperClosed() {
	s := c.latest.Load()
	if s == nil || s.State != lspbridge.Running && s.State != lspbridge.Starting {
		return
	}
	next := *s
	next.PID = 0
	if c.ctx.Err() == nil {
		next.State, next.Reason = lspbridge.Failed, "quack-lsp stopped unexpectedly"
	} else {
		// Cancelling a foreground lookup can also close the helper.
		next.State = lspbridge.Idle
	}
	c.latest.CompareAndSwap(s, &next)
}

// One helper can keep the previous language warm while a new tab waits
// for its first sync. Only show the server that handles the active file.
func (a *app) currentServer() *lspbridge.ServerStatus {
	if a.lsp == nil || a.lsp.status == nil || !a.lspAvailable() || a.doc().root.len() > lspbridge.MaxDocument {
		return nil
	}
	_, group := a.language(a.activeName())
	if a.lsp.status.Group != group {
		return nil
	}
	return a.lsp.status
}

func (a *app) canRetryServer() bool {
	s := a.currentServer()
	return s != nil && (s.State == lspbridge.Failed || s.State == lspbridge.Idle)
}

// The language label is also the server control. It stays in place when
// servers are off, during the first diagnostics debounce and across retries.
func (a *app) serverState(s *lspbridge.ServerStatus) (string, ink) {
	if s != nil {
		switch s.State {
		case lspbridge.Running:
			return "Running", a.blue
		case lspbridge.Failed:
			return "Failed", a.red
		case lspbridge.Idle:
			return "Idle", a.dim
		}
	} else if !a.prefs.EnableLSP {
		return "Off", a.dim
	} else if a.needsTrust() {
		return "Not trusted", a.gold
	} else if !a.lspAvailable() || a.doc().root.len() > lspbridge.MaxDocument {
		return "Unavailable", a.dim
	} else if c := a.lsp; c != nil && c.diagnostics.doc == a.doc() && c.diagnostics.pending == nil && c.diagnostics.due.IsZero() {
		// A skipped sync (for example, a set of oversized drafts) or an
		// older helper without status notifications should not spin forever.
		return "Unavailable", a.dim
	}
	return "Starting…", a.gold
}

func (a *app) drawLanguage(b box, language string) {
	a.drawStatusButton(b, a.status.menu == statusLanguage)
	s := a.currentServer()
	_, color := a.serverState(s)
	if s != nil && s.State == lspbridge.Running {
		a.statusUnderline(b, color)
	}
	a.note(b.x+10, b.y+b.h/2+4, language, color)
}

const (
	serverToggle = 1
	serverRetry  = 2
)

type serverPopup struct {
	statusMenuLayout
	title, state, action string
	color                ink
	lines                []string
}

func (a *app) serverLayout() serverPopup {
	const width = 356
	l := serverPopup{title: "Language server"}
	s := a.currentServer()
	l.state, l.color = a.serverState(s)
	var command, reason string
	if s != nil {
		l.title = s.Name
		command = s.Path
		if len(s.Args) != 0 {
			command += " " + strings.Join(s.Args, " ")
		}
		if s.PID != 0 {
			l.state += " · PID " + strconv.Itoa(s.PID)
		}
		switch s.State {
		case lspbridge.Failed:
			l.action, reason = "Retry", strings.Join(strings.Fields(s.Reason), " ")
		case lspbridge.Idle:
			l.action = "Start"
		}
	} else if a.prefs.EnableLSP {
		switch {
		case a.remote != nil:
			reason = "Language servers require a local project."
		case a.doc() == nil || a.doc().readOnly:
			reason = "Language servers are off for read-only files."
		case a.doc().root.len() > lspbridge.MaxDocument:
			reason = "Language servers support files up to " + fileSize(lspbridge.MaxDocument) + "."
		case a.needsTrust():
			l.action, reason = "Trust", "Language servers can run code from this project. Only trust projects whose source you trust."
			if v := a.serverFor(a.activeName()); v != nil && !a.extensionAllowed(v.ext) {
				l.title, l.action = v.Title, "Allow…"
				reason = v.ext.Name + " adds this language server. It runs with your full access and can run code from this project."
			}
		case !a.lspAvailable():
			reason = "No language server is configured for this file type."
		}
	}
	// Keep the switch anchored as the process starts or stops. Leave
	// space for the failure reason even with a long executable path.
	l.lines = a.serverLines(command, width-32, 3)
	l.lines = append(l.lines, a.serverLines(reason, width-32, 8-len(l.lines))...)
	h := 94 + len(l.lines)*18
	anchor := a.status.language
	x := clamp(anchor.x+anchor.w/2-width/2, 10, a.w-width-10)
	l.panel = box{x, a.contentBottom() - h - 8, width, h}
	y := l.panel.y + h - 41
	l.buttons[serverToggle] = box{x + 12, y, 222, 30}
	if l.action != "" {
		l.buttons[serverRetry] = box{x + width - 86, y, 70, 30}
	}
	return l
}

// Prefer breaks between path components and arguments. Only split a long
// component at a cluster boundary.
func (a *app) serverLines(text string, limit, rows int) []string {
	var lines []string
	for text != "" {
		if len(lines) == rows-1 {
			return append(lines, a.fitName(&a.small, text, limit))
		}
		end, word, w := 0, 0, 0
		for end < len(text) {
			n, advance := a.labelUnit(&a.small, text[end:])
			if end > 0 && w+advance > limit*64 {
				if word > 0 {
					end = word
				}
				break
			}
			switch text[end] {
			case ' ':
				word = end
			case '/', '\\':
				word = end + n
			}
			end, w = end+n, w+advance
		}
		lines = append(lines, text[:end])
		text = strings.TrimLeft(text[end:], " ")
	}
	return lines
}

func (a *app) drawServerMenu() {
	l := a.serverLayout()
	p := l.panel
	a.panel(p, 10)
	a.panelHeading(p, p.x+p.w-16, l.title, l.state, l.color)
	for i, line := range l.lines {
		a.note(p.x+16, p.y+46+i*18, line, a.dim)
	}
	a.divider(p.x+16, p.y+p.h-52, p.w-32)
	hover := l.hit(a.mx, a.my)
	if i := a.status.focus; i != 0 && l.buttons[i].w > 0 {
		a.focusRing(l.buttons[i], actionRadius)
	}
	b := l.buttons[serverToggle]
	a.toggleSwitch(box{b.x + 4, b.y + 5, 36, 20}, a.prefs.EnableLSP, hover == serverToggle, a.status.pressed == serverToggle)
	a.text(b.x+50, b.y+20, "Enable LSP", a.fg)
	if l.action != "" {
		b = l.buttons[serverRetry]
		a.actionButton(b, l.action, plainAction, hover == serverRetry, a.status.pressed == serverRetry)
	}
}

func (a *app) chooseServerAction(id int) {
	switch id {
	case serverToggle:
		p := a.prefs
		p.EnableLSP = !p.EnableLSP
		a.applyPreferences(p)
	case serverRetry:
		if a.needsTrust() {
			a.status.focus = 0
			a.trustServer()
		} else if a.canRetryServer() {
			a.status.focus = 0
			a.stopLSP()
		}
	}
}

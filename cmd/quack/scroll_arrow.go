package main

import "time"

const (
	arrowSlide = 140 * time.Millisecond
	arrowDelay = 400 * time.Millisecond
	arrowRate  = 20 // rows per second while held
)

type arrowMotion struct {
	pos              *position
	from, goal, step position
	start            time.Time
	mode             string
	hit              box
	button           int
	sliding          bool
}

func (a *app) startArrow(s scrollList, mode string, up bool, now time.Time) {
	hit := box{a.w - scrollW, s.top(), scrollW, s.arrowHeight()}
	step := position(1)
	switch mode {
	case "sideScroll", "viewScroll", "stagedScroll", "graphScroll":
		hit.x, hit.w = a.Width-scrollW, scrollW-splitGrab
	case "settings":
		step = settingsScrollStep // Settings uses pixel offsets.
	case "fonts":
		hit.x = a.settings.menu.x + a.settings.menu.w - scrollW
	case "commands":
		hit.x = a.commandLayout().track.x
	case "hoverScroll":
		hit.x = a.selectableCard().track().x
	case "recent":
		hit.x = a.welcomeLayout().track.x
	}
	if up {
		step = -step
	} else {
		hit.y += s.height - hit.h
	}
	// Each tap adds one full row, even before the previous tap settles.
	base := *s.pos
	if a.arrow.sliding && a.arrow.pos == s.pos {
		base = a.arrow.goal
	}
	goal := max(0, min(base+step, position(s.limit())/position(s.stride)))
	a.arrow = arrowMotion{
		pos: s.pos, from: *s.pos, goal: goal, step: step, start: now,
		mode: mode, hit: hit, button: a.dragButton, sliding: true,
	}
}

func (m *arrowMotion) input(e event) {
	if m.pos == nil {
		return
	}
	switch e.kind {
	case evUp:
		if e.button != m.button {
			return
		}
	case evMouse, evDown:
		if m.hit.has(e.x, e.y) {
			return
		}
		if e.kind == evDown {
			*m = arrowMotion{}
			return
		}
	case evWindow:
		switch e.button {
		case focusLost, mouseLeave, windowHidden, windowMini, windowResized:
		default:
			return
		}
	case evKey, evWheel, evText:
		*m = arrowMotion{}
		return
	default:
		return
	}
	// A quick release finishes the single row. A hold stops in place.
	m.button = 0
	if !m.sliding {
		*m = arrowMotion{}
	}
}

func (a *app) animateArrow(now time.Time) {
	m := &a.arrow
	if m.pos == nil {
		return
	}
	elapsed := now.Sub(m.start)
	if !m.sliding && elapsed < arrowDelay {
		return
	}
	s := a.scrollTarget(m.mode)
	if s.pos != m.pos || s.minimap {
		*m = arrowMotion{}
		return
	}
	next := m.goal
	m.sliding = elapsed < arrowSlide
	if m.sliding {
		t := position(elapsed) / position(arrowSlide)
		next = m.from + (m.goal-m.from)*t*t*(3-2*t)
	} else if m.button != 0 && elapsed > arrowDelay {
		// Integrate a short speed ramp, then glide at a constant rate.
		const ramp = 0.1 // seconds
		t := (elapsed - arrowDelay).Seconds()
		if t < ramp {
			t = t * t / (2 * ramp)
		} else {
			t -= ramp / 2
		}
		next += m.step * arrowRate * position(t)
	}
	limit := position(s.limit()) / position(s.stride)
	next = max(0, min(next, limit))
	if next != *m.pos {
		*m.pos = next
		a.paint = true
	}
	if !m.sliding && m.button == 0 || m.step < 0 && next == 0 || m.step > 0 && next == limit {
		*m = arrowMotion{}
	}
}

func (a *app) inputTimeout(ms int, now time.Time) int {
	ms = a.blink.timeout(ms, now)
	if due := a.nextGitProgress; !due.IsZero() {
		ms = clamp(int((due.Sub(now)+time.Millisecond-1)/time.Millisecond), 0, ms)
	}
	if m := &a.arrow; m.pos != nil {
		if wait := arrowDelay - now.Sub(m.start); !m.sliding && wait > 0 {
			return min(ms, int((wait+time.Millisecond-1)/time.Millisecond))
		}
		return min(ms, 8)
	}
	return ms
}

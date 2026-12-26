package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/registry"
)

// Only parse a README when its detail page is opened. A separate result
// channel per page keeps a late response from replacing another listing.
func loadReadme(parent context.Context, e registry.Entry) <-chan []registry.ReadmeLine {
	result := make(chan []registry.ReadmeLine, 1)
	go func() {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		var lines []registry.ReadmeLine
		if cmd, err := extensionHost(ctx); err == nil {
			cmd.Args = append(cmd.Args[:1:1], "readme", e.Repository, e.Commit)
			cmd.Stdin = strings.NewReader(e.ReadmeMarkdown)
			if data, err := cmd.Output(); err == nil {
				if err := json.Unmarshal(data, &lines); err != nil {
					lines = nil
				}
			}
		}
		// Older installations can have a helper without the readme command.
		if lines == nil {
			lines = e.PlainReadmeLines()
		}
		result <- lines
		postWake()
	}()
	return result
}

// README layout is relative to the column, so scrolling never rewraps the
// document. Every wrapped piece of a link retains the original target.
type readmeLayout struct {
	key    extensionWrap
	blocks []readmeBlock
	links  []string
	height int
}

type readmeBlock struct {
	kind   string
	marker string
	y, h   int
	header bool
	pieces []readmePiece
}

type readmePiece struct {
	box
	font         *face
	text         string
	link         setting
	code, strike bool
}

func (a *app) layoutReadme(lines []registry.ReadmeLine, key extensionWrap) *readmeLayout {
	l := &readmeLayout{key: key}
	for _, line := range lines {
		b := readmeBlock{kind: line.Kind, y: l.height}
		inset, pad, step := 0, 0, 23
		for _, span := range line.Parts {
			if span.Code() || line.Kind == "code" {
				step = max(step, a.lh)
			}
		}
		switch line.Kind {
		case "space":
			l.height += 10
			continue
		case "heading":
			b.y += 10
			step = 36
		case "subheading":
			b.y += 12
			step = 30
		case "minor":
			b.y += 8
			step = 28
		case "item":
			inset = 22
			if line.Ordered {
				b.marker = strconv.Itoa(line.Number) + "."
				inset = max(inset, a.width(&a.ui, b.marker)+10)
			}
			pad = 2
		case "quote", "code":
			inset = 14
			pad = 6
		case "table":
			b.header = line.First
			pad = 7
			// Stack very wide tables instead of clipping cells.
			cols := min(len(line.Cells), max(1, key.width/140))
			for i := 0; i < len(line.Cells); i += cols {
				h := 0
				for j, cell := range line.Cells[i:min(i+cols, len(line.Cells))] {
					w := key.width / cols
					h = max(h, a.wrapReadme(l, &b, cell, j*w+12, b.h+pad, w-24, step))
				}
				b.h += h
			}
		case "rule":
			b.h = 12
		}
		if b.h == 0 {
			b.h = a.wrapReadme(l, &b, line.Parts, inset, pad, key.width-2*inset, step)
		}
		b.h += pad * 2
		l.height = b.y + b.h
		l.blocks = append(l.blocks, b)
	}
	return l
}

func (a *app) wrapReadme(l *readmeLayout, b *readmeBlock, parts []registry.ReadmeSpan, left, top, width, step int) int {
	x, y := 0, top
	for _, p := range parts {
		f := &a.ui
		switch {
		case b.kind == "heading":
			f = &a.heading
		case b.kind == "subheading" || b.kind == "minor":
			f = a.sectionFont()
		case p.Code() || b.kind == "code":
			f = &a.code
		case p.Bold() || b.header:
			f = &a.strong
		case p.Italic() && a.italic.Face != nil:
			f = &a.italic
		}
		// Keep fractional advances within a run. For an unbroken URL or
		// token, always consume at least one grapheme per line.
		for text := p.Text; text != ""; {
			end, space, advance, breakWidth := 0, -1, 0, 0
			for end < len(text) && text[end] != '\n' {
				n, w := a.labelUnit(f, text[end:])
				if text[end] == ' ' {
					space, breakWidth = end, advance
				}
				if (x+advance+w+32)/64 > width && (x != 0 || end != 0) {
					break
				}
				end += n
				advance += w
			}
			if end < len(text) && text[end] != '\n' {
				if space >= 0 {
					end, advance = space, breakWidth
				} else if x != 0 {
					x = 0
					y += step
					continue
				}
			}
			if end > 0 {
				piece := readmePiece{box: box{left + (x+32)/64, y, (advance + 32) / 64, step}, text: text[:end], font: f, code: p.Code(), strike: p.Strike()}
				if p.URL != "" {
					piece.link = firstReadmeLink + setting(len(l.links))
					l.links = append(l.links, p.URL)
				}
				b.pieces = append(b.pieces, piece)
				x += advance
			}
			text = text[end:]
			if text != "" {
				if text[0] == '\n' {
					text = text[1:]
				} else {
					text = strings.TrimLeft(text, " ")
				}
				x = 0
				y += step
			}
		}
	}
	return y - top + step
}

func (a *app) drawReadme(c settingsColumn, l *readmeLayout) {
	for _, b := range l.blocks {
		y := c.y + b.y
		visible := y+b.h >= a.barHeight() && y < a.h
		if visible {
			switch b.kind {
			case "rule":
				a.fill(c.x, y+6, c.w, 1, a.border)
			case "item":
				if b.marker != "" {
					a.label(&a.ui, c.x, y+19, b.marker, a.teal)
				} else {
					a.rounded(box{c.x + 5, y + 11, 6, 6}, 3, a.teal)
				}
			case "quote":
				a.fill(c.x, y, 3, b.h, a.blue)
			case "code":
				a.fill(c.x, y, c.w, b.h, a.bg)
			case "table":
				bg := a.bg.mix(a.fg, 10)
				if b.header {
					bg = a.bg.mix(a.fg, 26)
				}
				a.fill(c.x, y, c.w, b.h-1, bg)
			}
		}
		for _, p := range b.pieces {
			rect := box{c.x + p.x, y + p.y, p.w, p.h}
			if rect.y+p.h < a.barHeight() || rect.y > a.h {
				if p.link != 0 {
					a.settings.controls = append(a.settings.controls, settingControl{rect, p.link})
				}
				continue
			}
			baseline := rect.y + p.h - 6
			fg := a.fg
			if b.kind == "minor" {
				fg = a.teal
			}
			if b.kind == "quote" {
				fg = a.dim
			}
			if p.code || b.kind == "code" {
				fg = a.teal
			}
			if p.code {
				a.rounded(box{rect.x - 2, rect.y + 1, rect.w + 4, rect.h - 2}, 4, a.teal.opacity(20))
			}
			if p.link != 0 {
				fg = a.blue
				if a.control(p.link, rect) {
					a.fill(rect.x, baseline+3, p.w, 1, fg)
				}
			}
			a.label(p.font, rect.x, baseline, p.text, fg)
			if p.strike {
				a.fill(rect.x, baseline-5, p.w, 1, fg)
			}
		}
	}
}

package main

import (
	"path/filepath"
	"strconv"
	"strings"
)

func (a *app) drawSearchResult(view *resultList, i, mid, maxLine int, wrap bool) {
	v := view.results[i]
	right := a.clip.w - 8
	baseline := mid + a.fileBaseline
	if view.quickResults && v.preview != "" {
		a.label(&a.files, 14, baseline, a.fitName(&a.files, v.preview, right-14), a.fg)
		return
	}
	if !view.quickResults && !v.group {
		left := a.excerptLeft(v, maxLine)
		if v.line > 0 {
			// Connect hits on one source line without merging their jump
			// targets. Repeat the number when the first row scrolls away.
			prev, next := view.sameLine(i, i-1), view.sameLine(i, i+1)
			step := a.sidebarStride()
			if !prev || mid-step < a.clip.y {
				number := strconv.Itoa(v.line)
				a.noteRight(left-15, mid+4, number, a.muted)
			}
			if prev || next {
				x, top := left-10, mid-step/2
				end := top + step
				if wrap {
					end += searchDetailLine
				}
				if !prev {
					top = mid
				}
				if !next {
					end = mid + 1
				}
				a.fill(x, top, 1, end-top, a.thumb)
				a.fill(x, mid, 4, 1, a.dim)
			}
		}
		if wrap {
			a.drawExcerptLines(v, left, mid+4, right-left, 2)
			return
		}
		a.drawExcerpt(v, left, mid+4, right)
		return
	}

	a.fileIcon(12, mid, v.path)
	color := a.fg
	if v.group {
		end := i + 1
		for end < len(view.results) && !view.results[end].group {
			end++
		}
		count := strconv.Itoa(end - i - 1)
		right -= a.width(&a.small, count)
		a.note(right, mid+4, count, a.dim)
		right -= 12
	} else {
		color, _ = a.treeColors(entry{name: v.path}, a.git.mark(v.path).kind)
	}

	const left = 36
	font := &a.files
	if v.group {
		font, baseline = &a.small, mid+4
	}
	name := a.fitName(font, filepath.Base(v.path), right-left)
	// A repeated directory must never hide the distinguishing part of a filename.
	room := right - left - a.width(font, name) - 10
	if dir := filepath.Dir(v.path); dir != "." && room >= 40 {
		if a.width(&a.small, dir) > room {
			leaf := filepath.Base(dir)
			if leaf != dir {
				dir = "…" + string(filepath.Separator) + leaf
			}
			dir = a.fitName(&a.small, dir, room)
		}
		a.noteRight(right, mid+4, dir, a.dim)
	}
	if view.quickResults && view.resultQuery != "" && subsequence(strings.ToLower(name), view.resultQuery) {
		a.drawQuickName(name, view.resultQuery, left, baseline, color)
	} else {
		a.label(font, left, baseline, name, color)
	}
}

func (v *resultList) sameLine(i, j int) bool {
	if i < 0 || i >= len(v.results) || j < 0 || j >= len(v.results) {
		return false
	}
	l, r := v.results[i], v.results[j]
	return !l.group && !r.group && l.line > 0 && l.line == r.line && l.path == r.path
}

// Results for a given line arrive together, in column order.
func (v *resultList) linePosition() (index, count int) {
	if v == nil || !v.sameLine(v.resultSelect, v.resultSelect) {
		return 0, 0
	}
	first, last := v.resultSelect, v.resultSelect
	for v.sameLine(first, first-1) {
		first--
	}
	for v.sameLine(last, last+1) {
		last++
	}
	return v.resultSelect - first + 1, last - first + 1
}

// Quick Open accepts letters in order, even across gaps. Keep each display
// unit intact when the matching letter has combining marks or an emoji.
func (p *painter) drawQuickName(name, query string, x, baseline int, color ink) {
	start, last := 0, color
	for i := 0; i < len(name) && len(query) > 0; {
		n := nextUnit(name[i:])
		tint := color
		for _, r := range strings.ToLower(name[i : i+n]) {
			if rest, ok := strings.CutPrefix(query, string(r)); ok {
				query, tint = rest, p.searchHit
			}
		}
		// Draw letters of one color together to keep their spacing.
		if tint != last {
			x = p.label(&p.files, x, baseline, name[start:i], last)
			start, last = i, tint
		}
		i += n
		if len(query) == 0 {
			x = p.label(&p.files, x, baseline, name[start:i], last)
			start, last = i, color
		}
	}
	p.label(&p.files, x, baseline, name[start:], last)
}

func (p *painter) drawExcerpt(v result, x, baseline, right int) {
	before, hit, after := v.excerptParts()
	hit = p.fitName(&p.small, hit, right-x)
	room := right - x - p.width(&p.small, hit)
	// Keep one end intact when the other still gets a third of the space.
	// If both ends are long, keep the words leading into the match and
	// leave room for the rest of its identifier, e.g. welcome_remote.go.
	head, tail := p.width(&p.small, before), p.width(&p.small, after)
	left := room * 2 / 3
	if tail > left {
		suffix, _, _ := strings.Cut(after, " ")
		left = clamp(room-p.width(&p.small, suffix+"…"), room*2/5, left)
	} else if v.clipped || head > left {
		left = room - tail
	}
	if v.clipped || head > left {
		before = p.excerptPrefix(before, left)
	}
	x = p.label(&p.small, x, baseline, before, p.dim)
	x = p.label(&p.small, x, baseline, hit, p.searchHit)
	p.label(&p.small, x, baseline, p.fitLabel(&p.small, after, right-x, ellipsisEnd), p.dim)
}

func (p *painter) excerptPrefix(before string, left int) string {
	before = p.fitLabel(&p.small, before, left, ellipsisStart)
	// Start a clipped edge on a complete word when the row holds one.
	if strings.HasPrefix(before, "…") {
		if word := strings.IndexByte(before, ' '); word >= 0 && strings.TrimSpace(before[word:]) != "" {
			return "… " + strings.TrimLeft(before[word:], " ")
		}
		// In a path or an expression, start after the next separator.
		rest := strings.TrimPrefix(before, "…")
		if at := strings.IndexAny(rest, "/\\.,:;=(){}[]<>'\"`|"); at >= 0 && at+1 < len(rest) {
			return "…" + rest[at+1:]
		}
	}
	return before
}

func (v result) excerptParts() (string, string, string) {
	start := v.previewAt
	end := start + clamp(v.length, 0, len(v.preview)-start)
	before := v.preview[:start]
	if v.clipped {
		before = "…" + before
	}
	after := v.preview[end:]
	if v.continues {
		after += "…"
	}
	return before, v.preview[start:end], after
}

// A fixed-height detail keeps the selected hit in context without moving
// the rows under the pointer as the selection changes. Short windows need
// the space for results, so the selected row grows instead.
const (
	searchDetailHeight = 66
	searchDetailLine   = 18
)

func (v *resultList) maxLine() int {
	line := 0
	for i := range v.results {
		line = max(line, v.results[i].line)
	}
	return line
}

// Where a match's text starts. Every row leaves room for the longest line
// number, so the numbers share a right edge and the matches a left one.
func (a *app) excerptLeft(v result, maxLine int) int {
	if v.line == 0 {
		return 36
	}
	return max(41, a.width(&a.small, strconv.Itoa(maxLine))+22)
}

// Without room for the detail, the selected match takes a second line.
func (a *app) searchExtra(view *resultList) int {
	if view.quickResults || view.resultSelect < 0 || view.resultSelect >= len(view.results) {
		return 0
	}
	v := view.results[view.resultSelect]
	if v.group || v.preview == "" {
		return 0
	}
	if _, height := a.searchDetail(); height > 0 {
		return 0
	}
	before, hit, after := v.excerptParts()
	if a.width(&a.small, before)+a.width(&a.small, hit)+a.width(&a.small, after) <= a.Width-scrollW-8-a.excerptLeft(v, view.maxLine()) {
		return 0
	}
	return searchDetailLine
}

func (a *app) searchDetail() (result, int) {
	view := a.sidebarResults()
	if view == nil || view.quickResults || a.Width < 240 || a.contentBottom()-a.barHeight() < 560 ||
		view.resultSelect < 0 || view.resultSelect >= len(view.results) {
		return result{}, 0
	}
	v := view.results[view.resultSelect]
	if v.line == 0 {
		return result{}, 0
	}
	// Take the leftover space so the last result above isn't cut in half.
	row := a.searchRow()
	rows := a.contentBottom() - searchControlsHeight - a.replaceRowHeight() - searchDetailHeight - row.y - row.h - a.changesHeader() - treePad
	height := searchDetailHeight
	// On a tall desktop reserve three lines of context for long hits.
	if rows >= 24*a.sidebarStride()+searchDetailLine {
		height += searchDetailLine
		rows -= searchDetailLine
	}
	return v, height + max(0, rows)%a.sidebarStride()
}

func (a *app) drawSearchDetail(v result, y, height int) {
	a.clip = box{0, y, a.Width - 1, height}
	a.fill(0, y, a.Width-1, height, a.top)
	a.fill(0, y, a.Width-1, 1, a.border)
	// Fill leftover space with more of the line.
	extra := (height - searchDetailHeight) / searchDetailLine
	y += (height - searchDetailHeight - extra*searchDetailLine) / 2
	room := a.Width - 24
	location := v.path + ":" + strconv.Itoa(v.line)
	if index, count := a.sidebarResults().linePosition(); count > 1 {
		label := strconv.Itoa(index) + " of " + strconv.Itoa(count) + " on line"
		if width := a.width(&a.small, label); room-width > 96 {
			a.note(12+room-width, y+17, label, a.dim)
			room -= width + 12
		}
	}
	a.note(12, y+17, a.fitName(&a.small, location, room), a.blue)
	a.drawExcerptLines(v, 12, y+37, a.Width-24, 2+extra)
	a.full()
}

// Wrap a match over a few lines, with some of what leads up to it.
func (a *app) drawExcerptLines(v result, left, baseline, room, lines int) {
	before, hit, after := v.excerptParts()
	hit = a.fitName(&a.small, hit, room)
	// Try to keep the rest of a matched identifier on the same line.
	suffix, _, _ := strings.Cut(after, " ")
	space := room - a.width(&a.small, hit)
	before = a.excerptPrefix(before, max(space/2, space-a.width(&a.small, suffix)))
	x := a.note(left, baseline, before, a.fg)
	x = a.label(&a.small, x, baseline, hit, a.searchHit)
	// Move a word to the next line rather than split it.
	next, _, _ := strings.Cut(strings.TrimLeft(after, " "), " ")
	split := strings.HasPrefix(after, " ") && a.width(&a.small, " "+next) > left+room-x
	if x < left+room-18 && !split {
		var first string
		first, after = a.commitLine(after, left+room-x, &a.small)
		a.note(x, baseline, first, a.fg)
	}
	for ; lines > 2 && after != ""; lines-- {
		var line string
		line, after = a.commitLine(after, room, &a.small)
		baseline += searchDetailLine
		a.note(left, baseline, line, a.fg)
	}
	a.note(left, baseline+searchDetailLine, a.fitLabel(&a.small, strings.TrimLeft(after, " "), room, ellipsisEnd), a.fg)
}

package main

import (
	"fmt"
	"strings"

	"github.com/QuackEditor/Quack/internal/registry"
)

const firstReadmeLink setting = firstExtension + 1<<18

func (a *app) extensionLinkURL(id setting) string {
	if id >= firstInstalled && id < firstListing && (id-firstInstalled)%extensionControls == sourceControl {
		i := int((id - firstInstalled) / extensionControls)
		if i < len(a.extensions.installed) {
			v := a.extensions.installed[i]
			if !a.extensions.catalog.byID[v.ID].sameRepo(v) && registry.WebLink(v.source.URL) {
				return v.source.URL
			}
		}
		return ""
	}
	d := &a.settings.discovery
	e := a.extensions.catalog.byID[d.detail]
	switch id {
	case repoDetail:
		return e.WebURL()
	case issuesDetail:
		return e.Issues
	}
	if i := int(id - firstReadmeLink); d.readme != nil && i >= 0 && i < len(d.readme.links) {
		return d.readme.links[i]
	}
	return ""
}

func (a *app) detailLink(x, y int, id setting, label string) int {
	w := a.width(&a.strong, label)
	b := box{x, y, w + 24, 26}
	if a.control(id, b) {
		a.fill(x, y+21, w, 1, a.blue)
	}
	a.label(&a.strong, x, y+18, label, a.blue)
	a.icon(iconExternal, x+w+13, y+13, a.blue)
	return x + b.w + 18
}

func (a *app) sectionFont() *face {
	if a.dialogTitle.Face == nil {
		if a.ui.Face == nil {
			return &a.strong
		}
		a.dialogTitle = a.systemFonts.strongFace(a.px(18))
	}
	return &a.dialogTitle
}

func (a *app) listingDetails(c settingsColumn, paint bool) int {
	d := &a.settings.discovery
	e, ok := a.extensions.catalog.byID[d.detail]
	if !ok {
		if paint {
			a.text(c.x, c.y+21, "Listing unavailable", a.dim)
			a.extensionActionButton(box{c.x + c.w - 110, c.y, 110, 32}, backListing, iconBack, "Back", plainAction)
		}
		return 48
	}
	top := c.y
	c.y += a.listingHeader(c, e, paint)
	if len(e.Screenshots) > 0 {
		if paint {
			a.label(a.sectionFont(), c.x, c.y+42, "Screenshots", a.fg)
		}
		c.y += 60
		for _, hash := range e.Screenshots {
			c.y += a.listingScreenshot(e, hash, c, paint) + 18
		}
	}
	if e.ReadmeMarkdown != "" && d.lines == nil {
		if d.loading == nil {
			d.loading = loadReadme(a.extensions.catalog.ctx, e.Entry)
		}
		return c.y - top
	}
	if e.ReadmeMarkdown != "" || e.Readme != "" {
		if d.lines == nil {
			d.lines = e.PlainReadmeLines()
		}
		c.y += 16
		key := extensionWrap{face: a.ui.Face, width: c.w}
		if d.readme == nil || d.readme.key != key {
			d.readme = a.layoutReadme(d.lines, key)
		}
		if paint {
			a.drawReadme(c, d.readme)
		}
		c.y += d.readme.height
	}
	return c.y - top
}

func (a *app) listingHeader(c settingsColumn, e listing, paint bool) int {
	const pad = 20
	x, y, width := c.x+pad, c.y+pad, c.w-2*pad
	button := box{x + width - listingButtonWidth, y, listingButtonWidth, 32}
	titleX := x + 72
	titleW := button.x - titleX - 12
	titleFont, lineHeight := &a.heading, 32
	if a.width(titleFont, e.Name) > titleW {
		titleFont, lineHeight = a.sectionFont(), 25
	}
	title := a.wrapExtension(titleFont, e.Name, titleW)
	descY := y + max(72, len(title)*lineHeight+29) + 15
	description := a.wrapExtension(&a.ui, e.Description, width)
	tagsY := descY + len(description)*22 + 12
	var badges []box
	right := x
	for _, category := range e.Categories {
		w := min(width, a.width(&a.small, category)+20)
		if right+w > x+width {
			tagsY += 32
			right = x
		}
		badges = append(badges, box{right, tagsY, w, 25})
		right += w + 7
	}
	if len(badges) > 0 {
		tagsY += 39
	}
	info := fmt.Sprintf("%d stars · API %d", e.Stars, e.API)
	if e.License != "" {
		info += " · " + e.License
	}
	separate := len(badges) == 0 || right+a.width(&a.small, info) > x+width
	footerY := tagsY + 10
	if separate {
		footerY += 22
	}
	provenance := e.provenance() + " · " + e.Commit[:min(10, len(e.Commit))]
	provenanceW := a.width(&a.small, provenance)
	tight := width < 260+provenanceW
	height := footerY + 42 - c.y
	if tight {
		height += 25
	}
	if !paint {
		return height
	}

	a.rounded(box{c.x, c.y, c.w, height}, 12, a.bg.mix(a.fg, 13))
	a.listingImage(box{x, y + 3, 56, 56}, e.source, e.Icon)
	for i, line := range title {
		a.label(titleFont, titleX, y+lineHeight-6+i*lineHeight, line, a.fg)
	}
	meta := strings.Trim(strings.Join([]string{e.Author, e.ID, "v" + e.Version}, " · "), " ·")
	a.note(titleX, y+lineHeight*len(title)+16, a.fitName(&a.small, meta, titleW), a.dim)
	a.listingButton(e, installDetail, button)
	button.y += 40
	a.extensionActionButton(button, backListing, iconBack, "Back", plainAction)
	for i, line := range description {
		a.text(x, descY+16+i*22, line, a.fg)
	}
	for i, b := range badges {
		a.rounded(b, 10, a.teal.opacity(25))
		a.note(b.x+10, b.y+17, a.fitName(&a.small, e.Categories[i], b.w-20), a.teal)
	}
	if separate {
		a.note(x, tagsY+3, a.fitName(&a.small, info, width), a.dim)
	} else {
		a.noteRight(x+width, tagsY-22, info, a.dim)
	}
	a.fill(x, footerY-10, width, 1, a.border)
	next := a.detailLink(x, footerY, repoDetail, "Repository")
	if e.Issues != "" {
		a.detailLink(next, footerY, issuesDetail, "Issues")
	}
	at, baseline := x+width-provenanceW-26, footerY+18
	if tight {
		at, baseline = x, footerY+43
	}
	fg, icon := a.dim, iconClipboard
	if a.control(copyCommitDetail, box{at, baseline - 18, provenanceW + 26, 26}) {
		fg = a.blue
	}
	if a.settings.discovery.copied == e.Commit {
		icon, fg = iconCheck, a.teal
	}
	a.note(at, baseline, provenance, fg)
	a.icon(icon, at+provenanceW+15, baseline-5, fg)
	return height
}

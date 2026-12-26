package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/registry"
)

const (
	firstListing       setting = firstExtension + 1<<17
	listingRow                 = 116
	listingButtonWidth         = 110
)

type discoveryPage struct {
	tabs    [registriesSection - discoverSection + 1]box
	section setting
	detail  string
	back    position
	readme  extensionWrap
	lines   []string
}

func (s *settingsPage) browsing() bool {
	return s.group == extensionsSettings && (s.discovery.section == discoverSection || s.discovery.section == updatesSection) && s.discovery.detail == ""
}

func (a *app) extensionTabsHeight() int { return a.barHeight() - tabTop + 18 }

func (d *discoveryPage) tabAt(x, y int) setting {
	if d.section >= discoverSection && d.section <= registriesSection && tabContains(d.tabs[d.section-discoverSection], x, y) {
		return d.section
	}
	for i := len(d.tabs) - 1; i >= 0; i-- {
		if tabContains(d.tabs[i], x, y) {
			return discoverSection + setting(i)
		}
	}
	return 0
}

// Use the Settings tab silhouette and draw the selected tab over the rule.
func (a *app) drawExtensionTabs(c settingsColumn) {
	s := a.settings
	d := &s.discovery
	titles := [...]string{"Discover", "Installed", "Updates", "Registries"}
	h := a.barHeight() - tabTop
	step := min(136, (c.w-tabOverlap)/len(titles))
	for i := range titles {
		b := box{c.x + step*i, c.y, step + tabOverlap, h}
		d.tabs[i] = b
		s.controls = append(s.controls, settingControl{b, discoverSection + setting(i)})
	}
	hover := d.tabAt(a.mx, a.my)
	draw := func(i int) {
		id := discoverSection + setting(i)
		b := d.tabs[i]
		active := id == d.section
		over := s.focus == id || hover == id && a.picker == nil && a.my >= a.barHeight()
		col := a.tabFace(b, a.pane, active, over)
		label := a.fitName(&a.files, titles[i], b.w-32)
		if s.focus == id {
			col = a.blue
		}
		a.label(&a.files, b.x+(b.w-a.width(&a.files, label))/2, b.y+h/2+a.fileBaseline, label, col)
	}
	for i := range titles {
		if discoverSection+setting(i) != d.section {
			draw(i)
		}
	}
	a.fill(c.x, c.y+h-1, c.w, 1, a.border)
	if d.section >= discoverSection && d.section <= registriesSection {
		draw(int(d.section - discoverSection))
	}
}

func (a *app) extensionSection(id setting) {
	s := a.settings
	a.stopScroll()
	s.discovery = discoveryPage{section: id}
	s.focus, s.scroll = 0, 0
	s.controls = nil
	if s.browsing() {
		s.focus = extensionFilter
	}
	a.paint = true
}

func (a *app) showListing(id string) {
	s := a.settings
	a.stopScroll()
	if id == "" {
		s.scroll = s.discovery.back
	} else {
		s.discovery.back, s.scroll = s.scroll, 0
	}
	s.focus = 0
	s.controls = nil
	s.discovery.detail = id
	a.paint = true
}

func (a *app) addRegistry() {
	a.askText("HTTPS address of registry.json", "", func(address string) {
		address = strings.TrimSpace(address)
		if !registry.ValidURL(address) {
			a.message("Enter an HTTPS registry URL without credentials or a query")
			return
		}
		a.changeExtensionFolders("Could not save registries", func(cfg *extensionConfig) error {
			if slices.Contains(registryURLs(cfg.Registries), address) {
				return nil
			}
			if len(cfg.Registries) >= maxRegistries {
				return fmt.Errorf("At most %d additional registries", maxRegistries)
			}
			cfg.Registries = append(cfg.Registries, address)
			return nil
		})
	})
}

func (a *app) removeRegistry(address string) {
	remove := choice(iconTrash, "Remove registry", func() {
		a.changeExtensionFolders("Could not remove registry", func(cfg *extensionConfig) error {
			cfg.Registries = slices.DeleteFunc(cfg.Registries, func(v string) bool { return v == address })
			return nil
		})
	})
	a.askMenu(choice(iconWarning, "Remove this registry?", nil), cancelChoice(), remove, choice(iconRight, address, nil), choice(iconRight, "Installed extensions will stay on this computer.", nil))
}

func (a *app) registrySettings(c settingsColumn, paint bool) int {
	s, x := a.settings, &a.extensions
	y := c.y
	sources := registryURLs(x.registries)
	if paint {
		b := box{c.x + c.w - 142, y, 142, 34}
		if len(sources) <= maxRegistries {
			a.actionButton(b, "Add registry", plainAction, a.control(addRegistrySetting, b), s.pressed == addRegistrySetting)
		}
		a.label(&a.strong, c.x, y+22, "Extension registries", a.fg)
	}
	y += 44
	for _, line := range a.wrapExtension(&a.small, "When two registries list the same extension, the first one below takes priority.", c.w) {
		if paint {
			a.note(c.x, y+14, line, a.dim)
		}
		y += extensionLine
	}
	y += 14
	for i, address := range sources {
		width := c.w
		if i > 0 {
			width -= 110
		}
		if paint {
			a.fill(c.x, y, c.w, 1, a.border)
			name := "Official registry"
			if i > 0 {
				name = "Community registry"
				id := firstRegistry + setting(i)
				b := box{c.x + c.w - 98, y + 14, 98, 32}
				a.actionButton(b, "Remove", plainAction, a.control(id, b), s.pressed == id)
			}
			idx := x.catalog.indexes[address]
			status, col := "Checking…", a.dim
			if x.catalog.problems[address] != "" {
				status, col = "Unavailable", a.gold
				if idx != nil {
					status = "Offline · cached"
				}
			} else if idx != nil {
				status, col = "Available", a.blue
				if x.catalog.cached[address] {
					status, col = "Checking · cached", a.dim
				}
			}
			if idx != nil {
				n := len(idx.Extensions)
				if n == 1 {
					status += " · 1 extension"
				} else {
					status += fmt.Sprintf(" · %d extensions", n)
				}
			}
			a.label(&a.strong, c.x, y+24, name, a.fg)
			a.note(c.x, y+46, status, col)
		}
		y += 54
		for _, line := range a.wrapExtension(&a.small, address, width) {
			if paint {
				a.note(c.x, y+14, line, a.dim)
			}
			y += extensionLine
		}
		y += 16
	}
	return y - c.y
}

func (a *app) matchingListings() []int {
	s := a.settings
	words := strings.Fields(strings.ToLower(s.keys.filter.text))
	var rows []int
	for i, e := range a.extensions.catalog.entries {
		if s.discovery.section == updatesSection && !e.update(a.extensions.byID(e.ID)) {
			continue
		}
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(e.search, w) }) {
			rows = append(rows, i)
		}
	}
	return rows
}

func (a *app) listingAction(e listing) string {
	if e.API != extbridge.API {
		return "Incompatible"
	}
	if v := a.extensions.byID(e.ID); v != nil {
		if !e.sameRepo(v) {
			return "Other source"
		}
		if e.update(v) {
			return "Update"
		}
		return "Installed"
	}
	return "Install"
}

func (a *app) installListing(e listing) {
	want := e.Entry
	switch a.listingAction(e) {
	case "Update":
		want.Repository = a.extensions.byID(e.ID).source.URL
	case "Install":
	default:
		return
	}
	a.installVersion(want)
}

func (a *app) listingButton(e listing, id setting, b box) {
	label := a.listingAction(e)
	if label != "Install" && label != "Update" {
		a.noteRight(b.x+b.w, b.y+b.h/2+5, label, a.dim)
		return
	}
	a.listingActionButton(b, id, iconDownload, label, primaryAction)
}

func (a *app) listingActionButton(b box, id setting, icon symbol, label string, kind actionKind) {
	fg := a.actionFace(b, actionRadius, kind, a.control(id, b), a.settings.pressed == id)
	a.iconLabel(b, icon, label, fg)
}

func (a *app) discoveryHeight(c settingsColumn) int {
	if a.settings.discovery.detail != "" {
		return a.listingDetails(c, false)
	}
	return a.filterHeight() + 36 + max(1, len(a.matchingListings()))*listingRow
}

func (a *app) discoverySettings(c settingsColumn) {
	s, x := a.settings, &a.extensions
	if s.discovery.detail != "" {
		a.listingDetails(c, true)
		return
	}
	rows := a.matchingListings()
	k := &s.keys
	field := box{c.x, c.y, c.w, a.filterHeight()}
	k.filterTop = s.top() + c.extensionsTop() + a.extensionTabsHeight() - 8
	k.filterBox = box{field.x + 36, field.y + 3, field.w - 100, field.h - 6}
	a.control(extensionFilter, field)
	focused := s.focus == extensionFilter && a.picker == nil
	edge := a.border
	if focused {
		edge = a.blue
	}
	a.well(field, actionRadius, edge, focused)
	mid := field.y + field.h/2
	a.icon(iconSearch, field.x+19, mid, a.dim)
	a.inputBox(&k.filter, k.filterBox, "Search by name, author or category", focused)
	a.noteRight(field.x+field.w-14, mid+4, strconv.Itoa(len(rows)), a.dim)
	c.y += field.h
	note := "Review the source and permissions before installing third-party code."
	if x.catalog.remaining > 0 {
		note = "Checking registries…"
	} else if n := len(x.catalog.problems); n > 0 {
		note = fmt.Sprintf("Unavailable registries · %d · using cached listings where available", n)
	}
	a.note(c.x, c.y+19, a.fitName(&a.small, note, c.w), a.dim)
	c.y += 36
	if len(rows) == 0 {
		msg := "No matching extensions"
		if k.filter.text == "" && s.discovery.section == updatesSection {
			msg = "No registered updates available"
		}
		if x.catalog.remaining > 0 {
			msg = "Loading extensions…"
		}
		a.text(c.x, c.y+24, msg, a.dim)
	}
	for _, i := range rows {
		e := x.catalog.entries[i]
		id := firstListing + setting(i)*2
		b := box{c.x + c.w - listingButtonWidth, c.y + 12, listingButtonWidth, 32}
		more := box{b.x, b.y + 40, b.w, b.h}
		if c.y+listingRow >= a.barHeight() && c.y < a.h {
			a.fill(c.x, c.y, c.w, 1, a.border)
			a.listingImage(box{c.x, c.y + 15, 38, 38}, e.source, e.Icon)
			left := c.x + 50
			width := b.x - left - 10
			a.label(&a.strong, left, c.y+24, a.fitName(&a.strong, e.Name+"  "+e.Version, width), a.fg)
			meta := e.Author + " · " + strings.Join(e.Categories, ", ")
			if old := x.byID(e.ID); e.update(old) {
				meta = "From " + old.Version + " · " + meta
			}
			a.note(left, c.y+45, a.fitName(&a.small, meta, width), a.blue)
			a.note(left, c.y+66, a.fitName(&a.small, e.Description, width), a.fg)
			a.note(left, c.y+87, a.fitName(&a.small, e.provenance()+" · "+e.WebURL(), width), a.dim)
			a.actionButton(more, "Details", plainAction, a.control(id, more), s.pressed == id)
			a.listingButton(e, id+1, b)
		} else {
			// Retain keyboard traversal without painting offscreen rows.
			s.controls = append(s.controls, settingControl{more, id})
			if label := a.listingAction(e); label == "Install" || label == "Update" {
				s.controls = append(s.controls, settingControl{b, id + 1})
			}
		}
		c.y += listingRow
	}
}

// One layout for scrolling and painting. No HTML, remote links or markup in
// the README are interpreted. Only validated repository and issue links open.
func (a *app) listingDetails(c settingsColumn, paint bool) int {
	s := a.settings
	e, ok := a.extensions.catalog.byID[s.discovery.detail]
	y := c.y
	if paint {
		b := box{c.x + c.w - listingButtonWidth, y, listingButtonWidth, 32}
		if ok {
			a.listingButton(e, installDetail, b)
			b.y += 40
		}
		a.listingActionButton(b, backListing, iconBack, "Back", plainAction)
	}
	if !ok {
		if paint {
			a.text(c.x, y+21, "Listing unavailable", a.dim)
		}
		return 48
	}
	if paint {
		width := c.w - 62 - listingButtonWidth - 12
		a.listingImage(box{c.x, y + 12, 48, 48}, e.source, e.Icon)
		a.label(&a.strong, c.x+62, y+30, a.fitName(&a.strong, e.Name+"  "+e.Version, width), a.fg)
		a.note(c.x+62, y+53, a.fitName(&a.small, e.Author+" · "+e.ID, width), a.blue)
	}
	y += 86
	text := func(value string, col ink) {
		for _, line := range a.wrapExtension(&a.small, value, c.w) {
			if paint && y+extensionLine > a.barHeight() && y < a.h {
				a.note(c.x, y+14, line, col)
			}
			y += extensionLine
		}
	}
	text(e.Description, a.fg)
	text(strings.Join(e.Categories, " · "), a.blue)
	license := e.License
	if license == "" {
		license = "License unspecified"
	}
	text(fmt.Sprintf("%s · API %d · %d stars", license, e.API, e.Stars), a.dim)
	text(e.provenance(), a.dim)
	text(e.Repository, a.dim)
	text(strings.TrimSpace(e.Tag+" "+e.Commit), a.dim)
	if v := a.extensions.byID(e.ID); v != nil {
		if e.sameRepo(v) {
			text("Installed · "+v.Version+" · "+v.source.short(), a.dim)
		} else {
			text("Already installed from another source", a.gold)
		}
	}
	y += 8
	if paint {
		b := box{c.x, y, 120, 32}
		a.actionButton(b, "Repository", plainAction, a.control(repoDetail, b), s.pressed == repoDetail)
		if e.Issues != "" {
			b.x += 130
			a.actionButton(b, "Issues", plainAction, a.control(issuesDetail, b), s.pressed == issuesDetail)
		}
	}
	y += 50
	size := min(220, c.w)
	columns := max(1, (c.w+10)/(size+10))
	for i, hash := range e.Screenshots {
		if paint {
			a.listingImage(box{c.x + (i%columns)*(size+10), y, size, size}, e.source, hash)
		}
		if (i+1)%columns == 0 || i == len(e.Screenshots)-1 {
			y += size + 10
		}
	}
	if e.Readme != "" {
		if paint {
			a.label(&a.strong, c.x, y+18, "README", a.fg)
		}
		y += 34
		// Cache just the open README. An index can contain more lines than
		// fit in the short-label cache, even for one extension.
		d := &s.discovery
		key := extensionWrap{a.small.Face, e.Readme, c.w}
		if d.readme != key {
			d.readme, d.lines = key, nil
			for line := range strings.SplitSeq(e.Readme, "\n") {
				d.lines = append(d.lines, a.wrapLabel(&a.small, line, c.w)...)
			}
		}
		for _, line := range d.lines {
			if line == "" {
				y += 10
				continue
			}
			if paint && y+extensionLine > a.barHeight() && y < a.h {
				a.note(c.x, y+14, line, a.fg)
			}
			y += extensionLine
		}
	}
	return y - c.y
}

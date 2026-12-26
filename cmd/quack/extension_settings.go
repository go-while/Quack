package main

import (
	"slices"
	"strings"

	"github.com/QuackEditor/Quack/internal/registry"
	"golang.org/x/image/font"
)

// The Extensions group of Settings. The first controls load, install and reload,
// then every extension has some of its own.
const (
	loadFolderSetting setting = firstExtension + iota
	installSetting
	reloadSetting
	discoverSection
	installedSection
	updatesSection
	registriesSection
	addRegistrySetting
	extensionFilter
	backListing
	installDetail
	repoDetail
	issuesDetail
	firstRegistry
	firstInstalled = firstRegistry + maxRegistries + 1
)

const (
	allowControl setting = iota
	removeControl
	updateControl
	permissionsControl
	detailsControl
	extensionControls
)

const (
	extensionsTop  = 74
	extensionsHead = 48 // the title, when it needs its own row above the buttons
	extensionLine  = 20
	extensionEnd   = 62 // the toggle below the text, and the space after it
)

type extensionWrap struct {
	face  font.Face
	text  string
	width int
}

// Settings measures its rows on every frame, so keep the wrapped lines.
func (a *app) wrapExtension(f *face, text string, width int) []string {
	x := &a.extensions
	key := extensionWrap{f.Face, text, width}
	lines, ok := x.wraps[key]
	if !ok {
		if x.wraps == nil || len(x.wraps) > 500 {
			x.wraps = make(map[extensionWrap][]string)
		}
		lines = a.wrapLabel(f, text, max(1, width))
		x.wraps[key] = lines
	}
	return lines
}

// The text of an extension in Settings, all of it.
type extensionLines struct {
	name  []string
	about string // beside the name, or empty if it is in the notes
	notes []string
	top   int // where the text starts below the row
	width int
}

const (
	extensionButton = 100
	extensionGap    = 10 // between the name and the version
)

type extensionAction struct {
	label string
	id    setting
}

// The buttons of an extension, from the right.
func (a *app) extensionButtons(v *installedExtension) []extensionAction {
	list := []extensionAction{{"Permissions", permissionsControl}}
	if e := a.extensions.catalog.byID[v.ID]; e.sameRepo(v) {
		list = append(list, extensionAction{"Details", detailsControl})
	}
	if v.linked {
		return append([]extensionAction{{"Unload", removeControl}}, list...)
	}
	if v.source.URL != "" {
		return append([]extensionAction{{"Uninstall", removeControl}, {"Update", updateControl}}, list...)
	}
	return list
}

func (a *app) extensionRow(v *installedExtension, c settingsColumn) (t extensionLines) {
	t.width = c.w - 44
	if beside := t.width - len(a.extensionButtons(v))*(extensionButton+c.gap()); beside >= 320 {
		t.width = beside
	} else {
		t.top = 40 // below the buttons
	}
	about := v.Version
	if v.source.URL != "" {
		about += " · " + v.source.short()
	}
	t.name = a.wrapExtension(&a.strong, extensionText(v.Name, 1000), t.width)
	if last := t.name[len(t.name)-1]; a.width(&a.strong, last)+extensionGap+a.width(&a.small, about) <= t.width {
		t.about, about = about, ""
	}
	e := a.extensions.catalog.byID[v.ID]
	source := "Unlisted"
	author, categories := v.Author, v.Categories
	if e.sameRepo(v) {
		source = e.provenance()
		author, categories = e.Author, e.Categories
	} else if a.extensions.catalog.delisted[v.ID] {
		source = "Delisted · review before use"
	}
	if v.source.URL != "" {
		source += " · " + v.source.URL
	}
	for _, s := range []string{about, extensionText(v.Description, 10000), strings.Trim(strings.Join(append([]string{author}, categories...), " · "), " ·"), source} {
		if s != "" {
			t.notes = append(t.notes, a.wrapExtension(&a.small, s, t.width)...)
		}
	}
	return t
}

func (t extensionLines) height() int {
	return t.top + (len(t.name)+len(t.notes))*extensionLine + extensionEnd
}

func (c settingsColumn) extensionsTop() int {
	if c.w < 620 {
		return extensionsTop + extensionsHead
	}
	return extensionsTop
}

func (a *app) extensionProblem(problem string, c settingsColumn) []string {
	return a.wrapExtension(&a.small, extensionText(problem, 1000), c.w-24)
}

func (a *app) extensionActionButton(b box, id setting, icon symbol, label string, kind actionKind) {
	fg := a.actionFace(b, actionRadius, kind, a.control(id, b), a.settings.pressed == id)
	a.iconLabel(b, icon, a.fitName(&a.ui, label, b.w-36), fg)
}

func (a *app) extensionsHeight(c settingsColumn) int {
	x := &a.extensions
	h := c.extensionsTop() + a.extensionTabsHeight()
	if a.settings != nil && a.settings.discovery.section == registriesSection {
		return h + a.registrySettings(c, false)
	}
	if a.settings != nil && (a.settings.browsing() || a.settings.discovery.detail != "") {
		return h + a.discoveryHeight(c)
	}
	for _, problem := range x.problems {
		h += len(a.extensionProblem(problem, c)) * extensionLine
	}
	for _, v := range x.installed {
		h += a.extensionRow(v, c).height()
	}
	if len(x.installed) == 0 {
		h += extensionEnd
	}
	return h
}

func (a *app) extensionSettings(c settingsColumn) {
	x, s := &a.extensions, a.settings
	a.label(&a.strong, c.x, c.y+16, "Quack Extensions", a.fg)
	note := "Off until you use one"
	if x.client != nil {
		note = "Running in the background"
	}
	if a.remote != nil {
		note = "Not available in SSH projects"
	}
	a.note(c.x, c.y+34, note, a.dim)
	// Give the longest label the space saved by the short Reload label.
	w := min(134, (c.w-2*c.gap())/3)
	y := c.y + c.extensionsTop() - extensionsTop
	install := box{c.x + c.w - w - 24, y, w + 24, 38}
	load := box{install.x - c.gap() - w, y, w, 38}
	reload := box{load.x - c.gap() - (w - 24), y, w - 24, 38}
	a.extensionActionButton(install, installSetting, iconBranch, "Install from Git", plainAction)
	a.extensionActionButton(reload, reloadSetting, iconReset, "Reload", plainAction)
	a.extensionActionButton(load, loadFolderSetting, iconFolderOpen, "Load folder", plainAction)
	c.y += c.extensionsTop()
	a.drawExtensionTabs(c)
	c.y += a.extensionTabsHeight()
	if s.discovery.section == registriesSection {
		a.registrySettings(c, true)
		return
	}
	if s.browsing() || s.discovery.detail != "" {
		a.discoverySettings(c)
		return
	}
	for _, problem := range x.problems {
		a.badge(c.x+8, c.y, 8, iconWarning, a.red)
		for _, line := range a.extensionProblem(problem, c) {
			a.note(c.x+24, c.y+4, line, a.red)
			c.y += extensionLine
		}
	}
	if len(x.installed) == 0 {
		text := "Install an extension from Git or load its folder"
		if !x.scanned || x.scanning != nil {
			text = "Loading…"
		}
		a.text(c.x, c.y+22, text, a.dim)
	}
	for i, v := range x.installed {
		a.fill(c.x, c.y-4, c.w, 1, a.border)
		id := firstInstalled + setting(i)*extensionControls
		width := min(extensionButton, (c.w+c.gap())/len(a.extensionButtons(v))-c.gap())
		b := box{c.x + c.w - width, c.y + 8, width, 32}
		for _, v := range a.extensionButtons(v) {
			a.actionButton(b, v.label, plainAction, a.control(id+v.id, b), s.pressed == id+v.id)
			b.x -= width + c.gap()
		}
		t := a.extensionRow(v, c)
		y := c.y + t.top + 22
		a.installedIcon(box{c.x, y - 15, 32, 32}, v)
		end := 0
		for _, line := range t.name {
			end = a.label(&a.strong, c.x+44, y, line, a.fg)
			y += extensionLine
		}
		a.note(end+extensionGap, y-extensionLine, t.about, a.dim)
		for _, line := range t.notes {
			a.note(c.x+44, y, line, a.dim)
			y += extensionLine
		}
		if a.session != nil && a.root != "" && a.remote == nil {
			item := settingToggle{id: id, label: "Allow in this project", on: a.extensionAllowed(v)}
			b := box{c.x, y - 12, c.w / 2, 40}
			a.toggleRow(b, item)
			if saved := a.Extensions[v.ID]; saved != "" && !item.on {
				a.note(b.x+b.w+8, b.y+24, "It has changed · Allow it again", a.gold)
			}
		}
		c.y += t.height()
	}
}

func (a *app) changeExtensionSetting(id setting) {
	s := a.settings
	c := &a.extensions.catalog
	if id >= firstListing {
		i := int(id-firstListing) / 2
		if i < len(c.entries) {
			e := c.entries[i]
			if (id-firstListing)%2 == 0 {
				a.showListing(e.ID)
			} else {
				a.installListing(e)
			}
		}
		return
	}
	switch id {
	case discoverSection, installedSection, updatesSection, registriesSection:
		a.extensionSection(id)
		return
	case addRegistrySetting:
		a.addRegistry()
		return
	case extensionFilter:
		return
	case backListing:
		a.showListing("")
		return
	case installDetail, repoDetail, issuesDetail:
		if e, ok := c.byID[s.discovery.detail]; ok {
			switch id {
			case installDetail:
				a.installListing(e)
			case repoDetail:
				a.openHoverLink(e.WebURL())
			case issuesDetail:
				a.openHoverLink(e.Issues)
			}
		}
		return
	case loadFolderSetting:
		a.chooseExtensionFolder()
		return
	case installSetting:
		a.askExtensionAddress()
		return
	case reloadSetting:
		if a.win != nil {
			a.refreshRegistry()
		}
		a.reloadExtensions()
		return
	}
	if id < firstInstalled {
		sources := registryURLs(a.extensions.registries)
		if i := int(id - firstRegistry); i > 0 && i < len(sources) {
			a.removeRegistry(sources[i])
		}
		return
	}
	i := int((id - firstInstalled) / extensionControls)
	if i >= len(a.extensions.installed) {
		return
	}
	x := a.extensions.installed[i]
	switch (id - firstInstalled) % extensionControls {
	case permissionsControl:
		a.showPermissions(x)
		return
	case detailsControl:
		a.showListing(x.ID)
		return
	case updateControl:
		if c.delisted[x.ID] {
			a.message("This extension was delisted")
			return
		}
		if e := c.byID[x.ID]; e.sameRepo(x) {
			if e.update(x) {
				a.installListing(e)
			} else {
				a.message("No compatible registered update")
			}
		} else {
			a.installVersion(registry.Entry{Repository: x.source.URL, ID: x.ID})
		}
		return
	case removeControl:
		if x.linked {
			a.removeExtensionFolder(x.dir)
			return
		}
		a.askUninstall(x)
		return
	}
	if a.extensionAllowed(x) {
		a.disallowExtension(x)
	} else {
		a.askExtension(x, func() {})
	}
}

func (a *app) manageExtensions() {
	if a.settings == nil {
		a.toggleSettings()
	}
	a.showSettings(extensionsSettings)
}

func (a *app) extensionAllowed(x *installedExtension) bool {
	return a.Extensions[x.ID] == x.grant()
}

func (a *app) allowExtension(x *installedExtension) {
	if a.Extensions == nil {
		a.Extensions = make(map[string]string)
	}
	a.Extensions[x.ID] = x.grant()
	a.checkpointSoon()
	a.paint = true
}

func (a *app) disallowExtension(x *installedExtension) {
	delete(a.Extensions, x.ID)
	a.checkpointSoon()
	if v := a.extensions.view; v != nil && v.extension == x.ID {
		a.closeExtensionView()
	}
	if p := a.extensions.page; p != nil && p.extension == x.ID {
		a.closePage()
	}
	a.checkServers()
	a.stopExtensions() // it may be running, and the others start again on use
	a.paint = true
}

func (a *app) removeExtensionFolder(dir string) {
	a.stopExtensions()
	a.changeExtensionFolders("Could not unload the extension", func(config *extensionConfig) error {
		config.Folders = slices.DeleteFunc(config.Folders, func(s string) bool { return s == dir })
		return nil
	})
}

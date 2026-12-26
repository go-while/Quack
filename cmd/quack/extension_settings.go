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
	extensionFilter
	backListing
	installDetail
	repoDetail
	issuesDetail
	copyCommitDetail
	firstInstalled
)

const (
	allowControl setting = iota
	removeControl
	updateControl
	permissionsControl
	detailsControl
	sourceControl
	extensionControls
)

const (
	extensionsTop  = 58
	extensionsHead = 50 // stack the search field and toolbar on narrow windows
	extensionLine  = 20
	extensionEnd   = 66 // controls and space below the card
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
	top   int // top padding
	extra int // narrow window or changed permissions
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
		e := a.extensions.catalog.byID[v.ID]
		if e.update(v) || !e.sameRepo(v) && !a.extensions.catalog.delisted[v.ID] {
			list = append([]extensionAction{{"Update", updateControl}}, list...)
		}
		return append([]extensionAction{{"Uninstall", removeControl}}, list...)
	}
	return list
}

func (a *app) extensionRow(v *installedExtension, c settingsColumn) (t extensionLines) {
	t.top, t.width = 14, c.w-92
	if a.session != nil && a.root != "" && a.remote == nil {
		if c.w < 245+len(a.extensionButtons(v))*(extensionButton+c.gap()) {
			t.extra = 42
		}
		if a.Extensions[v.ID] != "" && !a.extensionAllowed(v) {
			t.extra += 20
		}
	}
	e := a.extensions.catalog.byID[v.ID]
	about := v.Version
	if e.update(v) {
		about += " · " + e.Version + " available"
	} else if v.source.URL != "" && !e.sameRepo(v) {
		about += " · " + v.source.short()
	}
	t.name = a.wrapExtension(&a.strong, extensionText(v.Name, 1000), t.width)
	if last := t.name[len(t.name)-1]; a.width(&a.strong, last)+extensionGap+a.width(&a.small, about) <= t.width {
		t.about, about = about, ""
	}
	source := "Unlisted"
	author, categories := v.Author, v.Categories
	if e.sameRepo(v) {
		source = ""
		author, categories = e.Author, e.Categories
	} else if a.extensions.catalog.delisted[v.ID] {
		source = "Delisted · review before use"
	}
	if v.source.URL != "" && !e.sameRepo(v) {
		if !registry.WebLink(v.source.URL) {
			source += " · " + v.source.URL
		}
	} else if v.linked {
		source = "Local folder · " + v.dir
	}
	for _, s := range []string{about, strings.Trim(strings.Join(append([]string{author}, categories...), " · "), " ·"), extensionText(v.Description, 10000), source} {
		if s != "" {
			t.notes = append(t.notes, a.wrapExtension(&a.small, s, t.width)...)
		}
	}
	return t
}

func (t extensionLines) height() int {
	return t.top + max(54, (len(t.name)+len(t.notes))*extensionLine) + extensionEnd + t.extra
}

func (c settingsColumn) extensionsTop() int {
	if c.w < 700 {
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
	if a.settings != nil && a.settings.discovery.detail != "" {
		return a.listingDetails(c, false)
	}
	return a.extensionOverview(c, false)
}

func (a *app) extensionSettings(c settingsColumn) {
	if a.settings.discovery.detail != "" {
		a.listingDetails(c, true)
		return
	}
	a.extensionOverview(c, true)
}

func (a *app) installedRow(c settingsColumn, i int, v *installedExtension, t extensionLines, update bool) {
	id := firstInstalled + setting(i)*extensionControls
	a.rounded(box{c.x, c.y, c.w, t.height() - 12}, 10, a.bg.mix(a.fg, 13))
	a.installedIcon(box{c.x + 14, c.y + t.top, 50, 50}, v)
	left, y := c.x+78, c.y+t.top+13
	end := left
	for _, line := range t.name {
		end = a.label(&a.strong, left, y, line, a.fg)
		y += extensionLine
	}
	accent := a.dim
	if update {
		accent = a.teal
	}
	a.note(end+extensionGap, y-extensionLine, t.about, accent)
	for _, line := range t.notes {
		a.note(left, y, line, a.dim)
		y += extensionLine
	}
	if a.extensionLinkURL(id+sourceControl) != "" {
		a.detailLink(left+a.width(&a.small, t.notes[len(t.notes)-1])+16, y-extensionLine-17, id+sourceControl, "Repository")
	}
	actions := a.extensionButtons(v)
	width := min(extensionButton, (c.w-28+c.gap())/len(actions)-c.gap())
	bottom := c.y + t.height() - 56
	b := box{c.x + c.w - 14 - width, bottom, width, 32}
	for _, action := range actions {
		kind := plainAction
		if action.id == updateControl && update {
			kind = primaryAction
		}
		a.actionButton(b, action.label, kind, a.control(id+action.id, b), a.settings.pressed == id+action.id)
		b.x -= width + c.gap()
	}
	if a.session != nil && a.root != "" && a.remote == nil {
		item := settingToggle{id: id, label: "Allow in this project", on: a.extensionAllowed(v)}
		top := bottom - 4 - t.extra
		a.toggleRow(box{c.x + 14, top, 205, 40}, item)
		if saved := a.Extensions[v.ID]; saved != "" && !item.on {
			a.note(c.x+14, top+48, "It has changed · Allow it again", a.gold)
		}
	}
}

func (a *app) changeExtensionSetting(id setting) {
	s := a.settings
	c := &a.extensions.catalog
	if address := a.extensionLinkURL(id); address != "" {
		a.openWebLink(address)
		return
	}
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
	case extensionFilter:
		return
	case backListing:
		a.showListing("")
		return
	case installDetail:
		if e, ok := c.byID[s.discovery.detail]; ok {
			a.installListing(e)
		}
		return
	case copyCommitDetail:
		if e, ok := c.byID[s.discovery.detail]; ok {
			if copyText(e.Commit) {
				s.discovery.copied = e.Commit
				a.paint = true
			} else {
				a.copyFailed("the commit ID")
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
	case allowControl:
		if a.extensionAllowed(x) {
			a.disallowExtension(x)
		} else {
			a.askExtension(x, func() {})
		}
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

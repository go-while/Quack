package main

import (
	"slices"

	"golang.org/x/image/font"
)

// The Extensions group of Settings. The first controls load, install and reload,
// then every extension has some of its own.
const (
	loadFolderSetting setting = firstExtension + iota
	installSetting
	reloadSetting
	firstInstalled
)

const (
	allowControl setting = iota
	removeControl
	updateControl
	permissionsControl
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
func extensionButtons(v *installedExtension) []extensionAction {
	list := []extensionAction{{"Permissions", permissionsControl}}
	if v.linked {
		return append([]extensionAction{{"Unload", removeControl}}, list...)
	}
	if v.source.URL != "" {
		return append([]extensionAction{{"Uninstall", removeControl}, {"Update", updateControl}}, list...)
	}
	return list
}

func (a *app) extensionRow(v *installedExtension, c settingsColumn) (t extensionLines) {
	t.width = c.w
	if beside := c.w - len(extensionButtons(v))*(extensionButton+c.gap()); beside >= 320 {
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
	for _, s := range []string{about, extensionText(v.Description, 10000)} {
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

func (a *app) extensionsHeight(c settingsColumn) int {
	x := &a.extensions
	h := c.extensionsTop()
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
	a.label(&a.strong, c.x, c.y+16, "Extensions", a.fg)
	note := "Off until you use one"
	if x.client != nil {
		note = "Running in the background"
	}
	if a.remote != nil {
		note = "Not available in SSH projects"
	}
	a.note(c.x, c.y+34, note, a.dim)
	const w = 130
	step := w + c.gap()
	install := box{c.x + c.w - w, c.y + c.extensionsTop() - extensionsTop, w, 38}
	load, reload := install, install
	load.x -= step
	reload.x -= 2 * step
	a.actionButton(install, "Install from Git", plainAction, a.control(installSetting, install), s.pressed == installSetting)
	a.actionButton(reload, "Reload", plainAction, a.control(reloadSetting, reload), s.pressed == reloadSetting)
	a.actionButton(load, "Load folder", plainAction, a.control(loadFolderSetting, load), s.pressed == loadFolderSetting)
	c.y += c.extensionsTop()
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
		b := box{c.x + c.w - extensionButton, c.y + 8, extensionButton, 32}
		for _, v := range extensionButtons(v) {
			a.actionButton(b, v.label, plainAction, a.control(id+v.id, b), s.pressed == id+v.id)
			b.x -= extensionButton + c.gap()
		}
		t := a.extensionRow(v, c)
		y := c.y + t.top + 22
		end := 0
		for _, line := range t.name {
			end = a.label(&a.strong, c.x, y, line, a.fg)
			y += extensionLine
		}
		a.note(end+extensionGap, y-extensionLine, t.about, a.dim)
		for _, line := range t.notes {
			a.note(c.x, y, line, a.dim)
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
	switch id {
	case loadFolderSetting:
		a.chooseExtensionFolder()
		return
	case installSetting:
		a.askExtensionAddress()
		return
	case reloadSetting:
		a.reloadExtensions()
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
	case updateControl:
		a.installExtension(x.source.URL)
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

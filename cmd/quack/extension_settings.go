package main

import (
	"slices"
	"strings"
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
	extensionControls
)

const (
	extensionRow  = 104
	extensionsTop = 74
	extensionNote = 20 // a line for each problem
)

func (a *app) extensionsHeight() int {
	x := &a.extensions
	return extensionsTop + len(x.problems)*extensionNote + max(1, len(x.installed))*extensionRow
}

func (a *app) extensionSettings(c settingsColumn) {
	x, s := &a.extensions, a.settings
	const w = 130
	step := w + c.gap()
	install := box{c.x + c.w - w, c.y, w, 38}
	load, reload := box{install.x - step, c.y, w, 38}, box{install.x - 2*step, c.y, w, 38}
	a.actionButton(install, "Install from Git", plainAction, a.control(installSetting, install), s.pressed == installSetting)
	a.actionButton(reload, "Reload", plainAction, a.control(reloadSetting, reload), s.pressed == reloadSetting)
	a.actionButton(load, "Load folder", plainAction, a.control(loadFolderSetting, load), s.pressed == loadFolderSetting)
	a.label(&a.strong, c.x, c.y+16, "Extensions", a.fg)
	note := "Off until you use one"
	if x.client != nil {
		note = "Running in the background"
	}
	if a.remote != nil {
		note = "Not available in SSH projects"
	}
	a.note(c.x, c.y+34, a.fitName(&a.small, note, reload.x-c.x-10), a.dim)
	c.y += extensionsTop
	for _, problem := range x.problems {
		a.badge(c.x+8, c.y, 8, iconWarning, a.red)
		a.note(c.x+24, c.y+4, a.fitName(&a.small, extensionText(problem, 300), c.w-24), a.red)
		c.y += extensionNote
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
		right := c.x + c.w
		if v.linked {
			const w = 100
			b := box{right - w, c.y + 8, w, 32}
			a.actionButton(b, "Unload", plainAction, a.control(id+removeControl, b), s.pressed == id+removeControl)
			right = b.x - 12
		} else if v.source.URL != "" {
			const w = 100
			b := box{right - w, c.y + 8, w, 32}
			a.actionButton(b, "Uninstall", plainAction, a.control(id+removeControl, b), s.pressed == id+removeControl)
			b.x -= w + c.gap()
			a.actionButton(b, "Update", plainAction, a.control(id+updateControl, b), s.pressed == id+updateControl)
			right = b.x - 12
		}
		end := a.label(&a.strong, c.x, c.y+22, a.fitName(&a.strong, v.Name, (right-c.x)/2), a.fg) + 10
		about := v.Version
		if v.source.URL != "" {
			about += " · " + v.source.short()
		}
		if v.Description != "" {
			about += " · " + extensionText(v.Description, 200)
		}
		a.note(end, c.y+22, a.fitName(&a.small, about, max(0, right-end)), a.dim)
		wants := v.Permissions.Describe()
		if len(wants) == 0 {
			wants = []string{"Shows messages, lists and pages"}
		}
		a.note(c.x, c.y+42, a.fitName(&a.small, strings.Join(wants, " · "), right-c.x), a.dim)
		if a.session != nil && a.root != "" && a.remote == nil {
			item := settingToggle{id: id, label: "Allow in this project", on: a.extensionAllowed(v)}
			b := box{c.x, c.y + 50, c.w / 2, 40}
			a.toggleRow(b, item)
			if saved := a.Extensions[v.ID]; saved != "" && !item.on {
				a.note(b.x+b.w+8, b.y+24, "It has changed · Allow it again", a.gold)
			}
		}
		c.y += extensionRow
	}
}

func (a *app) changeExtensionSetting(id setting) {
	switch id {
	case loadFolderSetting:
		a.toggleSettings()
		a.runCommand(command{id: loadExtension})
		return
	case installSetting:
		a.toggleSettings()
		a.runCommand(command{id: installExtension})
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
	case updateControl:
		a.installExtension(x.source.URL)
		return
	case removeControl:
		if x.linked {
			a.removeExtensionFolder(x.dir)
			return
		}
		a.toggleSettings()
		a.askUninstall(x)
		return
	}
	if a.extensionAllowed(x) {
		a.disallowExtension(x)
	} else {
		// The row cuts a long list, so show all of it first.
		a.toggleSettings()
		a.askExtension(x, a.manageExtensions)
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

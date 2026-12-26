package main

import (
	"maps"
	"reflect"
	"slices"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Language servers of extensions come from quack.json alone. quack-lsp runs
// them like its own, so they never start quack-ext.
type extensionServer struct {
	*lspbridge.Server
	ext *installedExtension
}

// The first extension gets a file that several want, so installing another one
// changes nothing.
func (s *extensionScan) addServers(x *installedExtension) {
	if s.servers == nil {
		s.servers = make(map[string]*extensionServer)
	}
	for _, text := range x.ServerConflicts() {
		s.problems = append(s.problems, x.ID+" · "+text)
	}
	for _, v := range x.Servers() {
		for _, id := range slices.Sorted(maps.Keys(v.Languages)) {
			for _, key := range v.Languages[id] {
				if old := s.servers[key]; old == nil {
					s.servers[key] = &extensionServer{v, x}
				} else if old.ext != x {
					s.problems = append(s.problems, x.ID+" · "+old.ext.Name+" already has a language server for "+key)
				}
			}
		}
	}
}

// Nil if Quack has its own server for this file, or none.
func (a *app) serverFor(name string) *extensionServer {
	if len(a.extensions.servers) == 0 || a.remote != nil {
		return nil
	}
	if language, _ := lspbridge.Language(name); language != "" {
		return nil
	}
	for _, key := range lspbridge.Keys(name) {
		if v := a.extensions.servers[key]; v != nil {
			return v
		}
	}
	return nil
}

func (a *app) language(name string) (language, group string) {
	if v := a.serverFor(name); v != nil {
		return v.Language(name)
	}
	return lspbridge.Language(name)
}

// The project's own trust covers what Quack starts itself. A server of an
// extension also needs the extension's approval, which shows its command.
func (a *app) serverTrusted() bool {
	v := a.serverFor(a.activeName())
	return a.TrustLSP && (v == nil || a.extensionAllowed(v.ext))
}

func (a *app) trustServer() {
	if v := a.serverFor(a.activeName()); v != nil && !a.extensionAllowed(v.ext) {
		a.askExtension(v.ext, a.trustProject)
		return
	}
	a.trustProject()
}

// serveWith remembers whose server runs next, to stop it with its approval.
func (a *app) serveWith(name string) *lspbridge.Server {
	a.extensions.serving = a.serverFor(name)
	if v := a.extensions.serving; v != nil {
		return v.Server
	}
	return nil
}

// checkServers stops a server that was removed, changed or is no longer
// allowed. The next look at one of its files starts the new one.
func (a *app) checkServers() {
	old := a.extensions.serving
	if old == nil {
		return
	}
	for _, v := range a.extensions.servers {
		if v.Group == old.Group && reflect.DeepEqual(v.Server, old.Server) && a.extensionAllowed(v.ext) {
			return
		}
	}
	a.extensions.serving = nil
	a.stopLSP()
	if a.session != nil && a.session.problems.files != nil {
		a.session.problems.update(&lspbridge.ProjectReport{Group: old.Group, Reset: true})
		a.closeEmptyProblems()
	}
	a.paint = true
}

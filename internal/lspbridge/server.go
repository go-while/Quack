package lspbridge

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
)

// Server is a language server that an extension adds. Requests for its files
// carry it, so that quack-lsp needs no list of its own.
type Server struct {
	Group        string // the extension and the server, with a slash between them
	Title        string
	Command      []string
	Languages    map[string][]string // the language's ID, then extensions and file names
	ProjectFiles []string            `json:",omitempty"`
	Options      json.RawMessage     `json:",omitempty"`
	Settings     json.RawMessage     `json:",omitempty"`
}

// Language works without a server too. The built-in ones always go first.
func (s *Server) Language(name string) (language, group string) {
	if language, group = Language(name); language != "" || s == nil {
		return language, group
	}
	for _, key := range Keys(name) {
		for id, files := range s.Languages {
			if slices.Contains(files, key) {
				return id, s.Group
			}
		}
	}
	return "", ""
}

// Keys returns how a list of files can refer to one of them, best first.
func Keys(name string) [2]string {
	return [2]string{filepath.Base(name), strings.ToLower(filepath.Ext(name))}
}

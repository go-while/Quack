package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

type position = lspbridge.Position

// LSP defaults to UTF-16. Tabs count as one unit and astral runes as two.
func endPosition(text string) (p position) {
	p.Line = strings.Count(text, "\n")
	for _, r := range text[strings.LastIndexByte(text, '\n')+1:] {
		p.Character++
		if r > 0xffff {
			p.Character++
		}
	}
	return p
}

func fileURI(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	// Servers may write the drive letter in lower case.
	if runtime.GOOS == "windows" && len(path) > 2 && path[2] == ':' {
		path = strings.ToUpper(path[:2]) + path[2:]
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// Servers may escape other characters than Go does: clangd writes c++ as
// c%2B%2B. Spell their file URIs as ours before comparing them.
func canonicalURI(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" {
		return raw
	}
	return fileURI(u.Path)
}

func localFile(root, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" {
		return ""
	}
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	name, err := filepath.Rel(root, filepath.FromSlash(path))
	if err != nil || !filepath.IsLocal(name) {
		return ""
	}
	return name
}

func (s *server) initialize(ctx context.Context) error {
	params := map[string]any{
		"processId":        os.Getpid(),
		"rootUri":          s.folder["uri"],
		"workspaceFolders": []any{s.folder},
		"capabilities": map[string]any{
			"workspace": map[string]any{
				"semanticTokens": map[string]bool{"refreshSupport": true},
				"workspaceEdit":  map[string]bool{"documentChanges": true},
				"diagnostics":    map[string]bool{"refreshSupport": true},
			},
			"textDocument": map[string]any{
				"semanticTokens":     tokenCapabilities(),
				"diagnostic":         struct{}{},
				"publishDiagnostics": map[string]bool{"versionSupport": true},
				"hover":              map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"definition":         map[string]bool{"linkSupport": true},
			},
		},
	}
	// Negotiate once so changing the editor preference never needs a
	// second language server, even when hover started this one.
	if filepath.Base(s.cmd.Args[0]) == "gopls" {
		params["initializationOptions"] = map[string]bool{"semanticTokens": true}
	}
	if s.config != nil {
		if s.config.Options != nil {
			params["initializationOptions"] = s.config.Options
		}
		if s.config.Settings != nil {
			params["capabilities"].(map[string]any)["workspace"].(map[string]any)["configuration"] = true
		}
	}
	result, err := s.call(ctx, "initialize", params)
	if err != nil {
		return err
	}
	var init struct {
		ServerInfo   struct{ Name string }
		Capabilities struct {
			TextDocumentSync       json.RawMessage
			DiagnosticProvider     *struct{ Identifier string }
			SemanticTokensProvider json.RawMessage
			PositionEncoding       string
		}
	}
	if err := json.Unmarshal(result, &init); err != nil {
		return err
	}
	if enc := init.Capabilities.PositionEncoding; enc != "" && enc != "utf-16" {
		return errors.New("server requires an unsupported position encoding")
	}
	var sync struct {
		Change int
		Save   json.RawMessage
	}
	if data := init.Capabilities.TextDocumentSync; len(data) > 0 {
		if data[0] == '{' {
			json.Unmarshal(data, &sync)
		} else {
			json.Unmarshal(data, &sync.Change)
		}
	}
	s.incremental = sync.Change == 2
	if len(sync.Save) != 0 && sync.Save[0] == '{' {
		var options struct{ IncludeText bool }
		json.Unmarshal(sync.Save, &options)
		s.save, s.saveText = true, options.IncludeText
	} else {
		s.save = string(sync.Save) == "true"
	}
	s.provider = init.Capabilities.DiagnosticProvider
	s.tokens.provider = parseTokenProvider(init.Capabilities.SemanticTokensProvider, init.ServerInfo.Name)
	if err := s.notify("initialized", struct{}{}); err != nil || s.config == nil || s.config.Settings == nil {
		return err
	}
	// Some servers ask for their settings, others wait until they get them.
	return s.notify("workspace/didChangeConfiguration", map[string]any{"settings": s.config.Settings})
}

const maxOpenBytes = 32 << 20

type openDraft struct {
	text    string
	version int
}

// Close overlays when their tabs are saved or closed. A rename can refer
// to several open, unsaved files, so they must share a server snapshot.
func (s *server) syncWorkspace(root string, q lspbridge.Request) error {
	_, group := q.Server.Language(q.Name)
	drafts := map[string]openDraft{}
	for name, text := range q.Drafts {
		_, g := q.Server.Language(name)
		if !filepath.IsLocal(name) || g != group || len(text) > lspbridge.MaxDocument {
			return errors.New("invalid related draft")
		}
		drafts[fileURI(filepath.Join(root, name))] = openDraft{text: text}
	}
	drafts[fileURI(filepath.Join(root, q.Name))] = openDraft{text: q.Text}
	s.openClean(root, group, q, drafts)
	for uri := range s.drafts {
		if _, ok := drafts[uri]; !ok {
			s.diagnostics.track(uri, 0)
			if s.provider != nil {
				// Nothing asks again about a closed file, so its last answer
				// would stay forever.
				s.diagnostics.publish(uri, nil, nil)
			}
			if s.tokens.uri == uri {
				s.tokens.clear()
			}
			if s.diagnosticURI == uri {
				s.diagnosticURI = ""
			}
			if err := s.notify("textDocument/didClose", map[string]any{"textDocument": map[string]string{"uri": uri}}); err != nil {
				return err
			}
			delete(s.drafts, uri)
		}
	}
	for uri, d := range drafts {
		lang, _ := q.Server.Language(localFile(root, uri))
		if err := s.syncDraft(uri, lang, d.text); err != nil {
			return err
		}
	}
	if q.Saved && s.save {
		uri := fileURI(filepath.Join(root, q.Name))
		params := map[string]any{"textDocument": map[string]string{"uri": uri}}
		if s.saveText {
			params["text"] = q.Text
		}
		return s.notify("textDocument/didSave", params)
	}
	return nil
}

// Add tabs without edits, as they are on disk. A file that can't be opened
// only loses its problems.
func (s *server) openClean(root, group string, q lspbridge.Request, drafts map[string]openDraft) {
	prior, total := s.clean, 0
	s.clean = make(map[string]diskStamp)
	for _, d := range drafts {
		total += len(d.text)
	}
	for _, name := range q.Open {
		if _, g := q.Server.Language(name); g != group || !filepath.IsLocal(name) {
			continue
		}
		path := filepath.Join(root, name)
		uri := fileURI(path)
		if _, ok := drafts[uri]; ok {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > lspbridge.MaxDocument || total+int(info.Size()) > maxOpenBytes {
			continue
		}
		stamp := diskStamp{info.ModTime(), info.Size()}
		text := s.drafts[uri].text
		if old, ok := prior[uri]; !ok || old.size != stamp.size || !old.modified.Equal(stamp.modified) {
			data, err := os.ReadFile(path)
			if err != nil || len(data) > lspbridge.MaxDocument || !utf8.Valid(data) {
				continue
			}
			text = strings.TrimPrefix(string(data), "\ufeff")
		}
		total += len(text)
		s.clean[uri] = stamp
		drafts[uri] = openDraft{text: text}
	}
}

func (s *server) syncDraft(uri, language, text string) error {
	if s.drafts == nil {
		s.drafts = make(map[string]openDraft)
	}
	prev, open := s.drafts[uri]
	if open && prev.text == text {
		return nil
	}
	s.version++
	s.diagnostics.track(uri, s.version)
	doc := map[string]any{"uri": uri, "version": s.version}
	var err error
	if open {
		change := map[string]any{"text": text}
		if s.incremental {
			change["range"] = map[string]position{"start": {}, "end": endPosition(prev.text)}
		}
		err = s.notify("textDocument/didChange", map[string]any{"textDocument": doc, "contentChanges": []any{change}})
	} else {
		doc["languageId"], doc["text"] = language, text
		err = s.notify("textDocument/didOpen", map[string]any{"textDocument": doc})
	}
	if err == nil {
		s.drafts[uri] = openDraft{text, s.version}
	}
	return err
}

func (s *server) workspaceEdits(root string, result json.RawMessage) (map[string][]lspbridge.TextEdit, error) {
	var work struct {
		Changes         map[string][]lspbridge.TextEdit
		DocumentChanges []struct {
			Kind         string
			TextDocument struct {
				URI     string
				Version *int
			}
			Edits []lspbridge.TextEdit
		}
	}
	if err := json.Unmarshal(result, &work); err != nil {
		return nil, err
	}
	edits := make(map[string][]lspbridge.TextEdit)
	for _, change := range work.DocumentChanges {
		doc := change.TextDocument
		if change.Kind != "" || doc.URI == "" {
			return nil, errors.New("rename requires unsupported file operations")
		}
		if doc.Version != nil && *doc.Version != s.drafts[canonicalURI(doc.URI)].version {
			return nil, errors.New("server returned a stale rename")
		}
		if work.Changes == nil {
			work.Changes = make(map[string][]lspbridge.TextEdit)
		}
		work.Changes[doc.URI] = append(work.Changes[doc.URI], change.Edits...)
	}
	for uri, list := range work.Changes {
		name := localFile(root, uri)
		if name == "" {
			return nil, errors.New("rename would edit outside this project")
		}
		if len(list) > 0 {
			edits[name] = append(edits[name], list...)
		}
	}
	return edits, nil
}

// A server can hold an old copy of a file that changed on disk while it was
// not open here, with positions that are wrong for the current text. Open every
// file it names with that text and ask again. They are closed by the next
// request that syncs the workspace without them. The editor's positions start
// after a byte order mark, so the server must not see one.
func (s *server) renameEdits(ctx context.Context, root string, params any, result json.RawMessage) (map[string][]lspbridge.TextEdit, error) {
	for {
		edits, err := s.workspaceEdits(root, result)
		if err != nil {
			return nil, err
		}
		current := true
		for name := range edits {
			path := filepath.Join(root, name)
			uri := fileURI(path)
			if _, open := s.drafts[uri]; open {
				continue
			}
			current = false
			data, err := os.ReadFile(path)
			if err != nil || len(data) > lspbridge.MaxDocument {
				return nil, errors.New("cannot rename in " + name)
			}
			lang, _ := s.config.Language(name)
			if err := s.syncDraft(uri, lang, strings.TrimPrefix(string(data), "\ufeff")); err != nil {
				return nil, err
			}
		}
		if current {
			return edits, nil
		}
		if result, err = s.lookup(ctx, "textDocument/rename", params, false); err != nil {
			return nil, err
		}
	}
}

func definitions(root string, result json.RawMessage) ([]lspbridge.Location, error) {
	type span struct{ Start position }
	type location struct {
		URI, TargetURI              string
		Range, TargetSelectionRange span
	}
	var all []location
	if len(result) > 0 && result[0] == '{' {
		all = make([]location, 1)
		if err := json.Unmarshal(result, &all[0]); err != nil {
			return nil, err
		}
	} else if err := json.Unmarshal(result, &all); err != nil {
		return nil, err
	}
	var defs []lspbridge.Location
	for _, loc := range all {
		uri, p := loc.URI, loc.Range.Start
		if loc.TargetURI != "" {
			uri, p = loc.TargetURI, loc.TargetSelectionRange.Start
		}
		if name := localFile(root, uri); name != "" {
			defs = append(defs, lspbridge.Location{Name: name, Line: p.Line, Character: p.Character})
		}
	}
	return defs, nil
}

// Package lspbridge describes the line-delimited JSON exchanged between
// quack and quack-lsp. Names are relative to the project, the helper's cwd.
package lspbridge

import (
	"path/filepath"
	"strings"
)

const (
	Definition     = "definition"
	TypeDefinition = "typeDefinition"
	Implementation = "implementation"
	References     = "references"
	Rename         = "rename"
	Hover          = "hover"
	Diagnostics    = "diagnostics"
	Semantic       = "semantic"
	MaxDocument    = 8 << 20
)

type Request struct {
	Action, Name, Text string
	Offset             int               // byte offset in the current draft
	NewName            string            `json:",omitempty"`
	Drafts             map[string]string `json:",omitempty"`
	Open               []string          `json:",omitempty"` // tabs without edits, read from disk
	Revision           uint64            `json:",omitempty"`
	Saved              bool              `json:",omitempty"`
	Highlight          bool              `json:",omitempty"`
	WatchServer        bool              `json:",omitempty"`
	Project            bool              `json:",omitempty"` // send ProjectReports
	Server             *Server           `json:",omitempty"` // of an extension, for its files
	View               *TokenView        `json:",omitempty"`
}

type Reply struct {
	HoverContent
	Error       string
	Definitions []Location
	Edits       map[string][]TextEdit `json:",omitempty"`
	// Reports are asynchronous and do not consume a request's reply.
	Report    *DiagnosticReport `json:",omitempty"`
	Project   *ProjectReport    `json:",omitempty"`
	Server    *ServerStatus     `json:",omitempty"`
	TokenMode string            `json:",omitempty"`
	Colors    *TokenReport      `json:",omitempty"`
}

// Server notifications are independent of request results. A failed symbol
// lookup, for example, does not mean the language server failed to start.
type ServerStatus struct {
	Group, Name, State string
	Path               string   `json:",omitempty"`
	Args               []string `json:",omitempty"`
	PID                int      `json:",omitempty"`
	Reason             string   `json:",omitempty"`
}

const (
	Starting = "starting"
	Running  = "running"
	Failed   = "failed"
	Idle     = "idle"
)

// Semantic requests refer to a previously synchronized diagnostic revision.
// View lines are inclusive. A nil view cancels work. Turning highlighting
// off also drops the helper's delta base.
type TokenView struct {
	ID          uint64
	First, Last int
}

const (
	TokenRange = "range"
	TokenFull  = "full"
)

type TokenReport struct {
	ID             uint64
	Millis         int64
	Retry, Refresh bool
	Spans          []ColorSpan
}

// Offsets are UTF-8 bytes within a source line. Only these two roles
// cross the bridge. All other syntax stays under the local lexer's control.
type ColorSpan struct {
	Line, Start, End int
	Function         bool
}

// The helper parses Markdown. All ranges refer to UTF-8 bytes in the
// displayed text, independent of wrapping, syntax colors and selection.
type HoverContent struct {
	Hover string
	Runs  []HoverRun `json:",omitempty"`
}

type HoverRun struct {
	Start, End int
	Style      HoverStyle
	Level      int    `json:",omitempty"` // Markdown heading depth
	Language   string `json:",omitempty"`
	URL        string `json:",omitempty"`
}

type HoverStyle uint8

const (
	CodeBlock HoverStyle = 1 << iota
	InlineCode
	Strong
	Emphasis
	Heading
	Quote
	Strike
	Rule
)

type DiagnosticReport struct {
	Revision uint64
	Items    []Diagnostic
}

// Problems in any file of the project, open or not. A report only has files
// that changed since the one before. An empty list clears a file. Reset starts
// over for the group, whose server has just loaded the project.
type ProjectReport struct {
	Group string
	Reset bool                    `json:",omitempty"`
	Files map[string][]Diagnostic `json:",omitempty"`
}

type Diagnostic struct {
	Range                 struct{ Start, End Position }
	Severity              int
	Message, Source, Code string
}

const (
	Error   = 1
	Warning = 2
)

type Location struct {
	Name            string
	Line, Character int // zero-based line and UTF-16 column
}

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type TextEdit struct {
	Range   struct{ Start, End Position }
	NewText string
}

// NeedsOpenFiles reports whether a group's servers only check files that are
// open, so the other tabs have to be open there too.
func NeedsOpenFiles(group string) bool {
	return group == "typescript" || strings.Contains(group, "/")
}

// Language returns the LSP language ID and the group sharing a server.
// Checking a file type never requires looking up an executable.
func Language(name string) (string, string) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".go":
		return "go", "go"
	case ".rs":
		return "rust", "rust"
	case ".py", ".pyi", ".pyw":
		return "python", "python"
	case ".c":
		return "c", "cpp"
	case ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx":
		return "cpp", "cpp"
	case ".ts", ".mts", ".cts":
		return "typescript", "typescript"
	case ".tsx":
		return "typescriptreact", "typescript"
	case ".js", ".mjs", ".cjs":
		return "javascript", "typescript"
	case ".jsx":
		return "javascriptreact", "typescript"
	}
	return "", ""
}

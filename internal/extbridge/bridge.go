// Package extbridge describes the line-delimited JSON exchanged between quack
// and quack-ext, and the manifest of an extension, which both of them read.
package extbridge

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const (
	API        = 1
	MaxMessage = 4 << 20
	MaxText    = 1 << 20 // of a document, file or edit
)

// Both sides make calls, so every call has an ID and its reply repeats it.
// An event has no ID and gets no reply.
type Message struct {
	ID        uint64          `json:"id,omitempty"`
	Kind      string          `json:"kind"`
	Extension string          `json:"ext,omitempty"`
	Method    string          `json:"method,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	Error     *Error          `json:"error,omitempty"`
}

const (
	Call   = "call"
	Reply  = "reply"
	Event  = "event"
	Cancel = "cancel"
)

// Error codes are part of the public API. See QuackError in quack.d.ts.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

const (
	Failed           = "Failed"
	Cancelled        = "Cancelled"
	PermissionDenied = "PermissionDenied"
	StaleDocument    = "StaleDocument"
	NotFound         = "NotFound"
	TooLarge         = "TooLarge"
	InvalidArgument  = "InvalidArgument"
	Busy             = "Busy"
	UserMoved        = "UserMoved"
	Network          = "Network"
	SignedOut        = "SignedOut"
)

func Errorf(code, message string) *Error { return &Error{code, message} }

// AsError keeps the code of an Error and gives any other the code Failed.
func AsError(err error) *Error {
	var e *Error
	if err == nil {
		return nil
	}
	if errors.As(err, &e) {
		return e
	}
	return &Error{Failed, err.Error()}
}

// Methods of calls to the host. Each loads the extension if needed.
const (
	RunCommand = "run"
	ListItems  = "items" // the reply holds a list of Item
	OpenItem   = "open"
	RunAction  = "action"
)

type Run struct {
	Dir     string `json:"dir"`
	Root    string `json:"root"`
	Allowed string `json:"allowed,omitempty"` // digest of the rights that the user agreed to
	Command string `json:"command,omitempty"`
	View    string `json:"view,omitempty"`
	Item    string `json:"item,omitempty"` // or the parent of the items to list
	Action  string `json:"action,omitempty"`
}

// Item is a row of a view.
type Item struct {
	ID         string       `json:"id"`
	Label      string       `json:"label"`
	Note       string       `json:"note,omitempty"`
	Icon       string       `json:"icon,omitempty"`
	Color      string       `json:"color,omitempty"`
	Expandable bool         `json:"expandable,omitempty"`
	Menu       []ItemAction `json:"menu,omitempty"`
}

type ItemAction struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

const MaxPage = 256 << 10 // of Markdown

// Page is Markdown that the host has turned into text with styles.
type Page struct {
	Run   uint64               `json:"run"`
	Title string               `json:"title"`
	Text  string               `json:"text"`
	Runs  []lspbridge.HoverRun `json:"runs,omitempty"`
}

// Status is a label in the status bar. An empty text removes it.
type Status struct {
	Text    string `json:"text"`
	Command string `json:"command,omitempty"`
}

// Methods of calls that only the host makes. An extension can't.
const (
	HostPrefix = "host."
	Confirm    = "host.confirm" // the reply is true or false
	Secret     = "host.secret"  // the reply is a text, or null
)

// WriteRequest is what the user confirms before the host sends it. Fields
// comes from the body. Summary is the extension's own description.
type WriteRequest struct {
	Run     uint64   `json:"run"`
	Name    string   `json:"name"`
	Server  string   `json:"server"`
	Method  string   `json:"method"`
	Path    string   `json:"path"`
	Summary string   `json:"summary"`
	Fields  []string `json:"fields,omitempty"`
}

type GitRemote struct {
	Name   string `json:"name"`
	Server string `json:"server"`
	Path   string `json:"path"`
}

type GitPush struct {
	Remote   string `json:"remote"`
	Branch   string `json:"branch"`
	UpToDate bool   `json:"upToDate"`
}

// GitStatus leaves out credentials in the addresses of remotes.
type GitStatus struct {
	Branch  string      `json:"branch"`
	Head    string      `json:"head"`
	Subject string      `json:"subject"`
	Pushed  *GitPush    `json:"pushed"`
	Remotes []GitRemote `json:"remotes"`
}

type GitCheckout struct {
	Run    uint64 `json:"run"`
	Remote string `json:"remote"`
	Ref    string `json:"ref"`
	Branch string `json:"branch"`
}

// Position is a zero-based line and a UTF-16 column in it.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type Document struct {
	Path       string  `json:"path"`
	Revision   string  `json:"revision"`
	Selection  Range   `json:"selection"`
	Selections []Range `json:"selections"` // with the main one first
}

type ReadDocument struct {
	Path string `json:"path"`
}

type DocumentText struct {
	Text     string `json:"text"`
	Revision string `json:"revision"`
}

type Edit struct {
	Range Range  `json:"range"`
	Text  string `json:"text"`
}

type EditDocument struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
	Edits    []Edit `json:"edits"`
}

type Notice struct {
	Text  string `json:"text"`
	Level string `json:"level,omitempty"`
}

type OpenFile struct {
	Path     string    `json:"path"`
	Position *Position `json:"position,omitempty"`
}

type PickItem struct {
	Label string `json:"label"`
	Note  string `json:"note,omitempty"`
}

type Pick struct {
	Title string     `json:"title"`
	Items []PickItem `json:"items"`
}

type Prompt struct {
	Title string `json:"title"`
	Value string `json:"value,omitempty"`
}

// Data encodes the content of a message. Only types that always encode are used.
func Data(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

var errLong = errors.New("message too long")

// Reader returns one message at a time and refuses long lines without
// holding on to them.
type Reader struct{ r *bufio.Reader }

func NewReader(r io.Reader) *Reader { return &Reader{bufio.NewReaderSize(r, 64<<10)} }

func (r *Reader) Next() (m Message, err error) {
	var line []byte
	for {
		part, err := r.r.ReadSlice('\n')
		if len(line)+len(part) > MaxMessage {
			return m, errLong
		}
		line = append(line, part...)
		if err == nil {
			break
		}
		if err != bufio.ErrBufferFull {
			return m, err
		}
	}
	return m, json.Unmarshal(line, &m)
}

// Encode returns a message as a line, or an error if the other side would
// refuse it.
func Encode(m Message) ([]byte, error) {
	b, err := json.Marshal(m)
	if err == nil && len(b) >= MaxMessage {
		err = Errorf(TooLarge, "The message is over 4 MiB")
	}
	return append(b, '\n'), err
}

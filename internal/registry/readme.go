package registry

import (
	"net/url"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// WebLink is for user-activated links. Registry downloads use the stricter ValidURL.
func WebLink(s string) bool {
	if len(s) == 0 || len(s) > 4096 || strings.ContainsFunc(s, unsafe) || strings.ContainsAny(s, " \\") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

// CleanReadmeText also handles control characters introduced by Markdown entities.
func CleanReadmeText(value string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unsafe(r) {
			return ' '
		}
		return r
	}, value)
}

// ReadmeLine is shared by the native layout and the HTML template. It contains
// only literal text, validated web links and formatting flags, never HTML.
type ReadmeLine struct {
	Kind        string
	Parts       []ReadmeSpan
	Cells       [][]ReadmeSpan
	First, Last bool
	Ordered     bool
	Number      int
}
type ReadmeSpan struct {
	Text, URL string
	Style     lspbridge.HoverStyle
}

func (s ReadmeSpan) Bold() bool   { return s.Style&lspbridge.Strong != 0 }
func (s ReadmeSpan) Italic() bool { return s.Style&lspbridge.Emphasis != 0 }
func (s ReadmeSpan) Code() bool   { return s.Style&lspbridge.InlineCode != 0 }
func (s ReadmeSpan) Strike() bool { return s.Style&lspbridge.Strike != 0 }

// PlainReadmeLines preserves legacy text without interpreting any formatting.
func (e *Entry) PlainReadmeLines() []ReadmeLine {
	lines := []ReadmeLine{}
	if e.Readme == "" {
		return lines
	}
	for value := range strings.SplitSeq(e.Readme, "\n") {
		line := ReadmeLine{Kind: "space"}
		if value != "" {
			line = ReadmeLine{Kind: "paragraph", Parts: []ReadmeSpan{{Text: value}}}
		}
		lines = append(lines, line)
	}
	return lines
}

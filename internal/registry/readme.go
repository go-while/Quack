package registry

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const MaxReadmeRuns = 2048

// WebLink is for user-activated links. Registry downloads use the stricter ValidURL.
func WebLink(s string) bool {
	if len(s) == 0 || len(s) > 4096 || strings.ContainsFunc(s, unsafe) || strings.ContainsAny(s, " \\") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

func (e *Entry) validReadmeRuns() bool {
	if len(e.ReadmeRuns) > MaxReadmeRuns {
		return false
	}
	end := 0
	for _, r := range e.ReadmeRuns {
		if r.Start < end || r.End <= r.Start || r.End > len(e.Readme) ||
			!utf8.RuneStart(e.Readme[r.Start]) || r.End < len(e.Readme) && !utf8.RuneStart(e.Readme[r.End]) ||
			r.Level < 0 || r.Level > 6 || r.URL != "" && !WebLink(r.URL) || r.Language != "" {
			return false
		}
		end = r.End
	}
	return true
}

// ReadmeLine is shared by the native layout and the HTML template. It contains
// only literal text, validated web links and formatting flags, never HTML.
type ReadmeLine struct {
	Kind        string
	Parts       []ReadmeSpan
	Cells       [][]ReadmeSpan
	First, Last bool
}
type ReadmeSpan struct {
	Text, URL string
	Style     lspbridge.HoverStyle
}

func (s ReadmeSpan) Bold() bool   { return s.Style&lspbridge.Strong != 0 }
func (s ReadmeSpan) Italic() bool { return s.Style&lspbridge.Emphasis != 0 }
func (s ReadmeSpan) Code() bool   { return s.Style&lspbridge.InlineCode != 0 }
func (s ReadmeSpan) Strike() bool { return s.Style&lspbridge.Strike != 0 }

func (e *Entry) ReadmeLines() []ReadmeLine {
	var lines []ReadmeLine
	runs := e.ReadmeRuns
	start := 0
	for text := range strings.SplitSeq(e.Readme, "\n") {
		end := start + len(text)
		line := ReadmeLine{Kind: "paragraph"}
		if text == "" {
			line.Kind = "space"
		}
		for i := start; i < end; {
			for len(runs) > 0 && runs[0].End <= i {
				runs = runs[1:]
			}
			stop := end
			part := ReadmeSpan{}
			if len(runs) > 0 {
				r := runs[0]
				if r.Start > i {
					stop = min(stop, r.Start)
				} else {
					stop = min(stop, r.End)
					part.Style, part.URL = r.Style, r.URL
					if i == start {
						switch {
						case r.Style&lspbridge.Heading != 0:
							line.Kind = "heading"
							if r.Level > 2 {
								line.Kind = "minor"
							} else if r.Level == 2 {
								line.Kind = "subheading"
							}
						case r.Style&lspbridge.CodeBlock != 0:
							line.Kind = "code"
						case r.Style&lspbridge.Quote != 0:
							line.Kind = "quote"
						case r.Style&lspbridge.Rule != 0:
							line.Kind = "rule"
						}
					}
				}
			}
			part.Text = e.Readme[i:stop]
			line.Parts = append(line.Parts, part)
			i = stop
		}
		if line.Kind == "paragraph" {
			if strings.HasPrefix(strings.TrimLeft(text, " "), "• ") {
				line.Kind = "item"
				line.Parts[0].Text = strings.TrimPrefix(strings.TrimLeft(line.Parts[0].Text, " "), "• ")
			} else if strings.Contains(text, "  │  ") {
				line.Kind = "table"
				var cell []ReadmeSpan
				for _, p := range line.Parts {
					for {
						value, rest, more := strings.Cut(p.Text, "  │  ")
						p.Text = value
						if value != "" {
							cell = append(cell, p)
						}
						if !more {
							break
						}
						line.Cells = append(line.Cells, cell)
						cell = nil
						p.Text = rest
					}
				}
				line.Cells = append(line.Cells, cell)
			}
		}
		lines = append(lines, line)
		start = end + 1
	}
	if len(e.ReadmeRuns) == 0 {
		legacyHeadings(lines, e.Name)
	}
	for i := range lines {
		lines[i].First = i == 0 || lines[i-1].Kind != lines[i].Kind
		lines[i].Last = i+1 == len(lines) || lines[i+1].Kind != lines[i].Kind
	}
	return lines
}

// Older indexes flattened Markdown to text with blank lines between blocks.
// Only infer headings if the document opens with the extension's own name.
// Leave sentences, multi-line paragraphs, lists and tables alone.
func legacyHeadings(lines []ReadmeLine, name string) {
	if len(lines) < 3 || lines[0].Kind != "paragraph" || lines[1].Kind != "space" ||
		!strings.EqualFold(lines[0].Parts[0].Text, name) {
		return
	}
	lines[0].Kind = "heading"
	for i := 2; i+2 < len(lines); i++ {
		if lines[i].Kind != "paragraph" || lines[i-1].Kind != "space" ||
			lines[i+1].Kind != "space" || lines[i+2].Kind == "space" {
			continue
		}
		text := lines[i].Parts[0].Text
		if utf8.RuneCountInString(text) > 48 || len(strings.Fields(text)) > 6 {
			continue
		}
		first, _ := utf8.DecodeRuneInString(text)
		if unicode.IsLetter(first) && !strings.ContainsFunc(text, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" &/-'’", r)
		}) {
			lines[i].Kind = "subheading"
		}
	}
}

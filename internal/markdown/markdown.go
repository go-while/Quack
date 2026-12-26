// Package markdown turns Markdown into plain text with styled runs, for hover
// cards and the pages of extensions. quack itself doesn't include the parser.
package markdown

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

var parser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

// Page renders a whole document, with space between its blocks.
func Page(source string) lspbridge.HoverContent {
	w := Writer{Spaced: true}
	w.Markdown(strings.ReplaceAll(source, "\r\n", "\n"))
	return w.Result()
}

// Inlines renders the inline children of one Markdown block with the same
// emphasis, code and link handling as extension pages and hover cards.
func Inlines(block ast.Node, src []byte, base *url.URL, emit func(string, lspbridge.HoverRun)) {
	w := Writer{base: base, emit: emit}
	for child := block.FirstChild(); child != nil; child = child.NextSibling() {
		w.node(child, src, lspbridge.HoverRun{}, 0)
	}
}

func (w *Writer) Markdown(value string) {
	source := []byte(value)
	w.node(parser.Parse(text.NewReader(source)), source, lspbridge.HoverRun{}, 0)
}

func (w *Writer) Text() string { return w.text.String() }

func (w *Writer) Result() lspbridge.HoverContent {
	w.Content.Hover = w.text.String()
	return w.Content
}

type Writer struct {
	base    *url.URL
	emit    func(string, lspbridge.HoverRun)
	text    strings.Builder
	Content lspbridge.HoverContent
	Newline bool // before the next text
	HasMDN  bool
	Spaced  bool // leave an empty line between blocks
	blank   bool
}

func (w *Writer) Write(value string, run lspbridge.HoverRun) {
	if value == "" {
		return
	}
	value = strings.ReplaceAll(value, "\t", "    ")
	if w.emit != nil {
		if w.Newline {
			w.emit("\n", lspbridge.HoverRun{})
			w.Newline = false
		}
		w.emit(value, run)
		return
	}
	if w.Newline && w.text.Len() > 0 {
		w.text.WriteByte('\n')
		if w.blank {
			w.text.WriteByte('\n')
		}
	}
	w.Newline, w.blank = false, false
	run.Start = w.text.Len()
	w.text.WriteString(value)
	run.End = w.text.Len()
	if run.Style != 0 || run.URL != "" {
		w.Content.Runs = append(w.Content.Runs, run)
	}
}

func (w *Writer) Code(value, language string, run lspbridge.HoverRun) {
	run.Style |= lspbridge.CodeBlock
	run.Language = language
	w.Write(strings.TrimSuffix(value, "\n"), run)
}

func markdownText(b []byte) string {
	return string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(b))))
}

func (w *Writer) link(dest []byte) string {
	raw := markdownText(dest)
	u, err := url.Parse(raw)
	if err == nil && w.base != nil && !u.IsAbs() && u.Host == "" && u.Path != "" && !strings.HasPrefix(u.Path, "/") {
		target := w.base.ResolveReference(u)
		if strings.HasPrefix(target.Path, w.base.Path) {
			u, raw = target, target.String()
		}
	}
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	if strings.EqualFold(u.Hostname(), "developer.mozilla.org") {
		w.HasMDN = true
	}
	return raw
}

// Flatten the parsed document into inert, styled text. Raw HTML is never
// rendered and images contribute only their alternative text.
func (w *Writer) node(n ast.Node, src []byte, run lspbridge.HoverRun, depth int) {
	if n.Type() == ast.TypeBlock && n.PreviousSibling() != nil {
		w.Newline = true
		if p := n.Parent(); w.Spaced && p != nil && p.Kind() == ast.KindDocument {
			w.blank = true
		}
	}
	switch v := n.(type) {
	case *ast.Text:
		b := v.Segment.Value(src)
		if run.Style&lspbridge.InlineCode != 0 {
			w.Write(strings.ReplaceAll(string(b), "\n", " "), run)
		} else {
			w.Write(markdownText(b), run)
			if v.HardLineBreak() {
				w.Newline = true
			} else if v.SoftLineBreak() {
				w.Write(" ", run)
			}
		}
	case *ast.String:
		w.Write(string(v.Value), run)
	case *ast.FencedCodeBlock:
		w.Code(string(v.Lines().Value(src)), string(v.Language(src)), run)
	case *ast.CodeBlock:
		w.Code(string(v.Lines().Value(src)), "", run)
	case *ast.CodeSpan:
		run.Style |= lspbridge.InlineCode
	case *ast.Emphasis:
		if v.Level == 2 {
			run.Style |= lspbridge.Strong
		} else {
			run.Style |= lspbridge.Emphasis
		}
	case *ast.Heading:
		run.Style |= lspbridge.Heading | lspbridge.Strong
	case *ast.Blockquote:
		run.Style |= lspbridge.Quote
	case *ast.ThematicBreak:
		run.Style |= lspbridge.Rule
		w.Write("—", run)
	case *ast.List:
		number := v.Start
		for item := v.FirstChild(); item != nil; item = item.NextSibling() {
			marker := "• "
			if v.IsOrdered() {
				marker = fmt.Sprintf("%d. ", number)
				number++
			}
			w.Newline = true
			w.Write(strings.Repeat("  ", min(depth, 12))+marker, run)
			for child := item.FirstChild(); child != nil; child = child.NextSibling() {
				w.node(child, src, run, depth+1)
			}
		}
		return
	case *ast.Link:
		run.URL = w.link(v.Destination)
	case *ast.AutoLink:
		run.URL = w.link(v.URL(src))
		w.Write(string(v.Label(src)), run)
	case *ast.RawHTML:
		if tag := strings.ToLower(string(v.Segments.Value(src))); tag == "<br>" || tag == "<br/>" || tag == "<br />" {
			w.Newline = true
		}
	case *ext.Strikethrough:
		run.Style |= lspbridge.Strike
	case *ext.TableHeader:
		run.Style |= lspbridge.Strong
	case *ext.TableCell:
		if v.PreviousSibling() != nil {
			w.Newline = false
			w.Write("  │  ", run)
		}
	case *ext.TaskCheckBox:
		if v.IsChecked {
			w.Write("☑ ", run)
		} else {
			w.Write("☐ ", run)
		}
	}
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		w.node(child, src, run, depth)
	}
}

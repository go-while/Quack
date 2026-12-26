// Package readme renders registry Markdown for both the website and quack-ext.
// Block types come from the Markdown syntax tree. Raw HTML is never emitted.
package readme

import (
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/markdown"
	"github.com/QuackEditor/Quack/internal/registry"
)

// Only Markdown links and explicit autolinks (<https://...>) are clickable.
var parser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList)).Parser()

type document struct {
	src   []byte
	base  *url.URL
	lines []registry.ReadmeLine
}

func Render(e registry.Entry) []registry.ReadmeLine {
	if e.ReadmeMarkdown == "" {
		return e.PlainReadmeLines()
	}
	d := document{src: []byte(strings.ReplaceAll(e.ReadmeMarkdown, "\r\n", "\n")), lines: []registry.ReadmeLine{}}
	if registry.ValidURL(e.Repository) && registry.ValidCommit(e.Commit) {
		d.base, _ = url.Parse(e.WebURL() + "/blob/" + e.Commit + "/")
	}
	root := parser.Parse(text.NewReader(d.src))
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		start := len(d.lines)
		if start > 0 {
			d.lines = append(d.lines, registry.ReadmeLine{Kind: "space"})
		}
		before := len(d.lines)
		d.block(n, "paragraph")
		if len(d.lines) == before {
			d.lines = d.lines[:start]
		}
	}
	return d.lines
}

func (d *document) inlines(block ast.Node) []registry.ReadmeSpan {
	var parts []registry.ReadmeSpan
	markdown.Inlines(block, d.src, d.base, func(value string, run lspbridge.HoverRun) {
		if run.URL != "" && !registry.WebLink(run.URL) {
			run.URL = ""
		}
		parts = append(parts, registry.ReadmeSpan{Text: registry.CleanReadmeText(value), Style: run.Style, URL: run.URL})
	})
	return parts
}

func (d *document) block(n ast.Node, kind string) {
	line := registry.ReadmeLine{Kind: kind}
	switch v := n.(type) {
	case *ast.Heading:
		switch v.Level {
		case 1:
			line.Kind = "heading"
		case 2:
			line.Kind = "subheading"
		default:
			line.Kind = "minor"
		}
		line.Parts = d.inlines(v)
	case *ast.Paragraph, *ast.TextBlock:
		line.Parts = d.inlines(n)
		if len(line.Parts) == 0 {
			return
		}
	case *ast.Blockquote:
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			d.block(child, "quote")
		}
		return
	case *ast.ThematicBreak:
		line.Kind = "rule"
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		code := strings.TrimSuffix(string(n.Lines().Value(d.src)), "\n")
		line.Kind = "code"
		line.Parts = []registry.ReadmeSpan{{Text: registry.CleanReadmeText(strings.ReplaceAll(code, "\t", "    "))}}
	case *ast.List:
		number := v.Start
		first := len(d.lines)
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			for child := item.FirstChild(); child != nil; child = child.NextSibling() {
				if child.Kind() != ast.KindTextBlock && child.Kind() != ast.KindParagraph {
					d.block(child, "paragraph")
					continue
				}
				line := registry.ReadmeLine{Kind: "item", Parts: d.inlines(child), Ordered: v.IsOrdered(), Number: number}
				i := len(d.lines)
				line.First = i == first || d.lines[i-1].Kind != "item" || d.lines[i-1].Ordered != line.Ordered
				line.Last = true
				if !line.First {
					d.lines[i-1].Last = false
				}
				d.lines = append(d.lines, line)
			}
			number++
		}
		return
	case *ext.Table:
		for row := n.FirstChild(); row != nil; row = row.NextSibling() {
			l := registry.ReadmeLine{Kind: "table", First: row.Kind() == ext.KindTableHeader, Last: row.NextSibling() == nil}
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				l.Cells = append(l.Cells, d.inlines(cell))
			}
			d.lines = append(d.lines, l)
		}
		return
	default:
		return
	}
	d.lines = append(d.lines, line)
}

package main

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/markdown"
	"github.com/QuackEditor/Quack/internal/registry"
)

type document struct {
	Text string               `json:"text"`
	Runs []lspbridge.HoverRun `json:"runs,omitempty"`
}

// Only the publishing tool parses Markdown. Keep byte offsets stable when
// removing control characters, including those introduced by HTML entities.
func readme(src []byte, base *url.URL) document {
	content := markdown.PageWithBase(strings.ToValidUTF8(string(src), " "), base)
	buf := []byte(content.Hover)
	for i, r := range content.Hover {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029') {
			for n := range utf8.RuneLen(r) {
				buf[i+n] = ' '
			}
		}
	}
	if len(buf) > 64<<10 {
		buf = buf[:64<<10]
		for !utf8.Valid(buf) {
			buf = buf[:len(buf)-1]
		}
	}
	doc := document{Text: string(buf)}
	for _, run := range content.Runs {
		if run.Start >= len(buf) || len(doc.Runs) == registry.MaxReadmeRuns {
			break
		}
		if run.URL == "" && run.Style&lspbridge.InlineCode != 0 && run.End <= len(doc.Text) {
			run.URL = doc.Text[run.Start:run.End]
		}
		run.End = min(run.End, len(buf))
		if !registry.WebLink(run.URL) {
			run.URL = ""
		}
		run.Language = ""
		if run.Style == 0 && run.URL == "" {
			continue
		}
		if n := len(doc.Runs); n > 0 {
			prev := &doc.Runs[n-1]
			if prev.End == run.Start && prev.Style == run.Style && prev.URL == run.URL && prev.Level == run.Level {
				prev.End = run.End
				continue
			}
		}
		doc.Runs = append(doc.Runs, run)
	}
	return doc
}

package main

import (
	"encoding/json"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/markdown"
)

// LSP accepts MarkupContent, a legacy MarkedString, or an array of
// MarkedStrings. Plain text and language-tagged snippets are literal.
func hover(result json.RawMessage, language string) (lspbridge.HoverContent, error) {
	var h struct{ Contents any }
	var w markdown.Writer
	if err := json.Unmarshal(result, &h); err != nil {
		return w.Content, err
	}
	parts, ok := h.Contents.([]any)
	if !ok {
		parts = []any{h.Contents}
	}
	for _, part := range parts {
		value, _ := part.(string)
		var kind, lang string
		if m, ok := part.(map[string]any); ok {
			value, _ = m["value"].(string)
			kind, _ = m["kind"].(string)
			lang, _ = m["language"].(string)
		}
		if value == "" {
			continue
		}
		value = strings.ReplaceAll(value, "\r\n", "\n")
		w.Newline = true
		switch {
		case kind == "plaintext":
			w.Write(strings.TrimRight(value, "\n"), lspbridge.HoverRun{})
		case lang != "":
			w.Code(value, lang, lspbridge.HoverRun{})
		default:
			w.Markdown(value)
		}
	}
	if !w.HasMDN && len(w.Content.Runs) > 0 {
		run := w.Content.Runs[0]
		if run.Start == 0 && run.Style&lspbridge.CodeBlock != 0 {
			switch language {
			case "typescript", "typescriptreact", "javascript", "javascriptreact":
				if dest := jsReference(w.Text()[:run.End]); dest != "" {
					w.Newline = true
					w.Write("MDN Reference", lspbridge.HoverRun{URL: dest})
				}
			}
		}
	}
	return w.Result(), nil
}

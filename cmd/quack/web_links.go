package main

import (
	"regexp"
	"strings"

	"github.com/QuackEditor/Quack/internal/registry"
)

// Treat data received over the helper pipe as untrusted. Only explicit
// clicks on web URLs can open another application.
func (a *app) openWebLink(link string) {
	if registry.WebLink(link) {
		a.openExternal(link)
	}
}

func (a *app) webLinkMenu(e event, link string) {
	if !registry.WebLink(link) {
		return
	}
	a.stopScroll()
	a.showRevisionMenu(e, a.webLinkActions(link)...)
}

func (a *app) webLinkActions(link string) []menuAction {
	return []menuAction{
		choice(iconExternal, "Open in browser", func() { a.openWebLink(link) }),
		choice(iconClipboard, "Copy URL", func() {
			if !copyText(link) {
				a.message("Could not copy URL")
			}
		}),
	}
}

// Look only around the click, even on very long lines. A surrounding
// Markdown link or sentence may end in punctuation outside the URL.
var documentURL = regexp.MustCompile("(?i)\\bhttps?://[^\\s<>\"'`]+")

func documentLink(root *tree, at int) string {
	start := max(0, at-4097)
	text := string(root.read(start, at+4097))
	for _, match := range documentURL.FindAllStringIndex(text, -1) {
		if at-start < match[0] || at-start > match[1] {
			continue
		}
		link := strings.TrimRight(text[match[0]:match[1]], ".,;!")
		for _, pair := range []string{"()", "[]", "{}"} {
			extra := strings.Count(link, pair[1:]) - strings.Count(link, pair[:1])
			for ; extra > 0 && strings.HasSuffix(link, pair[1:]); extra-- {
				link = link[:len(link)-1]
			}
		}
		if at-start < match[0]+len(link) && registry.WebLink(link) {
			return link
		}
	}
	return ""
}

package readme

import (
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/registry"
)

func TestReadmeSource(t *testing.T) {
	e := registry.Entry{Name: "Pond", Readme: "Wrong text", ReadmeMarkdown: "Pond\n\nInstall\n\nJust a short paragraph\n\n• Literal  │  Value\n\n## **A subheading** with punctuation!\n\nSetext heading\n---\n\n`https://example.com` and https://example.com\n\n~~~\n## Code\n~~~"}
	var kinds []string
	for _, l := range Render(e) {
		if l.Kind == "space" {
			continue
		}
		kinds = append(kinds, l.Kind)
		for _, span := range l.Parts {
			if span.URL != "" || span.Text == e.Readme {
				t.Error(span)
			}
		}
		if l.Kind == "code" && l.Parts[0].Text != "## Code" {
			t.Fatal(l.Parts)
		}
	}
	if got := strings.Join(kinds, ","); got != "paragraph,paragraph,paragraph,paragraph,subheading,subheading,paragraph,code" {
		t.Fatal(got)
	}
}

func TestReadmeLinks(t *testing.T) {
	e := registry.Entry{Repository: "https://github.com/org/repo.git", Commit: strings.Repeat("a", 40),
		ReadmeMarkdown: "[source](src/main.ts) [escape](../main) [bad](javascript:alert) [user](https://user@example.com) <https://example.com> ![preview](https://example.com/image.jpg) &#x202e;\n\n<script>alert(1)</script>"}
	var links []string
	for _, l := range Render(e) {
		for _, part := range l.Parts {
			if part.URL != "" {
				links = append(links, part.URL)
			}
			if strings.ContainsAny(part.Text, "\u202e<>") || strings.Contains(part.Text, "alert(") {
				t.Error(part)
			}
		}
	}
	if len(links) != 2 || links[0] != e.WebURL()+"/blob/"+e.Commit+"/src/main.ts" || links[1] != "https://example.com" {
		t.Fatal(links)
	}
}

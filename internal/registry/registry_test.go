package registry

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestIndex(t *testing.T) {
	entry := Entry{ID: "duck.pond", Name: "Pond", API: 1, Version: "1.2.3", Repository: "https://git.example.test/author/pond.git", Commit: strings.Repeat("a", 40)}
	encode := func(v Index) []byte { b, _ := json.Marshal(v); return b }
	shot := strings.Repeat("b", 64)
	entry.ReadmeMarkdown = "## Heading\r\n\r\n\tcode"
	entry.Screenshots = []string{shot}
	entry.Screenshots2x = map[string]string{shot: strings.Repeat("c", 64)}
	good := Index{Format: 1, Extensions: []Entry{entry}}
	if _, err := Parse(encode(good)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, []byte("{}"), []byte(`{"format":1,"extensions":null}`), append(encode(good), 'x'), encode(Index{Format: 2, Extensions: []Entry{}}), encode(Index{Format: 1, Extensions: []Entry{entry, entry}}), encode(Index{Format: 1, Extensions: []Entry{entry}, Delisted: []string{entry.ID}})} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, change := range []func(*Entry){
		func(e *Entry) { e.Name = "Pond\u202e" },
		func(e *Entry) { e.Repository = "https://login@example.test/pond" },
		func(e *Entry) { e.Readme = "hello\x00" },
		func(e *Entry) { e.ReadmeMarkdown = "### bad\u202e" },
		func(e *Entry) { e.ReadmeMarkdown = strings.Repeat("x", MaxReadme+1) },
		func(e *Entry) { e.ID = "../bad" },
		func(e *Entry) { e.Icon = "https://evil.test/image" },
		func(e *Entry) { e.Screenshots = []string{"../foo"} },
		func(e *Entry) { e.Screenshots2x = map[string]string{shot: "../foo"} },
		func(e *Entry) { e.Screenshots2x = map[string]string{strings.Repeat("c", 64): shot} },
		func(e *Entry) { e.Commit = "HEAD" },
		func(e *Entry) { e.Issues = "javascript:alert(1)" },
		func(e *Entry) { e.Author = strings.Repeat("x", 130) },
	} {
		e := entry
		change(&e)
		if _, err := Parse(encode(Index{Format: 1, Extensions: []Entry{e}})); err == nil {
			t.Errorf("accepted %+v", e)
		}
	}
	if !Newer("1.10.0", "1.9.9") || Newer("1.2.0", "1.2.0") || Newer("1.3.2", "2.0.0") {
		t.Fatal("numeric version comparison")
	}
}

func TestInstallLink(t *testing.T) {
	e := Entry{ID: "duck.pond", Version: "1.0.1", Repository: "https://github.com/duck/pond.git", Commit: strings.Repeat("b", 40)}
	got, err := ParseInstall(e.InstallURL())
	if err != nil || got.InstallURL() != e.InstallURL() {
		t.Fatal(got, err)
	}
	const base = "quack://extensions/install?url="
	if _, err := ParseInstall(base + e.Repository); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"quack://test/install?url=" + e.Repository, base + "file:///tmp/x", base + "ssh://git@test/x", base + "https://example.test/a%0d", base + "https://example.test/../repo", base + e.Repository + "#x", e.InstallURL() + "&url=" + e.Repository, e.InstallURL() + "&approved=true", base + e.Repository + "&commit=HEAD", base + "https://example.test/%252e%252e/repo"} {
		if _, err := ParseInstall(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestReadmePlainText(t *testing.T) {
	e := Entry{Name: "Pond", Readme: "Pond\n\nInstall\n\n## Title\n• a\nName  │  Value\nhttps://example.org"}
	lines := e.PlainReadmeLines()
	for i, value := range strings.Split(e.Readme, "\n") {
		line := lines[i]
		if value == "" && line.Kind == "space" {
			continue
		}
		if line.Kind != "paragraph" || len(line.Parts) != 1 || line.Parts[0] != (ReadmeSpan{Text: value}) {
			t.Errorf("unexpected formatting: %+v", line)
		}
	}
}

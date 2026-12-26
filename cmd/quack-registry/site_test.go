package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/readme"
	"github.com/QuackEditor/Quack/internal/registry"
)

func TestDirectory(t *testing.T) {
	root := t.TempDir()
	for path, value := range map[string]string{"index.html": `<nav aria-label="Project and appearance"><a href="/extensions/">Old</a><a href="https://github.com/QuackEditor/Quack">GitHub</a><button>Support</button></nav>`, "robots.txt": "User-agent: *\n"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	e := registry.Entry{ID: "duck.pond", Name: "Pond", Author: "Duck", Repository: "https://git.test/pond.git", Commit: strings.Repeat("a", 40), Version: "1.0.0", API: 1, Readme: "<script>alert(1)</script>", Categories: []string{"Git"}, Screenshots: []string{strings.Repeat("b", 64)}}
	hi := strings.Repeat("c", 64)
	e.Screenshots2x = map[string]string{e.Screenshots[0]: hi}
	e.Screenshots = append(e.Screenshots, strings.Repeat("d", 64))
	idx := registry.Index{Format: 1, Extensions: []registry.Entry{e}}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for range 2 {
		if err := generateSite(&idx, root); err != nil {
			t.Fatal(err)
		}
	}
	detail := read("extensions/duck.pond/index.html")
	if strings.Contains(detail, "<script>alert") || strings.Contains(detail, "ZgotmplZ") {
		t.Fatal("unsafe or blocked markup")
	}
	if strings.Contains(detail, e.Screenshots[0]+".png") || !strings.Contains(detail, `id="screenshot"`) ||
		strings.Count(detail, hi+".png") != 2 || strings.Count(detail, e.Screenshots[1]+".png") != 2 {
		t.Fatal("expected 2x source and full-size link only for the first screenshot")
	}
	heading, _, _ := strings.Cut(detail, `<div class="panel">`)
	if !strings.Contains(heading, "<h1>Pond</h1>") || !strings.Contains(heading, "Install in Quack") {
		t.Fatal("missing install action in heading")
	}
	for _, field := range []string{"commit", "git-install"} {
		if !strings.Contains(detail, `aria-controls="`+field+`" aria-expanded="false"`) ||
			!strings.Contains(detail, `id="`+field+`"`) {
			t.Errorf("missing disclosure for %s", field)
		}
	}
	if strings.Count(detail, `aria-label="Copy `) != 2 || strings.Contains(detail, ">Copy URL<") {
		t.Fatal("expected labeled copy icons for the commit and Git URL")
	}
	for _, want := range []string{"&lt;script&gt;", "quack://extensions/install?", e.Commit, e.Repository, "directory.js?v=", "directory.css?v=", "/images/" + hi + ".png", "https://quackeditor.com/extensions/duck.pond/"} {
		if !strings.Contains(detail, want) {
			t.Error("missing", want)
		}
	}
	if strings.Count(read("index.html"), "href=\"/extensions/\"") != 1 || strings.Count(read("robots.txt"), "extensions/sitemap.xml") != 1 || !strings.Contains(read("extensions/index.html"), "<option>Git</option>") {
		t.Fatal("missing or duplicate navigation")
	}
	home := read("index.html")
	if strings.Contains(home, ">Old<") || !strings.Contains(home, `rotate(-45)" stroke="var(--teal)"`) ||
		strings.Index(home, "GitHub") > strings.Index(home, "/extensions/") || strings.Index(home, "/extensions/") > strings.Index(home, "Support") {
		t.Fatal("expected GitHub, updated Extensions link, then Support")
	}
	idx.Extensions[0].ReadmeMarkdown = "# Pond\n\n## Install\n\n### Setup\n\nRead [docs](src/main.ts).\n\n3. First\n4. Second\n\n<script>alert(1)</script>"
	if err := generateSite(&idx, root); err != nil {
		t.Fatal(err)
	}
	html := read("extensions/duck.pond/index.html")
	for _, want := range []string{"<h2>Pond</h2>", "<h3>Install</h3>", "<h4>Setup</h4>", e.WebURL() + "/blob/" + e.Commit + "/src/main.ts", `<ol start="3">`, "<li>Second</li>"} {
		if !strings.Contains(html, want) {
			t.Error("missing", want)
		}
	}
	if strings.Contains(html, "alert(1)") {
		t.Fatal("included HTML or legacy content")
	}
	idx.Extensions = nil
	if err := generateSite(&idx, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "extensions", e.ID)); !os.IsNotExist(err) || strings.Contains(read("extensions/sitemap.xml"), e.ID) {
		t.Fatal("delisted page survived")
	}
}

func TestReadme(t *testing.T) {
	e := registry.Entry{ReadmeMarkdown: "# Pond\n\n## Usage\n\n**Bold** and *italics* with `code` and ~~gone~~. [Docs](https://example.org/doc) [No](javascript:alert)\n\n- Item\n\n> Quote\n\n|Name|Value|\n|---|---|\n|A|`B`|\n\n```go\n<test>\n```"}
	kinds := []string{}
	var spans []registry.ReadmeSpan
	for _, line := range readme.Render(e) {
		if line.Kind != "space" {
			kinds = append(kinds, line.Kind)
		}
		if line.Kind == "table" && len(line.Cells) != 2 {
			t.Fatal(line.Cells)
		}
		spans = append(spans, line.Parts...)
	}
	if got := strings.Join(kinds, ","); got != "heading,subheading,paragraph,item,quote,table,table,code" {
		t.Fatal(got)
	}
	var bold, italic, struck, code, link bool
	for _, p := range spans {
		bold = bold || p.Bold() && p.Text == "Bold"
		italic = italic || p.Italic() && p.Text == "italics"
		struck = struck || p.Strike() && p.Text == "gone"
		code = code || p.Code() && p.Text == "code"
		if p.URL != "" {
			if p.URL != "https://example.org/doc" || p.Text != "Docs" {
				t.Fatal("unexpected link", p)
			}
			link = true
		}
	}
	if !bold || !italic || !struck || !code || !link {
		t.Fatal(spans)
	}
}

func TestThumbnail(t *testing.T) {
	var in, out bytes.Buffer
	if err := png.Encode(&in, image.NewRGBA(image.Rect(0, 0, 500, 250))); err != nil {
		t.Fatal(err)
	}
	if err := thumbnail(in.Bytes(), 128, &out); err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(&out)
	if err != nil || cfg.Width != 128 || cfg.Height != 64 {
		t.Fatal(cfg, err)
	}
}

func TestThumbnailDensity(t *testing.T) {
	for _, tc := range []struct{ width, normal, hi int }{
		{900, 900, 900}, {2200, 1100, 2200}, {3000, 1200, 2400},
	} {
		var in bytes.Buffer
		if err := png.Encode(&in, image.NewRGBA(image.Rect(0, 0, tc.width, 200))); err != nil {
			t.Fatal(err)
		}
		for limit, want := range map[int]int{registry.MaxScreenshot: tc.normal, 2 * registry.MaxScreenshot: tc.hi} {
			var out bytes.Buffer
			if err := thumbnail(in.Bytes(), limit, &out); err != nil {
				t.Fatal(err)
			}
			cfg, err := png.DecodeConfig(&out)
			if err != nil || cfg.Width != want || cfg.Height != 200*want/tc.width {
				t.Fatalf("width %d, limit %d: %+v %v", tc.width, limit, cfg, err)
			}
		}
	}
}

package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/registry"
)

func TestDirectory(t *testing.T) {
	root := t.TempDir()
	for path, value := range map[string]string{"index.html": `<nav aria-label="Project and appearance"></nav>`, "robots.txt": "User-agent: *\n"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	e := registry.Entry{ID: "duck.pond", Name: "Pond", Author: "Duck", Repository: "https://git.test/pond.git", Commit: strings.Repeat("a", 40), Version: "1.0.0", API: 1, Readme: "<script>alert(1)</script>", Categories: []string{"Git"}, Screenshots: []string{strings.Repeat("b", 64)}}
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
	for _, want := range []string{"&lt;script&gt;", "quack://extensions/install?", e.Commit, e.Repository, "/images/" + e.Screenshots[0] + ".png", "https://quackeditor.com/extensions/duck.pond/"} {
		if !strings.Contains(detail, want) {
			t.Error("missing", want)
		}
	}
	if strings.Count(read("index.html"), "href=\"/extensions/\"") != 1 || strings.Count(read("robots.txt"), "extensions/sitemap.xml") != 1 || !strings.Contains(read("extensions/index.html"), "<option>Git</option>") {
		t.Fatal("missing or duplicate navigation")
	}
	idx.Extensions = nil
	if err := generateSite(&idx, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "extensions", e.ID)); !os.IsNotExist(err) || strings.Contains(read("extensions/sitemap.xml"), e.ID) {
		t.Fatal("delisted page survived")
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

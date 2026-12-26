package main

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/QuackEditor/Quack/internal/readme"
	"github.com/QuackEditor/Quack/internal/registry"
)

//go:embed site/*
var site embed.FS

type page struct {
	Title, Description, Path string
	Categories               []string
	Entries                  []registry.Entry
	Detail                   *registry.Entry
}

func generateSite(idx *registry.Index, root string) error {
	// Keep the HTML and assets in sync when a browser has the previous release cached.
	assets := make(map[string]string)
	for _, name := range []string{"directory.css", "directory.js"} {
		b, err := site.ReadFile("site/" + name)
		if err != nil {
			return err
		}
		assets[name] = fmt.Sprintf("/extensions/%s?v=%.8x", name, sha256.Sum256(b))
	}
	tmpl, err := template.New("directory.html").Funcs(template.FuncMap{
		"readmeLines": readme.Render,
		"inc":         func(i int) int { return i + 1 },
		"asset":       func(name string) string { return assets[name] },
		"install":     func(e registry.Entry) template.URL { return template.URL(e.InstallURL()) },
		"image": func(hash string) string {
			return "/extensions/images/" + hash + ".png"
		},
	}).ParseFS(site, "site/directory.html")
	if err != nil {
		return err
	}
	categories := map[string]bool{}
	listing := page{Title: "Quack Extensions", Description: "Browse extensions for the Quack code editor. Search by name, author or category, then install from Git.", Entries: idx.Extensions}
	pages := []page{}
	for i, e := range idx.Extensions {
		for _, c := range e.Categories {
			categories[c] = true
		}
		pages = append(pages, page{Title: e.Name + " · Quack Extensions", Description: e.Description, Path: e.ID + "/", Detail: &idx.Extensions[i]})
	}
	listing.Categories = slices.Sorted(maps.Keys(categories))
	pages = append(pages, listing)
	home, err := os.ReadFile(filepath.Join(root, "index.html"))
	if err != nil {
		return err
	}
	if err := updateNavigation(root, home, tmpl); err != nil {
		return err
	}
	// Only this generated subtree is replaced, including any removed listings.
	dir := filepath.Join(root, "extensions")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	var sitemap strings.Builder
	sitemap.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
`)
	for _, p := range pages {
		path := filepath.Join(dir, p.Path)
		if err := os.MkdirAll(path, 0755); err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, p); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(path, "index.html"), buf.Bytes(), 0644); err != nil {
			return err
		}
		fmt.Fprintf(&sitemap, "  <url><loc>https://quackeditor.com/extensions/%s</loc></url>\n", p.Path)
	}
	for name := range assets {
		b, err := site.ReadFile("site/" + name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0644); err != nil {
			return err
		}
	}
	sitemap.WriteString("</urlset>\n")
	if err := os.WriteFile(filepath.Join(dir, "sitemap.xml"), []byte(sitemap.String()), 0644); err != nil {
		return err
	}
	robots := filepath.Join(root, "robots.txt")
	b, err := os.ReadFile(robots)
	if err != nil {
		return err
	}
	const line = "Sitemap: https://quackeditor.com/extensions/sitemap.xml"
	if !bytes.Contains(b, []byte(line)) {
		return os.WriteFile(robots, []byte(strings.TrimRight(string(b), "\n")+"\n"+line+"\n"), 0644)
	}
	return nil
}

// Replace the generated link on existing sites as well as fresh checkouts.
// Keep the surrounding hand-written homepage markup intact.
func updateNavigation(root string, home []byte, tmpl *template.Template) error {
	const nav = `<nav aria-label="Project and appearance">`
	before, rest, ok := strings.Cut(string(home), nav)
	menu, after, end := strings.Cut(rest, "</nav>")
	if !ok || !end {
		return fmt.Errorf("homepage navigation not found")
	}
	link := regexp.MustCompile(`(?s)\s*<a href="/extensions/"[^>]*>.*?</a>`)
	menu = link.ReplaceAllString(menu, "")
	const github = `<a href="https://github.com/QuackEditor/Quack"`
	start := strings.Index(menu, github)
	if start < 0 {
		return fmt.Errorf("homepage GitHub link not found")
	}
	source, next, ok := strings.Cut(menu[start:], "</a>")
	if !ok {
		return fmt.Errorf("incomplete GitHub link")
	}
	var extension strings.Builder
	if err := tmpl.ExecuteTemplate(&extension, "navigation", nil); err != nil {
		return err
	}
	updated := before + nav + menu[:start] + source + "</a>" + extension.String() + next + "</nav>" + after
	if updated == string(home) {
		return nil
	}
	return os.WriteFile(filepath.Join(root, "index.html"), []byte(updated), 0644)
}

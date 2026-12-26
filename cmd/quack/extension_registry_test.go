package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/readme"
	"github.com/QuackEditor/Quack/internal/registry"
)

func pondListing() registry.Entry {
	return registry.Entry{ID: "test.pond", Name: "Pond", Version: "1.0.0", API: 1, Author: "Duck", Description: "Swim here", Categories: []string{"Water"}, Repository: "https://example.org/pond.git", Commit: strings.Repeat("c", 40)}
}

func TestRegistryCache(t *testing.T) {
	isolatedAvatarCache(t)
	a := extensionApp(t)
	c := &a.extensions.catalog
	defer c.stop()
	e := pondListing()
	thumb := avatarFixture(t)
	e.Icon = fmt.Sprintf("%x", sha256.Sum256(thumb))
	var malformed atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/registry.json":
			if malformed.Load() {
				fmt.Fprint(w, "{")
				return
			}
			json.NewEncoder(w).Encode(registry.Index{Format: 1, Extensions: []registry.Entry{e}})
		case "/images/" + e.Icon + ".png":
			w.Write(thumb)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	old := registryHTTP
	registryHTTP = server.Client()
	defer func() { registryHTTP = old }()
	source := server.URL + "/registry.json"
	fetch := func() {
		c.stop()
		c.results = make(chan registryResult, 2)
		c.refreshing = true
		go readRegistry(context.Background(), source, c.results)
		waitExtensions(t, a, "registry", func() bool { return !c.refreshing })
		if len(c.entries) != 1 || c.entries[0].ID != e.ID {
			t.Fatalf("missing cached entries %+v", c)
		}
		if im := readRegistryImage(context.Background(), source, e.Icon); im == nil {
			t.Fatal("missing thumbnail")
		}
	}
	fetch()
	if c.unavailable {
		t.Fatal("unexpected registry failure")
	}
	malformed.Store(true)
	fetch()
	if !c.unavailable {
		t.Fatal("did not report malformed feed")
	}
	server.Close()
	fetch()
	a.manageExtensions()
	a.typed("duck WATER")
	if len(a.matchingListings()) != 1 {
		t.Fatal("offline search failed", a.settings.keys.filter.text)
	}
	a.typed(" nonsense")
	if len(a.matchingListings()) != 0 {
		t.Fatal("ignored search text")
	}
}

func TestRegistryOfficialCacheMigration(t *testing.T) {
	isolatedAvatarCache(t)
	const previous = "https://quackeditor.github.io/extensions/registry.json"
	const current = "https://quackeditor.com/extensions/registry.json"
	if got := registry.Official; got != current {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // offline, no network refresh
	for i, url := range []string{previous, current} {
		e := pondListing()
		e.Version = fmt.Sprintf("1.0.%d", i)
		b, err := json.Marshal(registry.Index{Format: 1, Extensions: []registry.Entry{e}})
		must(t, err)
		cacheData(context.Background(), url, b)
		results := make(chan registryResult, 2)
		readRegistry(ctx, current, results)
		select {
		case got := <-results:
			if !got.cached || got.url != current || got.index.Extensions[0].Version != e.Version {
				t.Fatal("wrong cached listing", got)
			}
		default:
			t.Fatal("missing offline listing")
		}
	}
}

func TestRegistryUnifiedSearch(t *testing.T) {
	a := extensionApp(t)
	a.manageExtensions()
	v := a.extensions.installed[0]
	local := *v
	manifest := *v.Manifest
	local.Manifest = &manifest
	local.ID, local.Name = "local.hen", "Hen"
	e := pondListing()
	v.ID, v.Version, v.source.URL = e.ID, "0.9.9", e.Repository
	a.extensions.installed = []*installedExtension{&local, v}
	other := e
	other.ID, other.Name, other.Repository = "other.ext", "Duckling", "https://example.org/duckling.git"
	c := &a.extensions.catalog
	c.setIndex(&registry.Index{Extensions: []registry.Entry{e, other}})
	check := func(want ...extensionMatch) {
		t.Helper()
		if got := a.matchingListings(); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	update, installed, available := extensionMatch{availableUpdate, 1}, extensionMatch{alreadyInstalled, 0}, extensionMatch{notInstalled, 0}
	check(update, installed, available)
	a.settings.keys.filter.set("pond WATER")
	check(update)
	a.settings.keys.filter.set("local.hen")
	check(installed)
	a.settings.keys.filter.set("")
	v.source.URL = "https://another.example.org/pond.git"
	check(installed, extensionMatch{alreadyInstalled, 1}, available)
	v.source.URL = e.Repository
	c.setIndex(&registry.Index{Delisted: []string{e.ID}})
	check(installed, extensionMatch{alreadyInstalled, 1})
	if !c.delisted[e.ID] {
		t.Fatal("missing delisting")
	}
}

func TestRegistryPinnedInstall(t *testing.T) {
	a := extensionApp(t)
	address, commit := packageRepo(t)
	e := pondListing()
	e.Repository = address
	e.Commit = commit(map[string]string{"main.ts": "old", "quack.json": packageManifest})
	second := commit(map[string]string{"main.ts": "new", "quack.json": strings.Replace(packageManifest, "1.0.0", "1.1.0", 1)})
	commit(map[string]string{"main.ts": "broken"})
	install := func(label, contents string) {
		t.Helper()
		a.installListing(listing{Entry: e})
		waitPackage(t, a)
		if a.picker == nil || a.extensions.pending == nil || a.extensions.pending.Commit != e.Commit {
			t.Fatalf("no pinned approval %v", a.notice)
		}
		pickMenu(t, a, label+" Pond")
		waitExtensions(t, a, "install", func() bool { return a.extensions.scanning == nil })
		v := a.extensions.byID(e.ID)
		if v == nil || v.source.Commit != e.Commit || v.Version != e.Version {
			t.Fatalf("wrong version %+v", v)
		}
		b, err := os.ReadFile(filepath.Join(v.dir, "main.ts"))
		if err != nil || string(b) != contents {
			t.Fatal(err, string(b))
		}
	}
	install("Install", "old")
	e.Version, e.Commit = "1.1.0", second
	install("Update", "new")
	for _, bad := range []registry.Entry{{Repository: address, ID: "other.pond", Commit: second}, {Repository: address, Version: "1.2.0", Commit: second}, {Repository: address, Commit: strings.Repeat("0", 40)}, {Repository: "file:///does-not-exist", Commit: second}} {
		if p, err := fetchVersion(context.Background(), bad); err == nil || p != nil {
			t.Fatal("accepted mismatched or unavailable package", bad)
		}
	}
	a.askUninstall(a.extensions.byID(e.ID))
	pickMenu(t, a, "Uninstall Pond")
	waitExtensions(t, a, "remove", func() bool { return a.extensions.scanning == nil })
	if a.extensions.byID(e.ID) != nil {
		t.Fatal("pinned version survived uninstall")
	}
}

func TestRegistryExternalLink(t *testing.T) {
	a := extensionApp(t)
	e := pondListing()
	raw := e.InstallURL()
	must(t, rememberProject(a.root))
	got := recordActivations(t, a.session)
	if !forwardInstall(context.Background(), raw) || <-got != raw {
		t.Fatal("not forwarded")
	}
	if forwardInstall(context.Background(), raw+"&approve=yes") {
		t.Fatal("forwarded invalid link")
	}
	a.receiveInstall(raw)
	a.pollExtensions(time.Now())
	if a.picker == nil || a.extensions.stopFetch != nil || !strings.Contains(strings.Join(menuNames(a), " "), e.Repository) {
		t.Fatal("missing source confirmation")
	}
	press(a, "Return", 0)
	if a.picker != nil || a.extensions.stopFetch != nil || a.extensions.pending != nil {
		t.Fatal("Enter should cancel")
	}
	if path, err := desktopPath("file:///tmp/my%20file"); err != nil || path != "/tmp/my file" {
		t.Fatal(path, err)
	}
}

func TestRegistryToolbar(t *testing.T) {
	for _, width := range []int{540, 1100} {
		a := settingsApp(width)
		a.showSettings(extensionsSettings)
		a.settingsView()
		if a.shortcutField() == nil {
			t.Fatal("search not focused")
		}
		var got []setting
		for _, c := range a.settings.controls {
			if c.id < firstExtension {
				continue
			}
			if hit := a.settingsHit(c.x+c.w/2, c.y+c.h/2); hit != c.id || c.x < 0 || c.x+c.w > width {
				t.Fatalf("toolbar control %+v hit %v on width %d", c, hit, width)
			}
			got = append(got, c.id)
		}
		if !slices.Equal(got, []setting{extensionFilter, reloadSetting, loadFolderSetting, installSetting}) {
			t.Fatal(got)
		}
	}
}

func TestWebLinkMenu(t *testing.T) {
	a := settingsApp(1000)
	a.showSettings(extensionsSettings)
	e := pondListing()
	e.Issues = e.WebURL() + "/issues"
	e.ReadmeMarkdown = "## Usage\n\nRead the [manual](https://example.org/doc)"
	a.extensions.catalog.byID = map[string]listing{e.ID: {Entry: e, source: registry.Official}}
	a.showListing(e.ID)
	a.settings.discovery.lines = readme.Render(e)
	a.settingsView()
	seen := 0
	for _, c := range a.settings.controls {
		if c.id != repoDetail && c.id != issuesDetail && c.id != firstReadmeLink {
			continue
		}
		a.settingsMouse(event{kind: evDown, button: 3, x: c.x + 1, y: c.y + 5})
		if m := a.treeMenu; m == nil || len(m.actions) != 2 || m.actions[0].label != "Open in browser" || m.actions[1].label != "Copy URL" || a.settings.pressed != 0 {
			t.Fatal("missing link menu", m)
		}
		a.treeMenu = nil
		seen++
	}
	if seen != 3 || a.extensionLinkURL(firstReadmeLink) != "https://example.org/doc" || a.extensionLinkURL(repoDetail) != e.WebURL() || a.extensionLinkURL(issuesDetail) != e.Issues {
		t.Fatal("wrong links")
	}
	for _, link := range []string{"", "file:///tmp/test", "javascript:alert(1)", "https://user:pass@example.org", "https://example.org/\x00"} {
		a.webLinkMenu(event{}, link)
		if a.treeMenu != nil {
			t.Fatal("accepted unsafe link", link)
		}
	}
}

func TestRegistryReadmeHelper(t *testing.T) {
	bin := os.Getenv("QUACK_EXT")
	if bin == "" {
		t.Skip("set QUACK_EXT to the path of quack-ext")
	}
	real := extensionHost
	defer func() { extensionHost = real }()
	extensionHost = func(ctx context.Context) (*exec.Cmd, error) { return exec.CommandContext(ctx, bin, "serve"), nil }
	e := pondListing()
	e.Readme = "Legacy text"
	e.ReadmeMarkdown = "# Pond\n\n## Install\n\nRead the [guide](docs/setup.md)."
	lines := <-loadReadme(t.Context(), e)
	if len(lines) != 5 || lines[0].Kind != "heading" || lines[2].Kind != "subheading" ||
		len(lines[4].Parts) < 2 || lines[4].Parts[1].URL != e.WebURL()+"/blob/"+e.Commit+"/docs/setup.md" {
		t.Fatal(lines)
	}
}

func TestRegistryReadmeHeadingFonts(t *testing.T) {
	a := settingsApp(1000)
	e := pondListing()
	e.Readme = "Pond\n\nInstall\n\nOpen Settings."
	plain := a.layoutReadme(readme.Render(e), extensionWrap{width: 810})
	for _, block := range plain.blocks {
		if block.pieces[0].font != &a.ui {
			t.Fatal("styled a plain paragraph as a heading")
		}
	}
	for _, level := range []int{2, 3} {
		e.ReadmeMarkdown = "# Pond\n\n" + strings.Repeat("#", level) + " Install\n\nOpen Settings."
		layout := a.layoutReadme(readme.Render(e), extensionWrap{width: 810})
		title, section, body := layout.blocks[0], layout.blocks[1], layout.blocks[2]
		if title.pieces[0].font != &a.heading || section.pieces[0].font != a.sectionFont() ||
			body.pieces[0].font != &a.ui || section.h <= body.h || title.h <= section.h {
			t.Fatalf("level %d lost the README heading hierarchy", level)
		}
	}
}

func TestRegistryDetailActions(t *testing.T) {
	a := settingsApp(1000)
	a.showSettings(extensionsSettings)
	e := pondListing()
	e.Readme = strings.Repeat("x", 60000) + "\n\nTail"
	c := &a.extensions.catalog
	c.setIndex(&registry.Index{Extensions: []registry.Entry{e}})
	a.showListing(e.ID)
	a.settingsView()
	var text strings.Builder
	for _, block := range a.settings.discovery.readme.blocks {
		for _, piece := range block.pieces {
			text.WriteString(piece.text)
		}
	}
	if got := text.String(); got != strings.ReplaceAll(e.Readme, "\n", "") {
		t.Fatal("lost content while wrapping the README")
	}
	var install, back box
	for _, control := range a.settings.controls {
		switch control.id {
		case installDetail:
			install = control.box
		case backListing:
			back = control.box
		}
	}
	if install.w == 0 || back.w != install.w || back.x != install.x || back.y <= install.y+install.h {
		t.Fatalf("expected Back below Install, got %+v and %+v", back, install)
	}
	for _, kind := range []int{evDown, evUp} {
		a.settingsMouse(event{kind: kind, x: back.x + back.w/2, y: back.y + back.h/2, button: 1})
	}
	if !a.settings.browsing() {
		t.Fatal("Back did not return to discovery")
	}
}

func TestRegistryScreenshotDPI(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1100, 810))
	for y := 0; y < 810; y++ {
		for x := 0; x < 1100; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: byte(x / 5), A: 255})
		}
	}
	for _, dpi := range []scale{1, 2, 4} {
		tiles := extensionTiles(src, dpi.px(220))
		x := 0
		for _, tile := range tiles {
			if tile.Rect.Min.X != x || tile.Rect.Dy() != dpi.px(162) || tile.Stride > 1024 || tile.Stride != 4*tile.Rect.Dx() {
				t.Fatalf("scale %v: invalid strip %v, stride %d", dpi, tile.Rect, tile.Stride)
			}
			for ; x < tile.Rect.Max.X; x++ {
				got := int(tile.NRGBAAt(x, 0).R)
				if want := int(float64(x) / float64(dpi)); got < want-1 || got > want+1 {
					t.Fatalf("scale %v: column %d has red %d, want %d", dpi, x, got, want)
				}
			}
		}
		if x != dpi.px(220) {
			t.Fatalf("scale %v: screenshot width %d", dpi, x)
		}
	}
}

func TestRegistryFullWidthScreenshot(t *testing.T) {
	a := settingsApp(1100)
	a.scale = 2
	src := image.NewNRGBA(image.Rect(0, 0, 1620, 1192))
	tiles := extensionTiles(src, 1620)
	area := 0
	for _, tile := range tiles {
		if tile.Stride > 1024 || tile.Rect.Dy() > 1024 {
			t.Fatal("atlas overflow", tile.Rect)
		}
		area += tile.Rect.Dx() * tile.Rect.Dy()
	}
	if area != 1620*1192 {
		t.Fatal("lost tiles", area)
	}
	a.extensions.catalog.images = map[registryImageKey][]*image.NRGBA{{"large", 1620}: tiles}
	e := listing{Entry: registry.Entry{Screenshots2x: map[string]string{"small": "large"}}}
	if got := a.listingScreenshot(e, "small", settingsColumn{w: 810}, false); got != 596 {
		t.Fatal("wrong logical height", got)
	}
}

func TestRegistryLocalIcon(t *testing.T) {
	dir := t.TempDir()
	must(t, os.Mkdir(filepath.Join(dir, "assets"), 0700))
	icon := avatarFixture(t)
	must(t, os.WriteFile(filepath.Join(dir, "assets", "icon.png"), icon, 0600))
	if img := readExtensionIcon(dir, "assets/icon.png"); img == nil || img.Bounds().Dx() != 10 {
		t.Fatal("local extension icon missing")
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	must(t, os.WriteFile(outside, icon, 0600))
	if os.Symlink(outside, filepath.Join(dir, "link.png")) == nil && readExtensionIcon(dir, "link.png") != nil {
		t.Fatal("followed a symlink outside of the extension")
	}
	must(t, os.WriteFile(filepath.Join(dir, "bad.png"), []byte("not an image"), 0600))
	for _, path := range []string{"assets", "bad.png", "missing.png", outside} {
		if readExtensionIcon(dir, path) != nil {
			t.Fatal("accepted", path)
		}
	}
}

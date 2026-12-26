package main

import (
	"bytes"
	"github.com/QuackEditor/Quack/assets/icons/quack"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogoDragAndSearch(t *testing.T) {
	a := scrollApp()
	a.focus = "code"
	a.mouse(event{kind: evDown, x: logoWidth - 1, y: bar / 2, button: 1})
	a.mouse(event{kind: evUp, x: logoWidth, y: bar / 2, button: 1})
	if a.focus != "code" || a.drag != "" || a.closeProject {
		t.Fatal("release over search should cancel the logo click")
	}
	a.settings = &settingsPage{}
	if a.settingsHit(logoWidth-1, bar/2) != 0 || a.settingsHit(logoWidth, bar/2) != backToEditor {
		t.Fatal("logo overlaps Back to editor")
	}
	a.settings = nil
	a.files.glyphs = map[rune]glyph{'x': {advance: 8}}
	for _, w := range []int{150, fullSearchWidth - 1, fullSearchWidth, 260} {
		a.Width = w
		a.search.set("xxxx")
		b := a.searchBox()
		if b.x < logoWidth || b.w < 40 || b.x+b.w > w-32 {
			t.Fatalf("bad search bounds at width %d: %+v", w, b)
		}
		a.mouse(event{kind: evDown, x: b.x + 1 + 16, y: bar / 2, button: 1})
		if a.focus != "search" || a.drag != "input" || a.search.at != 2 {
			t.Fatalf("search caret misplaced at width %d", w)
		}
		a.mouse(event{kind: evUp, button: 1})
	}
}

func TestDesktopIcons(t *testing.T) {
	requireXDG(t)
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	launcher := filepath.Join(dir, "applications", "quack.desktop")
	icon := filepath.Join(dir, "icons", "hicolor", "scalable", "apps", "quack.svg")
	fallback := filepath.Join(dir, "icons", "hicolor", "48x48", "apps", "quack.png")
	must(t, os.MkdirAll(filepath.Dir(fallback), 0755))
	must(t, os.WriteFile(fallback, []byte("other"), 0644))
	if installLauncher() == nil {
		t.Fatal("replaced another application's icon")
	}
	must(t, os.Remove(fallback))
	must(t, installLauncher())
	must(t, installLauncher())
	entry, err := os.ReadFile(launcher)
	must(t, err)
	exe, err := os.Executable()
	must(t, err)
	if !strings.Contains(desktopEntry, "\nExec=quack %u\n") || strings.Contains(desktopEntry, launcherMarker) {
		t.Fatal("packaged launcher must use quack on PATH")
	}
	for _, s := range []string{
		"Name=Quack", "Exec=" + desktopExec(exe) + " %u", "Icon=quack",
		"StartupWMClass=quack", "MimeType=text/plain;x-scheme-handler/quack;", launcherMarker,
	} {
		if !strings.Contains(string(entry), "\n"+s+"\n") {
			t.Fatal("missing", s)
		}
	}
	data, err := os.ReadFile(fallback)
	must(t, err)
	img, err := png.Decode(bytes.NewReader(data))
	must(t, err)
	if img.Bounds().Dx() != 48 || img.Bounds().Dy() != 48 || string(data) != iconPNG {
		t.Fatal("incorrect hicolor PNG fallback")
	}
	svg, err := os.ReadFile(icon)
	must(t, err)
	if string(svg) != iconSVG || !strings.Contains(iconSVG, "#FFF78F") || !strings.Contains(iconSVG, "#F74D20") {
		t.Fatal("launcher did not use the supplied duck")
	}
	must(t, os.WriteFile(launcher, []byte("[Desktop Entry]\nIcon=other\n"), 0644))
	if installLauncher() == nil {
		t.Fatal("replaced another launcher")
	}
}

func TestWelcomeImage(t *testing.T) {
	cfg, err := png.DecodeConfig(bytes.NewReader(icons.Welcome))
	must(t, err)
	if cfg.Width != 512 || cfg.Height != 512 {
		t.Fatal("welcome asset should cover the largest atlas tile pair", cfg)
	}
	p := &painter{scale: 1.7}
	for _, kind := range []logoKind{iconStartDuck, iconWelcomeDuck} {
		size := p.px(logoSize[kind])
		img := p.welcomeImage(size)
		if len(img.Pix) != 4*size*size {
			t.Fatal("retained more than the displayed image")
		}
		shadow := iconStartShadow
		if kind == iconWelcomeDuck {
			shadow = iconWelcomeShadow
		}
		mask := p.iconMask(shadow)
		if mask.Rect != img.Rect || p.welcomeImage(size) != img {
			t.Fatal("shadow should reuse the scaled logo")
		}
	}
	if p.welcomeImage(600).Rect.Dx() != 511 {
		t.Fatal("logo exceeds the atlas limit")
	}
}

func TestWindowIcon(t *testing.T) {
	for _, source := range [][]byte{icons.Window, icons.Welcome} {
		src := decodeIcon(source)
		for _, size := range []int{64, 128, 256} {
			img := scaleIcon(src, size)
			for _, p := range [][2]int{{0, 0}, {27, 21}, {40, 41}, {62, 62}} {
				if img.NRGBAAt(p[0]*size/64, p[1]*size/64).A != 0 {
					t.Fatal("expected transparency", size, p)
				}
			}
			body, bill := img.NRGBAAt(40*size/64, 25*size/64), img.NRGBAAt(10*size/64, 30*size/64)
			if body.A != 255 || bill.A != 255 || body.R < 220 || body.G < 180 || bill.G >= body.G {
				t.Fatal("incorrect duck colors", body, bill)
			}
		}
	}
}

func TestDesktopExec(t *testing.T) {
	for path, want := range map[string]string{
		"/home/user/.local/bin/quack": "/home/user/.local/bin/quack",
		"/media/My Drive/quack":       `/usr/bin/env "/media/My Drive/quack"`,
		"/media/A=B Drive/quack":      `"/media/A=B Drive/quack"`,
		"/media/100%/quack":           `/usr/bin/env "/media/100%%/quack"`,
	} {
		if got := desktopExec(path); got != want {
			t.Errorf("desktopExec(%q) = %q, want %q", path, got, want)
		}
	}
}

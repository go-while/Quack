// quack-registry is a build tool, never shipped with the editor. Its inputs
// are data on stdin. It never checks out an extension, loads JS or runs tsc.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/markdown"
	"github.com/QuackEditor/Quack/internal/registry"
	"golang.org/x/image/draw"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("expected manifest, readme, icon, screenshot, validate or site")
	}
	b, err := io.ReadAll(io.LimitReader(os.Stdin, registry.MaxBytes+1))
	if err != nil {
		return err
	}
	switch args[0] {
	case "manifest":
		if len(b) > 64<<10 {
			return errors.New("manifest exceeds 64 KiB")
		}
		m, err := extbridge.ParseManifest(b)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	case "readme":
		if len(b) > 64<<10 {
			return errors.New("README exceeds 64 KiB")
		}
		text := strings.Map(func(r rune) rune {
			if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029') {
				return ' '
			}
			return r
		}, markdown.Page(string(b)).Hover)
		_, err = io.WriteString(os.Stdout, text)
		return err
	case "icon", "screenshot":
		size := 128
		if args[0] == "screenshot" {
			size = 1200
		}
		return thumbnail(b, size, os.Stdout)
	case "validate", "site":
		idx, err := registry.Parse(b)
		if err != nil {
			return err
		}
		if args[0] == "validate" {
			return nil
		}
		if len(args) != 2 {
			return errors.New("provide a gh-pages checkout")
		}
		return generateSite(idx, args[1])
	}
	return errors.New("unknown command")
}

// Only re-encoded raster data can be served from the Pages origin.
func thumbnail(data []byte, limit int, w io.Writer) error {
	c, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || kind != "png" && kind != "jpeg" || c.Width < 1 || c.Height < 1 || c.Width > 8192 || c.Height > 8192 || c.Width*c.Height > 16<<20 {
		return errors.New("invalid or oversized PNG/JPEG")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if n := max(c.Width, c.Height); n > limit {
		dst := image.NewNRGBA(image.Rect(0, 0, max(1, c.Width*limit/n), max(1, c.Height*limit/n)))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
	}
	return png.Encode(w, src)
}

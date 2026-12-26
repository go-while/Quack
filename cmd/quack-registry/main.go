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
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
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
		return errors.New("expected manifest, readme, readme-json, icon, screenshot, screenshot2x, validate or site")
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
	case "readme", "readme-json":
		if len(b) > 64<<10 {
			return errors.New("README exceeds 64 KiB")
		}
		var base *url.URL
		if args[0] == "readme-json" && len(args) > 1 {
			if !registry.WebLink(args[1]) || !strings.HasSuffix(args[1], "/") {
				return errors.New("invalid README base")
			}
			base, err = url.Parse(args[1])
			if err != nil {
				return err
			}
		}
		doc := readme(b, base)
		if args[0] == "readme-json" {
			return json.NewEncoder(os.Stdout).Encode(doc)
		}
		_, err = io.WriteString(os.Stdout, doc.Text)
		return err
	case "icon":
		return thumbnail(b, 128, os.Stdout)
	case "screenshot":
		return thumbnail(b, registry.MaxScreenshot, os.Stdout)
	case "screenshot2x":
		return thumbnail(b, 2*registry.MaxScreenshot, os.Stdout)
	case "validate", "site":
		idx, err := registry.Parse(b)
		if err != nil {
			return err
		}
		if args[0] == "validate" {
			return nil
		}
		if len(args) != 2 && len(args) != 3 {
			return errors.New("provide a gh-pages checkout and optional image source URL")
		}
		if err := generateSite(idx, args[1]); err != nil {
			return err
		}
		dir := filepath.Join(args[1], "extensions")
		if len(args) == 3 {
			if err := mirrorImages(idx, args[2], filepath.Join(dir, "images")); err != nil {
				return err
			}
		}
		return os.WriteFile(filepath.Join(dir, "registry.json"), b, 0644)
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
		// Keep the fallback at the same logical size as its 2x source.
		if limit == registry.MaxScreenshot {
			limit = min(limit, (n+1)/2)
		}
		dst := image.NewNRGBA(image.Rect(0, 0, max(1, c.Width*limit/n), max(1, c.Height*limit/n)))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
	}
	return png.Encode(w, src)
}

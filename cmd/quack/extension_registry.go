package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/registry"
	"golang.org/x/image/draw"
)

type listing struct {
	registry.Entry
	source, search string
}

func (e listing) provenance() string {
	if e.source == registry.Official {
		return "Official registry"
	}
	return "Unlisted"
}

func (e listing) sameRepo(v *installedExtension) bool {
	return v != nil && e.Repository != "" && strings.TrimSuffix(v.source.URL, ".git") == e.WebURL()
}

func (e listing) update(v *installedExtension) bool {
	return e.API == extbridge.API && e.sameRepo(v) && v.source.Commit != e.Commit && registry.Newer(e.Version, v.Version)
}

type registryResult struct {
	url     string
	index   *registry.Index
	problem string
	cached  bool
}

type catalog struct {
	unavailable bool
	entries     []listing
	byID        map[string]listing
	delisted    map[string]bool
	results     chan registryResult
	refreshing  bool
	ctx         context.Context
	cancel      context.CancelFunc
	images      map[registryImageKey][]*image.NRGBA
	order       []registryImageKey
	imageBytes  int
	loaded      chan registryImage
	pending     int
}

func (c *catalog) stop() {
	if c.cancel != nil {
		c.cancel()
	}
	*c = catalog{}
}

func (c *catalog) setIndex(idx *registry.Index) {
	c.entries = make([]listing, 0, len(idx.Extensions))
	c.byID = make(map[string]listing, len(idx.Extensions))
	c.delisted = make(map[string]bool, len(idx.Delisted))
	for _, id := range idx.Delisted {
		c.delisted[id] = true
	}
	for _, e := range idx.Extensions {
		l := listing{e, registry.Official, strings.ToLower(strings.Join([]string{e.Name, e.ID, e.Author, e.Description, e.Repository, strings.Join(e.Categories, " ")}, " "))}
		c.byID[e.ID] = l
		c.entries = append(c.entries, l)
	}
	slices.SortStableFunc(c.entries, func(a, b listing) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
}

func registryCacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "quack", "registries")
}

var registryDisk sync.RWMutex

func registryFile(key string) string {
	dir := registryCacheDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
}

func cachedData(key string, limit int64) []byte {
	registryDisk.RLock()
	defer registryDisk.RUnlock()
	f, err := os.Open(registryFile(key))
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, limit+1))
	return b
}

func cacheData(ctx context.Context, key string, b []byte) {
	registryDisk.RLock()
	defer registryDisk.RUnlock()
	path := registryFile(key)
	if ctx.Err() != nil || path == "" || os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return
	}
	_ = atomicWrite(path, 0600, func(w io.Writer) error { _, err := w.Write(b); return err }, nil)
}

var registryHTTP = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func downloadRegistryData(ctx context.Context, address string, limit int64) ([]byte, error) {
	if !registry.ValidURL(address) {
		return nil, errors.New("invalid registry address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := registryHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if len(b) > int(limit) {
		return nil, errors.New("registry data too large")
	}
	return b, err
}

func readRegistry(ctx context.Context, address string, results chan<- registryResult) {
	cached := cachedData(address, registry.MaxBytes)
	if address == registry.Official && cached == nil {
		// Keep offline discovery working across the move to quackeditor.com.
		// Refresh only from the new URL. Image caches already use content hashes.
		cached = cachedData("https://quackeditor.github.io/extensions/registry.json", registry.MaxBytes)
	}
	if idx, err := registry.Parse(cached); err == nil {
		results <- registryResult{url: address, index: idx, cached: true}
		postWake()
	}
	data, err := downloadRegistryData(ctx, address, registry.MaxBytes)
	r := registryResult{url: address}
	if err == nil {
		r.index, err = registry.Parse(data)
	}
	if err != nil {
		r.problem = "Unavailable"
		if errors.Is(err, context.Canceled) {
			return
		}
	} else {
		cacheData(ctx, address, data)
	}
	results <- r
	postWake()
}

func (a *app) refreshRegistry() {
	x := &a.extensions
	c := &x.catalog
	c.stop()
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.results = make(chan registryResult, 2) // cached and fresh
	c.refreshing = true
	c.images = make(map[registryImageKey][]*image.NRGBA)
	c.loaded = make(chan registryImage, 3)
	go readRegistry(c.ctx, registry.Official, c.results)
	a.paint = true
}

func (a *app) pollRegistry() {
	x := &a.extensions
	c := &x.catalog
	s := a.settings
	if c.ctx == nil && c.results == nil && (s == nil || s.group != extensionsSettings) {
		return
	}
	if s != nil && s.group == extensionsSettings && a.win != nil && x.scanned && x.scanning == nil && a.clearingCaches == nil &&
		c.ctx == nil {
		a.refreshRegistry()
	}
	// Keep the entry under a pressed button stable until release.
	if s != nil && s.pressed >= firstExtension {
		return
	}
	if s != nil && s.discovery.loading != nil {
		d := &s.discovery
		select {
		case d.lines = <-d.loading:
			d.loading, d.readme = nil, nil
			a.paint = true
		default:
		}
	}
	changed := false
	for {
		select {
		case r := <-c.results:
			if !r.cached {
				c.refreshing = false
			}
			if r.index != nil {
				c.setIndex(r.index)
				changed = true
			}
			if r.problem != "" {
				c.unavailable = true
			}
			a.paint = true
		case im := <-c.loaded:
			c.pending--
			// A high-DPI screenshot can take up most of the budget. Evict
			// older images first, without dropping other in-flight requests.
			for len(c.order) > 0 && (len(c.order) >= 128 || c.imageBytes > 32<<20) {
				key := c.order[0]
				c.order = c.order[1:]
				for _, tile := range c.images[key] {
					c.imageBytes -= len(tile.Pix)
					delete(a.avatarTiles, avatarTile{tile, key.size})
				}
				delete(c.images, key)
			}
			c.order = append(c.order, im.key)
			c.images[im.key] = im.tiles
			for _, tile := range im.tiles {
				c.imageBytes += len(tile.Pix)
			}
			a.paint = true
		default:
			if changed && s != nil && s.group == extensionsSettings {
				s.controls = nil
				d := &s.discovery
				d.lines, d.loading, d.readme = nil, nil, nil
				if s.focus >= firstListing {
					s.focus = 0
				}
			}
			return
		}
	}
}

type registryImageKey struct {
	source string
	size   int // physical pixels
}

type registryImage struct {
	key   registryImageKey
	tiles []*image.NRGBA
}

func readRegistryImage(ctx context.Context, source, hash string) image.Image {
	return readRegistryPNG(ctx, source, hash, registry.MaxScreenshot)
}

func readRegistryPNG(ctx context.Context, source, hash string, maxEdge int) image.Image {
	// Content addresses are validated when the index is read. No third-party
	// tracking URLs, SVG, remote HTML or redirects are followed.
	valid := func(b []byte) bool { return len(b) <= registry.MaxImage && fmt.Sprintf("%x", sha256.Sum256(b)) == hash }
	key := "image:" + hash
	b := cachedData(key, registry.MaxImage)
	if !valid(b) {
		base := source[:strings.LastIndexByte(source, '/')+1]
		var err error
		b, err = downloadRegistryData(ctx, base+"images/"+hash+".png", registry.MaxImage)
		if err != nil || !valid(b) {
			return nil
		}
		cacheData(ctx, key, b)
	}
	return decodeExtensionImage(b, false, maxEdge)
}

// Folder installs and direct Git installs can have icons without a registry.
// Resolve them inside the extension, even when a folder contains symlinks.
func readExtensionIcon(dir, name string) image.Image {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	const limit = 4 << 20
	name = filepath.FromSlash(name)
	info, err := root.Stat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	f, err := root.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit {
		return nil
	}
	return decodeExtensionImage(b, true, 8192)
}

func decodeExtensionImage(b []byte, local bool, maxEdge int) image.Image {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "png" && !(local && format == "jpeg") {
		return nil
	}
	if max(cfg.Width, cfg.Height) > maxEdge || cfg.Width*cfg.Height > 16<<20 {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return src
}

// Scale once on the loader thread. The atlas holds 1024 rows of 1024
// bytes. Retain each tile's original coordinates for pixel-aligned drawing.
func extensionTiles(src image.Image, size int) []*image.NRGBA {
	if src == nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, max(1, w*size/max(w, h)), max(1, h*size/max(w, h))))
	if max(w, h) == size {
		draw.Draw(dst, dst.Rect, src, src.Bounds().Min, draw.Src)
	} else {
		draw.CatmullRom.Scale(dst, dst.Rect, src, src.Bounds(), draw.Src, nil)
	}
	const tw, th = 256, 1024
	if dst.Rect.Dx() <= tw && dst.Rect.Dy() <= th {
		return []*image.NRGBA{dst}
	}
	var tiles []*image.NRGBA
	for y := 0; y < dst.Rect.Dy(); y += th {
		for x := 0; x < dst.Rect.Dx(); x += tw {
			tile := image.NewNRGBA(image.Rect(x, y, min(x+tw, dst.Rect.Dx()), min(y+th, dst.Rect.Dy())))
			draw.Draw(tile, tile.Rect, dst, tile.Rect.Min, draw.Src)
			tiles = append(tiles, tile)
		}
	}
	return tiles
}

func (a *app) installedIcon(b box, v *installedExtension) {
	if v.Icon != "" {
		dir, name := v.dir, v.Icon
		a.extensionImage(b, filepath.Join(dir, name)+"\x00"+v.source.Commit, func(context.Context) image.Image {
			return readExtensionIcon(dir, name)
		})
		return
	}
	e := a.extensions.catalog.byID[v.ID]
	if !e.sameRepo(v) {
		e = listing{}
	}
	a.listingImage(b, e.source, e.Icon)
}

func (a *app) listingImage(b box, source, hash string) {
	a.extensionImage(b, hash, func(ctx context.Context) image.Image {
		return readRegistryImage(ctx, source, hash)
	})
}

// Load only visible icons and screenshots at the current display scale.
func (a *app) extensionImage(b box, source string, load func(context.Context) image.Image) {
	a.drawExtensionImage(b, registryImageKey{source, a.px(min(b.w, b.h))}, load)
}

// The column is in logical units. Load and draw at the physical display
// width, using the high-resolution asset when the display needs it.
func (a *app) listingScreenshot(e listing, hash string, c settingsColumn, paint bool) int {
	source := hash
	if hi := e.Screenshots2x[hash]; hi != "" && a.scale > 1 {
		source = hi
	}
	key := registryImageKey{source, min(2*registry.MaxScreenshot, a.px(c.w))}
	height := c.w * 2 / 3
	if tiles := a.extensions.catalog.images[key]; len(tiles) > 0 {
		height = max(1, a.logical(tiles[len(tiles)-1].Rect.Max.Y))
	}
	if paint {
		b := box{c.x, c.y, c.w, height}
		a.drawExtensionImage(b, key, func(ctx context.Context) image.Image {
			if source != hash {
				if img := readRegistryPNG(ctx, e.source, source, 2*registry.MaxScreenshot); img != nil {
					return img
				}
			}
			return readRegistryImage(ctx, e.source, hash)
		})
	}
	return height
}

func (a *app) drawExtensionImage(b box, key registryImageKey, load func(context.Context) image.Image) {
	if b.y+b.h < a.barHeight() || b.y > a.h {
		return
	}
	c := &a.extensions.catalog
	tiles, ok := c.images[key]
	if !ok && key.source != "" && c.ctx != nil && c.pending < 3 {
		c.images[key] = nil
		c.pending++
		ctx, ch := c.ctx, c.loaded
		go func() {
			ch <- registryImage{key, extensionTiles(load(ctx), key.size)}
			postWake()
		}()
	}
	if len(tiles) == 0 {
		a.icon(iconExtension, b.x+b.w/2, b.y+b.h/2, a.blue)
		return
	}
	if a.avatarTiles == nil {
		a.avatarTiles = make(map[avatarTile]box)
	}
	end := tiles[len(tiles)-1].Rect.Max
	left, top := a.drawX(b.x+b.w/2)-end.X/2, a.drawY(b.y+b.h/2)-end.Y/2
	clip := a.pixelClip()
	for _, img := range tiles {
		if top+img.Rect.Max.Y <= clip.y || top+img.Rect.Min.Y >= clip.y+clip.h {
			continue
		}
		tile := avatarTile{img, key.size}
		at := a.avatarTiles[tile]
		if at.w == 0 {
			at = a.cacheRGBA(img)
			a.avatarTiles[tile] = at
		}
		// Submit before the next strip can fill and reset the atlas.
		a.emit(left+img.Rect.Min.X, top+img.Rect.Min.Y, at.w, at.h, at.x, at.y, a.fg)
	}
}

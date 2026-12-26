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

const maxRegistries = 8

type listing struct {
	registry.Entry
	source, search string
}

func (e listing) provenance() string {
	if e.source == registry.Official {
		return "Official registry"
	}
	if e.source != "" {
		return "Community registry · " + e.source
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
	sources   []string
	indexes   map[string]*registry.Index
	problems  map[string]string
	cached    map[string]bool
	entries   []listing
	byID      map[string]listing
	delisted  map[string]bool
	results   chan registryResult
	remaining int
	ctx       context.Context
	cancel    context.CancelFunc
	images    map[string]*image.NRGBA
	loaded    chan registryImage
	pending   int
}

func (c *catalog) stop() {
	if c.cancel != nil {
		c.cancel()
	}
	*c = catalog{}
}

func (c *catalog) merge() {
	c.entries = nil
	c.byID = make(map[string]listing)
	c.delisted = make(map[string]bool)
	// Source order, never request completion order, decides conflicts. A
	// tombstone also reserves its ID against lower priority registries.
	for _, source := range c.sources {
		idx := c.indexes[source]
		if idx == nil {
			continue
		}
		for _, id := range idx.Delisted {
			if _, exists := c.byID[id]; !exists {
				c.delisted[id] = true
			}
		}
		for _, e := range idx.Extensions {
			if _, exists := c.byID[e.ID]; exists || c.delisted[e.ID] {
				continue
			}
			l := listing{e, source, strings.ToLower(strings.Join([]string{e.Name, e.ID, e.Author, e.Description, e.Repository, strings.Join(e.Categories, " ")}, " "))}
			c.byID[e.ID] = l
			c.entries = append(c.entries, l)
		}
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
	if idx, err := registry.Parse(cachedData(address, registry.MaxBytes)); err == nil {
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

func registryURLs(additional []string) []string {
	sources := []string{registry.Official}
	for _, s := range additional {
		if registry.ValidURL(s) && !slices.Contains(sources, s) && len(sources) <= maxRegistries {
			sources = append(sources, s)
		}
	}
	return sources
}

func (a *app) refreshRegistry() {
	x := &a.extensions
	c := &x.catalog
	c.stop()
	c.sources = registryURLs(x.registries)
	c.indexes = make(map[string]*registry.Index)
	c.problems = make(map[string]string)
	c.cached = make(map[string]bool)
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.results = make(chan registryResult, 2*len(c.sources))
	c.remaining = len(c.sources)
	c.images = make(map[string]*image.NRGBA)
	c.loaded = make(chan registryImage, 3)
	for _, address := range c.sources {
		go readRegistry(c.ctx, address, c.results)
	}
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
		(c.ctx == nil || !slices.Equal(c.sources, registryURLs(x.registries))) {
		a.refreshRegistry()
	}
	// Keep the entry under a pressed button stable until release.
	if s != nil && s.pressed >= firstExtension {
		return
	}
	changed := false
	for {
		select {
		case r := <-c.results:
			if !r.cached {
				c.remaining--
			}
			if r.index != nil {
				c.indexes[r.url] = r.index
				c.cached[r.url] = r.cached
				changed = true
			}
			if r.problem != "" {
				c.problems[r.url] = r.problem
			}
			a.paint = true
		case im := <-c.loaded:
			c.pending--
			if len(c.images) > 128 {
				clear(c.images)
				clear(a.avatarTiles)
			}
			c.images[im.key] = im.img
			a.paint = true
		default:
			if changed {
				c.merge()
				if s != nil && s.group == extensionsSettings {
					s.controls = nil
					if s.focus >= firstListing {
						s.focus = 0
					}
				}
			}
			return
		}
	}
}

type registryImage struct {
	key string
	img *image.NRGBA
}

func readRegistryImage(ctx context.Context, source, hash string) *image.NRGBA {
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
	return decodeExtensionImage(b, false)
}

// Folder installs and direct Git installs can have icons without a registry.
// Resolve them inside the extension, even when a folder contains symlinks.
func readExtensionIcon(dir, name string) *image.NRGBA {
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
	return decodeExtensionImage(b, true)
}

func decodeExtensionImage(b []byte, local bool) *image.NRGBA {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "png" && !(local && format == "jpeg") {
		return nil
	}
	if local {
		if cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 16<<20 {
			return nil
		}
	} else if cfg.Width > 1200 || cfg.Height > 1200 {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	scale := max(1.0, float64(max(cfg.Width, cfg.Height))/240)
	dst := image.NewNRGBA(image.Rect(0, 0, max(1, int(float64(cfg.Width)/scale)), max(1, int(float64(cfg.Height)/scale))))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst
}

func (a *app) installedIcon(b box, v *installedExtension) {
	if v.Icon != "" {
		dir, name := v.dir, v.Icon
		a.extensionImage(b, filepath.Join(dir, name)+"\x00"+v.source.Commit, func(context.Context) *image.NRGBA {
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
	a.extensionImage(b, hash, func(ctx context.Context) *image.NRGBA {
		return readRegistryImage(ctx, source, hash)
	})
}

// Load only visible icons and screenshots. Reuse Quack's RGBA atlas and its
// invalidation on a DPI change. A color tile fits at most 256 pixels across.
func (a *app) extensionImage(b box, key string, load func(context.Context) *image.NRGBA) {
	if b.y+b.h < a.barHeight() || b.y > a.h {
		return
	}
	c := &a.extensions.catalog
	src, ok := c.images[key]
	if !ok && key != "" && c.ctx != nil && c.pending < 3 {
		c.images[key] = nil
		c.pending++
		ctx, ch := c.ctx, c.loaded
		go func() {
			ch <- registryImage{key, load(ctx)}
			postWake()
		}()
	}
	if src == nil {
		a.icon(iconExtension, b.x+b.w/2, b.y+b.h/2, a.blue)
		return
	}
	size := min(240, a.px(min(b.w, b.h)))
	tile := avatarTile{src, size}
	at := a.avatarTiles[tile]
	if at.w == 0 {
		if a.avatarTiles == nil {
			a.avatarTiles = make(map[avatarTile]box)
		}
		w, h := src.Rect.Dx(), src.Rect.Dy()
		dst := image.NewNRGBA(image.Rect(0, 0, max(1, w*size/max(w, h)), max(1, h*size/max(w, h))))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		at = a.cacheRGBA(dst)
		a.avatarTiles[tile] = at
	}
	a.emit(a.drawX(b.x+b.w/2)-at.w/2, a.drawY(b.y+b.h/2)-at.h/2, at.w, at.h, at.x, at.y, a.fg)
}

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	avatarRemote  = "Remote avatars"
	avatarLocal   = "Local initials only"
	avatarOff     = "Disabled"
	avatarWorkers = 3
)

var avatarModes = [...]string{avatarRemote, avatarLocal, avatarOff}

// Workers can read and write different thumbnails concurrently. Clearing
// waits for any open files and excludes writes from cancelled lookups.
var avatarDisk sync.RWMutex

func avatarCacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "quack", "git-avatars"), nil
}

func clearAvatarCache() error {
	dir, err := avatarCacheDir()
	if err != nil {
		return err
	}
	avatarDisk.Lock()
	defer avatarDisk.Unlock()
	return os.RemoveAll(dir)
}

// Store one bounded, already decoded thumbnail with its source. Empty
// pixels cache a miss. Never write credentials or raw commit metadata.
type avatarRecord struct {
	URL         string `json:",omitempty"`
	Pixels      []byte `json:",omitempty"`
	CheckedRepo string `json:",omitempty"` // hashed host repository that was asked first
	Expires     time.Time
	transient   bool // keep stale pixels on outages, discard confirmed misses
}

func (rec avatarRecord) image() *image.NRGBA {
	if len(rec.Pixels) != avatarPixels*avatarPixels*4 {
		return nil
	}
	return &image.NRGBA{Pix: rec.Pixels, Stride: avatarPixels * 4, Rect: image.Rect(0, 0, avatarPixels, avatarPixels)}
}

func (r *avatarResolver) cachePath(key string) string {
	if r.dir == "" {
		return ""
	}
	return filepath.Join(r.dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(key))))
}

func readAvatar(path string) avatarRecord {
	var rec avatarRecord
	if path == "" {
		return rec
	}
	avatarDisk.RLock()
	defer avatarDisk.RUnlock()
	f, err := os.Open(path)
	if err != nil {
		return rec
	}
	defer f.Close()
	if json.NewDecoder(io.LimitReader(f, 32<<10)).Decode(&rec) != nil || (rec.URL != "" || len(rec.Pixels) != 0) && rec.image() == nil {
		return avatarRecord{}
	}
	return rec
}

func (r *avatarResolver) load(ctx context.Context, key, email, id string, stale func(avatarRecord)) avatarRecord {
	path := r.cachePath(r.cacheKey(ctx, key))
	old := readAvatar(path)
	if githubBot(email) && strings.HasPrefix(old.URL, "https://avatars.githubusercontent.com/u/") && strings.HasSuffix(old.URL, "?s=64") {
		old = avatarRecord{} // older versions cached the pattern
	}
	if time.Now().Before(old.Expires) {
		// The cache is shared across projects. A fallback from an older
		// version or a different repo hasn't tried this repository's history.
		fallback := old.URL == "" || strings.HasPrefix(old.URL, gravatarPrefix)
		if !fallback || !commitHex.MatchString(id) || !r.hasHost(ctx) || old.CheckedRepo == sessionID(r.repo) {
			return old
		}
	}
	if old.image() != nil && stale != nil {
		stale(old)
	}
	rec := r.resolve(ctx, email, id, old)
	avatarDisk.RLock()
	defer avatarDisk.RUnlock()
	if ctx.Err() != nil {
		return old
	}
	if rec.transient && rec.image() == nil && old.image() != nil {
		rec.URL, rec.Pixels = old.URL, old.Pixels
	}
	if path != "" && os.MkdirAll(r.dir, 0700) == nil {
		_ = atomicWrite(path, 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(rec) }, nil)
	}
	return rec
}

type avatarEntry struct {
	img     *image.NRGBA
	expires time.Time
	seen    uint64
	loading bool
}

type avatarResult struct {
	key    string
	record avatarRecord
	final  bool
}

// Owned by the UI thread. Only painted rows request images. Unstarted
// requests never accumulate behind a rapid scroll: the next paint fills
// vacant slots from the new viewport.
type avatarStore struct {
	frame    uint64
	badges   map[avatarAuthor]avatarBadge
	entries  map[string]*avatarEntry
	pending  int
	results  chan avatarResult
	ctx      context.Context
	cancel   context.CancelFunc
	resolver *avatarResolver
}

func (s *avatarStore) stop() {
	if s.cancel != nil {
		s.cancel()
	}
	*s = avatarStore{}
}

func (s *avatarStore) start(root string) {
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.entries = make(map[string]*avatarEntry)
	s.results = make(chan avatarResult, 2*avatarWorkers)
	s.resolver = &avatarResolver{root: root, client: avatarClient()}
	s.resolver.dir, _ = avatarCacheDir()
}

func (s *avatarStore) lookup(root, email, id string) *image.NRGBA {
	if s.ctx == nil {
		s.start(root)
	}
	key := email
	if key == "" {
		key = "commit:" + id
	}
	e := s.entries[key]
	if e != nil {
		e.seen = s.frame
		if e.loading || time.Now().Before(e.expires) || s.pending >= avatarWorkers {
			return e.img
		}
	} else {
		if s.pending >= avatarWorkers {
			return nil
		}
		if len(s.entries) >= 256 {
			for k, other := range s.entries {
				if !other.loading && other.seen+1 < s.frame {
					delete(s.entries, k)
				}
			}
		}
		e = &avatarEntry{seen: s.frame}
		s.entries[key] = e
	}
	e.loading = true
	s.pending++
	ctx, resolver, results := s.ctx, s.resolver, s.results
	go func() {
		rec := resolver.load(ctx, key, email, id, func(old avatarRecord) { results <- avatarResult{key, old, false} })
		results <- avatarResult{key, rec, true}
	}()
	return e.img
}

func (a *app) pollAvatars() {
	s := &a.avatars
	for s.pending > 0 {
		select {
		case result := <-s.results:
			e := s.entries[result.key]
			e.img, e.expires = result.record.image(), result.record.Expires
			if result.final {
				e.loading = false
				s.pending--
			}
			a.paint = true
		default:
			return
		}
	}
}

func authorName(name, email string) string {
	if s := strings.TrimSpace(name); s != "" {
		return s
	}
	if local, _, _ := strings.Cut(strings.TrimSpace(email), "@"); local != "" {
		return local
	}
	return "Unknown author"
}

// The copy buttons show just the name but copy the address with it.
func authorCopy(name, email string) string {
	if strings.TrimSpace(email) == "" {
		return "" // nothing beyond the visible name
	}
	return authorLabel(name, email)
}

func authorLabel(name, email string) string {
	label := authorName(name, email)
	if email = strings.TrimSpace(email); email != "" {
		label += " <" + email + ">"
	}
	return label
}

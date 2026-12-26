package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/mail"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	avatarPixels   = 64
	gravatarPrefix = "https://www.gravatar.com/avatar/"
)

var (
	noreplyAddress = regexp.MustCompile(`^(?:([0-9]+)\+)?([a-z0-9][a-z0-9-]{0,38})(?:\[bot\])?@users\.noreply\.github\.com$`)
	commitHex      = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

// A bot's account has only a generated pattern. Its logo belongs to the
// GitHub App, which the commits API reports.
func githubBot(email string) bool {
	return strings.HasSuffix(email, "[bot]@users.noreply.github.com")
}

func githubAvatar(email string) string {
	m := noreplyAddress.FindStringSubmatch(email)
	if m == nil || githubBot(email) {
		return ""
	}
	if m[1] != "" {
		return "https://avatars.githubusercontent.com/u/" + m[1] + "?s=64"
	}
	return "https://github.com/" + m[2] + ".png?size=64"
}

func gravatarURL(email string) string {
	_, domain, ok := strings.Cut(email, "@")
	if !ok || !strings.Contains(domain, ".") {
		return ""
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return ""
	}
	return fmt.Sprintf(gravatarPrefix+"%x?s=64&d=404", sha256.Sum256([]byte(email)))
}

// Prefer origin but also handle forks whose only known host is upstream.
func avatarRepo(ctx context.Context, root string) (host *avatarProvider, repo, name string) {
	out, _ := gitRun(ctx, root, "", "config", "-z", "--get-regexp", `^remote\..*\.url$`)
	for _, line := range strings.Split(out, "\x00") {
		key, remote, _ := strings.Cut(line, "\n")
		if p, path := parseAvatarRemote(remote); p != nil {
			if key == "remote.origin.url" {
				return p, path, "origin"
			}
			if host == nil {
				host, repo = p, path
				name = strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
			}
		}
	}
	return host, repo, name
}

// No prompts, including from Git credential managers. Run outside the
// project so its local config cannot supply a credential helper. Returns
// an Authorization header. Token variables for other hosts often belong to
// a self-hosted server, so only GitHub's are used.
func (p *avatarProvider) credential(ctx context.Context) string {
	github := p.host == "github.com"
	if github {
		for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
			if token := strings.TrimSpace(os.Getenv(key)); token != "" {
				return p.auth("", token)
			}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if github {
		gh := backgroundCommand(ctx, "gh", "auth", "token", "--hostname", "github.com")
		gh.Dir = home
		if out, err := gh.Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
			return p.auth("", strings.TrimSpace(string(out)))
		}
	}
	git := backgroundCommand(ctx, "git", "-c", "credential.interactive=false", "-c", "core.askPass=", "credential", "fill")
	git.Dir = home
	git.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_ASKPASS=", "SSH_ASKPASS=")
	git.Stdin = strings.NewReader("protocol=https\nhost=" + p.host + "\n\n")
	if out, err := git.Output(); err == nil {
		var user, token string
		for _, line := range strings.Split(string(out), "\n") {
			switch key, value, _ := strings.Cut(line, "="); key {
			case "username":
				user = strings.TrimSpace(value)
			case "password":
				token = strings.TrimSpace(value)
			}
		}
		if token != "" {
			return p.auth(user, token)
		}
	}
	return ""
}

func avatarClient() *http.Client {
	return &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 || !avatarHost(req.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}

type avatarResolver struct {
	root, dir          string
	client             *http.Client
	repoOnce, authOnce sync.Once
	host               *avatarProvider // nil without a recognized remote
	repo, remote       string
	mu                 sync.Mutex
	token              string // Authorization header, cleared once refused
	paused             map[string]time.Time
}

func (r *avatarResolver) hasHost(ctx context.Context) bool {
	r.repoOnce.Do(func() { r.host, r.repo, r.remote = avatarRepo(ctx, r.root) })
	return r.host != nil
}

// One email can have a different picture on each host.
func (r *avatarResolver) cacheKey(ctx context.Context, key string) string {
	if r.hasHost(ctx) && r.host.host != "github.com" {
		return r.host.host + "\x00" + key
	}
	return key
}

// An unpushed commit has no author on the host yet. Look for an exact match
// in this remote's local tracking refs, without fetching or checking out.
func (r *avatarResolver) publishedCommit(ctx context.Context, email string) string {
	if email == "" || r.remote == "" || ctx.Err() != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := gitRun(ctx, r.root, "", "log", "-1", "--format=%H%x00%ae",
		"--no-show-signature", "--fixed-strings", "--regexp-ignore-case",
		"--author=<"+email+">", "--remotes="+r.remote, "--")
	id, author, _ := strings.Cut(out, "\x00")
	if err != nil || !commitHex.MatchString(id) || !strings.EqualFold(author, email) {
		return ""
	}
	return id
}

func (r *avatarResolver) pause(host string, until time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.paused == nil {
		r.paused = make(map[string]time.Time)
	}
	if until.After(r.paused[host]) {
		r.paused[host] = until
	}
}

func avatarBackoff(h http.Header, now time.Time) time.Time {
	if seconds, err := strconv.Atoi(h.Get("Retry-After")); err == nil && seconds > 0 {
		return now.Add(time.Duration(min(seconds, 86400)) * time.Second)
	}
	if t, err := http.ParseTime(h.Get("Retry-After")); err == nil && t.After(now) {
		return t
	}
	if unix, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && unix > now.Unix() {
		return time.Unix(unix, 0)
	}
	return now.Add(time.Minute)
}

// A false second result means a transient failure. Back off for the whole
// host, not just the author whose request exhausted the rate limit.
func (r *avatarResolver) get(ctx context.Context, raw string, api bool) ([]byte, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil || ctx.Err() != nil {
		return nil, false
	}
	host := req.URL.Host
	r.mu.Lock()
	paused := time.Now().Before(r.paused[host])
	r.mu.Unlock()
	if paused {
		return nil, false
	}
	req.Header.Set("User-Agent", "Quack-Git-Avatars")
	client, token := r.client, ""
	if api {
		// Never follow a redirect with credentials.
		direct := *r.client
		direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &direct
		if r.host.accept != "" {
			req.Header.Set("Accept", r.host.accept)
		}
		r.authOnce.Do(func() {
			found := r.host.credential(ctx)
			r.mu.Lock()
			r.token = found
			r.mu.Unlock()
		})
		r.mu.Lock()
		token = r.token
		r.mu.Unlock()
		if token != "" {
			req.Header.Set("Authorization", token)
		}
	} else if !avatarHost(req.URL) {
		return nil, true
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			r.pause(host, time.Now().Add(30*time.Second))
		}
		return nil, false
	}
	defer res.Body.Close()
	limited := res.Header.Get("Retry-After") != "" || res.Header.Get("X-RateLimit-Remaining") == "0"
	if token != "" && !limited && (res.StatusCode == 401 || res.StatusCode == 403) {
		// A Git password may not work for the API. Public repositories
		// still answer without it.
		r.mu.Lock()
		r.token = ""
		r.mu.Unlock()
		return r.get(ctx, raw, api)
	}
	if res.StatusCode == 429 || res.StatusCode == 403 || res.StatusCode == 401 || res.Header.Get("X-RateLimit-Remaining") == "0" {
		r.pause(host, avatarBackoff(res.Header, time.Now()))
	}
	if res.StatusCode != 200 {
		return nil, res.StatusCode == 404 || res.StatusCode == 410 || res.StatusCode == 422
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, false
	}
	return data, true
}

func avatarImage(data []byte) *image.NRGBA {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > 2048 || c.Height > 2048 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	src := img.Bounds()
	side := min(src.Dx(), src.Dy())
	src.Min = src.Min.Add(image.Pt((src.Dx()-side)/2, (src.Dy()-side)/2))
	src.Max = src.Min.Add(image.Pt(side, side))
	out := image.NewNRGBA(image.Rect(0, 0, avatarPixels, avatarPixels))
	draw.BiLinear.Scale(out, out.Bounds(), img, src, draw.Src, nil)
	return out
}

func (r *avatarResolver) commitAvatar(ctx context.Context, id string) (string, bool) {
	data, ok := r.get(ctx, r.host.commit(r.repo, id), true)
	if len(data) == 0 {
		return "", ok
	}
	raw, err := r.host.author(data)
	if err != nil {
		return "", false
	}
	return r.host.picture(raw), ok
}

func (r *avatarResolver) resolve(ctx context.Context, email, id string, cached avatarRecord) avatarRecord {
	var result avatarRecord
	tried := ""
	try := func(raw string) bool {
		if raw == "" || raw == tried || ctx.Err() != nil {
			return false
		}
		tried = raw
		data, ok := r.get(ctx, raw, false)
		result.transient = result.transient || !ok
		if img := avatarImage(data); img != nil {
			result.URL, result.Pixels = raw, img.Pix
			result.Expires = time.Now().Add(7 * 24 * time.Hour)
			if result.transient {
				// Retry higher-priority providers after a temporary outage.
				result.Expires = time.Now().Add(5 * time.Minute)
			}
			return true
		}
		// A damaged picture is an outage, not a missing profile.
		result.transient = result.transient || data != nil
		return false
	}
	if try(githubAvatar(email)) || ctx.Err() != nil {
		return result
	}
	if commitHex.MatchString(id) && r.hasHost(ctx) {
		raw, ok := r.commitAvatar(ctx, id)
		if ok && raw == "" {
			if published := r.publishedCommit(ctx, email); published != "" && published != id {
				raw, ok = r.commitAvatar(ctx, published)
			}
		}
		result.transient = result.transient || !ok
		// Set this first: the host itself may point to a Gravatar.
		result.CheckedRepo = sessionID(r.repo)
		if try(raw) {
			return result
		}
	}
	// Rechecking the host should neither refetch a fresh Gravatar nor
	// downgrade a cached photo during a temporary outage.
	if time.Now().Before(cached.Expires) || result.transient && cached.image() != nil {
		result.URL, result.Pixels, result.Expires = cached.URL, cached.Pixels, cached.Expires
		if result.transient {
			result.Expires = time.Now().Add(5 * time.Minute)
		}
		return result
	}
	if try(gravatarURL(email)) {
		return result
	}
	ttl := 6 * time.Hour
	if result.transient {
		ttl = 5 * time.Minute
	}
	result.Expires = time.Now().Add(ttl)
	return result
}

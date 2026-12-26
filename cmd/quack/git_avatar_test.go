package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/basicfont"
)

type avatarTransport func(*http.Request) (*http.Response, error)

func (f avatarTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func avatarReply(code int, b []byte) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}
}

func avatarFixture(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 10, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 10; x++ {
			img.SetNRGBA(x, y, color.NRGBA{20, 120, 240, 255})
		}
	}
	var out bytes.Buffer
	must(t, png.Encode(&out, img))
	return out.Bytes()
}

func writeAvatarFixture(t *testing.T, path string, rec avatarRecord) {
	t.Helper()
	b, err := json.Marshal(rec)
	must(t, err)
	must(t, os.WriteFile(path, b, 0600))
}

func TestAvatarIdentity(t *testing.T) {
	for email, want := range map[string]string{
		"123456+username@users.noreply.github.com": "https://avatars.githubusercontent.com/u/123456?s=64",
		"legacy-user@users.noreply.github.com":     "https://github.com/legacy-user.png?size=64",
		"123+helper[bot]@users.noreply.github.com": "",
		"../../user@users.noreply.github.com":      "", "user@users.noreply.github.com.evil.test": "", "@users.noreply.github.com": "", "": ""} {
		if got := githubAvatar(email); got != want {
			t.Errorf("%s: %q", email, got)
		}
	}
	for remote, want := range map[string]string{
		"git@github.com:org/repo.git": "org/repo", "https://name:secret@github.com/org/repo": "org/repo",
		"ssh://git@github.com/org/repo.git": "org/repo", "https://github.com.evil.test/org/repo": "",
		"https://github.com/org/../repo": "", "git@other.test:org/repo": "", "file:///org/repo": ""} {
		if got := githubRepo(remote); got != want {
			t.Errorf("%s: %q", remote, got)
		}
	}
	b := makeAvatarBadge(" Zoë A. Ng ", " ZOE@Example.COM ")
	if b.initials != "ZN" || b.email != "zoe@example.com" || b.color != makeAvatarBadge("Other", "zoe@example.com").color {
		t.Fatal(b)
	}
	for name, want := range map[string]string{"李 明": "李明", "alice": "A", "": "?", "🎸": "?"} {
		if got := makeAvatarBadge(name, "").initials; got != want {
			t.Fatal(name, got)
		}
	}
	if makeAvatarBadge("", "alice.chen@example.com").initials != "AC" || authorLabel("Alice Chen", "alice@example.com") != "Alice Chen <alice@example.com>" {
		t.Fatal("missing author fallback")
	}
	for _, bad := range []string{"", "no-email", "user@", "a b@host.com", "name <abc@example.org>", "boss@localhost"} {
		if gravatarURL(bad) != "" {
			t.Fatal("invalid address", bad)
		}
	}
	want := fmt.Sprintf("https://www.gravatar.com/avatar/%x?s=64&d=404", sha256.Sum256([]byte("zoe@example.com")))
	if gravatarURL(b.email) != want {
		t.Fatal(gravatarURL(b.email))
	}
}

func TestAvatarResolution(t *testing.T) {
	root, git := gitFixture(t)
	git("remote", "add", "fork", "https://other.invalid/example/project")
	git("remote", "add", "upstream", "git@github.com:example/project.git")
	t.Setenv("GH_TOKEN", "fixture-token")
	data := avatarFixture(t)
	ctx := context.Background()
	id := strings.Repeat("a", 40)
	api := "https://api.github.com/repos/example/project/commits/" + id
	direct := "https://avatars.githubusercontent.com/u/4?s=64"
	fromAPI := "https://avatars.githubusercontent.com/u/88?v=4"
	email := "4+test@users.noreply.github.com"
	for _, test := range []struct {
		name, email string
		apiStatus   int
		apiBody     string
		want        []string
	}{
		{"id", email, 0, "", []string{direct}},
		{"legacy", "test@users.noreply.github.com", 0, "", []string{"https://github.com/test.png?size=64"}},
		{"api", email, 200, `{"author":{"avatar_url":"` + fromAPI + `"}}`, []string{direct, api, fromAPI}},
		{"deleted", "user@example.org", 200, `{"author":null}`, []string{api, gravatarURL("user@example.org")}},
		{"unpushed", "user@example.org", 404, "", []string{api, gravatarURL("user@example.org")}},
		{"untrusted", "user@example.org", 200, `{"author":{"avatar_url":"http://127.0.0.1/test"}}`, []string{api, gravatarURL("user@example.org")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := avatarResolver{root: root, client: avatarClient()}
			var urls []string
			r.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
				urls = append(urls, req.URL.String())
				token := req.Header.Get("Authorization")
				if req.URL.String() == api {
					if token != "Bearer fixture-token" {
						t.Fatal("missing authentication")
					}
					return avatarReply(test.apiStatus, []byte(test.apiBody)), nil
				}
				if token != "" {
					t.Fatal("credentials on image request")
				}
				if len(urls) < len(test.want) {
					return avatarReply(404, nil), nil
				}
				return avatarReply(200, data), nil
			})
			rec := r.resolve(ctx, test.email, id, avatarRecord{})
			if !slices.Equal(urls, test.want) || rec.URL != test.want[len(test.want)-1] || rec.image() == nil {
				t.Fatal(urls, rec.URL)
			}
			tile := circleAvatar(rec.image(), avatarSize)
			if tile.NRGBAAt(0, 0).A != 0 || tile.NRGBAAt(avatarSize/2, avatarSize/2) != (color.NRGBA{20, 120, 240, 255}) {
				t.Fatal("circle mask or color damaged")
			}
		})
	}
}

func TestAvatarUnpushedCommit(t *testing.T) {
	root, git := gitFixture(t)
	t.Setenv("GH_TOKEN", "fixture-token")
	git("remote", "add", "origin", "https://other.invalid/example/project")
	git("remote", "add", "upstream", "git@github.com:example/project.git")
	ctx := context.Background()
	head := func() string {
		id, err := gitRun(ctx, root, "", "rev-parse", "HEAD")
		must(t, err)
		return id
	}
	git("commit", "--allow-empty", "--author=Test <Test@Example.org>", "-qm", "published")
	published := head()
	git("commit", "--allow-empty", "--author=Other <other-test@example.org>", "-qm", "someone else")
	git("update-ref", "refs/remotes/upstream/gh-pages", "HEAD")
	git("commit", "--allow-empty", "--author=Test <test@example.org>", "-qm", "local")
	local := head()
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	const email = "test@example.org"
	const api = "https://api.github.com/repos/example/project/commits/"
	const photo = "https://avatars.githubusercontent.com/u/88?v=4"
	data := avatarFixture(t)
	for _, tc := range []struct {
		name   string
		status int
		cached bool
	}{
		{"unpublished", 422, false},
		{"not found", 404, false},
		{"unlinked", 200, false},
		{"cached Gravatar", 422, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			client := avatarClient()
			var urls []string
			client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
				urls = append(urls, req.URL.String())
				switch req.URL.String() {
				case api + local:
					return avatarReply(tc.status, []byte(`{"author":null}`)), nil
				case api + published:
					return avatarReply(200, []byte(`{"author":{"avatar_url":"`+photo+`"}}`)), nil
				case photo:
					return avatarReply(200, data), nil
				}
				t.Fatal("unexpected request", req.URL)
				return nil, nil
			})
			r := avatarResolver{root: root, dir: dir, client: client}
			if tc.cached {
				old := avatarRecord{URL: gravatarURL(email), Pixels: avatarImage(data).Pix, Expires: time.Now().Add(24 * time.Hour)}
				writeAvatarFixture(t, r.cachePath(email), old)
			}
			served := false
			got := r.load(ctx, email, email, local, func(old avatarRecord) {
				served = len(urls) == 0 && old.URL == gravatarURL(email) && old.image() != nil
			})
			restarted := avatarResolver{root: root, dir: dir, client: client}
			cached := restarted.load(ctx, email, email, local, nil)
			if served != tc.cached || got.URL != photo || got.image() == nil || cached.URL != photo || cached.image() == nil ||
				!slices.Equal(urls, []string{api + local, api + published, photo}) {
				t.Fatal("missing GitHub upgrade", served, got.URL, cached.URL, urls)
			}
			cached.Expires = time.Now().Add(-time.Hour)
			writeAvatarFixture(t, r.cachePath(email), cached)
			client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != api+local {
					t.Fatal("unexpected retry during outage", req.URL)
				}
				return avatarReply(503, nil), nil
			})
			retry := restarted.load(ctx, email, email, local, nil)
			if retry.URL != photo || retry.image() == nil || !retry.transient || time.Until(retry.Expires) > 6*time.Minute {
				t.Fatal("lost cached GitHub photo during outage")
			}
		})
	}
}

func TestAvatarCachedFallback(t *testing.T) {
	root, git := gitFixture(t)
	t.Setenv("GH_TOKEN", "fixture-token")
	git("commit", "--allow-empty", "--author=Other <other@example.org>", "-qm", "published")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	dir := t.TempDir()
	const email = "test@example.org"
	id := strings.Repeat("a", 40)
	client := avatarClient()
	data := avatarFixture(t)
	var urls []string
	client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		if req.URL.Host == "api.github.com" {
			return avatarReply(422, nil), nil
		}
		return avatarReply(200, data), nil
	})
	load := func() {
		r := avatarResolver{root: root, dir: dir, client: client}
		if got := r.load(context.Background(), email, email, id, nil); got.URL != gravatarURL(email) || got.image() == nil {
			t.Fatal("lost fallback for unpublished author")
		}
	}
	load()
	git("remote", "add", "origin", "git@github.com:example/project.git")
	load()
	load()
	if !slices.Equal(urls, []string{gravatarURL(email), "https://api.github.com/repos/example/project/commits/" + id}) {
		t.Fatal("retried a cached miss or used an unrelated author", urls)
	}
}

func TestAvatarCache(t *testing.T) {
	root, _ := gitFixture(t)
	dir := t.TempDir()
	data := avatarFixture(t)
	ctx := context.Background()
	email := "foo@example.org"
	calls := 0
	status := 404
	load := func(stale func(avatarRecord)) avatarRecord {
		// New resolver on every load to exercise the persistent cache.
		r := avatarResolver{root: root, dir: dir, client: avatarClient()}
		r.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.String() != gravatarURL(email) {
				t.Fatal(req.URL)
			}
			if status == 0 {
				return nil, errors.New("offline")
			}
			return avatarReply(status, data), nil
		})
		return r.load(ctx, email, email, strings.Repeat("1", 40), stale)
	}
	expire := func(rec avatarRecord) {
		rec.Expires = time.Now().Add(-time.Hour)
		r := avatarResolver{dir: dir}
		writeAvatarFixture(t, r.cachePath(email), rec)
	}
	miss := load(nil)
	if miss.image() != nil || !miss.Expires.After(time.Now()) || load(nil).image() != nil || calls != 1 {
		t.Fatal("negative cache", calls)
	}
	expire(miss)
	status = 200
	ok := load(nil)
	status = 0
	cached := load(nil)
	if calls != 2 || ok.image() == nil || cached.URL != gravatarURL(email) || !bytes.Equal(cached.Pixels, ok.Pixels) {
		t.Fatal("cache lost", calls)
	}
	expire(ok)
	served := false
	offline := load(func(old avatarRecord) { served = old.image() != nil && calls == 2 })
	if !served || calls != 3 || offline.image() == nil {
		t.Fatal("lost cached image while offline")
	}
	expire(offline)
	status, data = 200, data[:len(data)/2]
	if damaged := load(nil); damaged.image() == nil || time.Until(damaged.Expires) > 6*time.Minute {
		t.Fatal("damaged picture replaced the cached one")
	}
	expire(offline)
	data = nil
	if empty := load(nil); empty.image() == nil {
		t.Fatal("empty picture replaced the cached one")
	}
	expire(offline)
	status = 404
	if deleted := load(nil); deleted.image() != nil || calls != 6 {
		t.Fatal("deleted profile persisted after confirmed miss")
	}
}

func TestAvatarRateLimitAndBadImage(t *testing.T) {
	root, git := gitFixture(t)
	git("remote", "add", "origin", "https://github.com/example/project.git")
	t.Setenv("GH_TOKEN", "fixture-token")
	r := avatarResolver{root: root, client: avatarClient()}
	api, grav := 0, 0
	r.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "api.github.com" {
			api++
			res := avatarReply(429, nil)
			res.Header.Set("Retry-After", "120")
			return res, nil
		}
		grav++
		return avatarReply(200, []byte("not an image")), nil
	})
	for _, email := range []string{"a@example.org", "b@example.org"} {
		rec := r.resolve(context.Background(), email, strings.Repeat("1", 40), avatarRecord{})
		if rec.image() != nil || time.Until(rec.Expires) > 6*time.Minute {
			t.Fatal("expected transient miss")
		}
	}
	if api != 1 || grav != 2 || time.Until(r.paused["api.github.com"]) < time.Minute {
		t.Fatal(api, grav)
	}
}

func TestAvatarRowSpacing(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	a.prefs.GitAvatars = avatarRemote
	a.avatars.start(a.root)
	defer a.avatars.stop()
	const email = "author@example.org"
	img := image.NewNRGBA(image.Rect(0, 0, avatarPixels, avatarPixels))
	a.avatars.entries[email] = &avatarEntry{img: img, expires: time.Now().Add(time.Hour)}
	a.avatarTiles = make(map[avatarTile]box)
	for _, row := range []struct{ height, size int }{{13, 10}, {20, 16}, {22, 18}, {23, 18}, {25, 18}} {
		a.list = a.list[:0]
		a.avatarTiles[avatarTile{img, row.size}] = box{w: row.size, h: row.size}
		next := a.drawAvatar(30, row.height/2, row.height, "Test", email, "commit")
		if len(a.list) != 1 || int(a.list[0].y) != (row.height-row.size)/2 || int(a.list[0].h) != row.size || next != 30+row.size+5 {
			t.Fatal("avatar spacing", row, a.list, next)
		}
	}
}

func TestAvatarLazyLoadingAndPrivacy(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a := scrollApp()
	a.settings = &settingsPage{}
	prepareStatusPainter(a)
	a.disks[avatarSize/2] = box{w: avatarSize, h: avatarSize}
	a.avatarFace = face{basicfont.Face7x13, a.small.glyphs}
	a.Width = 260
	a.history = &gitHistory{columns: 2}
	c := historyCommit{author: "A Name", email: "42+name@users.noreply.github.com", id: strings.Repeat("1", 40)}
	local := a.historyLayout(&c)
	draw := func(y int, email string) int { return a.drawAvatar(local.avatar, y, 22, c.author, email, c.id) }
	if a.prefs.GitAvatars != avatarLocal || draw(22, c.email) != local.hash || a.avatars.ctx != nil {
		t.Fatal("local mode started a worker")
	}
	a.changeSetting(firstAvatar)
	if a.historyLayout(&c) != local || draw(-30, c.email) != local.hash || a.avatars.ctx != nil {
		t.Fatal("offscreen request or layout shift")
	}
	a.avatars.start(a.root)
	started := make(chan struct{}, avatarWorkers)
	done := make(chan struct{}, avatarWorkers)
	a.avatars.resolver.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-req.Context().Done()
		done <- struct{}{}
		return nil, req.Context().Err()
	})
	for i := 0; i < 1000; i++ {
		if draw(22, strings.ToUpper(c.email)) != local.hash {
			t.Fatal("layout shifted")
		}
	}
	if a.avatars.pending != 1 {
		t.Fatal("duplicate requests", a.avatars.pending)
	}
	for i := 0; i < 1000; i++ {
		draw(44, fmt.Sprintf("%d+other@users.noreply.github.com", i+50))
	}
	if a.avatars.pending != avatarWorkers || len(a.avatars.entries) != avatarWorkers {
		t.Fatal("unbounded work")
	}
	wait := func(ch chan struct{}) {
		for i := 0; i < avatarWorkers; i++ {
			select {
			case <-ch:
			case <-time.After(3 * time.Second):
				t.Fatal("worker timeout")
			}
		}
	}
	wait(started)
	a.changeSetting(firstAvatar + 2)
	wait(done)
	off := a.historyLayout(&c)
	if off.avatar != 0 || draw(22, c.email) != local.avatar || a.avatars.ctx != nil || off.hash+avatarSize+5 != local.hash {
		t.Fatal("disabled avatar", off)
	}
	for i, mode := range avatarModes {
		a.changeSetting(firstAvatar + setting(i))
		saved, err := loadPreferences()
		must(t, err)
		if saved.GitAvatars != mode {
			t.Fatal("lost preference", mode)
		}
	}
	path, err := settingsPath()
	must(t, err)
	must(t, os.WriteFile(path, []byte(`{"GitAvatars":"bogus"}`), 0600))
	saved, err := loadPreferences()
	must(t, err)
	if saved.GitAvatars != avatarLocal {
		t.Fatal("unsafe default")
	}
}

func TestAvatarWorkerRepaintAndDedup(t *testing.T) {
	a := scrollApp()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a.avatars.start(t.TempDir())
	defer a.avatars.stop()
	data := avatarFixture(t)
	calls := 0
	a.avatars.resolver.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return avatarReply(200, data), nil
	})
	email := "42+name@users.noreply.github.com"
	for i := 0; i < 100; i++ {
		if a.avatars.lookup("", email, fmt.Sprintf("%040x", i)) != nil {
			t.Fatal("blocking lookup")
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.avatars.pending > 0 && time.Now().Before(deadline) {
		a.pollAvatars()
		time.Sleep(time.Millisecond)
	}
	if a.avatars.pending != 0 || !a.paint || a.avatars.lookup("", email, "different") == nil || calls != 1 {
		t.Fatal("completion did not publish one image per author")
	}
}

func BenchmarkGitAvatarScroll(b *testing.B) {
	a := scrollApp()
	a.h = 1100
	prepareStatusPainter(a)
	a.disks[avatarSize/2] = box{w: avatarSize, h: avatarSize}
	a.avatarFace = face{basicfont.Face7x13, a.small.glyphs}
	commits := make([]historyCommit, 10000)
	for i := range commits {
		commits[i] = historyCommit{id: fmt.Sprintf("%040x", i), author: "A Name", email: fmt.Sprintf("person-%d@example.org", i%100)}
	}
	draw := func(start int) {
		a.list = a.list[:0]
		for row := 0; row < 40; row++ {
			c := &commits[(start+row)%len(commits)]
			a.drawAvatar(56, 12+row*23, 23, c.author, c.email, c.id)
		}
	}
	for i := 0; i < 100; i++ {
		draw(i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		draw(i)
	}
}

func TestAvatarRemoteChange(t *testing.T) {
	root, git := syncFixture(t)
	a := historyApp(t, root)
	a.focused = true
	a.toggleHistory()
	waitHistory(t, a)
	a.syncUI.snap = snapshotFor(t, root)
	defer a.avatars.stop()
	check := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); a.avatars.ctx != nil && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			a.pollSync(time.Now())
		}
		if a.avatars.ctx != nil {
			t.Fatal("avatar lookups kept the old remote", a.notice)
		}
		a.avatars.start(root)
		if a.avatars.resolver.hasHost(context.Background()); a.avatars.resolver.repo != want {
			t.Fatal("wrong repository", a.avatars.resolver.repo)
		}
	}
	check("")
	a.manageRemotes(a.syncUI.snap)
	for _, text := range []string{"Add Remote", "hub", "https://github.com/example/project.git"} {
		a.typed(text)
		press(a, "Return", 0)
	}
	check("example/project")
	git("remote", "set-url", "hub", "https://github.com/example/moved.git")
	a.syncUI.next = time.Time{}
	check("example/moved")
	// Pull and Restore replace the snapshot between refreshes.
	git("remote", "set-url", "hub", "https://github.com/example/again.git")
	a.syncUI.snap = snapshotFor(t, root)
	a.syncUI.next = time.Time{}
	check("example/again")
}

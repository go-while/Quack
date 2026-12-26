package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAvatarRemoteHosts(t *testing.T) {
	for remote, want := range map[string]string{
		"git@gitlab.com:group/sub/repo.git":                 "gitlab.com group/sub/repo",
		"ssh://git@altssh.gitlab.com:443/group/repo.git":    "gitlab.com group/repo",
		"https://user@bitbucket.org/team/repo.git":          "bitbucket.org team/repo",
		"ssh://git@codeberg.org/some.one/repo":              "codeberg.org some.one/repo",
		"https://GITEA.com/org/repo/":                       "gitea.com org/repo",
		"gitee.com:org/repo.git":                            "gitee.com org/repo",
		"ssh://git@ssh.github.com:443/org/repo.git":         "github.com org/repo",
		"https://github.com/org/sub/repo":                   "",
		"https://gitlab.example.org/org/repo":               "",
		"https://gitlab.com/group/../repo":                  "",
		"https://gitlab.com/group/a%22b":                    "",
		"https://dev.azure.com/org/project/_git/repo":       "",
		"/srv/gitlab.com:org/repo":                          "",
		"https://gitlab.com.evil.test/org/repo":             "",
		"https://evil.test/gitlab.com:org/repo":             "",
		"https://user:gitlab.com:x/y@evil.test/org/project": "",
	} {
		got := ""
		if p, path := parseAvatarRemote(remote); p != nil {
			got = p.host + " " + path
		}
		if got != want {
			t.Errorf("%s: %q", remote, got)
		}
	}
}

func TestAvatarProviders(t *testing.T) {
	// Keep saved credentials and helpers out of the test.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	data := avatarFixture(t)
	const email = "user@example.org"
	id := strings.Repeat("a", 40)
	hash := strings.Repeat("b", 32)
	fallback := gravatarURL(email)
	bitbucket := func(raw string) string {
		return `{"author":{"user":{"links":{"avatar":{"href":"` + raw + `"}}}}}`
	}
	gitlab := func(raw string) string {
		return `{"data":{"project":{"repository":{"commit":{"author":{"avatarUrl":"` + raw + `"}}}}}}`
	}
	for _, test := range []struct{ name, remote, api, body, want string }{
		{"GitLab upload", "git@gitlab.com:group/sub/repo.git", "gitlab.com/api/graphql", gitlab("/uploads/-/system/user/avatar/7/avatar.png?v=1"),
			"https://gitlab.com/uploads/-/system/user/avatar/7/avatar.png?width=64"},
		{"GitLab identicon", "git@gitlab.com:group/repo.git", "gitlab.com/api/graphql", gitlab("https://secure.gravatar.com/avatar/" + hash + "?s=80\\u0026d=identicon"),
			gravatarPrefix + hash + "?s=64&d=404"},
		{"GitLab unknown", "git@gitlab.com:group/repo.git", "gitlab.com/api/graphql", `{"data":{"project":null}}`, fallback},
		{"Bitbucket", "git@bitbucket.org:team/repo.git", "api.bitbucket.org/2.0/repositories/team/repo/commit/" + id,
			bitbucket("https://avatar-management--avatars.us-west-2.prod.public.atl-paas.net/x/y/128"),
			"https://avatar-management--avatars.us-west-2.prod.public.atl-paas.net/x/y/128"},
		{"Bitbucket initials", "git@bitbucket.org:team/repo.git", "api.bitbucket.org/2.0/repositories/team/repo/commit/" + id,
			bitbucket("https://avatar-management--avatars.us-west-2.prod.public.atl-paas.net/initials/BA-4.png"), fallback},
		{"Codeberg", "git@codeberg.org:org/repo.git", "codeberg.org/api/v1/repos/org/repo/git/commits/" + id,
			`{"author":{"avatar_url":"https://codeberg.org/avatars/abc"}}`, "https://codeberg.org/avatars/abc"},
		{"Gitea", "git@gitea.com:org/repo.git", "gitea.com/api/v1/repos/org/repo/git/commits/" + id,
			`{"author":{"avatar_url":"https://gitea.com/avatars/abc"}}`, "https://gitea.com/avatars/abc"},
		{"Gitee", "git@gitee.com:org/repo.git", "gitee.com/api/v5/repos/org/repo/commits/" + id,
			`{"author":{"avatar_url":"https://foruda.gitee.com/avatar/1/a.png"}}`, "https://foruda.gitee.com/avatar/1/a.png"},
		{"Gitee placeholder", "git@gitee.com:org/repo.git", "gitee.com/api/v5/repos/org/repo/commits/" + id,
			`{"author":{"avatar_url":"https://gitee.com/assets/no_portrait.png"}}`, fallback},
		{"untrusted", "git@codeberg.org:org/repo.git", "codeberg.org/api/v1/repos/org/repo/git/commits/" + id,
			`{"author":{"avatar_url":"https://127.0.0.1/x"}}`, fallback},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, git := gitFixture(t)
			git("remote", "add", "origin", test.remote)
			git("remote", "add", "upstream", "git@github.com:org/repo.git")
			dir := t.TempDir()
			var urls []string
			client := avatarClient()
			client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
				urls = append(urls, req.URL.String())
				if req.URL.Host+req.URL.Path == test.api {
					return avatarReply(200, []byte(test.body)), nil
				}
				return avatarReply(200, data), nil
			})
			// A picture cached for GitHub does not hide this host's.
			r := avatarResolver{root: root, dir: dir, client: client}
			writeAvatarFixture(t, r.cachePath(email), avatarRecord{URL: "https://github.com/x.png", Pixels: avatarImage(data).Pix, Expires: time.Now().Add(time.Hour)})
			for i := 0; i < 2; i++ {
				r := avatarResolver{root: root, dir: dir, client: client}
				if rec := r.load(context.Background(), email, email, id, nil); rec.URL != test.want || rec.image() == nil {
					t.Fatal(rec.URL, urls)
				}
			}
			if len(urls) != 2 || urls[1] != test.want {
				t.Fatal("unexpected requests", urls)
			}
		})
	}
}

func TestAvatarRefusedCredential(t *testing.T) {
	root, git := gitFixture(t)
	git("remote", "add", "origin", "https://codeberg.org/org/repo")
	r := avatarResolver{root: root, client: avatarClient()}
	r.authOnce.Do(func() { r.token = basicAuth("user", "password") })
	data := avatarFixture(t)
	var sent []string
	r.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
		token := req.Header.Get("Authorization")
		sent = append(sent, token)
		if token != "" {
			return avatarReply(401, nil), nil
		}
		if strings.HasPrefix(req.URL.Path, "/api/") {
			return avatarReply(200, []byte(`{"author":{"avatar_url":"https://codeberg.org/avatars/abc"}}`)), nil
		}
		return avatarReply(200, data), nil
	})
	rec := r.resolve(context.Background(), "user@example.org", strings.Repeat("a", 40), avatarRecord{})
	if rec.URL != "https://codeberg.org/avatars/abc" || rec.transient || !slices.Equal(sent, []string{"Basic dXNlcjpwYXNzd29yZA==", "", ""}) {
		t.Fatal(rec.URL, sent)
	}
}

func TestAvatarBotLogo(t *testing.T) {
	root, git := gitFixture(t)
	t.Setenv("GH_TOKEN", "fixture-token")
	git("remote", "add", "origin", "git@github.com:org/repo.git")
	const email = "41898282+github-actions[bot]@users.noreply.github.com"
	const logo = "https://avatars.githubusercontent.com/in/15368?v=4"
	data := avatarFixture(t)
	r := avatarResolver{root: root, dir: t.TempDir(), client: avatarClient()}
	r.client.Transport = avatarTransport(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Host == "api.github.com":
			return avatarReply(200, []byte(`{"author":{"avatar_url":"`+logo+`"}}`)), nil
		case req.URL.String() == logo:
			return avatarReply(200, data), nil
		}
		t.Fatal("unexpected request", req.URL)
		return nil, nil
	})
	// Replace the generated pattern that older versions cached.
	writeAvatarFixture(t, r.cachePath(email), avatarRecord{URL: "https://avatars.githubusercontent.com/u/41898282?s=64",
		Pixels: avatarImage(data).Pix, Expires: time.Now().Add(time.Hour)})
	stale := func(avatarRecord) { t.Fatal("showed the old pattern") }
	if rec := r.load(context.Background(), email, email, strings.Repeat("a", 40), stale); rec.URL != logo || rec.image() == nil {
		t.Fatal(rec.URL)
	}
}

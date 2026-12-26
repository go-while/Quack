package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// A provider finds the account that a Git host links to a commit. Hosts
// that show authors only after signing in, such as Azure DevOps and
// SourceHut, have none and go straight to Gravatar.
type avatarProvider struct {
	host      string   // web address, also names the Git credential
	ssh       string   // alternate SSH host
	images    []string // hosts that serve or redirect to its pictures
	subgroups bool     // repositories can be nested deeper than owner/name
	accept    string
	commit    func(repo, id string) string
	author    func(data []byte) (string, error)
	auth      func(user, token string) string
}

var avatarProviders = []*avatarProvider{
	{
		host: "github.com", ssh: "ssh.github.com",
		images: []string{"github.com", "avatars.githubusercontent.com"},
		accept: "application/vnd.github+json",
		commit: func(repo, id string) string { return "https://api.github.com/repos/" + repo + "/commits/" + id },
		author: accountAvatar, auth: bearerAuth,
	},
	{
		host: "gitlab.com", ssh: "altssh.gitlab.com",
		images:    []string{"gitlab.com"},
		subgroups: true,
		// The REST avatar lookup needs the plain email. GraphQL finds the
		// author from the commit ID.
		commit: func(repo, id string) string {
			query := fmt.Sprintf(`{project(fullPath:%q){repository{commit(ref:%q){author{avatarUrl}}}}}`, repo, id)
			return "https://gitlab.com/api/graphql?query=" + url.QueryEscape(query)
		},
		author: gitlabAuthor, auth: bearerAuth,
	},
	{
		host: "bitbucket.org", ssh: "altssh.bitbucket.org",
		images: []string{"bitbucket.org", "avatar-management--avatars.us-west-2.prod.public.atl-paas.net"},
		commit: func(repo, id string) string {
			return "https://api.bitbucket.org/2.0/repositories/" + repo + "/commit/" + id + "?fields=author.user.links.avatar.href"
		},
		author: bitbucketAuthor, auth: basicAuth,
	},
	{
		host: "codeberg.org", images: []string{"codeberg.org"},
		commit: giteaCommit("codeberg.org"), author: accountAvatar, auth: basicAuth,
	},
	{
		// Pictures redirect to a signed address in the site's own bucket.
		host: "gitea.com", images: []string{"gitea.com", "4d3e0f26919f429c2b0092fb846c818a.r2.cloudflarestorage.com"},
		commit: giteaCommit("gitea.com"), author: accountAvatar, auth: basicAuth,
	},
	{
		host: "gitee.com", images: []string{"gitee.com", "foruda.gitee.com"},
		commit: func(repo, id string) string { return "https://gitee.com/api/v5/repos/" + repo + "/commits/" + id },
		author: accountAvatar, auth: bearerAuth,
	},
}

func bearerAuth(_, token string) string { return "Bearer " + token }

func basicAuth(user, token string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+token))
}

func giteaCommit(host string) func(repo, id string) string {
	return func(repo, id string) string {
		return "https://" + host + "/api/v1/repos/" + repo + "/git/commits/" + id + "?stat=false&files=false&verification=false"
	}
}

// GitHub, Gitea, Forgejo and Gitee share this shape.
func accountAvatar(data []byte) (string, error) {
	var commit struct {
		Author struct {
			URL string `json:"avatar_url"`
		} `json:"author"`
	}
	err := json.Unmarshal(data, &commit)
	return commit.Author.URL, err
}

func gitlabAuthor(data []byte) (string, error) {
	var reply struct {
		Data struct {
			Project struct {
				Repository struct {
					Commit struct {
						Author struct {
							URL string `json:"avatarUrl"`
						} `json:"author"`
					} `json:"commit"`
				} `json:"repository"`
			} `json:"project"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	err := json.Unmarshal(data, &reply)
	if err == nil && len(reply.Errors) != 0 {
		err = errors.New("GitLab query failed") // reported with status 200
	}
	return reply.Data.Project.Repository.Commit.Author.URL, err
}

func bitbucketAuthor(data []byte) (string, error) {
	var commit struct {
		Author struct {
			User struct {
				Links struct {
					Avatar struct {
						URL string `json:"href"`
					} `json:"avatar"`
				} `json:"links"`
			} `json:"user"`
		} `json:"author"`
	}
	err := json.Unmarshal(data, &commit)
	return commit.Author.User.Links.Avatar.URL, err
}

var gravatarPath = regexp.MustCompile(`^/avatar/([0-9a-f]{32}|[0-9a-f]{64})$`)

func gravatarHost(host string) bool {
	return host == "www.gravatar.com" || host == "gravatar.com" || host == "secure.gravatar.com"
}

// Hosts fill in generated pictures for accounts without one. Drop those
// that can be recognized, so Gravatar and Quack's own initials get a turn.
func (p *avatarProvider) picture(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u = (&url.URL{Scheme: "https", Host: p.host, Path: "/"}).ResolveReference(u)
	if gravatarHost(u.Host) {
		m := gravatarPath.FindStringSubmatch(u.Path)
		if m == nil {
			return ""
		}
		return gravatarPrefix + m[1] + "?s=64&d=404"
	}
	switch p.host {
	case "gitlab.com":
		u.RawQuery = "width=64"
	case "bitbucket.org":
		if strings.HasPrefix(u.Path, "/initials/") {
			return ""
		}
	case "gitee.com":
		if strings.HasSuffix(u.Path, "/no_portrait.png") {
			return ""
		}
	}
	return u.String()
}

func avatarHost(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	return gravatarHost(u.Host) || slices.ContainsFunc(avatarProviders, func(p *avatarProvider) bool {
		return slices.Contains(p.images, u.Host)
	})
}

var (
	scpRemote  = regexp.MustCompile(`^(?:[^@/:]+@)?([^@/:]+):([^/].*)$`)
	remotePath = regexp.MustCompile(`^[a-zA-Z0-9_.-]+(?:/[a-zA-Z0-9_.-]+)+$`)
)

// Use only the path from a remote, never its credentials, port or host as
// an HTTP destination.
func parseAvatarRemote(remote string) (*avatarProvider, string) {
	var host, path string
	if m := scpRemote.FindStringSubmatch(remote); m != nil {
		host, path = m[1], m[2]
	} else {
		u, err := url.Parse(remote)
		if err != nil {
			return nil, ""
		}
		switch u.Scheme {
		case "https", "http", "ssh", "git":
		default:
			return nil, ""
		}
		host, path = u.Hostname(), strings.TrimPrefix(u.Path, "/")
	}
	host = strings.ToLower(host)
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	if !remotePath.MatchString(path) {
		return nil, ""
	}
	parts := strings.Split(path, "/")
	if slices.Contains(parts, ".") || slices.Contains(parts, "..") {
		return nil, ""
	}
	for _, p := range avatarProviders {
		if host == p.host || p.ssh != "" && host == p.ssh {
			if len(parts) > 2 && !p.subgroups {
				return nil, ""
			}
			return p, path
		}
	}
	return nil, ""
}

func githubRepo(remote string) string {
	if p, path := parseAvatarRemote(remote); p != nil && p.host == "github.com" {
		return path
	}
	return ""
}

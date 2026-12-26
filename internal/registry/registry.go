// Package registry is the versioned data shared by Quack and its static directory.
// A listing has no authority to grant permissions or change an installed source.
package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const (
	Official      = "https://quackeditor.com/extensions/registry.json"
	MaxReadme     = 64 << 10
	MaxBytes      = 8 << 20
	MaxImage      = 2 << 20
	MaxScreenshot = 1200
)

type Index struct {
	Format     int      `json:"format"`
	Extensions []Entry  `json:"extensions"`
	Delisted   []string `json:"delisted,omitempty"`
}

type Entry struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Version        string            `json:"version"`
	API            int               `json:"api"`
	Description    string            `json:"description"`
	Author         string            `json:"author"`
	License        string            `json:"license"`
	Categories     []string          `json:"categories"`
	Repository     string            `json:"repository"`
	Issues         string            `json:"issues,omitempty"`
	Commit         string            `json:"commit"`
	Tag            string            `json:"tag,omitempty"`
	Stars          int               `json:"stars,omitempty"`
	Readme         string            `json:"readme,omitempty"`         // inert text, including newlines
	ReadmeMarkdown string            `json:"readmeMarkdown,omitempty"` // source at Commit
	Icon           string            `json:"icon,omitempty"`           // sha256 of a PNG in images/
	Screenshots    []string          `json:"screenshots,omitempty"`
	Screenshots2x  map[string]string `json:"screenshots2x,omitempty"` // normal digest to high-resolution digest
}

var (
	commit  = regexp.MustCompile("^[0-9a-f]{40}$")
	digest  = regexp.MustCompile("^[0-9a-f]{64}$")
	version = regexp.MustCompile(`^[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}$`)
	// No userinfo, escapes, options, queries, or alternate Git transports.
	address = regexp.MustCompile(`^https://[a-zA-Z0-9][a-zA-Z0-9.-]*(:[0-9]{1,5})?(/[a-zA-Z0-9_~.-]+)+$`)
)

func ValidURL(s string) bool {
	if len(s) > 500 || !address.MatchString(s) {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

func ValidCommit(s string) bool { return commit.MatchString(s) }

func (e Entry) WebURL() string { return strings.TrimSuffix(e.Repository, ".git") }

func (e Entry) InstallURL() string {
	q := url.Values{"commit": {e.Commit}, "id": {e.ID}, "version": {e.Version}}
	return "quack://extensions/install?url=" + url.QueryEscape(e.Repository) + "&" + q.Encode()
}

// External requests carry no registry identity. Check the actual manifest and
// show the repository and permissions again before placing anything on disk.
func ParseInstall(raw string) (Entry, error) {
	var e Entry
	bad := errors.New("invalid Quack extension link")
	if len(raw) > 2048 || !strings.HasPrefix(raw, "quack://extensions/install?") || strings.Contains(raw, "#") {
		return e, bad
	}
	q, err := url.ParseQuery(strings.TrimPrefix(raw, "quack://extensions/install?"))
	if err != nil {
		return e, bad
	}
	for k, values := range q {
		if len(values) != 1 || values[0] == "" {
			return e, bad
		}
		switch k {
		case "url":
			e.Repository = values[0]
		case "commit":
			e.Commit = values[0]
		case "id":
			e.ID = values[0]
		case "version":
			e.Version = values[0]
		default:
			return e, bad
		}
	}
	if !ValidURL(e.Repository) || e.Commit != "" && !ValidCommit(e.Commit) || e.ID != "" && !extbridge.ValidID(e.ID) || e.Version != "" && !version.MatchString(e.Version) {
		return Entry{}, bad
	}
	return e, nil
}

func unsafe(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
}

func (e Entry) valid() bool {
	if !extbridge.ValidID(e.ID) || !version.MatchString(e.Version) || e.API < 1 || e.API > 9999 ||
		!ValidURL(e.Repository) || !ValidCommit(e.Commit) || e.Issues != "" && !ValidURL(e.Issues) ||
		len(e.Name) > 40 || strings.TrimSpace(e.Name) == "" || len(e.Description) > 2048 || len(e.Author) > 120 || len(e.License) > 120 ||
		len(e.Tag) > 80 || e.Stars < 0 || len(e.Categories) > 10 || len(e.Readme) > MaxReadme || len(e.ReadmeMarkdown) > MaxReadme || len(e.Screenshots) > 6 ||
		e.Icon != "" && !digest.MatchString(e.Icon) {
		return false
	}
	for _, v := range []string{e.Name, e.Description, e.Author, e.License, e.Tag} {
		if strings.ContainsFunc(v, unsafe) {
			return false
		}
	}
	for _, v := range e.Categories {
		if strings.TrimSpace(v) == "" || len(v) > 40 || strings.ContainsFunc(v, unsafe) {
			return false
		}
	}
	for _, v := range e.Screenshots {
		if !digest.MatchString(v) {
			return false
		}
	}
	for normal, hi := range e.Screenshots2x {
		if !slices.Contains(e.Screenshots, normal) || !digest.MatchString(hi) {
			return false
		}
	}
	return !strings.ContainsFunc(e.ReadmeMarkdown, func(r rune) bool {
		return r != '\n' && r != '\r' && r != '\t' && unsafe(r)
	}) && !strings.ContainsFunc(e.Readme, func(r rune) bool { return r != '\n' && unsafe(r) })
}

// Reject a broken refresh as a unit so it cannot evict a good disk cache.
func Parse(data []byte) (*Index, error) {
	var idx Index
	if len(data) > MaxBytes || !utf8.Valid(data) || json.Unmarshal(data, &idx) != nil || idx.Format != 1 || idx.Extensions == nil || len(idx.Extensions)+len(idx.Delisted) > 5000 {
		return nil, errors.New("invalid or unsupported registry")
	}
	seen := make(map[string]bool)
	for _, id := range idx.Delisted {
		if !extbridge.ValidID(id) || seen[id] {
			return nil, errors.New("invalid delisting")
		}
		seen[id] = true
	}
	for i, e := range idx.Extensions {
		if seen[e.ID] || !e.valid() {
			return nil, fmt.Errorf("invalid or duplicate entry %d", i+1)
		}
		seen[e.ID] = true
	}
	return &idx, nil
}

func Newer(next, old string) bool {
	if !version.MatchString(next) || !version.MatchString(old) {
		return false
	}
	a, b := strings.Split(next, "."), strings.Split(old, ".")
	for i, s := range a {
		x, _ := strconv.Atoi(s)
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

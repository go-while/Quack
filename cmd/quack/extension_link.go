package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/registry"
)

// %u in the desktop file also permits local file URLs.
func desktopPath(raw string) (string, error) {
	if !strings.HasPrefix(raw, "file:") {
		return raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host != "" && u.Host != "localhost" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return "", errors.New("invalid local file URL")
	}
	return u.Path, nil
}

// Prefer the most recently used local project that is still open. Only
// contact existing session owners, never open a project on a link's behalf.
func forwardInstall(ctx context.Context, raw string) bool {
	if _, err := registry.ParseInstall(raw); err != nil {
		return false
	}
	base, err := stateHome()
	if err != nil {
		return false
	}
	recent, _ := readRecent(filepath.Join(base, "quack"))
	for _, p := range recent {
		if p.remote {
			continue
		}
		lock, err := os.Open(filepath.Join(sessionDir(base, p.root), "lock"))
		if err != nil {
			continue
		}
		owner := windowOwner(lock)
		lock.Close()
		if owner.raise(ctx, raw) {
			return true
		}
	}
	return false
}

func (a *app) receiveInstall(raw string) {
	if _, err := registry.ParseInstall(raw); err != nil {
		return
	}
	x := &a.extensions
	if x.link != "" || x.pending != nil || x.stopFetch != nil {
		return
	}
	x.link = raw
	if a.welcome != nil {
		a.welcome.message = "Open a local project to review the extension link"
		a.paint = true
	}
}

func (a *app) reviewInstall() {
	x := &a.extensions
	if x.link == "" || a.welcome != nil || a.dialog != "" || a.picker != nil || a.naming != nil || a.treeMenu != nil || x.scanning != nil || !x.scanned {
		return
	}
	e, err := registry.ParseInstall(x.link)
	x.link = ""
	if err != nil {
		return
	}
	if a.remote != nil {
		a.message("Open the link in a local project")
		return
	}
	if x.catalog.delisted[e.ID] {
		a.notify(iconWarning, "This extension was delisted")
		return
	}
	if x.catalog.ctx == nil && a.win != nil {
		a.refreshRegistry()
	}
	target := e.Repository
	if e.Commit != "" {
		target += " · " + e.Commit
	}
	a.askMenu(choice(iconWarning, "Download from this external link?", nil),
		cancelChoice(), choice(iconExtension, "Download and review permissions", func() {
			if x.catalog.delisted[e.ID] {
				a.notify(iconWarning, "This extension was delisted")
				return
			}
			if e.Commit == "" {
				for _, current := range x.catalog.entries {
					if current.Repository == e.Repository && (e.ID == "" || e.ID == current.ID) && (e.Version == "" || e.Version == current.Version) {
						e = current.Entry
						break
					}
				}
			}
			a.installVersion(e)
		}), choice(iconRight, target, nil), choice(iconWarning, "Only continue if you trust this repository. Extensions run third-party code.", nil))
}

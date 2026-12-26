package main

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Servers rely on the editor to tell them about files that change on disk,
// or problems in files that aren't open would never go away.
type diskFiles struct {
	files map[string]diskStamp // by URI
	next  time.Time            // a slow walk waits longer for the next one
	off   bool
}

type diskStamp struct {
	modified time.Time
	size     int64
}

const maxDiskEntries = 200_000

var errTooManyFiles = errors.New("too many files to watch")

// Files that decide how a project builds, whatever their extension.
var buildFiles = map[string]string{
	"go.mod": "go", "go.sum": "go", "go.work": "go",
	"Cargo.toml": "rust", "Cargo.lock": "rust",
	"pyproject.toml": "python", "pyrightconfig.json": "python",
	"compile_commands.json": "cpp", "compile_flags.txt": "cpp", ".clangd": "cpp",
	"tsconfig.json": "typescript", "jsconfig.json": "typescript", "package.json": "typescript",
}

func (s *server) scanDisk(root, group string) (map[string]diskStamp, error) {
	files, entries := map[string]diskStamp{}, 0
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable or already gone
		}
		if entries++; entries > maxDiskEntries {
			return errTooManyFiles
		}
		name := e.Name()
		if e.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "target") {
				return filepath.SkipDir
			}
			return nil
		}
		if _, g := s.config.Language(name); g != group && buildFiles[name] != group && (s.config == nil || !slices.Contains(s.config.ProjectFiles, name)) {
			return nil
		}
		if info, err := e.Info(); err == nil {
			files[fileURI(path)] = diskStamp{info.ModTime(), info.Size()}
		}
		return nil
	})
	return files, err
}

// The first scan of a session only records what the server is about to load.
func (s *server) syncDisk(root, group string) error {
	d := &s.disk
	start := time.Now()
	if d.off || start.Before(d.next) {
		return nil
	}
	files, err := s.scanDisk(root, group)
	if err != nil {
		*d = diskFiles{off: true}
		return nil
	}
	d.next = time.Now().Add(10 * time.Since(start))
	prior := d.files
	d.files = files
	if prior == nil {
		return nil
	}
	const created, changed, deleted = 1, 2, 3
	var changes []map[string]any
	add := func(uri string, kind int) {
		changes = append(changes, map[string]any{"uri": uri, "type": kind})
	}
	for uri, stamp := range files {
		if old, ok := prior[uri]; !ok {
			add(uri, created)
		} else if old.size != stamp.size || !old.modified.Equal(stamp.modified) {
			add(uri, changed)
		}
	}
	for uri := range prior {
		if _, ok := files[uri]; !ok {
			add(uri, deleted)
		}
	}
	if len(changes) == 0 {
		return nil
	}
	return s.notify("workspace/didChangeWatchedFiles", map[string]any{"changes": changes})
}

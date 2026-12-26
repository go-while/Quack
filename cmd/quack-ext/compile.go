package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const (
	maxSources    = 16 << 20
	maxSourceFile = 2000
)

// A problem in an extension, for a person or an agent that fixes it.
type problem struct {
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

func (p problem) String() string {
	s := p.Message
	if p.File != "" {
		s = fmt.Sprintf("%s:%d:%d: %s", p.File, p.Line, p.Column, s)
	}
	if p.Fix != "" {
		s += "\n  fix: " + p.Fix
	}
	return s
}

type buildError []problem

func (e buildError) Error() string {
	var list []string
	for _, p := range e {
		list = append(list, p.String())
	}
	return strings.Join(list, "\n")
}

// Bundle an extension into one CommonJS file. Only files inside its folder and
// Quack's own modules can be imported.
func compile(dir, entry string) ([]byte, error) {
	// First make it absolute, since the current folder can be behind a link.
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return nil, err
	}
	inside := func(path string) bool {
		path, err := filepath.EvalSymlinks(path)
		if err != nil {
			return false
		}
		rel, err := filepath.Rel(root, path)
		return err == nil && filepath.IsLocal(rel)
	}
	refuse := func(text, note string) []api.Message {
		return []api.Message{{Text: text, Notes: []api.Note{{Text: note}}}}
	}
	guard := api.Plugin{Name: "quack", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(a api.OnResolveArgs) (r api.OnResolveResult, err error) {
			switch {
			case a.Kind == api.ResolveEntryPoint:
			case a.Path == "quack" || a.Path == "quack/test":
				r.Path, r.External = a.Path, true
			case !strings.HasPrefix(a.Path, "./") && !strings.HasPrefix(a.Path, "../"):
				r.Errors = refuse(fmt.Sprintf("Cannot import %q", a.Path), `Import from "quack" or a relative path. For a library, copy its source into the extension. Node modules are not available.`)
			}
			return r, nil
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*"}, func(a api.OnLoadArgs) (r api.OnLoadResult, err error) {
			if !inside(a.Path) {
				r.Errors = refuse("Cannot import a file outside the extension", "Copy the file into the extension's folder.")
			}
			return r, nil
		})
	}}
	r := api.Build(api.BuildOptions{
		AbsWorkingDir: root,
		EntryPoints:   []string{filepath.Join(root, filepath.FromSlash(entry))},
		Bundle:        true,
		Format:        api.FormatCommonJS,
		Target:        api.ES2017,
		Platform:      api.PlatformNeutral,
		Sourcemap:     api.SourceMapInline,
		// The sources are on disk. Leaving them out halves the bundle.
		SourcesContent: api.SourcesContentExclude,
		TsconfigRaw:    "{}",
		Outfile:        filepath.Join(root, "extension.js"),
		Plugins:        []api.Plugin{guard},
	})
	if len(r.Errors) > 0 {
		var list buildError
		for _, m := range r.Errors {
			p := problem{Code: "build", Message: m.Text}
			if m.Location != nil {
				p.File, p.Line, p.Column = m.Location.File, m.Location.Line, m.Location.Column+1
			}
			if len(m.Notes) > 0 {
				p.Fix = m.Notes[0].Text
			}
			list = append(list, p)
		}
		return nil, list
	}
	if len(r.OutputFiles) != 1 {
		return nil, errors.New("the build has no output")
	}
	return r.OutputFiles[0].Contents, nil
}

// A key that changes with any source file, the API or this program.
func sourceKey(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	sum := sha256.New()
	fmt.Fprintf(sum, "%d %s\n", extbridge.API, buildVersion())
	files, total := 0, int64(0)
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".ts", ".js", ".mjs", ".cjs", ".json", ".txt":
		default:
			return nil
		}
		f, err := root.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		files++
		total += info.Size()
		if files > maxSourceFile || total > maxSources {
			return errors.New("the extension has over 2,000 source files or 16 MiB of source")
		}
		fmt.Fprintf(sum, "%s %d\n", path, info.Size())
		_, err = io.Copy(sum, f)
		return err
	})
	return fmt.Sprintf("%x", sum.Sum(nil))[:32], err
}

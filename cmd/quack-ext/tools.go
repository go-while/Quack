package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/extensions/sdk"
	"github.com/QuackEditor/Quack/internal/extbridge"
)

// What the tools print, as text or with --json as one object.
type report struct {
	OK       bool         `json:"ok"`
	Types    string       `json:"types,omitempty"` // passed, failed or skipped
	Problems []problem    `json:"problems"`
	Tests    []testResult `json:"tests,omitempty"`
}

type testResult struct {
	Name   string   `json:"name"`
	OK     bool     `json:"ok"`
	Error  string   `json:"error,omitempty"`
	Log    []string `json:"log,omitempty"`
	Millis int64    `json:"ms"`
}

func (r *report) add(code string, err error) {
	var list buildError
	if errors.As(err, &list) {
		r.Problems = append(r.Problems, list...)
	} else if err != nil {
		p := problem{Code: code, Message: describe(err)}
		if m := stackLine.FindStringSubmatch(p.Message); m != nil {
			p.File = m[1]
			p.Line, _ = strconv.Atoi(m[2])
			p.Column, _ = strconv.Atoi(m[3])
		}
		r.Problems = append(r.Problems, p)
	}
}

// The first line of a stack that is in the extension.
var stackLine = regexp.MustCompile(`\(?((?:[\w.-]+/)*[\w.-]+\.ts):(\d+):(\d+)`)

func (r *report) print(w io.Writer, asJSON bool) int {
	r.OK = len(r.Problems) == 0
	for _, t := range r.Tests {
		r.OK = r.OK && t.OK
	}
	if asJSON {
		if r.Problems == nil {
			r.Problems = []problem{}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		enc.Encode(r)
	} else {
		for _, p := range r.Problems {
			fmt.Fprintln(w, p)
		}
		for _, t := range r.Tests {
			if t.OK {
				fmt.Fprintf(w, "ok    %s (%d ms)\n", t.Name, t.Millis)
			} else {
				fmt.Fprintf(w, "FAIL  %s\n      %s\n", t.Name, strings.ReplaceAll(strings.TrimSpace(t.Error), "\n", "\n      "))
				for _, line := range t.Log {
					fmt.Fprintln(w, "      log:", line)
				}
			}
		}
		switch r.Types {
		case "skipped":
			fmt.Fprintln(w, "Types not checked: install TypeScript in node_modules or on PATH")
		case "passed":
			fmt.Fprintln(w, "Types checked")
		}
		if r.OK {
			fmt.Fprintln(w, "OK")
		}
	}
	if r.OK {
		return 0
	}
	return 1
}

func readManifest(dir string, r *report) *extbridge.Manifest {
	m, err := extbridge.ReadManifest(dir)
	if err != nil {
		p := problem{Code: "manifest", Message: err.Error()}
		if errors.Is(err, fs.ErrNotExist) {
			p.Fix = "Run quack-ext new to start an extension"
		} else {
			p.File, p.Line, p.Column = extbridge.ManifestName, 1, 1
		}
		r.Problems = append(r.Problems, p)
		return nil
	}
	return m
}

func check(dir string) *report {
	r := new(report)
	m := readManifest(dir, r)
	if m == nil {
		return r
	}
	for _, text := range m.ServerConflicts() {
		r.Problems = append(r.Problems, problem{Code: "languageServers", File: extbridge.ManifestName, Line: 1, Column: 1, Message: text, Fix: "Remove it from languages"})
	}
	if m.Main == "" {
		return r
	}
	bundle, err := compile(dir, m.Main)
	if err != nil {
		r.add("build", err)
	} else {
		x := newMachine(m, "project", func(context.Context, string, json.RawMessage) (any, error) {
			return nil, extbridge.Errorf(extbridge.Failed, "activate can't use the editor")
		}, func(string, string) {})
		defer x.stop()
		if err := x.load(bundle, nil); err != nil {
			r.add("activate", err)
		} else {
			for _, v := range [][2]string{{"command", "commands.register(%q, { run })"}, {"view", "views.register(%q, { items })"}} {
				for _, id := range x.missing(v[0]) {
					r.Problems = append(r.Problems, problem{Code: v[0], File: extbridge.ManifestName, Line: 1, Column: 1,
						Message: fmt.Sprintf("The %s %q has no handler", v[0], id),
						Fix:     fmt.Sprintf("Call "+v[1]+" in activate, or remove the %s", id, v[0])})
				}
			}
		}
	}
	checkTypes(dir, r)
	return r
}

func findTypeScript(dir string) string {
	names := []string{"tsc"}
	if runtime.GOOS == "windows" {
		names = []string{"tsc.exe", "tsc.cmd"} // from bun and from npm
	}
	dir, err := filepath.Abs(dir)
	for err == nil {
		for _, name := range names {
			path := filepath.Join(dir, "node_modules", ".bin", name)
			if _, err := os.Stat(path); err == nil {
				return path
			}
		}
		if filepath.Dir(dir) == dir {
			break
		}
		dir = filepath.Dir(dir)
	}
	path, _ := exec.LookPath("tsc")
	return path
}

var typeError = regexp.MustCompile(`^(.+?)\((\d+),(\d+)\): error (TS\d+): (.*)$`)

func checkTypes(dir string, r *report) {
	tsc := findTypeScript(dir)
	if tsc == "" {
		r.Types = "skipped"
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, tsc, "--noEmit", "--pretty", "false", "-p", ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil {
		r.Types = "passed"
		return
	}
	r.Types = "failed"
	found := false
	for _, line := range strings.Split(string(out), "\n") {
		if m := typeError.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			row, _ := strconv.Atoi(m[2])
			column, _ := strconv.Atoi(m[3])
			r.Problems = append(r.Problems, problem{File: filepath.ToSlash(m[1]), Line: row, Column: column, Code: m[4], Message: m[5]})
			found = true
		}
	}
	if !found {
		r.Problems = append(r.Problems, problem{Code: "types", Message: strings.TrimSpace(string(out)) + " (" + err.Error() + ")"})
	}
}

// Each test runs in its own engine, so that none depends on another.
func runTests(dir string) *report {
	r := new(report)
	m := readManifest(dir, r)
	if m == nil || m.Main == "" { // no code to test
		return r
	}
	bundle, err := compile(dir, m.Main)
	if err != nil {
		r.add("build", err)
		return r
	}
	var files []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != dir && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
			return fs.SkipDir
		}
		if d.IsDir() && path != dir {
			if _, err := os.Stat(filepath.Join(path, extbridge.ManifestName)); err == nil {
				return fs.SkipDir // another extension, such as an example
			}
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".test.ts") {
			rel, err := filepath.Rel(dir, path)
			files = append(files, filepath.ToSlash(rel))
			return err
		}
		return nil
	})
	if err != nil {
		r.add("tests", err)
		return r
	}
	if len(files) == 0 {
		r.Problems = append(r.Problems, problem{Code: "tests", Message: "There are no tests", Fix: `Add src/main.test.ts and import { test } from "quack/test"`})
		return r
	}
	for _, file := range files {
		tests, err := compile(dir, file)
		if err != nil {
			r.add("build", err)
			continue
		}
		for i, count := 0, 1; i < count; i++ {
			var log []string
			x := newMachine(m, "project", nil, func(level, text string) { log = append(log, level+" "+text) })
			if err := x.load(bundle, tests); err != nil {
				r.add("load", err)
				x.stop()
				break
			}
			v, _ := x.function(x.testing, "count")()
			if count = int(v.ToInteger()); count == 0 {
				r.Problems = append(r.Problems, problem{Code: "tests", File: file, Line: 1, Column: 1, Message: "The file has no tests"})
				x.stop()
				break
			}
			names, _ := x.function(x.testing, "names")()
			t := testResult{Name: strings.Split(names.String(), "\n")[i]}
			start := time.Now()
			err := x.runTest(i)
			t.Millis = time.Since(start).Milliseconds()
			if t.OK = err == nil; !t.OK {
				t.Error = describe(err)
				t.Log = log
			}
			r.Tests = append(r.Tests, t)
		}
	}
	return r
}

const testLimit = 10 * time.Second

func (m *machine) runTest(i int) error {
	defer m.stop()
	result := make(chan error, 2)
	err := m.guard(func() error {
		v, err := m.function(m.testing, "start")(i)
		if err == nil {
			m.settle(v, func(_ json.RawMessage, err error) { result <- err })
		}
		return err
	})
	if err != nil {
		return err
	}
	limit := time.After(testLimit)
	for {
		select {
		case err := <-result:
			return err
		default:
		}
		select {
		case job := <-m.jobs:
			job()
		case err := <-result:
			return err
		case <-m.ctx.Done():
			return m.broken
		case <-limit:
			return errors.New("the test took over 10 seconds")
		}
	}
}

func writeTypes(dir string) error {
	return copyFiles(sdk.Types, ".", filepath.Join(dir, ".quack"), nil)
}

func copyFiles(from fs.FS, base, to string, change func([]byte) []byte) error {
	return fs.WalkDir(from, base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(filepath.FromSlash(base), filepath.FromSlash(path))
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		b, err := fs.ReadFile(from, path)
		if err != nil {
			return err
		}
		if change != nil {
			b = change(b)
		}
		return os.WriteFile(filepath.Join(to, rel), b, 0o644)
	})
}

var notID = regexp.MustCompile(`[^a-z0-9]+`)

func create(dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if list, err := os.ReadDir(dir); err == nil && len(list) > 0 {
		return fmt.Errorf("%s is not empty", dir)
	}
	name := strings.Trim(notID.ReplaceAllString(strings.ToLower(filepath.Base(dir)), "-"), "-")
	if name == "" || name[0] < 'a' {
		name = "extension"
	}
	name = strings.Trim(name[:min(len(name), 40)], "-")
	err = copyFiles(sdk.Template, "template", dir, func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("NAME"), []byte(name)) })
	if err != nil {
		return err
	}
	return writeTypes(dir)
}

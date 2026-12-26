package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Writes each message that it gets as a problem of the open file.
func TestExtensionServerProcess(t *testing.T) {
	if os.Getenv("QUACK_EXTENSION_EXE") == "" {
		return
	}
	r := bufio.NewReader(os.Stdin)
	s := server{in: os.Stdout}
	var seen []serverDiagnostic
	for {
		m, err := readMessage(r)
		if err != nil {
			os.Exit(1)
		}
		text := string(m.Params)
		switch m.Method {
		case "initialize":
			s.send(map[string]any{"id": m.ID, "result": map[string]any{"capabilities": struct{}{}}})
			s.send(map[string]any{"id": 1, "method": "workspace/configuration", "params": map[string]any{"items": []any{
				map[string]string{"section": "pond.depth"}, map[string]string{"section": "other"}, struct{}{}}}})
		case "shutdown":
			s.send(map[string]any{"id": m.ID, "result": nil})
		case "exit":
			os.Exit(0)
		case "":
			text = "configuration " + string(m.Result)
		}
		seen = append(seen, serverDiagnostic{Diagnostic: lspbridge.Diagnostic{Severity: 1, Message: m.Method + " " + text}})
		if m.Method == "textDocument/didOpen" {
			var p struct{ TextDocument struct{ URI string } }
			json.Unmarshal(m.Params, &p)
			s.notify("textDocument/publishDiagnostics", map[string]any{"uri": p.TextDocument.URI, "diagnostics": seen})
		}
	}
}

func TestExtensionServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell launcher")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("QUACK_EXTENSION_EXE", os.Args[0])
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	script := "#!/bin/sh\nexec \"$QUACK_EXTENSION_EXE\" -test.run=^TestExtensionServerProcess$\n"
	for _, name := range []string{"pondls", "pyright-langserver"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	input, send := io.Pipe()
	output, reply := io.Pipe()
	defer send.Close()
	defer output.Close()
	go func() {
		defer reply.Close()
		defer input.Close()
		p := project{root: dir}
		p.serve(input, reply, 10*time.Second)
	}()
	enc, dec := json.NewEncoder(send), json.NewDecoder(output)
	revision := uint64(0)
	ask := func(name string, s *lspbridge.Server) (events []lspbridge.ServerStatus, problems string) {
		t.Helper()
		revision++
		if err := enc.Encode(lspbridge.Request{Action: lspbridge.Diagnostics, Name: name, Text: "x", Revision: revision, WatchServer: true, Server: s}); err != nil {
			t.Fatal(err)
		}
		for answered := false; !answered || len(events) > 0 && problems == ""; {
			var r lspbridge.Reply
			if err := dec.Decode(&r); err != nil {
				t.Fatal(err)
			}
			switch {
			case r.Server != nil:
				events = append(events, *r.Server)
			case r.Report != nil:
				if r.Report.Revision != revision {
					continue
				}
				for _, d := range r.Report.Items {
					problems += d.Message + "\n"
				}
			default:
				if answered = true; r.Error != "" {
					t.Fatal(r.Error)
				}
			}
		}
		return events, problems
	}
	pond := lspbridge.Server{
		Group: "test.pond/pondls", Title: "Pond Server", Command: []string{"pondls", "--stdio"},
		Languages: map[string][]string{"pond": {".pond"}},
		Options:   json.RawMessage(`{"ducks":2}`), Settings: json.RawMessage(`{"pond":{"depth":3}}`),
	}
	events, problems := ask("a.pond", &pond)
	if len(events) != 2 || events[1].State != lspbridge.Running || events[1].Name != "Pond Server" || events[1].Group != pond.Group || strings.Join(events[1].Args, " ") != "--stdio" {
		t.Fatal("wrong server", events)
	}
	for _, want := range []string{
		`"initializationOptions":{"ducks":2}`, `"configuration":true`, `"languageId":"pond"`,
		`workspace/didChangeConfiguration {"settings":{"pond":{"depth":3}}}`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("the server did not get %s in\n%s", want, problems)
		}
	}
	if events, _ := ask("a.pond", &pond); len(events) != 0 {
		t.Fatal("started again without a change", events)
	}
	changed := pond
	changed.Settings = json.RawMessage(`{"pond":{"depth":4}}`)
	if events, problems := ask("a.pond", &changed); len(events) != 2 || !strings.Contains(problems, `"depth":4`) {
		t.Fatal("kept the old settings", events)
	}
	// An extension can't take over a language that Quack supports itself.
	changed.Languages = map[string][]string{"python": {".py"}}
	if events, problems := ask("a.py", &changed); len(events) != 2 || events[1].Name != "pyright-langserver" || strings.Contains(problems, "depth") {
		t.Fatal("replaced a built-in server", events)
	}
}

func TestServerSettings(t *testing.T) {
	s := server{config: &lspbridge.Server{Settings: json.RawMessage(`{"a":{"b":{"c":1}},"x.y":2}`)}}
	for section, want := range map[string]string{"": `{"a":{"b":{"c":1}},"x.y":2}`, "a.b": `{"c":1}`, "a.b.c": "1", "x.y": "2", "a.z": "", "a.b.c.d": "", "z": ""} {
		if got := string(s.setting(section)); got != want {
			t.Errorf("%q is %s, not %s", section, got, want)
		}
	}
}

func TestExtensionProjectFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.pond", "pond.toml", "a.go", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := server{config: &lspbridge.Server{Group: "test.pond/p", Languages: map[string][]string{"pond": {".pond"}}, ProjectFiles: []string{"pond.toml"}}}
	files, err := s.scanDisk(root, s.config.Group)
	if err != nil || len(files) != 2 {
		t.Fatal("expected the source and the project file", files, err)
	}
}

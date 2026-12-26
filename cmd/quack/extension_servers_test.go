package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const serverExtension = `{"id":"test.pond","name":"Pond","version":"1.0.0","api":1,"languageServers":{"ls":{
	"title":"Pond Server","command":["pondls","--stdio"],"languages":{"pond":[".txt",".py"]}}}}`

func TestExtensionServerApproval(t *testing.T) {
	a := manifestApp(t, serverExtension)
	prepareStatusPainter(a)
	now := time.Now()
	a.tickDiagnostics(now)
	a.prefs.EnableLSP, a.TrustLSP = true, true
	defer a.stopLSP()
	a.tickDiagnostics(now)
	if a.lsp != nil || !a.needsTrust() {
		t.Fatal("the trust of a project must not cover the extension")
	}
	if l := a.serverLayout(); l.title != "Pond Server" || l.action != "Allow…" {
		t.Fatal(l.title, l.action)
	}
	if _, group := a.language("x.py"); group != "python" || len(a.extensions.problems) != 1 {
		t.Fatal("took over a built-in server", group, a.extensions.problems)
	}
	a.chooseServerAction(serverRetry)
	if text := strings.Join(menuNames(a), "|"); !strings.Contains(text, "Run “pondls --stdio”") || strings.Contains(text, "Show messages") {
		t.Fatal(text)
	}
	if a.lspAvailable() {
		t.Fatal("allowed without an answer")
	}
	pickMenu(t, a, "Allow Pond in this project")
	a.tickDiagnostics(now)
	c := a.lsp
	if c == nil {
		t.Fatal("not started after the approval")
	}
	var requests bytes.Buffer
	c.input, c.replies = json.NewEncoder(&requests), make(chan lspbridge.Reply, 1)
	c.replies <- lspbridge.Reply{}
	a.tickDiagnostics(c.diagnostics.due)
	for range c.diagnostics.pending {
	}
	var q lspbridge.Request
	must(t, json.NewDecoder(&requests).Decode(&q))
	if q.Server == nil || q.Server.Group != "test.pond/ls" || strings.Join(q.Server.Command, " ") != "pondls --stdio" {
		t.Fatalf("%+v", q.Server)
	}
	problem := func() {
		a.session.problems.update(&lspbridge.ProjectReport{Group: "test.pond/ls", Files: map[string][]lspbridge.Diagnostic{"a.txt": {{Severity: 1, Message: "deep"}}}})
	}
	problem()
	a.scanExtensions()
	waitExtensions(t, a, "the scan", func() bool { return a.extensions.scanning == nil })
	if a.lsp != c || len(a.session.problems.shown) != 1 {
		t.Fatal("a reload without changes stopped the server")
	}

	// Another command needs another approval.
	dir, err := configFile("extensions/test")
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "quack.json"), []byte(strings.Replace(serverExtension, "--stdio", "--other", 1)), 0o600))
	a.scanExtensions()
	waitExtensions(t, a, "the scan", func() bool { return a.extensions.scanning == nil })
	if a.lsp != nil || a.lspAvailable() || len(a.session.problems.shown) != 0 {
		t.Fatal("kept a server that the user has not seen")
	}

	x := a.extensions.installed[0]
	a.allowExtension(x)
	a.serveWith("a.txt")
	a.languageClient()
	problem()
	a.disallowExtension(x)
	if a.lsp != nil || a.lspAvailable() || len(a.session.problems.shown) != 0 {
		t.Fatal("still runs without an approval")
	}
	if a.extensions.client != nil {
		t.Fatal("started the extension host")
	}
}

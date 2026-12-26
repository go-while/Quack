package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const packageManifest = `{"id":"test.pond","name":"Pond","version":"1.0.0","api":1,"main":"main.ts","commands":{"swim":{"title":"Swim"}},"permissions":{"documents":"read"}}`

// A repository that the installer may read from disk.
func packageRepo(t *testing.T) (address string, commit func(files map[string]string) string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	oldProtocols, oldTool := packageProtocols, extensionTool
	packageProtocols += ":file"
	extensionTool = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "bundle" {
			b, err := os.ReadFile(filepath.Join(args[1], args[2]))
			if err == nil && strings.Contains(string(b), "broken") {
				err = errors.New("main.ts:1:1: broken")
			}
			return "", err
		}
		return "", nil
	}
	t.Cleanup(func() { packageProtocols, extensionTool = oldProtocols, oldTool })
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Duck", "-c", "user.email=duck@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(args, string(b))
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "-q")
	path := filepath.ToSlash(dir)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "file://" + path, func(files map[string]string) string {
		t.Helper()
		for name, text := range files {
			full := filepath.Join(dir, filepath.FromSlash(name))
			must(t, os.MkdirAll(filepath.Dir(full), 0o755))
			must(t, os.WriteFile(full, []byte(text), 0o600))
		}
		git("add", "-A")
		git("commit", "-q", "-m", "change")
		return git("rev-parse", "HEAD")
	}
}

func waitPackage(t *testing.T, a *app) {
	t.Helper()
	waitExtensions(t, a, "the download", func() bool { return a.extensions.stopFetch == nil })
}

func stages(t *testing.T) (list []string) {
	base, err := configFile("extensions")
	must(t, err)
	list, _ = filepath.Glob(filepath.Join(base, packagePrefix+"*"))
	return list
}

func TestExtensionInstall(t *testing.T) {
	a := extensionApp(t)
	address, commit := packageRepo(t)
	first := commit(map[string]string{"quack.json": packageManifest, "main.ts": "one", "src/deep/x.ts": "x\n", ".gitattributes": "* text eol=crlf\n"})
	installed := func() *installedExtension { return a.extensions.byID("test.pond") }
	settle := func() {
		t.Helper()
		waitExtensions(t, a, "the change", func() bool { return a.extensions.scanning == nil })
	}

	a.installExtension(address)
	waitPackage(t, a)
	text := strings.Join(menuNames(a), "|")
	for _, want := range []string{"Install Pond", address, "Version 1.0.0 · commit " + first[:8], "Read open documents"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no %q in %q", want, text)
		}
	}
	if installed() != nil {
		t.Fatal("installed without asking")
	}
	press(a, "Return", 0) // Cancel is first
	waitExtensions(t, a, "the cleanup", func() bool { return len(stages(t)) == 0 })

	a.installExtension(address)
	waitPackage(t, a)
	pickMenu(t, a, "Install Pond")
	settle()
	x := installed()
	if x == nil || x.source != (extensionSource{address, first}) || a.extensionAllowed(x) || len(stages(t)) != 0 {
		t.Fatalf("%+v %v %v", x, a.notice, stages(t))
	}
	if b, _ := os.ReadFile(filepath.Join(x.dir, "src", "deep", "x.ts")); string(b) != "x\n" {
		t.Fatalf("Git changed the file: %q", b)
	}
	if _, err := os.Stat(filepath.Join(x.dir, ".git")); err == nil {
		t.Fatal("kept the repository")
	}
	a.allowExtension(x)

	a.installExtension(address)
	waitPackage(t, a)
	if a.picker != nil || !strings.Contains(a.notice, "up to date") {
		t.Fatal(a.notice)
	}

	// A broken update leaves the working version.
	commit(map[string]string{"main.ts": "broken"})
	a.installExtension(address)
	waitPackage(t, a)
	if a.picker != nil || !strings.Contains(a.notice, "broken") {
		t.Fatal(a.notice)
	}

	more := strings.NewReplacer(`"1.0.0"`, `"1.1.0"`, `"documents":"read"`, `"documents":"edit"`).Replace(packageManifest)
	second := commit(map[string]string{"quack.json": more, "main.ts": "two"})
	a.installExtension(address)
	a.open("b.txt") // the user goes on, so it must not take the focus
	waitPackage(t, a)
	if a.picker != nil || a.extensions.pending == nil {
		t.Fatal("took the focus")
	}
	a.runExtensionCommand(command{id: finishInstall})
	if text := strings.Join(menuNames(a), "|"); !strings.Contains(text, "Now version 1.0.0 · commit "+first[:8]) || a.picker.title.label != "Update Pond?" {
		t.Fatal(text)
	}
	pickMenu(t, a, "Update Pond")
	settle()
	x = installed()
	if b, _ := os.ReadFile(filepath.Join(x.dir, "main.ts")); string(b) != "two" || x.source.Commit != second || a.extensionAllowed(x) {
		t.Fatal(string(b), x.source)
	}

	a.allowExtension(x)
	a.askUninstall(x)
	pickMenu(t, a, "Uninstall Pond")
	settle()
	if _, err := os.Stat(x.dir); installed() != nil || err == nil || a.Extensions["test.pond"] != "" || len(stages(t)) != 0 {
		t.Fatal("still installed", a.notice)
	}
}

// The same ID from somewhere else must not take over the rights and logins.
func TestExtensionInstallOtherSource(t *testing.T) {
	a := extensionApp(t)
	address, commit := packageRepo(t)
	commit(map[string]string{"quack.json": strings.ReplaceAll(packageManifest, "test.pond", a.extensions.installed[0].ID), "main.ts": ""})
	a.installExtension(address)
	waitPackage(t, a)
	if a.picker != nil || !strings.Contains(a.notice, "somewhere else") {
		t.Fatal(a.notice)
	}
	x := *a.extensions.installed[0]
	a.allowExtension(&x)
	if x.source.URL = "https://example.com/a"; a.extensionAllowed(&x) {
		t.Fatal("a copy from Git has the rights of a folder")
	}
	a.allowExtension(&x)
	if x.source.URL = "https://example.com/b"; a.extensionAllowed(&x) {
		t.Fatal("another address has the same rights")
	}
}

func TestExtensionInstallCancel(t *testing.T) {
	a := extensionApp(t)
	_, _ = packageRepo(t)
	fetched := make(chan func(*app), 1)
	ctx, stop := context.WithCancelCause(context.Background())
	a.extensions.fetched, a.extensions.stopFetch = fetched, stop
	a.runExtensionCommand(command{id: cancelExtensions})
	if _, err := fetchPackage(ctx, "file:///nowhere"); !errors.Is(err, errPackageCancelled) || len(stages(t)) != 0 {
		t.Fatal(err)
	}
}

func TestPackageURL(t *testing.T) {
	for _, s := range []string{"https://example.com/a/b.git", "https://example.com:8443/a", "ssh://git@example.com/a", "git@example.com:a/b.git", "deploy_user@host:repo"} {
		if err := checkPackageURL(s); err != nil {
			t.Error(s, err)
		}
	}
	for _, s := range []string{"", "a/b", "/tmp/x", "http://example.com/a", "file:///tmp/a", "ext::sh -c x", "git://example.com/a", "--upload-pack=x", "-x@host:a", "git@-host:a", "git@host:-a",
		"ssh://-oProxyCommand=x/a", "ssh://-x@host/a", "https://token@example.com/a", "https://a:b@example.com/a", "ssh://a:b@example.com/a", "https://example.com", "https://example.com/a?b=c", "https://example.com/a b", "https://example.com/a\nb"} {
		if checkPackageURL(s) == nil {
			t.Error("accepted ", s)
		}
	}
}

func TestPackageFiles(t *testing.T) {
	row := func(mode, kind string, size int, name string) string {
		return fmt.Sprintf("%s %s %s %7d\t%s\x00", mode, kind, strings.Repeat("a", 40), size, name)
	}
	good := row("100644", "blob", 5, "a file.ts") + row("100755", "blob", 0, "src/b.ts")
	if list, err := listPackage([]byte(good)); err != nil || len(list) != 2 || list[0].name != "a file.ts" || list[0].size != 5 {
		t.Fatal(list, err)
	}
	for name, tree := range map[string]string{
		"empty": "", "link": row("120000", "blob", 5, "a"), "submodule": "160000 commit " + strings.Repeat("a", 40) + "       -\ta\x00",
		"outside": row("100644", "blob", 5, "../a"), "absolute": row("100644", "blob", 5, "/a"), "backslash": row("100644", "blob", 5, `..\a`),
		"stream": row("100644", "blob", 5, "a:b"), "line": row("100644", "blob", 5, "a\nb"), "big": row("100644", "blob", maxPackageBytes+1, "a"),
		"many": strings.Repeat(row("100644", "blob", 0, "a"), maxPackageFiles+1),
	} {
		if list, err := listPackage([]byte(tree)); err == nil {
			t.Error("accepted ", name, len(list))
		}
	}
}

// A config that can't be written must not lose the version in use.
func TestExtensionInstallRollback(t *testing.T) {
	extensionApp(t)
	address, commit := packageRepo(t)
	commit(map[string]string{"quack.json": packageManifest, "main.ts": "one"})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p, err := fetchPackage(ctx, address)
	must(t, err)
	must(t, p.install())
	commit(map[string]string{"main.ts": "two"})
	p, err = fetchPackage(ctx, address)
	must(t, err)
	path, err := configFile(extensionsFile)
	must(t, err)
	saved, err := os.ReadFile(path)
	must(t, err)
	// Someone else took the ID meanwhile.
	must(t, os.WriteFile(path, []byte(strings.ReplaceAll(string(saved), address, "https://example.com/other")), 0o600))
	if p.install() == nil {
		t.Fatal("replaced an extension from somewhere else")
	}
	s := scanExtensions()
	for _, x := range s.installed {
		if x.ID == "test.pond" {
			if b, _ := os.ReadFile(filepath.Join(x.dir, "main.ts")); string(b) != "one" {
				t.Fatal(string(b))
			}
			return
		}
	}
	t.Fatal("lost it", extbridge.ManifestName)
}

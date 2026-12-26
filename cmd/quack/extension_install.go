package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/registry"
)

// Extensions from Git are a copy of one commit. They only change when the user
// asks for an update. A repository has no way to run anything here: Git gets
// the objects without a checkout, and Quack writes the files itself.
const (
	maxPackageFiles = 2000
	maxPackageBytes = 10 << 20
	maxPackageFetch = 64 << 20 // what Git downloads for them
	packageTimeout  = 3 * time.Minute
	packagePrefix   = ".new-" // the scan leaves these folders out
)

// Tests also allow file.
var packageProtocols = "https:ssh"

// Where an extension comes from, by its ID in extensionsFile.
type extensionSource struct {
	URL    string
	Commit string
}

func (s extensionSource) short() string { return s.Commit[:min(8, len(s.Commit))] }

// A download that waits for the user's approval.
type extensionPackage struct {
	*extbridge.Manifest
	extensionSource
	stage string // holds the files, and the old ones for a moment
}

func (p *extensionPackage) files() string { return filepath.Join(p.stage, "files") }

var scpAddress = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9.-]*:[^-:\s][^\s]*$`)

func checkPackageURL(s string) error {
	refused := errors.New("Enter an address like https://example.com/name/extension.git")
	if len(s) > 500 || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return refused
	}
	if !strings.Contains(s, "://") {
		if scpAddress.MatchString(s) {
			return nil
		}
		return refused
	}
	u, err := url.Parse(s)
	if err != nil || u.RawQuery != "" || u.Fragment != "" || !slices.Contains(strings.Split(packageProtocols, ":"), u.Scheme) {
		return refused
	}
	if u.Scheme != "file" && (u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-")) || strings.Trim(u.Path, "/") == "" {
		return refused
	}
	if _, secret := u.User.Password(); secret || u.Scheme == "https" && u.User != nil {
		return errors.New("Leave the login out of the address. Git's credential helper can provide it")
	}
	if strings.HasPrefix(u.User.Username(), "-") {
		return refused
	}
	return nil
}

func packageGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	// An empty folder has no hooks.
	args = append([]string{"-c", "core.hooksPath=" + filepath.Join(filepath.Dir(dir), "hooks"), "-c", "gc.auto=0", "-c", "maintenance.auto=false"}, args...)
	cmd := gitCommand(ctx, filepath.Dir(dir), args...)
	cmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL="+packageProtocols, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never",
		"GIT_ASKPASS=", "SSH_ASKPASS=quack-does-not-ask", "SSH_ASKPASS_REQUIRE=force")
	cmd.Env = slices.DeleteFunc(cmd.Env, func(s string) bool {
		name, _, _ := strings.Cut(s, "=")
		return name == "GIT_DIR" || name == "GIT_WORK_TREE" || name == "GIT_INDEX_FILE" || name == "GIT_TEMPLATE_DIR"
	})
	cancelGitChildren(cmd)
	var problem lastOutput
	cmd.Stderr = &problem
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if text := problem.last(); err != nil && text != "" {
		return nil, errors.New(strings.TrimPrefix(text, "fatal: "))
	}
	return out, err
}

// Runs in a worker. The caller removes the stage once it has no use for it.
func fetchPackage(ctx context.Context, address string) (p *extensionPackage, err error) {
	return fetchVersion(ctx, registry.Entry{Repository: address})
}

func fetchVersion(ctx context.Context, want registry.Entry) (p *extensionPackage, err error) {
	address := want.Repository
	if want.Commit != "" && !registry.ValidCommit(want.Commit) {
		return nil, errors.New("Invalid extension commit")
	}
	if err := checkPackageURL(address); err != nil {
		return nil, err
	}
	base, err := configFile("extensions")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, err
	}
	removeOldStages(base)
	stage, err := os.MkdirTemp(base, packagePrefix+"*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(stage)
		}
	}()
	ctx, cancel := context.WithTimeoutCause(ctx, packageTimeout, errors.New("The download took too long"))
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	repo := filepath.Join(stage, "git")
	go func() {
		for ctx.Err() == nil {
			if folderBytes(repo) > maxPackageFetch {
				stop(fmt.Errorf("The repository is over %d MiB", maxPackageFetch>>20))
			}
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()
	ref := "HEAD"
	if want.Commit != "" {
		// Fetch only the registered object, including when the branch has advanced.
		if _, err := packageGit(ctx, repo, "init", "--quiet", "--bare", "--template=", repo); err != nil {
			return nil, err
		}
		if _, err := packageGit(ctx, repo, "--git-dir="+repo, "fetch", "--quiet", "--no-tags", "--depth=1", "--", address, want.Commit); err != nil {
			return nil, err
		}
		ref = "FETCH_HEAD"
	} else if _, err := packageGit(ctx, repo, "clone", "--quiet", "--bare", "--depth=1", "--single-branch", "--no-tags", "--template=", "--", address, repo); err != nil {
		return nil, err
	}
	head, err := packageGit(ctx, repo, "--git-dir="+repo, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return nil, errors.New("The repository has no commits")
	}
	p = &extensionPackage{extensionSource: extensionSource{address, strings.TrimSpace(string(head))}, stage: stage}
	if want.Commit != "" && want.Commit != p.Commit {
		return nil, errors.New("The download did not match the requested commit")
	}
	if err := writePackage(ctx, repo, p.Commit, p.files()); err != nil {
		return nil, err
	}
	os.RemoveAll(repo)
	p.Manifest, err = extbridge.ReadManifest(p.files())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("The repository has no " + extbridge.ManifestName + " at its top")
	}
	if err != nil {
		return nil, fmt.Errorf("%s · %w", extbridge.ManifestName, err)
	}
	if want.ID != "" && p.ID != want.ID || want.Version != "" && p.Version != want.Version {
		return nil, errors.New("The extension ID or version did not match the request")
	}
	return p, buildPackage(ctx, p)
}

func removeOldStages(base string) {
	list, _ := os.ReadDir(base)
	for _, e := range list {
		// Another window can be using a new one.
		if info, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), packagePrefix) && time.Since(info.ModTime()) > 24*time.Hour {
			os.RemoveAll(filepath.Join(base, e.Name()))
		}
	}
}

func folderBytes(dir string) (n int64) {
	filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			if info, err := e.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

type packageFile struct {
	name, object string
	size         int64
}

// Check everything before writing anything.
func listPackage(tree []byte) (list []packageFile, err error) {
	total := int64(0)
	for line := range strings.SplitSeq(strings.TrimSuffix(string(tree), "\x00"), "\x00") {
		about, name, _ := strings.Cut(line, "\t")
		f := strings.Fields(about) // mode, type, object and size
		if len(f) != 4 {
			return nil, errors.New("The repository is empty")
		}
		switch {
		case f[0] == "120000":
			return nil, fmt.Errorf("%s is a link, which extensions can't have", extensionText(name, 100))
		case f[1] != "blob":
			return nil, fmt.Errorf("%s is a submodule, which extensions can't have", extensionText(name, 100))
		case !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:") || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }):
			return nil, fmt.Errorf("%s is not a safe file name", extensionText(name, 100))
		}
		size, err := strconv.ParseInt(f[3], 10, 64)
		if err != nil {
			return nil, err
		}
		if total += size; total > maxPackageBytes {
			return nil, fmt.Errorf("The extension is over %d MiB", maxPackageBytes>>20)
		}
		if list = append(list, packageFile{name, f[2], size}); len(list) > maxPackageFiles {
			return nil, fmt.Errorf("The extension has over %d files", maxPackageFiles)
		}
	}
	return list, nil
}

func writePackage(ctx context.Context, repo, commit, dir string) error {
	tree, err := packageGit(ctx, repo, "--git-dir="+repo, "ls-tree", "-r", "-l", "-z", "--full-tree", commit)
	if err != nil {
		return err
	}
	list, err := listPackage(tree)
	if err != nil {
		return err
	}
	var names bytes.Buffer
	for _, f := range list {
		names.WriteString(f.object + "\n")
	}
	cmd := gitCommand(ctx, filepath.Dir(repo), "--git-dir="+repo, "cat-file", "--batch")
	cmd.Stdin = &names
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	defer out.Close()
	r := bufio.NewReader(out)
	for _, f := range list {
		header, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if header != fmt.Sprintf("%s blob %d\n", f.object, f.size) {
			return errors.New("Git could not read " + extensionText(f.name, 100))
		}
		path := filepath.Join(dir, filepath.FromSlash(f.name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		// Two names can be the same file where case doesn't count.
		w, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, err = io.CopyN(w, r, f.size)
		if e := w.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		if _, err := r.ReadByte(); err != nil { // the line end after it
			return err
		}
	}
	return nil
}

// Find mistakes before the user agrees to anything.
func buildPackage(ctx context.Context, p *extensionPackage) error {
	if p.Main == "" {
		return nil
	}
	_, err := extensionTool(ctx, "bundle", p.files(), p.Main, filepath.Join(p.stage, "test.js"))
	return err
}

var extensionTool = func(ctx context.Context, args ...string) (string, error) {
	cmd, err := extensionHost(ctx)
	if err != nil {
		return "", err
	}
	cmd.Args = append(cmd.Args[:1:1], args...)
	b, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(b))
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if err != nil && text != "" {
		first, _, _ := strings.Cut(text, "\n")
		return "", errors.New(strings.TrimPrefix(first, "quack-ext: "))
	}
	return text, err
}

// Put the files in place. Runs in a worker.
func (p *extensionPackage) install() error {
	base, err := configFile("extensions")
	if err != nil {
		return err
	}
	dir, old := filepath.Join(base, p.ID), filepath.Join(p.stage, "old")
	moved, placed := false, false
	err = saveExtensionConfig(func(config *extensionConfig) error {
		if from, ok := config.Installed[p.ID]; ok && from.URL != p.URL {
			return errors.New(p.ID + " is registered to another source · Uninstall it first")
		}
		if _, err := os.Lstat(dir); err == nil {
			if config.Installed[p.ID].URL != p.URL {
				return errors.New(p.ID + " is already installed from somewhere else · Uninstall it first")
			}
			if err := os.Rename(dir, old); err != nil {
				return err
			}
			moved = true
		}
		if err := os.Rename(p.files(), dir); err != nil {
			return err
		}
		placed = true
		if config.Installed == nil {
			config.Installed = make(map[string]extensionSource)
		}
		config.Installed[p.ID] = p.extensionSource
		return nil
	})
	if err != nil {
		if placed {
			os.Rename(dir, p.files())
		}
		if moved {
			if e := os.Rename(old, dir); e != nil {
				return fmt.Errorf("%w · The old version is in %s", err, old)
			}
		}
	}
	os.RemoveAll(p.stage)
	return err
}

func uninstallPackage(id string) error {
	base, err := configFile("extensions")
	if err != nil {
		return err
	}
	// Another extension with this ID must not find its logins.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := extensionTool(ctx, "forget", id); err != nil {
		return err
	}
	return saveExtensionConfig(func(config *extensionConfig) error {
		if _, ok := config.Installed[id]; !ok {
			return errors.New(id + " was not installed from Git")
		}
		// Move it first, so that no half of it stays in use.
		stage, err := os.MkdirTemp(base, packagePrefix+"*")
		if err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(base, id), filepath.Join(stage, "old")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			os.RemoveAll(stage)
			return err
		}
		delete(config.Installed, id)
		os.RemoveAll(stage)
		return nil
	})
}

func (a *app) installExtension(address string) {
	a.installVersion(registry.Entry{Repository: strings.TrimSpace(address)})
}

func (a *app) installVersion(want registry.Entry) {
	x := &a.extensions
	address := want.Repository
	if err := checkPackageURL(address); err != nil {
		a.notify(iconWarning, err.Error())
		return
	}
	if x.stopFetch != nil {
		a.message("Another extension is still downloading")
		return
	}
	a.discardPackage()
	ctx, stop := context.WithCancelCause(context.Background())
	x.stopFetch = stop
	fetched := make(chan func(*app), 1)
	x.fetched = fetched
	origin := a.extensionOrigin()
	a.message("Downloading the extension…")
	go func() {
		p, err := fetchVersion(ctx, want)
		fetched <- func(a *app) { a.packageFetched(p, err, origin) }
		postWake()
	}()
}

var errPackageCancelled = errors.New("The download was cancelled")

func (a *app) packageFetched(p *extensionPackage, err error, origin extensionOrigin) {
	x := &a.extensions
	if err != nil {
		a.notify(iconWarning, "Could not install the extension · "+extensionText(err.Error(), 200))
		return
	}
	x.pending = p
	if old := x.byID(p.ID); old != nil {
		if old.source.URL != p.URL {
			a.discardPackage()
			a.notify(iconWarning, old.Name+" is already installed from somewhere else")
			return
		}
		if old.source.Commit == p.Commit {
			a.discardPackage()
			a.message(old.Name + " is up to date")
			return
		}
	}
	// Only take the focus if the user is still waiting for it.
	waiting := a.settings != nil && a.settings.group == extensionsSettings && a.picker == nil && a.dialog == ""
	if !waiting && (origin != a.extensionOrigin() || !a.undisturbed()) {
		a.message(p.Name + " is ready · Choose Extensions: Finish Installing")
		return
	}
	a.askInstall()
}

func (x *extensionStore) byID(id string) *installedExtension {
	i := slices.IndexFunc(x.installed, func(v *installedExtension) bool { return v.ID == id })
	if i < 0 {
		return nil
	}
	return x.installed[i]
}

func (a *app) askInstall() {
	p := a.extensions.pending
	if p == nil {
		return
	}
	old, verb := a.extensions.byID(p.ID), "Install"
	if old != nil {
		verb = "Update"
	}
	list := []menuAction{choice(iconBack, "Cancel", a.discardPackage), choice(iconCheck, verb+" "+p.Name, func() { a.finishInstall(p) })}
	info := func(heading, text string) {
		list = append(list, section(heading, choice(iconRight, text, a.discardPackage))...)
	}
	info("From", p.URL)
	var listed listing
	if item := a.extensions.catalog.byID[p.ID]; item.Commit == p.Commit && item.Version == p.Version && item.WebURL() == strings.TrimSuffix(p.URL, ".git") {
		listed = item
	}
	info("From", listed.provenance()+" · "+p.ID)
	info("From", "Version "+p.Version+" · commit "+p.short())
	if old != nil {
		info("From", "Now version "+old.Version+" · commit "+old.source.short())
		had := old.Describe()
		for _, s := range p.Describe() {
			if !slices.Contains(had, s) {
				info("New: it can", s)
			}
		}
	}
	info("Review the source", "Extensions run third-party code. A listing does not guarantee safety.")
	if a.extensions.catalog.delisted[p.ID] {
		info("Warning", "This extension was delisted. Cancel unless you trust this source.")
	}
	for _, s := range p.Describe() {
		info("It can", s)
	}
	for _, id := range slices.Sorted(maps.Keys(p.Commands)) {
		if v := p.Commands[id]; v.Shortcut != "" {
			info("Shortcuts, if they are free", v.Shortcut+" · "+v.Title)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Views)) {
		if v := p.Views[id]; v.Shortcut != "" {
			info("Shortcuts, if they are free", v.Shortcut+" · Show "+v.Title)
		}
	}
	a.askMenu(choice(iconWarning, verb+" "+p.Name+"?", nil), list...)
	a.picker.cancel = a.discardPackage
}

func (a *app) discardPackage() {
	if p := a.extensions.pending; p != nil {
		a.extensions.pending = nil
		go os.RemoveAll(p.stage)
	}
}

func (a *app) finishInstall(p *extensionPackage) {
	a.extensions.pending = nil
	a.stopExtensions()
	delete(a.extensions.crashes, p.ID)
	a.changeExtensions("Could not install "+p.Name, p.Name+" is installed · Find its commands in the palette", p.install)
}

func (a *app) askUninstall(x *installedExtension) {
	remove := choice(iconTrash, "Uninstall "+x.Name, func() {
		a.disallowExtension(x)
		a.changeExtensions("Could not uninstall "+x.Name, x.Name+" is uninstalled", func() error { return uninstallPackage(x.ID) })
	})
	info := section("This removes", choice(iconRight, "Its files, stored data and logins", nil))
	a.askMenu(choice(iconWarning, "Uninstall "+x.Name+"?", nil), append([]menuAction{cancelChoice(), remove.risky()}, info...)...)
}

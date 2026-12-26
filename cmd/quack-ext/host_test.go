package main

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/extensions/sdk"
	"github.com/QuackEditor/Quack/internal/extbridge"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const testManifest = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts",
	"commands":{"go":{"title":"Go"},"other":{"title":"Other"}},"views":{"list":{"title":"List"}},
	"permissions":{"documents":"read","project":"read","hosts":["api.example.com","cdn.example.com"]}}`

func extension(t *testing.T, manifest string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["quack.json"] = manifest
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte(text), 0o644))
	}
	return dir
}

// The window's side of a host.
type window struct {
	t    *testing.T
	in   io.WriteCloser
	got  chan extbridge.Message
	done chan error
	root string
	dir  string
	next uint64
}

func open(t *testing.T, source string) *window {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	compileApart = func(_ context.Context, dir, entry, out string) error {
		b, err := compile(dir, entry)
		if err != nil {
			return err
		}
		return replaceFile(out, b)
	}
	return connect(t, extension(t, testManifest, map[string]string{"src/main.ts": source}), t.TempDir())
}

func openHostAgain(t *testing.T, w *window) *window { return connect(t, w.dir, w.root) }

func connect(t *testing.T, dir, root string) *window {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	w := &window{t: t, in: inW, got: make(chan extbridge.Message, 100), done: make(chan error, 1), root: root, dir: dir}
	go func() { w.done <- newHost(outW).serve(inR); outW.Close() }()
	go func() {
		r := extbridge.NewReader(outR)
		for {
			m, err := r.Next()
			if err != nil {
				close(w.got)
				return
			}
			w.got <- m
		}
	}()
	t.Cleanup(func() { inW.Close() })
	return w
}

func (w *window) send(m extbridge.Message) {
	b, err := extbridge.Encode(m)
	must(w.t, err)
	_, err = w.in.Write(b)
	must(w.t, err)
}

func (w *window) run(command string) uint64 {
	w.next++
	w.send(extbridge.Message{ID: w.next, Kind: extbridge.Call, Extension: "test.ext", Method: "run",
		Data: extbridge.Data(extbridge.Run{Dir: w.dir, Root: w.root, Command: command})})
	return w.next
}

func (w *window) receive() extbridge.Message {
	w.t.Helper()
	select {
	case m := <-w.got:
		return m
	case <-time.After(8 * time.Second):
		w.t.Fatal("no message from the host")
	}
	panic("unreachable")
}

// Answer notices and return their text, until the run ends.
func (w *window) finish(id uint64) (notices []string, err *extbridge.Error) {
	w.t.Helper()
	for {
		m := w.receive()
		if m.Kind == extbridge.Reply && m.ID == id {
			return notices, m.Error
		}
		if m.Method == "ui.notify" {
			var n extbridge.Notice
			must(w.t, json.Unmarshal(m.Data, &n))
			notices = append(notices, n.Text)
			w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
		}
	}
}

func (w *window) expect(command string, want ...string) {
	w.t.Helper()
	got, err := w.finish(w.run(command))
	if err != nil || !slices.Equal(got, want) {
		w.t.Fatalf("got %q, %v, want %q", got, err, want)
	}
}

func program(body string) string {
	return `import { commands, documents, http, project, storage, ui, QuackError } from "quack"
export function activate() {
  commands.register("go", { async run(ctx) {` + body + `} })
  commands.register("other", { run: () => ui.notify("other") })
}
`
}

func TestLanguageFeatures(t *testing.T) {
	w := open(t, program(`
		async function* count() { for (let i = 0; i < 3; i++) { await null; yield i } }
		class Box<T> { #v: T; constructor(v: T) { this.#v = v } get v() { return this.#v } }
		let sum = 0
		for await (const n of count()) sum += n
		await new Promise<void>(done => setTimeout(done, 5))
		await ui.notify(sum + " " + new Box("x").v + " " + ([] as string[])[0]?.length)`))
	w.expect("go", "3 x undefined")
	w.expect("other", "other")
}

func TestStorageStays(t *testing.T) {
	w := open(t, program(`
		const n = (await storage.get<number>("n")) ?? 0
		await storage.set("n", n + 1)
		if (n === 2) await storage.remove("n")
		await ui.notify("n " + n)`))
	for _, want := range []string{"n 0", "n 1", "n 2", "n 0"} {
		w.expect("go", want)
	}
}

func TestProjectFiles(t *testing.T) {
	w := open(t, program(`
		const code = async (p: string) => { try { return await project.readFile(p) } catch (e) { return e instanceof QuackError ? e.code : String(e) } }
		await ui.notify([await code("a.txt"), await code("none"), await code("../x"), await code("link"), await code(".")].join(" "))`))
	must(t, os.WriteFile(filepath.Join(w.root, "a.txt"), []byte("hé"), 0o600))
	secret := filepath.Join(t.TempDir(), "secret")
	must(t, os.WriteFile(secret, []byte("secret"), 0o600))
	must(t, os.Symlink(secret, filepath.Join(w.root, "link")))
	w.expect("go", "hé NotFound InvalidArgument Failed InvalidArgument")
}

func TestErrorsUseSourceLines(t *testing.T) {
	w := open(t, program("\n\n    throw new Error('oops')"))
	_, err := w.finish(w.run("go"))
	if err == nil || !strings.Contains(err.Message, "oops") || !strings.Contains(err.Message, "src/main.ts:5:") {
		t.Fatal(err)
	}
	w.expect("other", "other") // still works
}

func TestLongCallbackStopsOnlyItsExtension(t *testing.T) {
	w := open(t, program(`await ui.notify("start"); for (;;) {}`))
	start := time.Now()
	_, err := w.finish(w.run("go"))
	if err == nil || !strings.Contains(err.Message, "over a second") || time.Since(start) > 5*time.Second {
		t.Fatal(err, time.Since(start))
	}
	w.expect("other", "other") // in a new engine
}

func TestCancelRun(t *testing.T) {
	w := open(t, program(`
		ctx.signal.onAbort(() => ui.notify("aborted"))
		await ctx.pick([{ label: "a", value: 1 }])`))
	id := w.run("go")
	m := w.receive()
	if m.Method != "ui.pick" {
		t.Fatal(m)
	}
	w.send(extbridge.Message{ID: id, Kind: extbridge.Cancel})
	cancelled, aborted := false, false
	for range 3 {
		switch r := w.receive(); {
		case r.Kind == extbridge.Cancel && r.ID == m.ID:
			cancelled = true
		case r.Method == "ui.notify":
			aborted = true
		case r.Kind == extbridge.Reply && r.ID == id:
			if r.Error == nil || r.Error.Code != extbridge.Cancelled {
				t.Fatal(r.Error)
			}
		}
	}
	if !cancelled || !aborted {
		t.Fatal("cancelled", cancelled, "aborted", aborted)
	}
}

func TestEventsAndPermissions(t *testing.T) {
	w := open(t, `import { commands, documents, ui } from "quack"
export function activate() {
  documents.onDidSave(e => ui.notify("saved " + e.path))
  commands.register("go", { async run() { try { await documents.edit("a", "1", []) } catch (e) { await ui.notify((e as { code: string }).code) } } })
  commands.register("other", { run() {} })
}`)
	w.expect("go", "PermissionDenied")
	w.send(extbridge.Message{Kind: extbridge.Event, Method: "save", Data: extbridge.Data(map[string]string{"path": "x.go"})})
	if m := w.receive(); !strings.Contains(string(m.Data), "saved x.go") {
		t.Fatal(string(m.Data))
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRequests(t *testing.T) {
	old := transport
	defer func() { transport = old }()
	var leaked []string
	transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		answer := func(status int, header, value, body string) *http.Response {
			return &http.Response{StatusCode: status, Header: http.Header{header: {value}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
		}
		switch r.URL.String() {
		case "https://api.example.com/ok":
			return answer(200, "X-Test", "yes", `{"a":[1]}`), nil
		case "https://api.example.com/cdn":
			return answer(302, "Location", "https://cdn.example.com/file", ""), nil
		case "https://cdn.example.com/file":
			leaked = append(leaked, r.Header.Get("X-Token"))
			return answer(200, "X-Test", "", "file"), nil
		case "https://api.example.com/evil":
			return answer(302, "Location", "https://evil.example.net/", ""), nil
		case "https://api.example.com/big":
			return answer(200, "X-Test", "", strings.Repeat("x", maxResponse+1)), nil
		}
		t.Errorf("unexpected request %s", r.URL)
		return nil, io.EOF
	})
	w := open(t, program(`
		const get = async (url: string) => { try { const r = await http.fetch(url, { headers: { "X-Token": "secret" } }); return r.status + (r.headers["x-test"] ?? "") + await r.text() } catch (e) { return (e as { code: string }).code } }
		const list: string[] = []
		for (const u of ["https://api.example.com/ok", "https://api.example.com/cdn", "https://api.example.com/evil", "https://api.example.com/big",
			"http://api.example.com/ok", "https://other.example.com/", "https://api.example.com:444/ok", "https://a:b@api.example.com/ok"]) list.push(await get(u))
		await ui.notify(list.join(" "))`))
	w.expect("go", `200yes{"a":[1]} 200file PermissionDenied TooLarge PermissionDenied PermissionDenied PermissionDenied PermissionDenied`)
	if !slices.Equal(leaked, []string{""}) {
		t.Fatalf("a redirect took the headers to another host: %q", leaked)
	}
}

func (w *window) call(method string, q extbridge.Run) uint64 {
	w.next++
	q.Dir, q.Root = w.dir, w.root
	w.send(extbridge.Message{ID: w.next, Kind: extbridge.Call, Extension: "test.ext", Method: method, Data: extbridge.Data(q)})
	return w.next
}

func TestViews(t *testing.T) {
	w := open(t, `import { commands, ui, views } from "quack"
export function activate() {
  commands.register("go", { run: ctx => ctx.showView("list") })
  commands.register("other", { run: () => ui.setStatus({ text: "3", command: "go" }) })
  views.register("list", {
    items(ctx, parent) {
      if (parent === "bad") return [{ id: "a", label: "" }, { id: "a", label: "" }]
      if (parent === "icon") return [{ id: "a", label: "", icon: "nope" as "file" }]
      return parent ? [{ id: parent + "/1", label: "One" }] : [{ id: "top", label: "Top", note: "2", icon: "folder", color: "blue", expandable: true, menu: [{ id: "x", label: "X" }] }]
    },
    open: (ctx, item) => ctx.showPage({ title: item, markdown: "# Hi\n\nSome **bold** [link](https://example.com/a)" }),
    action: (ctx, item, action) => ui.notify(item + action),
  })
}`)
	list := func(parent string) (string, *extbridge.Error) {
		m := w.reply(w.call(extbridge.ListItems, extbridge.Run{View: "list", Item: parent}))
		return string(m.Data), m.Error
	}
	if s, err := list(""); err != nil || s != `[{"id":"top","label":"Top","note":"2","icon":"folder","color":"blue","expandable":true,"menu":[{"id":"x","label":"X"}]}]` {
		t.Fatal(s, err)
	}
	if s, err := list("top"); err != nil || !strings.Contains(s, "top/1") {
		t.Fatal(s, err)
	}
	for _, parent := range []string{"bad", "icon"} {
		if _, err := list(parent); err == nil || err.Code != extbridge.InvalidArgument {
			t.Fatal(parent, err)
		}
	}
	id := w.call(extbridge.OpenItem, extbridge.Run{View: "list", Item: "top"})
	m := w.receive()
	var p extbridge.Page
	must(t, json.Unmarshal(m.Data, &p))
	if m.Method != "ui.showPage" || p.Run != id || p.Title != "top" || p.Text != "Hi\n\nSome bold link" || len(p.Runs) != 3 || p.Runs[2].URL != "https://example.com/a" {
		t.Fatalf("%s %+v", m.Method, p)
	}
	w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
	w.reply(id)
	if got, err := w.finish(w.call(extbridge.RunAction, extbridge.Run{View: "list", Item: "top", Action: "x"})); err != nil || !slices.Equal(got, []string{"topx"}) {
		t.Fatal(got, err)
	}
	for command, want := range map[string]string{"go": `"view":"list"`, "other": `{"command":"go","text":"3"}`} {
		id := w.run(command)
		if m := w.receive(); !strings.Contains(string(m.Data), want) {
			var v any
			json.Unmarshal(m.Data, &v)
			if string(extbridge.Data(v)) != want {
				t.Fatal(string(m.Data))
			}
			w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
		} else {
			w.send(extbridge.Message{ID: m.ID, Kind: extbridge.Reply})
		}
		w.reply(id)
	}
}

// The reply to a call.
func (w *window) reply(id uint64) extbridge.Message {
	w.t.Helper()
	for {
		if m := w.receive(); m.Kind == extbridge.Reply && m.ID == id {
			return m
		}
	}
}

func TestPageLimit(t *testing.T) {
	if _, err := renderPage(extbridge.Data(map[string]string{"markdown": strings.Repeat("x", extbridge.MaxPage+1)})); err == nil {
		t.Fatal("accepted")
	}
}

func TestViewFakes(t *testing.T) {
	dir := extension(t, testManifest, map[string]string{"src/main.ts": `import { commands, ui, views } from "quack"
export function activate(): void {
  commands.register("go", { run: ctx => ctx.showView("list") })
  commands.register("other", { run: () => ui.setStatus({ text: "3", command: "go" }) })
  views.register("list", {
    items: (_, parent) => parent ? [] : [{ id: "a", label: "A" }],
    open: (ctx, item) => ctx.showPage({ title: item, markdown: "*x*" }),
    action: () => views.refresh("list"),
  })
}`, "src/main.test.ts": `import { assert, editor, items, openItem, run, runAction, test } from "quack/test"
test("view", async () => {
  assert.equal((await items("list")).map(v => v.label), ["A"])
  assert.equal((await items("list", "a")).length, 0)
  await openItem("list", "a")
  assert.equal(editor.pages, [{ title: "a", markdown: "*x*" }])
  await runAction("list", "a", "x")
  assert.equal(editor.refreshed, ["list"])
  await run("go")
  assert.equal(editor.view, "list")
  await run("other")
  assert.equal(editor.status, { text: "3", command: "go" })
})`})
	config, err := sdk.Template.ReadFile("template/tsconfig.json")
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "tsconfig.json"), config, 0o600))
	must(t, writeTypes(dir))
	if r := check(dir); len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	if r := runTests(dir); len(r.Tests) != 1 || !r.Tests[0].OK {
		t.Fatalf("%+v", r)
	}
}

func TestBrokenInput(t *testing.T) {
	for name, line := range map[string]string{"not JSON": "nope\n", "too long": strings.Repeat("x", extbridge.MaxMessage+1) + "\n"} {
		if err := newHost(io.Discard).serve(strings.NewReader(line)); err == nil {
			t.Error(name)
		}
	}
	if err := newHost(io.Discard).serve(strings.NewReader("")); err != nil {
		t.Error(err)
	}
}

func TestMemoryLimit(t *testing.T) {
	limit, stop := overLimit, outOfMemory
	defer func() { overLimit, outOfMemory = limit, stop }()
	hit := make(chan bool, 1)
	overLimit = func() bool { return true }
	outOfMemory = func() {
		select {
		case hit <- true:
		default:
		}
	}
	m, err := extbridge.ParseManifest([]byte(testManifest))
	must(t, err)
	x := newMachine(m, "", nil, func(string, string) {})
	x.guard(func() error {
		_, err := x.vm.RunString("for (let i = 0, t = Date.now(); Date.now() - t < 200; i++);")
		return err
	})
	select {
	case <-hit:
	default:
		t.Fatal("the memory was not checked")
	}
}

func TestImports(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.ts")
	must(t, os.WriteFile(outside, []byte("export const x = 1"), 0o600))
	for name, want := range map[string]string{
		`import "fs"`:                       `Cannot import "fs"`,
		`import "../../secret"`:             "secret",
		`import { x } from "./link"; x`:     "outside the extension",
		`let x: = 1`:                        "main.ts:1:",
		`import "` + outside + `"`:          "Cannot import",
		`import v from "./data.json"; v`:    "",
		`import { y } from "./lib/a.js"; y`: "",
	} {
		dir := extension(t, testManifest, map[string]string{"src/main.ts": name, "src/data.json": "{}", "src/lib/a.js": "export const y = 1"})
		must(t, os.Symlink(outside, filepath.Join(dir, "src/link.ts")))
		_, err := compile(dir, "src/main.ts")
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCacheFollowsSources(t *testing.T) {
	dir := extension(t, testManifest, map[string]string{"src/main.ts": "1"})
	key := func() string { k, err := sourceKey(dir); must(t, err); return k }
	first := key()
	if key() != first {
		t.Fatal("not stable")
	}
	must(t, os.WriteFile(filepath.Join(dir, "src/main.ts"), []byte("2"), 0o600))
	if key() == first {
		t.Fatal("an edit kept the old build")
	}
}

func TestManifest(t *testing.T) {
	for _, change := range [][2]string{
		{`"test.ext"`, `"Test"`}, {`"test.ext"`, `"../x.y"`}, {`"1.0.0"`, `"1"`}, {`"api":1`, `"api":2`}, {`src/main.ts`, `../main.ts`},
		{`"project":"read"`, `"project":"write"`}, {`"hosts"`, `"host"`}, {`cdn.example.com`, `*.example.com`}, {`"title":"Go"`, `"title":""`},
	} {
		text := strings.Replace(testManifest, change[0], change[1], 1)
		if _, err := extbridge.ParseManifest([]byte(text)); err == nil {
			t.Error("accepted", change[1])
		}
	}
	m, err := extbridge.ParseManifest([]byte(testManifest))
	must(t, err)
	p := m.Permissions
	digest := p.Digest()
	slices.Reverse(p.Hosts)
	if p.Digest() != digest {
		t.Error("the order of hosts matters")
	}
	p.Documents = "edit"
	if p.Digest() == digest {
		t.Error("a new permission keeps the approval")
	}
}

func TestTemplate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Ext")
	must(t, create(dir))
	if create(dir) == nil {
		t.Error("replaced a folder")
	}
	r := check(dir)
	if len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	if findTypeScript(dir) == "" && r.Types != "skipped" || findTypeScript(dir) != "" && r.Types != "passed" {
		t.Fatal(r.Types)
	}
	tests := runTests(dir)
	if tests.print(io.Discard, false) != 0 || len(tests.Tests) != 3 {
		t.Fatalf("%+v", tests)
	}
	nested := filepath.Join(dir, "examples/other")
	must(t, create(nested))
	if tests := runTests(dir); len(tests.Tests) != 3 {
		t.Fatal("ran the tests of another extension", len(tests.Tests))
	}
	must(t, os.WriteFile(filepath.Join(dir, "src/bad.test.ts"), []byte("import {test,run,assert,editor} from 'quack/test'\ntest('bad', async () => {\n  await run('count')\n  assert.equal(editor.notices.length, 5)\n})"), 0o600))
	tests = runTests(dir)
	last := tests.Tests[0]
	if last.OK || !strings.Contains(last.Error, "Want 5") || !strings.Contains(last.Error, "src/bad.test.ts:4") {
		t.Fatalf("%+v", last)
	}
	manifest := filepath.Join(dir, "quack.json")
	b, err := os.ReadFile(manifest)
	must(t, err)
	must(t, os.WriteFile(manifest, []byte(strings.Replace(string(b), `"count":`, `"more": { "title": "More" }, "count":`, 1)), 0o600))
	if r := check(dir); len(r.Problems) != 1 || r.Problems[0].Code != "command" {
		t.Fatal(r.Problems)
	}
}

func TestExtensionWithoutCode(t *testing.T) {
	dir := t.TempDir()
	write := func(files string) {
		must(t, os.WriteFile(filepath.Join(dir, "quack.json"), []byte(`{"id":"a.b","name":"A","version":"1.0.0","api":1,
			"languageServers":{"x":{"title":"X","command":["xls"],"languages":{"x":[`+files+`]}}}}`), 0o600))
	}
	write(`".x"`)
	if r := check(dir); r.print(io.Discard, false) != 0 {
		t.Fatal(r.Problems)
	}
	if r := runTests(dir); r.print(io.Discard, false) != 0 {
		t.Fatal(r.Problems)
	}
	write(`".x", ".py"`)
	if r := check(dir); len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Message, ".py") {
		t.Fatal(r.Problems)
	}
}

// A shell in a linked folder says so in PWD.
func TestLinkedFolder(t *testing.T) {
	base := t.TempDir()
	must(t, create(filepath.Join(base, "real/ext")))
	link := filepath.Join(base, "link")
	if err := os.Symlink(filepath.Join(base, "real"), link); err != nil {
		t.Skip(err)
	}
	t.Chdir(filepath.Join(link, "ext"))
	if r := check("."); len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	if tests := runTests("."); tests.print(io.Discard, false) != 0 {
		t.Fatal(tests.Problems)
	}
}

// extensions/test uses all of the API, so this also runs the fake editor.
func TestAPIExtension(t *testing.T) {
	const dir = "../../extensions/test"
	if r := check(dir); len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	var out strings.Builder
	if runTests(dir).print(&out, false) != 0 {
		t.Fatal(out.String())
	}
	types, err := sdk.Types.ReadFile("quack.d.ts")
	must(t, err)
	public, fake, _ := strings.Cut(string(types), `declare module "quack/test"`)
	used := func(file, text string, members *regexp.Regexp, before string) {
		b, err := os.ReadFile(filepath.Join(dir, "src", file))
		must(t, err)
		for _, m := range members.FindAllStringSubmatch(text, -1) {
			if !regexp.MustCompile(before + m[1] + `\b`).Match(b) {
				t.Errorf("%s doesn't use %s", file, m[1])
			}
		}
	}
	_, ctx, _ := strings.Cut(public, "interface CommandContext {")
	ctx, _, _ = strings.Cut(ctx, "\n  }")
	_, editor, _ := strings.Cut(fake, "const editor: {")
	used("main.ts", ctx, regexp.MustCompile(`(?m)^    (?:readonly )?(\w+)[<(:]`), `ctx\.`)
	used("main.ts", public, regexp.MustCompile(`(?m)^    (?:function|const) (\w+)`), `\.`)
	used("main.test.ts", editor, regexp.MustCompile(`(?m)^    (?:readonly )?(\w+)[<(:]`), `editor\.`)
}

// Every function in quack.d.ts exists in the runtime, and the other way around.
func TestTypesMatchRuntime(t *testing.T) {
	b, err := sdk.Types.ReadFile("quack.d.ts")
	must(t, err)
	text, _, _ := strings.Cut(string(b), `declare module "quack/test"`)
	var want []string
	space := regexp.MustCompile(`(?s)export namespace (\w+) \{(.*?)\n  \}`)
	member := regexp.MustCompile(`(?m)^    (?:function|const) (\w+)`)
	for _, m := range space.FindAllStringSubmatch(text, -1) {
		for _, f := range member.FindAllStringSubmatch(m[2], -1) {
			want = append(want, m[1]+"."+f[1])
		}
	}
	m, err := extbridge.ParseManifest([]byte(testManifest))
	must(t, err)
	x := newMachine(m, "", nil, func(string, string) {})
	must(t, x.load([]byte("exports.activate=()=>{}"), nil))
	var got []string
	quack := x.api.Get("modules").ToObject(x.vm).Get("quack").ToObject(x.vm)
	for _, k := range quack.Keys() {
		if k != "QuackError" {
			for _, f := range quack.Get(k).ToObject(x.vm).Keys() {
				got = append(got, k+"."+f)
			}
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("runtime %q\ntypes   %q", got, want)
	}
	union, _, _ := strings.Cut(text[strings.Index(text, "type QuackCommand ="):], "\n\n")
	var ids []string
	for _, m := range regexp.MustCompile(`"(\w+)"`).FindAllStringSubmatch(union, -1) {
		ids = append(ids, m[1])
	}
	if known := slices.Sorted(maps.Keys(extbridge.QuackCommands)); !slices.Equal(ids, known) {
		t.Fatalf("types %q\nquack %q", ids, known)
	}
	schema, err := sdk.Types.ReadFile("manifest.schema.json")
	must(t, err)
	if list := string(extbridge.Data(ids)); !strings.Contains(strings.ReplaceAll(string(schema), ", ", ","), list) {
		t.Fatal("the schema has other commands")
	}
	codes := regexp.MustCompile(`(?m)^    \| "([A-Z]\w+)"`).FindAllStringSubmatch(text, -1)
	if len(codes) != 11 {
		t.Fatalf("%d error codes", len(codes))
	}
}

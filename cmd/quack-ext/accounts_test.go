package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const accountManifest = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts",
	"commands":{"go":{"title":"Go"},"other":{"title":"Other"},"in":{"title":"In"},"out":{"title":"Out"},"write":{"title":"Write"}},
	"permissions":{"hosts":["api.example.com"],"accounts":{
		"fixed":{"title":"Ducks","server":"api.example.com","whoami":{"path":"/user","name":"login"},"tokenCommand":["ducktoken","--user","{account}"],"gitServer":"example.com","write":true},
		"any":{"title":"Geese","whoami":{"path":"/v4/user","name":"username"},"auth":"private-token"}}}}`

type sentRequest struct{ method, url, token, body string }

// A server that knows two tokens, and records what it gets.
func accountServer(t *testing.T) *[]sentRequest {
	old := transport
	t.Cleanup(func() { transport = old })
	list := new([]sentRequest)
	var mu sync.Mutex
	names := map[string]string{"Bearer ada-secret": "ada", "Bearer bob-secret": "bob", "ada-secret": "ada"}
	transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		token := r.Header.Get("Authorization") + r.Header.Get("Private-Token")
		mu.Lock()
		*list = append(*list, sentRequest{r.Method, r.URL.String(), token, string(b)})
		mu.Unlock()
		res := &http.Response{StatusCode: 200, Header: http.Header{}, Request: r}
		body := `{"token seen":` + map[bool]string{true: "true", false: "false"}[token != ""] + `}`
		switch name := names[token]; {
		case token != "" && name == "":
			res.StatusCode = 401
		case strings.HasSuffix(r.URL.Path, "/user"):
			body = `{"login":"` + name + `","username":"` + name + `"}`
		case r.URL.Path == "/moved":
			res.StatusCode = 302
			res.Header.Set("Location", "https://evil.example.net/")
		}
		res.Body = io.NopCloser(strings.NewReader(body))
		return res, nil
	})
	return list
}

// Keep the test away from the real logins of this computer.
func accountHome(t *testing.T, helper bool) string {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("DUCK_TOKEN", "bob-secret")
	config := ""
	if helper {
		config = "[credential]\n\thelper = store\n"
	}
	must(t, os.WriteFile(filepath.Join(home, "gitconfig"), []byte(config), 0o600))
	bin := filepath.Join(home, "bin")
	must(t, os.Mkdir(bin, 0o755))
	// Like gh, it prefers a token from the environment.
	must(t, os.WriteFile(filepath.Join(bin, "ducktoken"), []byte("#!/bin/sh\necho \"${DUCK_TOKEN:-$2-secret}\"\n"), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return home
}

const accountProgramSource = `import { accounts, commands, http, ui } from "quack"
const code = async (f: () => Promise<unknown>) => { try { return JSON.stringify(await f()) ?? "undefined" } catch (e) { return (e as { code: string }).code } }
const get = (url: string, options = {}) => code(async () => { const r = await http.fetch(url, { account: "fixed", ...options }); return r.status + await r.text() })
export function activate() {
  commands.register("in", { async run(ctx) { await ui.notify(await code(() => ctx.signIn("fixed"))) } })
  commands.register("other", { async run(ctx) { await ui.notify(await code(() => ctx.signIn("any", { server: "git.example.org" }))) } })
  commands.register("out", { run: () => accounts.signOut("fixed") })
  commands.register("write", { async run(ctx) {
    await ui.notify(await code(async () => { const r = await ctx.send("https://api.example.com/items?a=1", { account: "fixed", summary: "Add it", body: JSON.stringify({ title: "Nest", n: 2 }) }); return r?.status }))
  } })
  commands.register("go", { async run(ctx) {
    await ui.notify(JSON.stringify(await accounts.current("fixed")))
    for (const v of [get("https://api.example.com/x"), get("https://api.example.com/moved"), get("https://evil.example.net/x"), get("https://api.example.com:444/x"),
      get("http://api.example.com/x"), get("https://api.example.com/x", { method: "POST" }), get("https://api.example.com/x", { headers: { Authorization: "x" } }),
      get("https://api.example.com/x", { headers: { "X-HTTP-Method-Override": "DELETE" } }), get("https://api.example.com/x", { body: "x" }), get("https://api.example.com/x", { account: "none" }),
      code(() => ctx.send("https://git.example.org/x", { account: "any", summary: "" }))]) await ui.notify(await v)
  } })
}`

func openAccounts(t *testing.T) *window {
	w := open(t, accountProgramSource)
	must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), []byte(accountManifest), 0o600))
	return w
}

// Run a command and give these answers to the questions of the host.
func (w *window) answer(command string, answers ...any) (questions []extbridge.Message, notice string) {
	w.t.Helper()
	id := w.run(command)
	for {
		m := w.receive()
		if m.Kind == extbridge.Reply && m.ID == id {
			if m.Error != nil {
				w.t.Fatal(m.Error)
			}
			return questions, notice
		}
		if strings.Contains(string(m.Data), "secret") {
			w.t.Fatalf("a token left the host: %s", m.Data)
		}
		r := extbridge.Message{ID: m.ID, Kind: extbridge.Reply}
		if m.Method == "ui.notify" {
			var n extbridge.Notice
			must(w.t, json.Unmarshal(m.Data, &n))
			notice += n.Text + "\n"
		} else {
			questions = append(questions, m)
			if len(answers) == 0 {
				w.t.Fatalf("unexpected question %s %s", m.Method, m.Data)
			}
			r.Data = extbridge.Data(answers[0])
			answers = answers[1:]
		}
		w.send(r)
	}
}

func TestAccountRequests(t *testing.T) {
	home := accountHome(t, true)
	sent := accountServer(t)
	w := openAccounts(t)
	const denied = "PermissionDenied\n"
	if _, got := w.answer("go"); got != "null\nSignedOut\nSignedOut\nSignedOut\nSignedOut\nSignedOut\nInvalidArgument\nSignedOut\nSignedOut\nSignedOut\n"+denied+"SignedOut\n" || len(*sent) != 0 {
		t.Fatalf("%q %v", got, *sent)
	}
	questions, got := w.answer("in", 2, "ada-secret")
	if got != `{"name":"ada","server":"api.example.com"}`+"\n" || questions[1].Method != extbridge.Secret || !strings.Contains(string(questions[0].Data), "ducktoken --user NAME") {
		t.Fatalf("%q %+v", got, questions)
	}
	*sent = nil
	_, got = w.answer("go")
	want := `{"name":"ada","server":"api.example.com"}` + "\n" + `"200{\"token seen\":true}"` + "\n" + `"302{\"token seen\":true}"` + "\n" + denied + denied + denied + "InvalidArgument\nInvalidArgument\nInvalidArgument\nInvalidArgument\n" + denied + "SignedOut\n"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	for _, r := range *sent {
		if !strings.HasPrefix(r.url, "https://api.example.com/") || r.method != "GET" || r.token != "Bearer ada-secret" {
			t.Fatalf("%+v", r)
		}
	}

	// The choice stays, in Git's store under a name that no server has.
	b, err := os.ReadFile(filepath.Join(home, ".git-credentials"))
	must(t, err)
	if string(b) != "https://ada:ada-secret@api.example.com.test.ext.quack.invalid\n" {
		t.Fatalf("%s", b)
	}
	b, err = os.ReadFile(filepath.Join(os.Getenv("XDG_STATE_HOME"), "quack/extensions/test.ext/accounts.json"))
	must(t, err)
	if strings.Contains(string(b), "secret") || !strings.Contains(string(b), "ada") {
		t.Fatalf("%s", b)
	}
	w.answer("out")
	if b, _ := os.ReadFile(filepath.Join(home, ".git-credentials")); len(b) != 0 {
		t.Fatalf("the token stays: %s", b)
	}
	if _, got := w.answer("go"); !strings.HasPrefix(got, "null\nSignedOut\n") {
		t.Fatal(got)
	}
}

func TestAccountWrites(t *testing.T) {
	accountHome(t, true)
	sent := accountServer(t)
	w := openAccounts(t)
	if q, got := w.answer("write"); got != "SignedOut\n" || len(q) != 0 {
		t.Fatal(got)
	}
	w.answer("in", 2, "ada-secret")
	*sent = nil
	questions, got := w.answer("write", false)
	if got != "undefined\n" || len(*sent) != 0 {
		t.Fatalf("%q %v", got, *sent)
	}
	var q extbridge.WriteRequest
	must(t, json.Unmarshal(questions[0].Data, &q))
	if questions[0].Method != extbridge.Confirm || q.Name != "ada" || q.Server != "api.example.com" || q.Method != "POST" || q.Path != "/items?a=1" || q.Summary != "Add it" || !slices.Equal(q.Fields, []string{"n: 2", "title: Nest"}) {
		t.Fatalf("%+v", q)
	}
	if _, got = w.answer("write", true); got != "200\n" || len(*sent) != 1 || (*sent)[0] != (sentRequest{"POST", "https://api.example.com/items?a=1", "Bearer ada-secret", `{"title":"Nest","n":2}`}) {
		t.Fatalf("%q %v", got, *sent)
	}
}

func TestAccountCommand(t *testing.T) {
	accountHome(t, false)
	accountServer(t)
	w := openAccounts(t)
	// DUCK_TOKEN would give the login of bob.
	if _, got := w.answer("in", 0, "ada"); got != `{"name":"ada","server":"api.example.com"}`+"\n" {
		t.Fatal(got)
	}
	if _, got := w.answer("in", 1, "--help"); got != "InvalidArgument\n" {
		t.Fatal(got)
	}
	// The first entry is now the login that this account already has.
	if q, got := w.answer("in", 0); !strings.Contains(string(q[0].Data), "Continue as ada") || !strings.Contains(got, `"ada"`) {
		t.Fatal(got, q)
	}
	// A login that turns into another one is refused, with no other to fall back to.
	old := transport
	transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(`{"login":"bob"}`))}, nil
	})
	fresh := openHostAgain(t, w)
	_, got := fresh.answer("go")
	if !strings.HasPrefix(got, `{"name":"ada","server":"api.example.com"}`+"\nSignedOut\nSignedOut\n") {
		t.Fatal(got)
	}
	transport = old
	// Another command in an update needs a new choice.
	must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), []byte(strings.Replace(accountManifest, `"--user"`, `"--other"`, 1)), 0o600))
	if _, got := openHostAgain(t, w).answer("go"); !strings.HasPrefix(got, "null\nSignedOut\n") {
		t.Fatal(got)
	}
}

func TestAccountFromGit(t *testing.T) {
	home := accountHome(t, true)
	sent := accountServer(t)
	w := openAccounts(t)
	if _, got := w.answer("in", 1); got != "SignedOut\n" || len(*sent) != 0 {
		t.Fatal(got, *sent)
	}
	file := filepath.Join(home, ".git-credentials")
	save := func(token string) {
		must(t, os.WriteFile(file, []byte("https://git:"+token+"@example.com\nhttps://git:other-secret@evil.example.net\n"), 0o600))
	}
	save("ada-secret")
	questions, got := w.answer("in", 1)
	if got != `{"name":"ada","server":"api.example.com"}`+"\n" || !strings.Contains(string(questions[0].Data), "Use Git's login for example.com") {
		t.Fatal(got, questions)
	}
	if _, got := w.answer("write", true); got != "200\n" {
		t.Fatal(got)
	}
	// Git now has the login of someone else.
	save("bob-secret")
	*sent = nil
	if _, got := openHostAgain(t, w).answer("write"); got != "SignedOut\n" || slices.ContainsFunc(*sent, func(r sentRequest) bool { return r.method != "GET" }) {
		t.Fatal(got, *sent)
	}
	w.answer("out")
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "bob-secret") {
		t.Fatal("signing out took the login away from Git")
	}
}

func TestAccountServer(t *testing.T) {
	accountHome(t, false)
	sent := accountServer(t)
	w := openAccounts(t)
	for _, bad := range []string{"http://git.example.org", "git.example.org/path", "a b", "-x", ""} {
		if _, got := w.answer("other", bad); got != "InvalidArgument\n" {
			t.Fatal(bad, got)
		}
	}
	questions, got := w.answer("other", "https://Git.example.org:8443/", 0, "ada-secret")
	if !strings.Contains(string(questions[0].Data), "git.example.org") || !strings.Contains(got, "ends with this window") || !strings.Contains(got, `{"name":"ada","server":"git.example.org:8443"}`) {
		t.Fatal(got, questions)
	}
	if len(*sent) != 1 || (*sent)[0].url != "https://git.example.org:8443/v4/user" || (*sent)[0].token != "ada-secret" {
		t.Fatal(*sent)
	}
	if _, got := w.answer("other", "git.example.org", 0, "wrong"); got != "SignedOut\n" {
		t.Fatal(got)
	}
	if _, got := w.answer("other", nil); got != "undefined\n" {
		t.Fatal(got)
	}
}

func TestAccountManifest(t *testing.T) {
	for _, change := range [][2]string{
		{`"api.example.com","whoami"`, `"https://api.example.com","whoami"`}, {`"/user"`, `"user"`}, {`"/user"`, `"/user?x=1"`}, {`["ducktoken"`, `["/bin/ducktoken"`},
		{`["ducktoken"`, `["-x"`}, {`"--user",`, `"--user","a b",`}, {`"--user",`, `"--user","` + strings.Repeat("x", 60) + `",`}, {`"private-token"`, `"cookie"`}, {`"title":"Ducks",`, ``}, {`"hosts"`, `"git":"push","hosts"`},
		{`"gitServer":"example.com"`, `"gitServer":"github.com"`}, {`"gitServer":"example.com"`, `"gitServer":"com"`}, {`"gitServer":"example.com"`, `"gitServer":"ple.com"`},
		{`"gitServer":"example.com"`, `"gitServer":"{server}"`}, {`"title":"Geese",`, `"title":"Geese","gitServer":"example.com",`},
	} {
		text := strings.Replace(accountManifest, change[0], change[1], 1)
		if _, err := extbridge.ParseManifest([]byte(text)); err == nil || text == accountManifest {
			t.Errorf("accepted %s", change[1])
		}
	}
	m, err := extbridge.ParseManifest([]byte(accountManifest))
	must(t, err)
	old := m.Permissions.Digest()
	want := []string{"Read a Geese server with your login", "Read and change api.example.com with your login",
		"Run “ducktoken --user {account}”", "Use the login that Git has for the same site"}
	if d := m.Permissions.Describe(); !slices.Equal(d, want) {
		t.Fatalf("%q", d)
	}
	v := m.Permissions.Accounts["any"]
	v.Write = true
	m.Permissions.Accounts["any"] = v
	if m.Permissions.Digest() == old {
		t.Fatal("the old approval still counts")
	}
	x := newMachine(m, "", nil, nil)
	for _, method := range []string{extbridge.Confirm, extbridge.Secret, "git.status", "git.checkout"} {
		if x.allowed(method) == nil {
			t.Error("allowed ", method)
		}
	}
}

// The extension in this repository uses all of it.
func TestIssuesExtension(t *testing.T) {
	const dir = "../../extensions/issues"
	if r := check(dir); len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	var out strings.Builder
	if runTests(dir).print(&out, false) != 0 {
		t.Fatal(out.String())
	}
}

func TestForget(t *testing.T) {
	home := accountHome(t, true)
	accountServer(t)
	w := openAccounts(t)
	if _, got := w.answer("in", 2, "ada-secret"); !strings.Contains(got, "ada") {
		t.Fatal(got)
	}
	file := filepath.Join(home, ".git-credentials")
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "ada-secret") {
		t.Fatalf("not kept: %s", b)
	}
	const id = "test.ext"
	must(t, forget(id))
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "ada-secret") {
		t.Fatalf("still kept: %s", b)
	}
	if _, got := openHostAgain(t, w).answer("go"); !strings.HasPrefix(got, "null\nSignedOut\n") {
		t.Fatal(got)
	}
	for _, id := range []string{"", "..", "../a.b", "A.b"} {
		if forget(id) == nil {
			t.Error("accepted ", id)
		}
	}
}

func TestExampleExtensions(t *testing.T) {
	dirs, err := filepath.Glob("../../extensions/examples/*/quack.json")
	if err != nil || len(dirs) < 3 {
		t.Fatal(dirs, err)
	}
	for _, path := range dirs {
		dir := filepath.Dir(path)
		if r := check(dir); len(r.Problems) != 0 {
			t.Error(dir, r.Problems)
		}
		var out strings.Builder
		if runTests(dir).print(&out, false) != 0 {
			t.Error(dir, out.String())
		}
	}
}

// Another window can update an extension after this one asked the user.
func TestChangedPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	must(t, create(dir))
	m, err := extbridge.ReadManifest(dir)
	must(t, err)
	h := newHost(io.Discard)
	x := newMachine(nil, "project", nil, func(string, string) {})
	defer x.stop()
	err = h.load(x, m.ID, extbridge.Run{Dir: dir, Allowed: "other"})
	if err == nil || !strings.Contains(err.Error(), "other permissions") {
		t.Fatal(err)
	}
}

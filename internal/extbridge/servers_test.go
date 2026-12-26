package extbridge

import (
	"strings"
	"testing"
)

func TestLanguageServers(t *testing.T) {
	const zig = `"title":"Zig","command":["zls"],"languages":{"zig":[".zig","build.zon"]}`
	parse := func(rest string) (*Manifest, error) {
		return ParseManifest([]byte(`{"id":"a.b","name":"A","version":"1.0.0","api":1,` + rest + `}`))
	}
	server := func(v string) string { return `"languageServers":{"zls":{` + v + `}}` }
	m, err := parse(server(zig + `,"projectFiles":["build.zig"],"settings":{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if list := m.Describe(); len(list) != 1 || !strings.Contains(list[0], "“zls”") {
		t.Fatal("the command must be all that it can do", list)
	}
	s := m.Servers()[0]
	for name, want := range map[string]string{"src/a.zig": "zig", "A.ZIG": "zig", "x/build.zon": "zig", "other.zon": "", "main.go": "go"} {
		if got, _ := s.Language(name); got != want {
			t.Errorf("%s is %q, not %q", name, got, want)
		}
	}
	for _, change := range []string{
		strings.Replace(zig, `"zls"`, `"zls","--x"`, 1), zig + `,"settings":{"a":2}`, zig + `,"initializationOptions":{}`,
	} {
		if v, err := parse(server(change)); err != nil || v.Digest() == m.Digest() {
			t.Error("an old approval counts for", change, err)
		}
	}
	code := `"main":"m.ts","commands":{"go":{"title":"Go"}}`
	if m, err := parse(code); err != nil || m.Digest() != m.Permissions.Digest() {
		t.Error("approvals without servers changed", err)
	}
	if _, err := parse(code + "," + server(zig)); err != nil {
		t.Error("code and a server", err)
	}
	if m, err := parse(server(strings.Replace(zig, ".zig", ".py", 1))); err != nil || len(m.ServerConflicts()) != 1 {
		t.Error("no conflict with a built-in server", err)
	}
	for _, bad := range []string{
		`"description":"x"`,
		server(zig) + `,"commands":{"go":{"title":"Go"}}`,
		server(zig) + `,"permissions":{"documents":"read"}`,
		server(strings.Replace(zig, `["zls"]`, `[]`, 1)),
		server(strings.Replace(zig, `"zls"`, `"/bin/zls"`, 1)),
		server(strings.Replace(zig, `"zls"`, `"zls","\u200b"`, 1)),
		server(strings.Replace(zig, ".zig", "*.zig/", 1)),
		server(strings.Replace(zig, ".zig", ".ZIG", 1)),
		server(strings.Replace(zig, "build.zon", ".zig", 1)),
		server(strings.Replace(zig, `[".zig","build.zon"]`, `[]`, 1)),
		server(zig + `,"settings":[]`),
		server(zig + `,"projectFiles":["a/b"]`),
		server(zig + `,"shell":true`),
	} {
		if _, err := parse(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}

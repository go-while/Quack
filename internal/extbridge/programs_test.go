package extbridge

import (
	"slices"
	"strings"
	"testing"
)

func TestProgramManifest(t *testing.T) {
	parse := func(rights string) (*Manifest, error) {
		return ParseManifest([]byte(`{"id":"a.b","name":"A","version":"1.0.0","api":1,"main":"m.ts","commands":{"go":{"title":"Go"}},"permissions":{` + rights + `}}`))
	}
	long := `"` + strings.Repeat("x", 301) + `"`
	for _, s := range []string{`"programs":{"a":[]}`, `"programs":{"a":["../x"]}`, `"programs":{"a":["/bin/sh"]}`, `"programs":{"a":["a/b"]}`, `"programs":{"a":["./../x"]}`,
		`"programs":{"a":["-x"]}`, `"programs":{"A":["x"]}`, `"programs":{"a":["x","\n"]}`, `"programs":{"a":["x","\u202e"]}`, `"programs":{"a":["x","\u200b"]}`,
		`"programs":{"a":["x",` + long + `]}`, `"customPrograms":{"a":""}`, `"programs":{"a":["x"]},"customPrograms":{"a":"B"}`} {
		if _, err := parse(s); err == nil {
			t.Error("accepted", s)
		}
	}
	m, err := parse(`"programs":{"b":["./gradlew","build it","$X"],"a":["g++","-c"]},"customPrograms":{"c":"Build command"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Run “g++ -c” on your computer, with your full access", "Run “./gradlew 'build it' '$X'” on your computer, with your full access",
		"Run a command that you type in, with your full access: Build command"}
	if got := m.Permissions.Describe(); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	before := m.Permissions.Digest()
	m.Permissions.Programs["a"][1] = "-S"
	if m.Permissions.Digest() == before {
		t.Fatal("another command keeps the approval")
	}
}

func TestSplitCommand(t *testing.T) {
	for line, want := range map[string][]string{
		"make": {"make"}, "  make  -j4 check ": {"make", "-j4", "check"}, `a "b c" 'd "e"' f\ g`: {"a", "b c", `d "e"`, "f g"},
		`a "" ''`: {"a", "", ""}, `a x"y z"w`: {"a", "xy zw"}, `a '$X && *' "\$Y \n"`: {"a", "$X && *", `$Y \n`}, "a k=v --x=1 a~b c#d": {"a", "k=v", "--x=1", "a~b", "c#d"},
		"env A=1 make": {"env", "A=1", "make"}, `a \* \&`: {"a", "*", "&"}, "a ü": {"a", "ü"},
	} {
		got, err := SplitCommand(line, true)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %q %v", line, got, err)
			continue
		}
		if again, err := SplitCommand(CommandLine(got), true); err != nil || !slices.Equal(again, got) {
			t.Errorf("%q shows as %q", got, CommandLine(got))
		}
	}
	for _, line := range []string{"", "  ", "a && b", "a|b", "a > f", "a; b", "a $X", "a `b`", `a "$X"`, "a *.go", "a ~/x", "a # b", "A=1 make", `a "b`, `a 'b`, `a \`, "a\nb", "a\u202eb", `""`, strings.Repeat("a", 1001)} {
		if got, err := SplitCommand(line, true); err == nil {
			t.Errorf("accepted %q as %q", line, got)
		}
	}
	if got, err := SplitCommand(`.\gradlew.bat "C:\a b\"`, false); err != nil || !slices.Equal(got, []string{`.\gradlew.bat`, `C:\a b\`}) {
		t.Error(got, err)
	}
}

package extbridge

import (
	"strings"
	"testing"
)

func TestCommandManifest(t *testing.T) {
	manifest := func(shortcut, commands string) error {
		_, err := ParseManifest([]byte(`{"id":"a.b","name":"A","version":"1.0.0","api":1,"main":"m.ts",
			"commands":{"go":{"title":"Go","shortcut":"` + shortcut + `"}},"permissions":{"commands":[` + commands + `]}}`))
		return err
	}
	for _, s := range []string{"", "Ctrl+K", "Ctrl+Alt+Shift+9", "Alt+X", "F9", "Shift+F12", "Ctrl+Alt+K S", "Ctrl+K Ctrl+C"} {
		if err := manifest(s, ""); err != nil {
			t.Error(s, err)
		}
	}
	for _, s := range []string{"K", "Shift+K", "ctrl+k", "Alt+Ctrl+K", "Ctrl+Left", "Ctrl+Tab", "Enter", "F13", "F0", "Ctrl+K Ctrl+C X", "Ctrl+", " "} {
		if manifest(s, "") == nil {
			t.Error("accepted", s)
		}
	}
	if err := manifest("", `"save","undo"`); err != nil {
		t.Error(err)
	}
	for _, s := range []string{`"quit"`, `"save","save"`, `""`} {
		if manifest("", s) == nil {
			t.Error("accepted", s)
		}
	}
	a, b := Permissions{Commands: []string{"undo", "save"}}, Permissions{Commands: []string{"save", "undo"}}
	if a.Digest() != b.Digest() || a.Digest() == (Permissions{}).Digest() || a.Commands[0] != "undo" {
		t.Error("digest")
	}
	if got := strings.Join(a.Describe(), "|"); got != "Run commands of Quack: Save File, Undo" {
		t.Error(got)
	}
}

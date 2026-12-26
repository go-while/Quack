package extbridge

import (
	"strings"
	"testing"
)

func TestListingMetadata(t *testing.T) {
	const base = `{"id":"pond.tools","name":"Tools","version":"1.0.0","api":1,"main":"main.ts","commands":{"swim":{"title":"Swim"}}`
	const details = `,"author":"Pond","license":"MIT","categories":["Git"],"icon":"assets/icon.png","screenshots":["preview.jpg"]}`
	m, err := ParseManifest([]byte(base + details))
	if err != nil || m.Author != "Pond" || m.Icon != "assets/icon.png" || m.Categories[0] != "Git" || m.License != "MIT" || m.Screenshots[0] != "preview.jpg" {
		t.Fatal(m, err)
	}
	for _, bad := range []string{`,"icon":"../other.png"}`, `,"screenshots":["https://example.test/track"]}`, `,"categories":[""]}`, `,"author":"A\nB"}`, `,"author":"A\u202eB"}`, `,"licence":"MIT"}`, `,"license":"` + strings.Repeat("x", 121) + `"}`, `}{}`} {
		if _, err := ParseManifest([]byte(base + bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

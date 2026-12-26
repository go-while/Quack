package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuackEditor/Quack/internal/registry"
)

func TestMirrorImages(t *testing.T) {
	files := make(map[string][]byte)
	add := func(size int) string {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, size, size))); err != nil {
			t.Fatal(err)
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
		files[hash+".png"] = buf.Bytes()
		return hash
	}
	icon, shot, hi := add(1), add(2), add(4)
	e := registry.Entry{Icon: icon, Screenshots: []string{shot}, Screenshots2x: map[string]string{shot: hi}}
	idx := &registry.Index{Extensions: []registry.Entry{e, e}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		if r.URL.Path == "/bad/"+name {
			w.Write(files[icon+".png"])
			return
		}
		w.Write(files[name])
	}))
	defer server.Close()
	dir := t.TempDir()
	if err := mirrorImages(idx, server.URL+"/images", dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("missing or changed %s: %v", name, err)
		}
	}
	if err := mirrorImages(idx, server.URL+"/bad", t.TempDir()); err == nil {
		t.Fatal("published image with incorrect digest")
	}
}

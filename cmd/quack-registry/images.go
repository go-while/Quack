package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/registry"
)

// Only the publisher supplies the origin. Every filename comes from a digest
// validated by registry.Parse. A missing or corrupt image stops publication.
func mirrorImages(idx *registry.Index, source, dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	defer client.CloseIdleConnections()
	seen := make(map[string]bool)
	for _, e := range idx.Extensions {
		images := append([]string{e.Icon}, e.Screenshots...)
		for _, hash := range e.Screenshots2x {
			images = append(images, hash)
		}
		for _, hash := range images {
			if hash == "" || seen[hash] {
				continue
			}
			name := hash + ".png"
			url := strings.TrimRight(source, "/") + "/" + name
			if err := mirrorImage(client, url, hash, filepath.Join(dir, name)); err != nil {
				return fmt.Errorf("publishing %s: %w", name, err)
			}
			seen[hash] = true
		}
	}
	return nil
}

func mirrorImage(client *http.Client, url, hash, path string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("image returned %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, registry.MaxImage+1))
	if err != nil {
		return err
	}
	if len(data) > registry.MaxImage || fmt.Sprintf("%x", sha256.Sum256(data)) != hash {
		return fmt.Errorf("oversized image or digest mismatch")
	}
	c, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || max(c.Width, c.Height) > 2*registry.MaxScreenshot {
		return fmt.Errorf("invalid or oversized PNG")
	}
	return os.WriteFile(path, data, 0644)
}

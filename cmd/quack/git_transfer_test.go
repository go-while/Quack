package main

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSyncCredentials(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ch := make(chan authPrompt, 1)
	path, closeFn, e := askSocket(ctx, "origin", ch)
	must(t, e)
	defer closeFn()
	c, e := net.Dial("unix", path)
	must(t, e)
	defer c.Close()
	_, e = io.WriteString(c, "Password")
	must(t, e)
	select {
	case p := <-ch:
		p.reply <- "example"
	case <-ctx.Done():
		t.Fatal("no prompt")
	}
	b, e := io.ReadAll(c)
	must(t, e)
	if string(b) != "example" {
		t.Fatal("missing response")
	}
	if strings.Contains(transferError(ctx, "origin", []byte("https://example:token@host")).Error(), "token") {
		t.Fatal("credential leaked")
	}
}
func TestSyncFetch(t *testing.T) {
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	run("update-ref", "-d", s.Pull.ref())
	ctx, cancel := context.WithCancel(context.Background())
	_, err := transfer(ctx, s, "origin", nil, "fetch", "--", "origin")
	must(t, err)
	if snapshotFor(t, root).Pull.ID != s.Head {
		t.Fatal("failed to fetch")
	}
	cancel()
	if _, e := transfer(ctx, s, "origin", nil, "fetch", "--", "origin"); e == nil {
		t.Fatal("canceled fetch")
	}
	if defaults().AutoFetch || defaults().FetchMinutes != 5 {
		t.Fatal("unexpected network activity")
	}

}
func TestSyncBusyTransferKeepsChannels(t *testing.T) {
	a := previewApp(t)
	a.palette = &themes[0]
	s := syncSnapshot{Branch: "main", Head: "1234567"}
	prompts, progress := make(chan authPrompt, 1), make(chan string, 1)
	u := &a.syncUI
	u.busy, u.prompts, u.progress = make(chan func(), 1), prompts, progress
	a.fetchSync(s, []string{"origin"}, false, nil)
	a.fetchSync(s, []string{"origin"}, true, nil)
	a.checkPush(s, pushReceipt{Remote: "origin", Branch: "main"})
	a.pushTag(s, "origin", "v1")
	a.picker.choose(1) // Confirm
	a.showPush(pushReview{snapshot: s, target: syncTarget{Remote: "origin", Branch: "main"}})
	a.picker.choose(1) // Publish
	a.picker.choose(1) // Confirm
	if u.prompts != prompts || u.progress != progress {
		t.Fatal("a refused transfer detached the active transfer's prompts or progress")
	}
}

func TestSyncTransferProgress(t *testing.T) {
	progress := make(chan string, 1)
	log := transferLog{remote: "origin", progress: progress}
	io.WriteString(&log, "remote: Counting objects:  12% (12/100) secret\r")
	if len(progress) != 1 || <-progress != "12% · Counting objects · origin" {
		t.Fatal("unrecognized transfer progress")
	}
	io.WriteString(&log, strings.Repeat("x", 10000))
	if len(log.tail) > 8192 || len(progress) > 0 {
		t.Fatal("unbounded output")
	}
}

func TestSyncTransferRespectsProtocolSettings(t *testing.T) {
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	ctx := context.Background()
	t.Run("narrow env", func(t *testing.T) {
		t.Setenv("GIT_ALLOW_PROTOCOL", "https:ssh")
		if _, err := transfer(ctx, s, "origin", nil, "ls-remote", "--", "origin"); err == nil {
			t.Fatal("ignored inherited GIT_ALLOW_PROTOCOL")
		}
	})
	t.Run("empty env", func(t *testing.T) {
		t.Setenv("GIT_ALLOW_PROTOCOL", "")
		if _, err := transfer(ctx, s, "origin", nil, "ls-remote", "--", "origin"); err == nil {
			t.Fatal("ignored empty GIT_ALLOW_PROTOCOL")
		}
	})
	t.Run("config", func(t *testing.T) {
		run("config", "protocol.file.allow", "never")
		if _, err := transfer(ctx, s, "origin", nil, "ls-remote", "--", "origin"); err == nil {
			t.Fatal("ignored protocol.file.allow=never")
		}
	})
}

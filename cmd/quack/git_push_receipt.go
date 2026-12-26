package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Persist the requested ref change before handing it to Git. When Git or
// Quack is interrupted the only recovery action is a read of the server.
type pushReceipt struct {
	Remote, Branch, AddressID, Before, After string
}

func (p pushReview) receipt() pushReceipt {
	_, after := p.local()
	if p.delete {
		after = ""
	}
	return pushReceipt{p.target.Remote, p.target.Branch, sessionID(p.url), p.target.ID, after}
}
func receiptPath(s syncSnapshot) (string, error) {
	dir, e := syncHome(s.Common)
	return filepath.Join(dir, "push.json"), e
}
func readReceipt(s syncSnapshot) (*pushReceipt, error) {
	path, e := receiptPath(s)
	if e != nil {
		return nil, e
	}
	data, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var rec pushReceipt
	if e = json.Unmarshal(data, &rec); e != nil {
		return nil, e
	}
	return &rec, nil
}
func (r pushReceipt) record(s syncSnapshot) error {
	path, e := receiptPath(s)
	if e != nil {
		return e
	}
	if prior, e := readReceipt(s); e != nil {
		return e
	} else if prior != nil {
		return errors.New("Check the previous Push before sending another update")
	}
	return atomicWrite(path, 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(r) }, nil)
}
func (r pushReceipt) clear(s syncSnapshot) error {
	prior, e := readReceipt(s)
	if e != nil {
		return e
	}
	if prior == nil || *prior != r {
		return errors.New("Pending Push changed · check again")
	}
	path, e := receiptPath(s)
	if e != nil {
		return e
	}
	return os.Remove(path)
}
func (r pushReceipt) verify(ctx context.Context, s syncSnapshot, prompts chan authPrompt) (string, error) {
	addr, e := gitRun(ctx, s.Root, "", "remote", "get-url", "--push", "--all", "--", r.Remote)
	if e != nil || sessionID(addr) != r.AddressID {
		return "", errors.New("Push address changed · check the previous destination")
	}
	ref := "refs/heads/" + r.Branch
	out, e := transfer(ctx, s, r.Remote, prompts, "ls-remote", "--refs", "--", addr, ref)
	if e != nil {
		return "", e
	}
	var current string
	for _, line := range strings.Split(out, "\n") {
		id, name, ok := strings.Cut(line, "\t")
		if ok && name == ref {
			current = id
			break
		}
	}
	status := "Server branch has changed"
	switch current {
	case r.After:
		status = "Server matches the requested update"
	case r.Before:
		status = "Server still has the previous state"
	}
	if current == "" {
		status += " · absent"
	} else {
		status += fmt.Sprintf(" · %.7s", current)
	}
	return status, r.clear(s)
}

func (a *app) checkPush(s syncSnapshot, r pushReceipt) {
	prompts := make(chan authPrompt, 1)
	var status string
	a.syncTransfer(s, "Checking "+r.Remote+"/"+r.Branch, prompts, nil, func(ctx context.Context) error {
		var e error
		status, e = r.verify(ctx, s, prompts)
		return e
	}, func(e error) {
		if e != nil {
			a.syncMenu(choice(iconWarning, e.Error(), nil), closeChoice(), choice(iconTrash, "Forget pending check", func() {
				a.syncConfirm(choice(iconTrash, "Forget the check without updating the server", nil).risky(), func() {
					a.syncChange(s, "Forget check", false, func(context.Context) error { return r.clear(s) }, nil)
				})
			}).risky().more())
			return
		}
		title := choice(iconInfo, status, nil)
		if text, id, ok := strings.Cut(status, " · "); ok && shortHash(id) {
			title = a.refAction(s, iconInfo, "%s · %s", nil, plain(text), id)
		}
		a.syncMenu(title, closeChoice(), choice(iconDownload, "Fetch "+r.Remote, func() { a.fetchSync(s, []string{r.Remote}, false, nil) }))
	})
}

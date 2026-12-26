package main

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
)

type pushReview struct {
	progress             chan string
	files                commitDetails
	ref                  commitRef
	snapshot             syncSnapshot
	target               syncTarget
	url                  string
	outgoing, removed    []string
	delete, force, track bool
	branch               string // to push instead of the current one
}

// The local branch to push and its commit.
func (p pushReview) local() (name, id string) {
	if p.branch == "" {
		return p.snapshot.Branch, p.snapshot.Head
	}
	return p.branch, p.snapshot.Refs["refs/heads/"+p.branch]
}

func (p *pushReview) prepare(ctx context.Context) error {
	s, t := p.snapshot, p.target
	name, id := p.local()
	if !slices.Contains(s.Remotes, t.Remote) || id == "" || name == "" || t.Branch == "" || strings.HasPrefix(t.Branch, "-") {
		return errors.New("Select a local branch and a remote destination")
	}
	if _, err := gitRun(ctx, s.Root, "", "check-ref-format", "refs/heads/"+t.Branch); err != nil {
		return errors.New("Invalid destination branch")
	}
	addr, e := gitRun(ctx, s.Root, "", "remote", "get-url", "--push", "--all", "--", t.Remote)
	if e != nil {
		return errors.New("Check the remote URL")
	}
	if e = checkRemoteURL(addr); e != nil {
		return e
	}
	p.url = addr
	if p.delete && t.ID == "" {
		return errors.New("Fetch the remote before deleting")
	}
	list := func(id, base string) ([]string, error) {
		args := []string{"log", "--no-show-signature", "--format=%H %s", id}
		if base != "" {
			args = append(args, "^"+base)
		} else {
			args = append(args, "--not", "--remotes="+t.Remote)
		}
		out, e := gitRun(ctx, s.Root, "", append(args, "--")...)
		if out == "" {
			return nil, e
		}
		return strings.Split(out, "\n"), e
	}
	if !p.delete {
		from := t.ID
		if from == "" {
			from, e = gitRun(ctx, s.Root, "", "hash-object", "-t", "tree", "--stdin")
			if e != nil {
				return e
			}
		}
		p.ref = commitRef{ID: id, From: from, Left: t.name(), Right: name}
		if p.files, e = p.ref.load(ctx, s.Root); e != nil {
			return e
		}
		p.outgoing, e = list(id, t.ID)
		if e != nil {
			return e
		}
	}
	if t.ID != "" {
		p.removed, e = list(t.ID, id)
	}
	return e
}
func (p pushReview) send(ctx context.Context, prompts chan authPrompt) error {
	s, t := p.snapshot, p.target
	name, id := p.local()
	current, e := syncRead(ctx, s.Root, s)
	if e != nil {
		return e
	}
	if current.Head != s.Head || current.Branch != s.Branch || current.Refs[t.ref()] != t.ID || (!p.delete && t.ID != "" && current.Push != s.Push) {
		return errCheckoutMoved
	}
	if p.branch != "" {
		_, was := s.targets(name)
		if _, now := current.targets(name); now != was || current.Refs["refs/heads/"+name] != id {
			return errCheckoutMoved
		}
	}
	addr, e := gitRun(ctx, s.Root, "", "remote", "get-url", "--push", "--all", "--", t.Remote)
	if e != nil || addr != p.url {
		return errors.New("Remote address changed · review again")
	}
	if !p.force && !p.delete && t.ID != "" {
		if _, e = gitRun(ctx, s.Root, "", "merge-base", "--is-ancestor", t.ID, id); e != nil {
			return errors.New("Remote has other commits · fetch and compare first")
		}
	}
	ref := "refs/heads/" + t.Branch
	src := id
	if p.delete {
		src = ""
	}
	// Always bind a reviewed update to its expected server ID. A normal push
	// additionally requires the ancestry check above. Empty ID means create.
	receipt := p.receipt()
	if e := receipt.record(s); e != nil {
		return e
	}
	_, e = transferProgress(ctx, s, t.Remote, prompts, p.progress, "push", "--progress", "--no-follow-tags", "--recurse-submodules=no", "--force-with-lease="+ref+":"+t.ID, "--", t.Remote, src+":"+ref)
	if e != nil {
		return e
	}
	if e = receipt.clear(s); e != nil {
		return e
	}
	if p.track && !p.delete {
		_, e = gitRun(ctx, s.Root, "", "branch", "--set-upstream-to="+t.ref(), "--", name)
		if e != nil {
			return errors.New("Branch published · set upstream manually")
		}
	}
	return nil
}
func (a *app) reviewPush(p pushReview) {
	a.syncTask("Reading outgoing changes", func(ctx context.Context) (func(), error) {
		if r, e := readReceipt(p.snapshot); e != nil {
			return nil, e
		} else if r != nil {
			return func() {
				a.syncMenu(choice(iconWarning, "Check previous Push first", nil), cancelChoice(), a.verifyAction(p.snapshot, *r))
			}, nil
		}
		e := p.prepare(ctx)
		return func() { a.showPush(p) }, e
	})
}
func (a *app) showPush(p pushReview) {
	s, t := p.snapshot, p.target
	name, id := p.local()
	local := s.current()
	if p.branch != "" {
		local = "refs/heads/" + name
	}
	word := "commits"
	if len(p.outgoing) == 1 {
		word = "commit"
	}
	send := a.refAction(s, iconArrowUp, "Push %s %s to %s", nil, plain(strconv.Itoa(len(p.outgoing))), plain(word), t.ref())
	if p.delete {
		send = a.refAction(s, iconTrash, "Delete %s", nil, t.ref()).risky()
	} else if p.force {
		send = a.refAction(s, iconUpload, "Force Push with Lease · %s", nil, t.ref()).risky()
	} else if t.ID == "" {
		send = a.refAction(s, iconUpload, "Publish %s → %s", nil, local, t.ref())
	}
	label := send.label
	compare := a.refAction(s, iconCompare, "Compare tips · %s → %s", func() {
		a.syncHistory(s)
		a.compareHistory(historyRange{base: historyTarget{id: t.ID, branch: t.name()}, target: historyTarget{id: id, branch: name}, tips: true}, "")
	}, t.ref(), local)
	fetch := choice(iconDownload, "Fetch "+t.Remote, func() { a.fetchSync(s, []string{t.Remote}, false, nil) })
	run := func() {
		prompts := make(chan authPrompt, 1)
		job := p
		job.progress = make(chan string, 1)
		a.syncTransfer(s, label, prompts, job.progress, func(ctx context.Context) error { return job.send(ctx, prompts) }, func(err error) {
			if err != nil {
				items := []menuAction{closeChoice()}
				if r, e := readReceipt(s); e == nil && r != nil {
					items = append(items, a.verifyAction(s, *r))
				}
				items = append(items, fetch)
				if t.ID != "" {
					items = append(items, compare)
				}
				a.syncMenu(a.refAction(s, iconWarning, "%s · %s", nil, t.ref(), plain(err.Error())), items...)
				return
			}
			a.notify(iconCheck, label+" complete")
		})
	}
	// The commits can fill the window, so they follow what to do with them.
	actions := []menuAction{cancelChoice()}
	if len(p.removed) > 0 && !p.force && !p.delete {
		actions = append(actions, fetch.noted("Remote has other commits"))
	} else if p.delete || p.force {
		ask := send.more()
		ask.run = func() { a.confirmName(send, t.Branch, run) }
		actions = append(actions, ask)
	} else if t.ID != id {
		ask := send.more()
		ask.run = func() { a.syncConfirm(send, run) }
		actions = append(actions, ask)
	}
	if !p.delete {
		actions = append(actions, choice(iconGitDiff, "Changed files", func() {
			a.syncHistory(s)
			a.replaceInspection("", 0, p.ref)
		}).noted(strconv.Itoa(len(p.files.paths))))
	} else if t.ID != "" {
		actions = append(actions, compare)
	}
	actions = append(actions, a.commitMenu(s, "Only on the remote", p.removed)...)
	actions = append(actions, a.commitMenu(s, "Outgoing", p.outgoing)...)
	a.syncMenu(a.refAction(s, iconArrowUp, "%s → %s", nil, local, t.ref()), actions...)
}

// Without a name, publish the current branch.
func (a *app) publishBranch(s syncSnapshot, name string) {
	local, initial := s.current(), s.Branch
	if name != "" {
		local, initial = "refs/heads/"+name, name
	}
	title := a.refAction(s, iconUpload, "Publish %s", nil, local)
	a.chooseRemote(s, title, func(remote string) {
		a.syncInput(a.refAction(s, iconUpload, "Publish %s to %s", nil, local, plain(remote)), "Destination branch", initial, func(branch string) {
			t := s.target(remote, branch)
			if t.ID != "" && (name == "" || name == s.Branch) {
				a.message("Branch already exists · choose Set Push Destination")
				return
			}
			if t.ID != "" {
				p := pushReview{snapshot: s, target: t, branch: name}
				list := []menuAction{cancelChoice(), a.refAction(s, iconRemote, "Set as Upstream of %s", func() { a.setUpstream(s, name, t.ref()) }, local)}
				if _, id := p.local(); id != t.ID {
					list = append(list, a.refAction(s, iconArrowUp, "Push to %s", func() { a.reviewPush(p) }, t.ref()).more())
				}
				a.syncMenu(a.refAction(s, iconInfo, "%s already exists", nil, t.ref()), list...)
				return
			}
			a.syncMenu(a.refAction(s, iconUpload, "Publish %s → %s", nil, local, t.ref()),
				choice(iconArrowDown, "Publish and set upstream", func() { a.reviewPush(pushReview{snapshot: s, target: t, branch: name, track: true}) }).more(),
				choice(iconUpload, "Publish and keep current upstream", func() { a.reviewPush(pushReview{snapshot: s, target: t, branch: name}) }).more())
		})
	})
}
func (a *app) pushCurrent(s syncSnapshot) {
	if s.Push.ID == "" {
		a.publishBranch(s, "")
		return
	}
	a.reviewPush(pushReview{snapshot: s, target: s.Push})
}
func (a *app) verifyAction(s syncSnapshot, r pushReceipt) menuAction {
	return a.refAction(s, iconCheck, "Check Push to %s", func() { a.checkPush(s, r) }, "refs/remotes/"+r.Remote+"/"+r.Branch)
}

func (a *app) pushActions(s syncSnapshot) []menuAction {
	list := []menuAction{choice(iconUpload, "Publish Branch", func() { a.publishBranch(s, "") }).more()}
	if r, e := readReceipt(s); e == nil && r != nil {
		list = append(list, a.verifyAction(s, *r))
	}
	if s.Push.ID != "" {
		list = append(list, choice(iconUpload, "Force Push with Lease", func() { a.reviewPush(pushReview{snapshot: s, target: s.Push, force: true}) }).risky().more())
	}
	return append(list, choice(iconTrash, "Delete Remote Branch", func() {
		title := choice(iconTrash, "Delete on remote", nil)
		a.chooseRemote(s, title, func(remote string) {
			refs := s.remoteBranches(remote)
			a.syncMenu(title, a.refMenu(s, refs, nil, func(i int) {
				a.reviewPush(pushReview{snapshot: s, target: s.target(remote, strings.TrimPrefix(refs[i], "refs/remotes/"+remote+"/")), delete: true})
			})...)
		})
	}).risky().more())
}

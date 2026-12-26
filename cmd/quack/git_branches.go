package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

func checkBranchName(ctx context.Context, root, name string) error {
	if strings.HasPrefix(name, "-") || name == "HEAD" {
		return errors.New("Invalid branch name")
	}
	if _, err := gitRun(ctx, root, "", "check-ref-format", "refs/heads/"+name); err != nil {
		return errors.New("Invalid branch name")
	}
	return nil
}
func branchCheck(ctx context.Context, s syncSnapshot, name, id string) error {
	if name != s.Branch {
		info, err := gitRun(ctx, s.Root, "", "worktree", "list", "--porcelain", "-z")
		if err != nil {
			return err
		}
		if slices.Contains(strings.Split(info, "\x00"), "branch refs/heads/"+name) {
			return errors.New("Branch checked out in another working tree")
		}
	}
	now, err := gitRun(ctx, s.Root, "", "rev-parse", "--verify", "refs/heads/"+name)
	if err != nil || now != id {
		return errCheckoutMoved
	}
	return nil
}

// Ask for the name of a new branch at a commit, or of an existing one there.
func (a *app) nameBranch(s syncSnapshot, title menuAction, action, id, rename string) {
	a.syncInput(title, "New branch name", rename, func(newName string) {
		a.syncChange(s, action, false, func(ctx context.Context) error {
			if err := checkBranchName(ctx, s.Root, newName); err != nil {
				return err
			}
			args := []string{"branch", "--no-track", "--", newName, id}
			if rename != "" {
				if e := branchCheck(ctx, s, rename, id); e != nil {
					return e
				}
				args = []string{"branch", "-m", "--", rename, newName}
			}
			_, err := gitRun(ctx, s.Root, "", args...)
			return err
		}, nil)
	})
}

func (a *app) branchHere(s syncSnapshot, id string) menuAction {
	return choice(iconBranch, "Create Branch Here", func() {
		a.nameBranch(s, a.refAction(s, iconBranch, "Create a branch at %s", nil, id), "Create branch", id, "")
	})
}

func (a *app) renameBranch(s syncSnapshot, id, name string) menuAction {
	return a.refAction(s, iconRename, "Rename %s", func() {
		a.nameBranch(s, a.refAction(s, iconRename, "Rename %s", nil, "refs/heads/"+name), "Rename "+name, id, name)
	}, "refs/heads/"+name)
}

// Empty for the current branch, which can't be deleted.
func (a *app) deleteBranch(s syncSnapshot, id, name string) []menuAction {
	if name == s.Branch {
		return nil
	}
	return []menuAction{a.refAction(s, iconTrash, "Delete local %s", func() {
		a.syncTask("Checking branch", func(ctx context.Context) (func(), error) {
			out, e := gitRun(ctx, s.Root, "", "log", "--no-show-signature", "--format=%H %s", s.Head+".."+id, "--")
			return func() {
				del := func() {
					a.syncChange(s, "Delete "+name, false, func(ctx context.Context) error {
						if e := branchCheck(ctx, s, name, id); e != nil {
							return e
						}
						_, e := gitRun(ctx, s.Root, "", "branch", "-D", "--", name)
						return e
					}, nil)
				}
				if out == "" {
					a.syncConfirm(a.refAction(s, iconTrash, "Delete local branch %s", nil, "refs/heads/"+name).risky(), del)
					return
				}
				force := a.refAction(s, iconTrash, "Force Delete %s", nil, "refs/heads/"+name).risky().more()
				title := force
				force.run = func() { a.confirmName(title, name, del) }
				list := append([]menuAction{cancelChoice(), force}, a.commitMenu(s, "Only on this branch", strings.Split(out, "\n"))...)
				a.syncMenu(a.refAction(s, iconWarning, "%s is not merged into %s", nil, "refs/heads/"+name, s.current()), list...)
			}, e
		})
	}, "refs/heads/"+name).risky()}
}

func (a *app) chooseRemote(s syncSnapshot, title menuAction, pick func(string)) {
	list := make([]menuAction, len(s.Remotes))
	for i, remote := range s.Remotes {
		remote := remote
		list[i] = choice(iconRemote, remote, func() { pick(remote) })
	}
	a.syncMenu(title, list...)
}

// The branches known to exist on a remote, as full references.
func (s syncSnapshot) remoteBranches(remote string) (refs []string) {
	for ref := range s.Refs {
		if strings.HasPrefix(ref, "refs/remotes/"+remote+"/") {
			refs = append(refs, ref)
		}
	}
	slices.Sort(refs)
	return refs
}

func (a *app) setSyncTarget(s syncSnapshot, push bool) {
	if s.Branch == "" {
		a.message("Checkout a local branch first")
		return
	}
	hint, now := "Pull from", s.Pull
	title := a.refAction(s, iconArrowDown, "Pull %s from", nil, s.current())
	if push {
		hint, now = "Push to", s.Push
		title = a.refAction(s, iconArrowUp, "Push %s to", nil, s.current())
	}
	a.chooseRemote(s, title, func(remote string) {
		prefix := "refs/remotes/" + remote + "/"
		branches := s.remoteBranches(remote)
		if len(branches) == 0 {
			a.message("Fetch " + remote + " first")
			return
		}
		note := func(i int) string {
			if branches[i] == now.ref() {
				return "Current"
			}
			return ""
		}
		a.syncMenu(title, a.refMenu(s, branches, note, func(i int) {
			branch := strings.TrimPrefix(branches[i], prefix)
			if !push {
				a.setUpstream(s, s.Branch, prefix+branch)
				return
			}
			a.syncChange(s, hint+" "+remote+"/"+branch, false, func(ctx context.Context) error {
				key := "branch." + s.Branch + "."
				if _, e := gitRun(ctx, s.Root, "", "config", "--local", "--", key+"pushRemote", remote); e != nil {
					return e
				}
				_, e := gitRun(ctx, s.Root, "", "config", "--local", "--", key+"quackPushBranch", branch)
				return e
			}, nil)
		})...)
	})
}

// Pull a local branch from a remote-tracking branch from now on.
func (a *app) setUpstream(s syncSnapshot, name, ref string) {
	a.syncChange(s, "Pull from "+shortRef(ref), false, func(ctx context.Context) error {
		_, err := gitRun(ctx, s.Root, "", "branch", "--set-upstream-to="+ref, "--", name)
		return err
	}, nil)
}

func isHelperName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func hasRemoteHelper(addr string) bool {
	i := strings.Index(addr, "::")
	if i < 0 {
		return false
	}
	if j := strings.Index(addr, "://"); j >= 0 && j < i {
		return false
	}
	if isHelperName(addr[:i]) {
		return true
	}
	if strings.Contains(addr[:i], "/") {
		return false
	}
	rest := addr
	if user, after, ok := strings.Cut(rest, "@"); ok && !strings.ContainsAny(user, ":/") {
		rest = after
	}
	if !strings.HasPrefix(rest, "[") {
		return true
	}
	host, path, ok := strings.Cut(rest[1:], "]:")
	if !ok || path == "" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err != nil || !ip.Is6()
}

func checkRemoteURL(addr string) error {
	if addr == "" || strings.HasPrefix(addr, "-") || strings.ContainsAny(addr, "\r\n") || hasRemoteHelper(addr) {
		return errors.New("Invalid remote address")
	}
	if strings.Contains(addr, "://") {
		u, e := url.Parse(addr)
		if e != nil {
			return errors.New("Invalid remote URL")
		}
		switch u.Scheme {
		case "https", "http", "ssh", "git", "file":
		default:
			return errors.New("Use an HTTPS, SSH, Git or file URL")
		}
		if u.RawQuery != "" || u.Fragment != "" || u.User != nil && u.Scheme != "ssh" {
			return errors.New("Keep credentials out of remote URLs")
		}
		if _, ok := u.User.Password(); ok {
			return errors.New("Keep credentials out of remote URLs")
		}
	}
	return nil
}
func (a *app) manageRemotes(s syncSnapshot) {
	change := func(args ...string) {
		a.syncChange(s, "Remote "+args[0], false, func(ctx context.Context) error {
			if strings.HasPrefix(args[1], "-") || strings.TrimSpace(args[1]) == "" || args[0] == "rename" && strings.HasPrefix(args[2], "-") {
				return errors.New("Invalid remote name")
			}
			if args[0] == "add" || args[0] == "set-url" {
				if e := checkRemoteURL(args[2]); e != nil {
					return e
				}
			}
			_, err := gitRun(ctx, s.Root, "", append([]string{"remote"}, args...)...)
			if err != nil {
				return fmt.Errorf("Could not %s remote · check the name and URL", args[0])
			}
			return nil
		}, nil)
	}
	list := []menuAction{choice(iconPlus, "Add Remote", func() {
		title := choice(iconPlus, "Add Remote", nil)
		a.syncInput(title, "Remote name", "", func(name string) {
			a.syncInput(choice(iconPlus, "Add Remote · "+name, nil), "Remote URL", "", func(addr string) { change("add", name, addr) })
		})
	}).more()}
	for _, remote := range s.Remotes {
		remote := remote
		list = append(list, choice(iconRemote, remote, func() { a.remoteMenu(s, remote, change) }).more())
	}
	a.syncMenu(choice(iconRemote, "Manage remotes", nil), list...)
}

// The configured addresses of a remote, without passwords or tokens.
func (s syncSnapshot) remoteURLs(remote string) (list []string) {
	for _, rec := range strings.Split(s.URLs, "\x00") {
		if addr, ok := strings.CutPrefix(rec, "remote."+remote+".url\n"); ok && addr != "" {
			list = append(list, hideCredentials(addr))
		}
	}
	return list
}

// Tokens can take the place of the user name, except with SSH.
func hideCredentials(addr string) string {
	scheme, rest, ok := strings.Cut(addr, "://")
	if !ok {
		return addr
	}
	host, path, slash := strings.Cut(rest, "/")
	if at := strings.LastIndexByte(host, '@'); at >= 0 {
		user, _, _ := strings.Cut(host[:at], ":")
		host = host[at+1:]
		if scheme == "ssh" && user != "" {
			host = user + "@" + host
		}
	}
	if slash {
		host += "/" + path
	}
	return scheme + "://" + host
}

func (a *app) remoteMenu(s syncSnapshot, remote string, change func(...string)) {
	var deps []string
	for k, v := range s.Config {
		if v == remote && (strings.HasSuffix(k, ".remote") || strings.HasSuffix(k, ".pushremote")) {
			key := strings.TrimPrefix(k, "branch.")
			if name := key[:strings.LastIndexByte(key, '.')]; !slices.Contains(deps, name) {
				deps = append(deps, name)
			}
		}
	}
	slices.Sort(deps)
	ask := func(icon symbol, label, prompt, initial string, done func(string)) menuAction {
		return choice(icon, label, func() {
			a.syncInput(choice(icon, label+" · "+remote, nil), prompt, initial, done)
		}).more()
	}
	var list []menuAction
	for _, addr := range s.remoteURLs(remote) {
		addr := addr
		list = append(list, choice(iconClipboard, addr, func() {
			a.copyWithNotice(addr, "Remote URL copied", "remote URL")
		}).noted("Copy"))
	}
	a.syncMenu(choice(iconRemote, remote, nil), append(list,
		ask(iconPencil, "Edit URL", "New URL", "", func(addr string) { change("set-url", remote, addr) }),
		ask(iconRename, "Rename Remote", "New name", remote, func(name string) { change("rename", remote, name) }),
		choice(iconTrash, "Remove Remote", func() {
			label, refs := "Remove %s from this computer", []string{plain(remote)}
			for i, name := range deps {
				if i == 0 {
					label += " · used by"
				}
				label += " %s"
				refs = append(refs, "refs/heads/"+name)
			}
			a.syncConfirm(a.refAction(s, iconTrash, label, nil, refs...).risky(), func() { change("remove", remote) })
		}).risky().more())...)
}

// Everything the Git controls have no button for, grouped by what it
// changes.
func (a *app) branchMenu(s syncSnapshot) []menuAction {
	list := section("Combine",
		choice(iconMerge, "Merge Branch", func() { a.pickMerge(s) }).more(),
		choice(iconRebase, "Rebase onto Branch", func() { a.pickRebase(s) }).more(),
		choice(iconPencil, "Interactive Rebase", func() { a.rebaseRecent(s) }))
	last := section("Last commit",
		choice(iconCommit, "Amend Last Commit", a.startAmend),
		choice(iconUndo, "Undo Last Commit", func() { a.undoCommit(s) }))
	if s.Head != "" {
		last[0] = last[0].notedRef(a.refAction(s, iconCommit, "%s", nil, s.Head))
	}
	list = append(list, last...)
	list = append(list, section("Stash",
		choice(iconStash, "Stash Changes", func() { a.stashChanges(s) }).more(),
		choice(iconClock, "Stashes", func() { a.pickStash(s) }).more())...)
	var local []menuAction
	if s.Head != "" {
		local = append(local, a.branchHere(s, s.Head).more())
		if s.Branch != "" {
			local = append(local, a.renameBranch(s, s.Head, s.Branch).more())
		}
	}
	list = append(list, section("Branch", append(local, a.pushActions(s)...)...)...)
	return append(list, section("Remotes",
		a.noteTarget(s, s.Pull, choice(iconArrowDown, "Set Pull Upstream", func() { a.setSyncTarget(s, false) }).more()),
		a.noteTarget(s, s.Push, choice(iconArrowUp, "Set Push Destination", func() { a.setSyncTarget(s, true) }).more()),
		choice(iconRemote, "Manage Remotes", func() { a.manageRemotes(s) }).more())...)
}

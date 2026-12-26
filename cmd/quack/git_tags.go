package main

import (
	"context"
	"errors"
	"strings"
)

type gitRef struct{ name, id string }

// List branches and tags with the commits they stand for, in the order of
// their full names. An annotated tag stands for the commit it describes. Skip
// aliases like origin/HEAD and tags of anything other than a commit.
func readRefs(ctx context.Context, root string) (list []gitRef, err error) {
	out, err := gitRun(ctx, root, "", "for-each-ref", "--format=%(refname)%09%(symref)%09%(objecttype)%09%(objectname)%09%(*objecttype)%09%(*objectname)", "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 4 {
			f = append(f, "", "") // trimmed from the last line
		}
		if len(f) != 6 || f[1] != "" {
			continue
		}
		if f[2] == "tag" {
			f[2], f[3] = f[4], f[5]
		}
		if f[2] == "commit" {
			list = append(list, gitRef{f[0], f[3]})
		}
	}
	return list, nil
}

func (r historyRef) branch() bool { return !r.remote && !r.tag }

// The full name of a reference in the graph.
func (r historyRef) full() string {
	switch {
	case r.tag:
		return "refs/tags/" + r.name
	case r.remote:
		return "refs/remotes/" + r.name
	}
	return "refs/heads/" + r.name
}

func (a *app) refColor(r historyRef, lane ink) ink {
	if r.tag {
		return a.gold
	}
	return lane
}

func (a *app) createTag(s syncSnapshot, id string) {
	a.syncInput(a.refAction(s, iconTag, "Create a tag at %s", nil, id), "Tag name", "", func(name string) {
		if s.Refs["refs/tags/"+name] != "" {
			a.message("Tag " + name + " already exists")
			return
		}
		create := func(message string) {
			a.syncChange(s, "Create tag", false, func(ctx context.Context) error {
				if strings.HasPrefix(name, "-") {
					return errors.New("Invalid tag name")
				}
				if _, err := gitRun(ctx, s.Root, "", "check-ref-format", "refs/tags/"+name); err != nil {
					return errors.New("Invalid tag name")
				}
				// Without a message, signing would open Git's own editor.
				args := []string{"-c", "tag.gpgSign=false", "tag", "--", name, id}
				if message != "" {
					args = []string{"tag", "-a", "--cleanup=whitespace", "-F", "-", "--", name, id}
				}
				_, err := gitRun(ctx, s.Root, message, args...)
				return err
			}, func(err error) {
				if err != nil {
					a.notify(iconWarning, err.Error())
					return
				}
				a.notify(iconCheck, "Created tag "+name+" at "+id[:7])
			})
		}
		title := a.refAction(s, iconTag, "Tag %s as %s", nil, id, "refs/tags/"+name)
		a.syncMenu(title, cancelChoice(),
			choice(iconTag, "Create tag", func() { create("") }),
			choice(iconPencil, "Create tag with a message", func() {
				a.syncInput(title, "Tag message", name, func(text string) {
					if strings.TrimSpace(text) == "" {
						a.message("Write a message for the tag")
						return
					}
					create(text)
				})
			}).more())
	})
}

func (a *app) tagHere(s syncSnapshot, id string) menuAction {
	return choice(iconTag, "Create Tag Here", func() { a.createTag(s, id) })
}

// The last action deletes the tag.
func (a *app) tagMenu(s syncSnapshot, name string) (list []menuAction) {
	if len(s.Remotes) > 0 {
		list = append(list, a.refAction(s, iconArrowUp, "Push tag %s", func() {
			if len(s.Remotes) == 1 {
				a.pushTag(s, s.Remotes[0], name)
				return
			}
			a.chooseRemote(s, a.refAction(s, iconArrowUp, "Push tag %s", nil, "refs/tags/"+name), func(remote string) { a.pushTag(s, remote, name) })
		}, "refs/tags/"+name))
	}
	return append(list, a.refAction(s, iconTrash, "Delete tag %s", func() {
		a.syncConfirm(a.refAction(s, iconTrash, "Delete tag %s from this computer", nil, "refs/tags/"+name).risky(), func() { a.deleteTag(s, name) })
	}, "refs/tags/"+name).risky())
}

// Return the object behind a tag, if it still stands for the same commit.
func tagObject(ctx context.Context, s syncSnapshot, name string) (string, error) {
	ref := "refs/tags/" + name
	if id, err := gitRun(ctx, s.Root, "", "rev-parse", "--verify", ref+"^{commit}"); err != nil || id != s.Refs[ref] {
		return "", errors.New("Tag " + name + " changed · try again")
	}
	return gitRun(ctx, s.Root, "", "rev-parse", "--verify", ref)
}

func (a *app) deleteTag(s syncSnapshot, name string) {
	was := ""
	a.syncChange(s, "Delete tag", false, func(ctx context.Context) (err error) {
		if was, err = tagObject(ctx, s, name); err != nil {
			return err
		}
		_, err = gitRun(ctx, s.Root, "", "tag", "-d", "--", name)
		return err
	}, func(err error) {
		if err != nil {
			a.notify(iconWarning, err.Error())
			return
		}
		a.notify(iconCheck, "Deleted tag "+name+" · was "+was[:7])
	})
}

// Git refuses to replace a tag that is already on the server.
func (a *app) pushTag(s syncSnapshot, remote, name string) {
	label := "Push tag " + name + " to " + remote
	a.syncConfirm(a.refAction(s, iconArrowUp, "Push tag %s to %s", nil, "refs/tags/"+name, plain(remote)), func() {
		prompts, progress := make(chan authPrompt, 1), make(chan string, 1)
		a.syncTransfer(s, label, prompts, progress, func(ctx context.Context) error {
			id, err := tagObject(ctx, s, name)
			if err != nil {
				return err
			}
			_, err = transferProgress(ctx, s, remote, prompts, progress, "push", "--progress", "--no-follow-tags", "--recurse-submodules=no", "--", remote, id+":refs/tags/"+name)
			return err
		}, nil)
	})
}

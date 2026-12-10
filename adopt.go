package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// adopt makes a task the running session's own: the task of an agent seen to have ended, in its own worktree; or work
// declared abandoned, or a branch left without a worktree, in a new worktree. The adoption is recorded, and nothing is discarded. An
// owner that is live keeps its task; one whose state is unknown keeps it from every agent, and gives it up only to a person at a terminal.
func adopt(m Machine, args []string) int {
	name, err := oneTask(args, "carson adopt")
	var said []string
	if err == nil {
		said, err = m.adoptTask(name)
	}
	for _, line := range said {
		fmt.Fprintln(m.Out, line)
	}
	if err != nil {
		fmt.Fprintln(m.Out, "Not adopted: "+err.Error())
		return codeOf(err)
	}
	return done
}

func (m Machine) adoptTask(name string) ([]string, error) {
	if strings.EqualFold(name, "main") || strings.EqualFold(name, "master") {
		return nil, refuse(refused, "%s is a trunk's name, not a task's.", name)
	}
	if name == "abandoned" {
		return nil, refuse(refused, "abandoned is where carson keeps the branches of abandoned tasks, not a task's name.")
	}
	repo, err := m.repository()
	if err != nil {
		return nil, err
	}
	if t, on, found := repo.task(name); found {
		return m.takeOver(repo, t, on)
	}
	// Accept any safe local branch name that already exists as a leftover or abandoned branch, so branches abandoned by carson abandon
	// can always be adopted back; reject invalid names when nothing by that name exists.
	existing := repo.hasBranch(name) || repo.hasBranch("abandoned/"+name)
	if !existing {
		if err := newTaskName(name); err != nil {
			return nil, err
		}
	} else if !filepath.IsLocal(name) || strings.HasPrefix(name, ".") || strings.HasSuffix(name, "/") {
		return nil, refuse(refused, "%q is not a safe worktree name.", name)
	}
	return m.takeUp(repo, name)
}

// takeOver makes an ended agent's task the running session's own, in the task's worktree as it is: the previous owner is kept in the
// new record, and no file of the task is touched.
func (m Machine) takeOver(repo *repository, t task, on string) ([]string, error) {
	name := t.branch
	if t.admin == "" {
		return nil, refuse(failed, "the owner record of %s cannot be found: git keeps no administrative folder that points back to its worktree; "+settled+".", name)
	}
	record, found, err := readOwner(t.admin)
	switch {
	case err != nil:
		return nil, refuse(failed, "the owner record of %s cannot be read (%v); "+settled+".", name, err)
	case !found:
		return m.registerAtTerminal(t)
	}
	me, unobserved := m.ownerRecord(name)
	if sameOwner(record, me) {
		// A task already yours is adopted again only to relink it: where the link is whole, there is nothing to do.
		relinked, err := repo.relink(t)
		if err != nil {
			return nil, err
		}
		if relinked == nil {
			return nil, repo.yours(name, t.path, record)
		}
		return append([]string{repo.alreadyYours(name, t.path, record)}, relinked...), nil
	}
	if err := observableOwner(me, unobserved, "carson adopt "+name); err != nil {
		return nil, err
	}
	state, why := m.livenessOf(record)
	switch state {
	case live:
		return nil, refuse(refused, "%s belongs to %s, which is live; only an ended agent's task is adopted. Leave it to that session.", name, ownerName(record))
	case unknown:
		// Whether the owner has gone cannot be told, so only a person decides: at a terminal, carson adopt is that decision (found
		// 2026-12-06: tasks the Claude app made for conversations that had gone could be adopted by no one, a person included). A runner
		// carson cannot name also records as "terminal", so a person is known only by the terminal they type in.
		if me.Harness != "terminal" || !m.AtTerminal {
			return nil, refuse(refused, "%s belongs to %s, whose state is unknown (%s); only an agent seen to have ended gives up its task. Leave it to that session; if it is gone, a person settles it by running carson adopt %s in a terminal.", name, ownerName(record), why, name)
		}
	}
	// Relinked before the record is replaced, so a worktree that cannot be relinked is not adopted: the task is left as it was.
	relinked, err := repo.relink(t)
	if err != nil {
		return nil, err
	}
	previous := record
	previous.Previous = nil
	me.Previous = append(record.Previous, previous)
	me.Landed = record.Landed
	err = replaceOwner(t.admin, record, me)
	if errors.Is(err, errOwned) {
		return relinked, refuse(refused, "%s was adopted meanwhile by another session; carson status shows whose it is now.", name)
	}
	if err != nil {
		return relinked, refuse(failed, "the owner record of %s could not be replaced (%v); it is left as it was. Run carson adopt %s again once that is cleared.", name, err, name)
	}
	how := "which has ended"
	if state == unknown {
		how = "whose state is unknown, as you decided"
	}
	if _, err := os.Stat(t.path); errors.Is(err, fs.ErrNotExist) {
		return repo.adoptedWithoutFolder(t, record, how), nil
	}
	said := []string{fmt.Sprintf("Adopted %s from %s, %s: its worktree at %s is yours now, as it was left.", name, ownerName(record), how, t.path)}
	said = append(said, relinked...)
	if on != "" {
		said = append(said, fmt.Sprintf("It is on %s, not its branch; switch it back there with git switch %s.", on, name))
	}
	if unobserved != "" {
		said = append(said, unobserved)
	}
	return said, nil
}

// takeUp makes work declared abandoned, or a branch left without a worktree, the running session's task, in a new worktree beside the
// repository. Abandoned work's branch takes the task's name again. Every check comes before any change.
func (m Machine) takeUp(repo *repository, name string) ([]string, error) {
	hasBranch, hasAbandoned := repo.hasBranch(name), repo.hasBranch("abandoned/"+name)
	if !hasBranch && !hasAbandoned {
		return nil, refuse(refused, "no task or branch is named %s, and no abandoned work either. Start it with: carson start %s", name, name)
	}
	from := name
	if !hasBranch {
		from = "abandoned/" + name
	}
	ahead, err := repo.notOnMain(from)
	if err != nil {
		return nil, refuse(failed, "what branch %s holds against main cannot be read (%s). Nothing was changed; run carson adopt %s again once that is cleared.", from, reason(err), name)
	}
	if ahead == 0 && from == name {
		if hasAbandoned {
			return nil, refuse(refused, "branch %s holds nothing main lacks, and its name stands in the way of the abandoned work on abandoned/%s. Remove it with carson remove %s, then adopt again to take up that work.", name, name, name)
		}
		return nil, refuse(refused, "branch %s holds nothing main lacks, so there is nothing to adopt. Remove it with: carson remove %s", name, name)
	}
	home := m.Env("HOME")
	if !filepath.IsAbs(home) {
		return nil, refuse(failed, "HOME does not name a folder, so there is no ~/.worktrees to adopt the task in. Nothing was changed; set HOME to your home folder, then run carson adopt %s again.", name)
	}
	record, unobserved := m.ownerRecord(name)
	if err := observableOwner(record, unobserved, "carson adopt "+name); err != nil {
		return nil, err
	}
	base := repo.taskFolder(filepath.Clean(home), "")
	folder := repo.taskFolder(filepath.Clean(home), name)
	if err := noSymlinkParent(base, folder); err != nil {
		return nil, refuse(refused, "%s crosses a symbolic link (%v). Nothing was changed; move that link out of the way, then run carson adopt %s again.", folder, err, name)
	}
	if _, err := os.Lstat(folder); err == nil {
		return nil, refuse(refused, "%s already exists, and is not a worktree of this task. Nothing was changed; move that folder out of the way, then run carson adopt %s again.", folder, name)
	}
	if from != name {
		if _, err := git(repo.top, "branch", "-m", from, name); err != nil {
			return nil, refuse(failed, "branch %s could not be renamed %s (%s). Nothing was changed; run carson adopt %s again once that is cleared.", from, name, reason(err), name)
		}
	}
	if _, err := git(repo.top, "worktree", "add", "-q", folder, name); err != nil {
		renamed := ""
		if from != name {
			renamed = fmt.Sprintf("Branch %s is now named %s. ", from, name)
		}
		return nil, refuse(failed, "its worktree could not be made (%s). %sRun carson adopt %s again once that is cleared.", reason(err), renamed, name)
	}
	admin, err := git(folder, "rev-parse", "--absolute-git-dir")
	if err == nil {
		err = createOwner(admin, record)
	}
	if err != nil {
		return nil, refuse(failed, "its worktree is made at %s, but its owner record could not be written (%s), so it shows as made outside carson; "+settled+".", folder, reason(err))
	}
	what := fmt.Sprintf("branch %s, left without a worktree with %s not on main,", name, plural(ahead, "commit"))
	if from != name {
		what = fmt.Sprintf("its abandoned work, %s not on main, now back on branch %s,", plural(ahead, "commit"), name)
	}
	said := []string{fmt.Sprintf("Adopted %s: %s is in %s, owned by %s.", name, what, folder, ownerName(record))}
	if from == name && hasAbandoned {
		said = append(said, fmt.Sprintf("Earlier work on %s, declared abandoned, is still kept as branch abandoned/%s.", name, name))
	}
	if unobserved != "" {
		said = append(said, unobserved)
	}
	return said, nil
}

// noSymlinkParent ensures no existing path component between base and folder is a symbolic link, so adopting a multi-segment branch
// name such as feat/login cannot follow a planted symlink outside the repository's worktree folder.
func noSymlinkParent(base, folder string) error {
	rel, err := filepath.Rel(base, folder)
	if err != nil {
		return err
	}
	current := base
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link", current)
		}
	}
	return nil
}

// relink links a task's worktree back to its repository when the git folder the worktree's .git file names is gone, as after the
// repository's folder has moved: git keeps the link both ways, and a move breaks only the worktree's side. The repository's side
// still names the worktree, so the task's administrative folder is known, and the worktree's .git file is written to name it, as git
// writes it. git's own repair is not used: run from the repository, it relinks every worktree there, other agents' tasks among them.
// relink says what it did, nothing when the link was whole, or why it could not relink, having changed nothing.
func (r *repository) relink(t task) ([]string, error) {
	gone := brokenLink(t.path)
	if gone == "" {
		return nil, nil
	}
	if err := writeLink(filepath.Join(t.path, ".git"), t.admin); err != nil {
		return nil, refuse(failed, "%s's worktree at %s is linked to %s, which is gone, and could not be linked back (%v). Nothing was changed; run carson adopt %s again once that is cleared.", t.branch, t.path, gone, err, t.branch)
	}
	return []string{fmt.Sprintf("%s's worktree was still linked to %s, which is gone; it is linked to the repository at %s again.", t.branch, gone, r.top)}, nil
}

// writeLink writes a worktree's .git file to name its administrative folder, in one step — written aside, then renamed into place —
// so a failure leaves the old link as it was, and nothing beside it. The file aside is made new under a name no file has, so no file
// already in the worktree is written through.
func writeLink(path, admin string) error {
	aside, err := os.CreateTemp(filepath.Dir(path), ".git.*.new")
	if err != nil {
		return err
	}
	_, err = aside.WriteString("gitdir: " + admin + "\n")
	if err == nil {
		err = aside.Chmod(0o644)
	}
	if closed := aside.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(aside.Name(), path)
	}
	if err != nil {
		os.Remove(aside.Name())
	}
	return err
}

// brokenLink is the git folder a worktree's .git file names, when that folder is gone; "" when it is there, or when the worktree has
// no .git file to read — its folder gone, or a .git folder of its own — which git judges as it always has.
func brokenLink(worktree string) string {
	content, err := os.ReadFile(filepath.Join(worktree, ".git"))
	if err != nil {
		return ""
	}
	named, found := strings.CutPrefix(strings.TrimSpace(string(content)), "gitdir: ")
	if !found {
		return ""
	}
	if !filepath.IsAbs(named) {
		named = filepath.Join(worktree, named)
	}
	if _, err := os.Stat(named); !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return named
}

// linkGone refuses a task's worktree whose .git file names a git folder that is gone, and says the way back, carson adopt, which
// relinks only the task it adopts; nil when the link is whole. git itself, asked about such a worktree, says only that it is not a git
// repository.
func linkGone(worktree, name string) error {
	gone := brokenLink(worktree)
	if gone == "" {
		return nil
	}
	return refuse(failed, "%s's worktree at %s is linked to %s, which is gone, as when the repository's folder is moved or renamed. Nothing was changed; link it back from the repository's folder with: carson adopt %s", name, worktree, gone, name)
}

// worktreeAbove is the nearest folder at or above dir that holds a .git, or "" when there is none: where carson runs inside a worktree
// git cannot open, the worktree.
func worktreeAbove(dir string) string {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// adoptedWithoutFolder says what an adopted task whose worktree folder is gone holds, and the one way on: to keep its commits as
// abandoned work, or, when main holds them all, to remove it. how says what became of the owner it was taken from.
func (r *repository) adoptedWithoutFolder(t task, previous Record, how string) []string {
	said := fmt.Sprintf("Adopted %s from %s, %s. Its worktree folder, %s, is gone", t.branch, ownerName(previous), how, t.path)
	ahead, err := r.notOnMain(t.branch)
	switch {
	case err != nil:
		return []string{fmt.Sprintf("%s, and what its branch holds against main cannot be read (%s). Once that is cleared, keep its work with carson abandon %s, or, if main holds it all, remove it with carson remove %s.", said, reason(err), t.branch, t.branch)}
	case ahead > 0:
		return []string{fmt.Sprintf("%s: keep its %s with: carson abandon %s", said, plural(ahead, "commit"), t.branch)}
	}
	return []string{fmt.Sprintf("%s, and main holds all its work: remove it with: carson remove %s", said, t.branch)}
}

// A missing record says nothing about abandonment. Only a person at a terminal can settle it.
// Recheck both directions of the checkout link before publishing the first record without replacement.
func (m Machine) registerAtTerminal(t task) ([]string, error) {
	me, why := m.ownerRecord(t.branch)
	if me.Harness != "terminal" || !m.AtTerminal {
		return nil, refuse(refused, "%s was made outside carson, so whose it is cannot be told; "+settled+".", t.branch)
	}
	if err := observableOwner(me, why, "carson adopt "+t.branch); err != nil {
		return nil, err
	}
	admin, err := git(t.path, "rev-parse", "--absolute-git-dir")
	if err != nil || admin != t.admin {
		return nil, refuse(refused, "cannot verify the worktree of %s. Nothing was changed.", t.branch)
	}
	ref, err := git(t.path, "symbolic-ref", "-q", "HEAD")
	if err != nil || ref != "refs/heads/"+t.branch {
		return nil, refuse(refused, "the worktree is not on %s. Nothing was changed.", t.branch)
	}
	if err := createOwner(t.admin, me); err != nil {
		return nil, refuse(failed, "could not register %s (%v). No record was replaced.", t.branch, err)
	}
	return []string{fmt.Sprintf("Adopted %s at %s by your decision at the terminal. It had no owner record. Its files are unchanged.", t.branch, t.path)}, nil
}

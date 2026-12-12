package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// A task's name is lowercase words joined by hyphens; it names the branch and the worktree.
var taskNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// start starts a task: from the latest main, in a worktree of its own beside the repository, owned by the session running carson.
// Every refusal comes before any change, and it removes nothing, ever.
func start(m Machine, args []string) int {
	codexLayout := len(args) > 0 && args[0] == "--codex-layout"
	if codexLayout {
		args = args[1:]
	}
	name, err := oneTask(args, "carson start")
	if err == nil {
		err = newTaskName(name)
	}
	if err != nil {
		fmt.Fprintln(m.Out, "Not started: "+err.Error())
		return codeOf(err)
	}
	folder, repo, err := m.prepare(name, codexLayout)
	if err != nil {
		fmt.Fprintln(m.Out, "Not started: "+err.Error())
		return codeOf(err)
	}
	record, unobserved := m.ownerRecord(name)
	// A terminal owner is matched only by its process and start time; recording an unobserved terminal would strand the task so neither
	// its creator could manage it nor anyone else could adopt it.
	if err := observableOwner(record, unobserved, "carson start "+name); err != nil {
		fmt.Fprintln(m.Out, "Not started: "+err.Error())
		return codeOf(err)
	}
	notes, err := repo.syncForStart(m, name)
	for _, note := range notes {
		fmt.Fprintln(m.Out, note)
	}
	if err != nil {
		fmt.Fprintln(m.Out, "Not started: "+err.Error())
		return codeOf(err)
	}
	add := []string{"worktree", "add", "-q", "-b", name, folder, "main"}
	// With no main yet, there is nothing to start from: the task starts empty, on a branch of its own, and its landing makes main.
	first := repo.noMainYet()
	if first {
		add = []string{"worktree", "add", "-q", "--orphan", "-b", name, folder}
	}
	_, added := git(repo.top, add...)
	if added != nil {
		// git failed; what it made, if anything, is looked at rather than guessed.
		if err := repo.afterFailedAdd(m, name, folder, added); err != nil {
			fmt.Fprintln(m.Out, "Not started: "+err.Error())
			return codeOf(err)
		}
	}
	admin, err := git(folder, "rev-parse", "--absolute-git-dir")
	if err == nil {
		err = createOwner(admin, record)
	}
	if errors.Is(err, errOwned) {
		taken := repo.heldBy(m, name, task{worktree: worktree{path: folder, branch: name}, admin: admin}, "was taken meanwhile by")
		fmt.Fprintln(m.Out, "Not started: "+taken.Error())
		return codeOf(taken)
	}
	if err != nil {
		fmt.Fprintf(m.Out, "Started %s in %s, but its owner record could not be written (%s), so it shows as made outside carson; "+settled+".\n", name, folder, reason(err))
		return failed
	}
	line := fmt.Sprintf("Started %s in %s, owned by %s", name, folder, ownerName(record))
	if !first {
		head, err := git(folder, "rev-parse", "--short", "HEAD")
		if err != nil {
			head = "a commit git could not name (" + reason(err) + ")"
		}
		line = fmt.Sprintf("Started %s from local main at %s in %s, owned by %s", name, head, folder, ownerName(record))
	}
	switch {
	case added != nil:
		fmt.Fprintf(m.Out, "%s, but git reported a failure after making it (%s). The task is yours; look at its worktree before working there.\n", line, reason(added))
	case first:
		fmt.Fprintln(m.Out, line+". "+repo.firstTask())
	default:
		fmt.Fprintln(m.Out, line+".")
	}
	if unobserved != "" {
		fmt.Fprintln(m.Out, unobserved)
	}
	if record.Harness == "terminal" {
		fmt.Fprintln(m.Out, "This task is owned by your shell process; once that shell ends, another session can adopt it. Set CARSON_SESSION to keep ownership across shells.")
	}
	if repo.hasBranch("abandoned/" + name) {
		fmt.Fprintf(m.Out, "Earlier work on %s, declared abandoned, is kept as branch abandoned/%s; this task starts afresh from main.\n", name, name)
	}
	if added != nil {
		return failed
	}
	return done
}

// prepare finds the repository and checks the task can start there: a home for its worktree, not a Pi-managed package clone, a main
// to start from, a free name, and no folder in the way. It changes nothing.
func (m Machine) prepare(name string, codexLayout bool) (string, *repository, error) {
	home := m.Env("HOME")
	if !filepath.IsAbs(home) {
		return "", nil, refuse(failed, "HOME does not name a folder, so there is no ~/.worktrees to start the task in. Nothing was changed; set HOME to your home folder, then run carson start %s again.", name)
	}
	home = filepath.Clean(home)
	repo, err := openRepository(m.Dir)
	if errors.Is(err, errNotARepository) {
		return "", nil, refuse(failed, notARepository, m.Dir)
	}
	if err != nil {
		return "", nil, refuse(failed, unreadableRepository, reason(err))
	}
	if m.piManagedClone(repo, home) {
		return "", nil, refuse(refused, "%s is a Pi-managed package clone: Pi can reset or remove its git metadata on package updates, taking any worktrees with it. Nothing was changed; run carson start %s from your regular development checkout instead.", repo.top, name)
	}
	if missing := repo.mainMissing(); missing != "" {
		return "", nil, refuse(failed, "%s. Nothing was changed.", missing)
	}
	if remotes, err := git(repo.top, "remote"); err == nil && slices.Contains(lines(remotes), name) {
		return "", nil, refuse(refused, "%s is a remote's name, not a task's: git could not tell the two apart. Choose another name.", name)
	}
	if err := repo.nameTaken(m, name); err != nil {
		return "", nil, err
	}
	folder := repo.taskFolder(home, name)
	// Codex attaches a checkout by task and repository. Keep creation and ownership in the same Carson operation.
	if codexLayout {
		parent := filepath.Join(home, ".codex", "worktrees", name)
		if err := noSymlinkParent(home, parent); err != nil {
			return "", nil, refuse(refused, "cannot verify the Codex task folder %s. Nothing was changed.", parent)
		}
		folder = filepath.Join(parent, filepath.Base(repo.top))
	}
	if _, err := os.Lstat(folder); err == nil {
		return "", nil, refuse(refused, "%s already exists, and is not a worktree of this task. Nothing was changed; move that folder out of the way, or choose another name.", folder)
	}
	return folder, repo, nil
}

// piManagedClone reports whether repo lives inside a Pi-managed Git package root. Pi clones packages into its own git and temporary
// extension folders (and into project-scoped .pi/git folders) and may reset or remove those clones on package updates, taking any
// worktrees rooted in their git metadata with them.
func (m Machine) piManagedClone(repo *repository, home string) bool {
	candidates := pathVariants(repo.common, repo.top)
	for _, candidate := range candidates {
		if underProjectPiGit(candidate) {
			return true
		}
	}
	for _, agentFolder := range m.piAgentFolders(home) {
		gitRoots := pathVariants(filepath.Join(agentFolder, "git"))
		temporaryExtensionRoots := pathVariants(filepath.Join(agentFolder, "tmp", "extensions"))
		for _, candidate := range candidates {
			for _, root := range gitRoots {
				if withinFolder(candidate, root) {
					return true
				}
			}
			for _, root := range temporaryExtensionRoots {
				if withinPiTemporaryGitExtension(candidate, root) {
					return true
				}
			}
		}
	}
	return false
}

// piAgentFolders returns the Pi agent folders whose git and temporary extension package roots start refuses: the default ~/.pi/agent
// (regardless of whether PI_SESSION_ID is set), plus PI_CODING_AGENT_DIR when configured.
func (m Machine) piAgentFolders(home string) []string {
	folders := []string{filepath.Join(home, ".pi", "agent")}
	if configured := strings.TrimSpace(m.Env("PI_CODING_AGENT_DIR")); configured != "" {
		if expanded := expandPiAgentFolder(configured, home, m.Dir); !slices.Contains(folders, expanded) {
			folders = append(folders, expanded)
		}
	}
	return folders
}

// expandPiAgentFolder expands a leading ~ or ~/ against home (matching Pi's PI_CODING_AGENT_DIR handling) and cleans relative paths
// and trailing slashes.
func expandPiAgentFolder(configured, home, workingFolder string) string {
	switch {
	case configured == "~":
		return home
	case strings.HasPrefix(configured, "~/") || strings.HasPrefix(configured, "~"+string(filepath.Separator)):
		return filepath.Join(home, configured[2:])
	case filepath.IsAbs(configured):
		return filepath.Clean(configured)
	default:
		return filepath.Join(filepath.Clean(workingFolder), configured)
	}
}

// pathVariants returns each non-empty path in its cleaned form and, when symlinks resolve elsewhere, its symlink-resolved form.
func pathVariants(paths ...string) []string {
	var variants []string
	add := func(path string) {
		if path != "" && !slices.Contains(variants, path) {
			variants = append(variants, path)
		}
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		cleaned := filepath.Clean(path)
		add(cleaned)
		if resolved := resolveExisting(cleaned); resolved != "" {
			add(resolved)
		}
	}
	return variants
}

// resolveExisting evaluates symlinks along path as far as its deepest existing ancestor allows, so a symlinked HOME or agent folder
// still resolves even when nested folders such as tmp/extensions do not exist yet.
func resolveExisting(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	var tail []string
	current := filepath.Clean(path)
	for {
		parent := filepath.Dir(current)
		if parent == current {
			return ""
		}
		tail = append(tail, filepath.Base(current))
		current = parent
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			slices.Reverse(tail)
			parts := append([]string{filepath.Clean(resolved)}, tail...)
			return filepath.Join(parts...)
		}
	}
}

// withinFolder reports whether path is root or lies beneath it.
func withinFolder(path, root string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

// withinPiTemporaryGitExtension reports whether path lies inside a git-* folder beneath Pi's tmp/extensions root.
func withinPiTemporaryGitExtension(path, extensionsRoot string) bool {
	relative, err := filepath.Rel(extensionsRoot, path)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false
	}
	first, _, _ := strings.Cut(relative, string(filepath.Separator))
	return strings.HasPrefix(first, "git-")
}

// underProjectPiGit reports whether path lies under a project-scoped .pi/git directory segment.
func underProjectPiGit(path string) bool {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == ".pi" && parts[i+1] == "git" {
			return true
		}
	}
	return false
}

// nameTaken says why a task name is not free — a worktree holds its branch, or the branch exists — or nil when it is free.
func (r *repository) nameTaken(m Machine, name string) error {
	for _, t := range r.tasks() {
		if t.branch == name {
			return r.heldBy(m, name, t, "is held by")
		}
	}
	if twin := r.caseTwin(name); twin != "" {
		return refuse(refused, "branch %s exists, and differs from %s only in case, which git cannot always tell apart; choose another name.", twin, name)
	}
	if !r.hasBranch(name) {
		return nil
	}
	ahead, err := r.notOnMain(name)
	switch {
	case err != nil:
		return refuse(refused, "branch %s already exists; what it holds against main is unknown (%s). Run carson start %s again once that is cleared, or choose another name.", name, reason(err), name)
	case ahead == 0:
		return refuse(refused, "branch %s already exists, and its work is on main. Remove it with: carson remove %s", name, name)
	default:
		return refuse(refused, "branch %s already exists, with %s not on main. Adopt it with: carson adopt %s", name, plural(ahead, "commit"), name)
	}
}

// heldBy says who holds the task's worktree, and whether that owner is live.
func (r *repository) heldBy(m Machine, name string, t task, held string) error {
	record, found, err := readOwner(t.admin)
	if t.admin == "" || err != nil || !found {
		return refuse(refused, "%s %s a worktree made outside carson, at %s, whose owner cannot be told. Choose another name.", name, held, t.path)
	}
	// Asked before liveness, as land and adopt ask it: a task the Claude app made names no process, so its state is unknown, and it is
	// still its own conversation's (found by the audit of the fix for app-made tasks, 2026-12-06).
	if me, _ := m.ownerRecord(name); sameOwner(record, me) {
		return r.yours(name, t.path, record)
	}
	state, why := m.livenessOf(record)
	switch state {
	case live:
		if held == "is held by" {
			held = "is taken by"
		}
		return refuse(refused, "%s %s %s, which is live; its worktree is at %s. Choose another name.", name, held, ownerName(record), t.path)
	case ended:
		return refuse(refused, "%s %s %s, which has ended. Adopt it with: carson adopt %s", name, held, ownerName(record), name)
	default:
		return refuse(refused, "%s %s %s, whose state is unknown (%s). Choose another name; if that session is gone, a person settles it by running carson adopt %s in a terminal.", name, held, ownerName(record), why, name)
	}
}

// afterFailedAdd looks at what git worktree add left when it failed. nil means the worktree carson asked for is there — git failed
// after making it — and carson owns it; otherwise the error says what is there instead.
func (r *repository) afterFailedAdd(m Machine, name, folder string, cause error) error {
	now, err := openRepository(r.top)
	if err != nil {
		return refuse(failed, "the worktree could not be made (%s), and what git left cannot be read (%s). Run carson status to see what is there before trying again.", reason(cause), reason(err))
	}
	for _, t := range now.tasks() {
		if t.branch != name {
			continue
		}
		// The folder is where carson asked git to make the worktree; if it holds a record, another session made it first.
		if t.path == folder {
			if _, found, _ := readOwner(t.admin); found {
				return now.heldBy(m, name, t, "was taken meanwhile by")
			}
			// git refused the branch because it already existed: git made nothing for this session, so the worktree is another's.
			if cause := reason(cause); strings.Contains(cause, "already exists") || strings.Contains(cause, "cannot lock ref") {
				return refuse(refused, "%s was taken meanwhile by a session that has not recorded itself yet, at %s. Choose another name.", name, folder)
			}
			return nil
		}
		return now.heldBy(m, name, t, "was taken meanwhile by")
	}
	if r.hasBranch(name) {
		return refuse(failed, "the worktree could not be made (%s). Branch %s exists now, with no worktree; adopt it with carson adopt %s once that is cleared.", reason(cause), name, name)
	}
	return refuse(failed, "the worktree could not be made (%s). No branch or worktree was made; run carson start %s again once that is cleared.", reason(cause), name)
}

// taskFolder is where a task's worktree goes: under ~/.worktrees, mirroring the repository's place, so never inside the main working
// tree, which holds main and nothing else.
func (r *repository) taskFolder(home, task string) string {
	place := strings.TrimPrefix(r.top, "/")
	if strings.HasPrefix(r.top, home+"/") {
		place = strings.TrimPrefix(r.top, home+"/")
	}
	return filepath.Join(home, ".worktrees", place, task)
}

// latestMain brings local main to the latest main before a task starts from it. Landed work GitHub lacks is pushed; GitHub's commits
// come into local main by fast-forward in the main working tree, never over what that tree holds; a divergence is reported, for the
// task's merge to bring in. It returns what it did, and the refusal when the task cannot start; name is the task's, for the way on.
func (r *repository) latestMain(name string) ([]string, error) {
	if r.remote == "" {
		if r.noMainYet() {
			return nil, nil
		}
		return []string{"No GitHub remote: the task starts from local main."}, nil
	}
	answer, err := gitNetwork(r.top, "ls-remote", r.remote, "refs/heads/main")
	if notFound(err) {
		return nil, refuse(failed, "%s. Nothing was changed.", r.noRepository(err, "carson start "+name+" again"))
	}
	if err != nil {
		return nil, refuse(failed, "GitHub could not be reached (%s): the latest main cannot be known. Nothing was changed; run carson start %s again when GitHub answers.", reason(err), name)
	}
	// Neither has a main yet: there is nothing to bring forward or push until the first landing makes it.
	if answer == "" && r.noMainYet() {
		return nil, nil
	}
	if answer == "" {
		now, err := r.pushMain()
		var unchecked pushedUnchecked
		if errors.As(err, &unchecked) {
			return nil, refuse(failed, "GitHub had no main; local main was pushed, but %s. Nothing else was changed; run carson start %s again to check it.", unchecked.why, name)
		}
		if err != nil {
			return nil, refuse(failed, "GitHub has no main, and pushing local main there failed (%s). Nothing else was changed; run carson start %s again once that is cleared.", reason(err), name)
		}
		return []string{"GitHub had no main; local main is pushed there, and GitHub's main is now " + now + "."}, nil
	}
	tracking, err := r.fetchMain()
	if err != nil {
		return nil, refuse(failed, "GitHub's main could not be fetched (%s): the latest main cannot be known. Nothing was changed; run carson start %s again when GitHub answers.", reason(err), name)
	}
	const fetched = "GitHub's main was fetched; nothing else was changed."
	ahead, behind, err := r.aheadBehind(tracking)
	if err != nil {
		return nil, refuse(failed, "how local main stands against GitHub's is unknown (%s). %s Run carson start %s again once that is cleared.", reason(err), fetched, name)
	}
	return r.bringUpToDate(tracking, ahead, behind, fetched, name)
}

func (r *repository) bringUpToDate(tracking string, ahead, behind int, fetched, name string) ([]string, error) {
	switch {
	case ahead > 0 && behind > 0:
		return []string{fmt.Sprintf("Local main and GitHub's have diverged: %s here, %d there. Landing this task will bring GitHub's commits in.", plural(ahead, "commit"), behind)}, nil
	case ahead > 0:
		now, err := r.pushMain()
		var unchecked pushedUnchecked
		if errors.As(err, &unchecked) {
			return nil, refuse(failed, "local main was pushed, but %s. GitHub's main had been fetched first; nothing else was changed. Run carson start %s again to check it.", unchecked.why, name)
		}
		if wasCut(err) {
			return nil, refuse(failed, "local main holds %s GitHub lacked, and whether the push reached GitHub is unknown (%s). GitHub's main had been fetched first; nothing else was changed. Run carson start %s again to push or confirm them.", plural(ahead, "commit"), reason(err), name)
		}
		if err != nil {
			return nil, refuse(failed, "local main holds %s GitHub lacks, and pushing them failed (%s). %s Run carson start %s again to push them.", plural(ahead, "commit"), reason(err), fetched, name)
		}
		return []string{fmt.Sprintf("Pushed %s of local main that GitHub lacked; GitHub's main is now %s.", plural(ahead, "commit"), now)}, nil
	case behind > 0:
		if branch := r.mainTreeBranch(); branch != "main" {
			return nil, refuse(refused, "GitHub's main is %s ahead, and the main working tree is on %s, not main, so local main cannot be brought forward there. %s Switch the main working tree back to main, then run carson start %s again.", plural(behind, "commit"), branch, fetched, name)
		}
		inTheWay, err := r.forwardMain(tracking)
		if len(inTheWay) > 0 {
			return nil, refuse(refused, "bringing local main forward would overwrite what the main working tree holds in %s. carson did not touch them and cannot tell whose they are. %s Ask a person whose they are; once they are out of the main working tree, run carson start %s again.", strings.Join(inTheWay, ", "), fetched, name)
		}
		if err != nil {
			return nil, refuse(failed, "local main could not be brought forward to GitHub's in the main working tree (%s). %s Run carson start %s again once that is cleared.", reason(err), fetched, name)
		}
		return []string{fmt.Sprintf("Local main was %s behind GitHub's and is brought forward to it.", plural(behind, "commit"))}, nil
	}
	return nil, nil
}

// inTheWay lists what the main working tree holds that bringing main forward to target would overwrite: a file the move changes that
// is modified there, untracked, or ignored — each with its kind and when it last changed.
func (r *repository) inTheWay(target string) ([]string, error) {
	arriving := []string{"diff", "--name-only", "-z", "main", target}
	unchanged := map[string]bool{}
	if !r.hasBranch("main") {
		// With no main yet, every file target holds arrives in the main working tree. One already staged there as target has it, as
		// the files of a main deleted are, is left as it is.
		arriving = []string{"ls-tree", "-r", "--name-only", "-z", target}
		var err error
		if unchanged, err = r.stagedAs(target); err != nil {
			return nil, err
		}
	}
	return filesInWay(r.top, arriving, unchanged)
}

func filesInWay(dir string, arriving []string, unchanged map[string]bool) ([]string, error) {
	changed, err := git(dir, arriving...)
	if err != nil {
		return nil, err
	}
	held, err := git(dir, "--no-optional-locks", "status", "--porcelain", "-z", "--ignored=matching", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	kinds := map[string]string{}
	entries := strings.Split(held, "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		code, path := entry[:2], entry[3:]
		switch {
		case code == "??":
			kinds[path] = "untracked"
		case code == "!!":
			kinds[path] = "ignored"
		default:
			kinds[path] = "modified"
		}
		// A rename or copy is followed by the path it came from, which the working tree no longer holds as main does either.
		if (code[0] == 'R' || code[0] == 'C') && i+1 < len(entries) {
			i++
			kinds[entries[i]] = "modified"
		}
	}
	var found []string
	for _, path := range strings.Split(changed, "\x00") {
		if path == "" {
			continue
		}
		kind, statPath := kinds[path], path
		for held, heldKind := range kinds {
			// An ignored or untracked folder is listed once, as the folder; a file may arrive inside a held file or folder, or where a folder of files is held.
			if kind == "" && (strings.HasSuffix(held, "/") && strings.HasPrefix(path, held) || strings.HasPrefix(path, held+"/") || strings.HasPrefix(held, path+"/")) {
				kind, statPath = heldKind, strings.TrimSuffix(held, "/")
			}
		}
		if kind == "" || kind == "modified" && unchanged[path] {
			continue
		}
		item := path + " (" + kind
		if info, err := os.Stat(filepath.Join(dir, path)); err == nil {
			item += ", changed " + info.ModTime().Format("15:04")
		} else if statPath != path {
			if info, err := os.Stat(filepath.Join(dir, statPath)); err == nil {
				item += ", changed " + info.ModTime().Format("15:04")
			}
		}
		found = append(found, item+")")
	}
	return found, nil
}

// stagedAs is the set of files the main working tree holds staged, and unchanged since, exactly as target has them.
func (r *repository) stagedAs(target string) (map[string]bool, error) {
	staged, err := git(r.top, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	differ := map[string]bool{}
	for _, against := range [][]string{{"diff", "--name-only", "-z", target}, {"diff", "--cached", "--name-only", "-z", target}} {
		out, err := git(r.top, against...)
		if err != nil {
			return nil, err
		}
		for _, path := range strings.Split(out, "\x00") {
			differ[path] = true
		}
	}
	same := map[string]bool{}
	for _, path := range strings.Split(staged, "\x00") {
		if path != "" && !differ[path] {
			same[path] = true
		}
	}
	return same, nil
}

// pushedUnchecked is a push that went through, whose result on GitHub could not be confirmed afterwards.
type pushedUnchecked struct{ why string }

func (e pushedUnchecked) Error() string { return e.why }

// pushMain pushes local main to GitHub and then looks: it returns GitHub's main as observed afterwards, which must be local main.
func (r *repository) pushMain() (string, error) {
	if _, err := gitNetwork(r.top, "push", "-q", r.remote, "main"); err != nil {
		return "", err
	}
	local, _ := git(r.top, "rev-parse", "main")
	answer, err := gitNetwork(r.top, "ls-remote", r.remote, "refs/heads/main")
	if err != nil {
		return "", pushedUnchecked{"GitHub's main could not be checked afterwards (" + reason(err) + ")"}
	}
	if fields := strings.Fields(answer); len(fields) == 0 || fields[0] != local {
		return "", pushedUnchecked{"GitHub's main is not local main's " + r.short(local) + " afterwards"}
	}
	return r.short(local), nil
}

// ownerRecord is who is running carson: an explicit CARSON_SESSION declaration; a Claude Code, Pi or Codex session with its living
// process (when harnesses are nested, the one nearest above carson wins); or a terminal, whose process is the shell carson runs in.
// When that process cannot be observed, the second value says so, for the start message.
func (m Machine) ownerRecord(task string) (Record, string) {
	record := Record{Task: task, Created: time.Now().UTC()}
	if session := strings.TrimSpace(m.Env("CARSON_SESSION")); session != "" {
		// Explicit CARSON_SESSION tracks ownership by session identity alone, without guessing which ancestor process represents the
		// session's lifetime (a transient wrapper like timeout or mise exec would exit early and falsely mark a live session ended).
		record.Harness, record.Session = "session", session
		return record, ""
	}
	type candidate struct {
		harness, session, host string
		pid, depth             int
	}
	var found []candidate
	if session := m.Env("CLAUDE_CODE_SESSION_ID"); session != "" {
		pid, _ := strconv.Atoi(m.Env("CLAUDE_PID"))
		if pid <= 0 || m.above(pid) == 0 {
			if ancestor := m.ancestor("claude"); ancestor > 0 {
				pid = ancestor
			}
		}
		// The Claude app names its own id for the conversation as local_<id>. Only the conversation's own claude, which the app started,
		// speaks for it: a claude started inside it inherits its variables, CLAUDE_PID among them, and is a session of its own (found
		// 2026-12-06 in the release check of 5.12.0: a nested session abandoned the task the app had made for its conversation).
		host := ""
		if m.underOneClaude() {
			host = strings.TrimPrefix(m.Env("CLAUDE_CODE_HOST_SESSION_ID"), "local_")
		}
		found = append(found, candidate{"claude", session, host, pid, m.above(pid)})
	}
	if session := m.Env("PI_SESSION_ID"); session != "" {
		pid := m.ancestor("pi")
		found = append(found, candidate{"pi", session, "", pid, m.above(pid)})
	}
	if session := m.Env("CODEX_THREAD_ID"); session != "" {
		pid := m.ancestor("codex")
		found = append(found, candidate{"codex", session, "", pid, m.above(pid)})
	}
	if len(found) > 0 {
		// A harness started inside another inherits the outer one's variables: the harness nearest above carson is the one running it.
		best := found[0]
		for _, c := range found[1:] {
			if c.depth > 0 && (best.depth == 0 || c.depth < best.depth) {
				best = c
			}
		}
		record.Harness, record.Session, record.Host, record.PID = best.harness, best.session, best.host, best.pid
	} else {
		record.Harness = "terminal"
		record.PID, _, _ = m.Processes.Process(m.PID)
	}
	if record.PID <= 0 {
		return record, "No process of its session could be found, so status will show this task's owner as unknown."
	}
	started, err := m.Processes.Started(record.PID)
	if err != nil {
		return record, fmt.Sprintf("Its process, %d, could not be observed (%s), so status will show this task's owner as unknown.", record.PID, err)
	}
	record.Started = started
	return record, ""
}

// underOneClaude is whether exactly one claude runs above carson, every process up to the first seen: a conversation's own claude, which
// the Claude app started under processes of its own, none named claude. Whatever cannot be seen, it is not.
func (m Machine) underOneClaude() bool {
	claudes := 0
	for pid, step := m.PID, 0; step < 64; step++ {
		parent, name, err := m.Processes.Process(pid)
		if err != nil {
			return false
		}
		if pid != m.PID && name == "claude" {
			claudes++
		}
		if parent <= 1 {
			return claudes == 1
		}
		pid = parent
	}
	return false
}

// ancestor is the nearest process above carson running the command named, or 0 when there is none within reach.
func (m Machine) ancestor(command string) int {
	pid := m.PID
	for step := 0; step < 16; step++ {
		parent, _, err := m.Processes.Process(pid)
		if err != nil || parent <= 1 {
			return 0
		}
		if _, name, err := m.Processes.Process(parent); err == nil && name == command {
			return parent
		}
		pid = parent
	}
	return 0
}

// above is how many steps above carson the process pid is, 1 being its parent, or 0 when it is not above carson within reach.
func (m Machine) above(pid int) int {
	current := m.PID
	for step := 1; step <= 16 && pid > 1; step++ {
		parent, _, err := m.Processes.Process(current)
		if err != nil || parent <= 1 {
			return 0
		}
		if parent == pid {
			return step
		}
		current = parent
	}
	return 0
}

// observableOwner refuses an invalid session ID (non-UTF-8 or control characters, which JSON or single-line output would alter) and
// refuses a terminal owner whose shell process or start time could not be observed, which would leave the task permanently unmanageable.
func observableOwner(record Record, unobserved, command string) error {
	if record.Harness != "terminal" && !validSessionID(record.Session) {
		return refuse(refused, "the session ID is not valid printable UTF-8 text; set a clean session ID and run %s again.", command)
	}
	if record.Harness == "terminal" && (record.PID <= 0 || record.Started == "") {
		return refuse(failed, "your terminal process could not be observed (%s), so the task could not be managed afterwards. Nothing was changed; run %s again once ps can observe it.", strings.TrimSuffix(unobserved, "."), command)
	}
	return nil
}

func validSessionID(session string) bool {
	if session == "" || !utf8.ValidString(session) {
		return false
	}
	for _, r := range session {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// ownerName names a record's owner: "Claude session 4e7a91d2-a065", "session marktone-release-worker-3", or "a terminal, process 800".
func ownerName(record Record) string {
	switch record.Harness {
	case "terminal":
		return fmt.Sprintf("a terminal, process %d", record.PID)
	case "session":
		return "session " + shortSession(record.Session)
	default:
		return fmt.Sprintf("%s session %s", capitalised(record.Harness), shortSession(record.Session))
	}
}

// shortSession abbreviates hex UUID-shaped session identities (3+ all-hex groups starting with 8 hex digits) to their first two groups
// ("9cb74d03-a065"), keeping custom or human-readable hyphenated session IDs intact even if they start with eight hex characters.
func shortSession(session string) string {
	parts := strings.Split(session, "-")
	if len(parts) < 3 || len(parts[0]) != 8 {
		return session
	}
	for _, part := range parts {
		if !isHex(part) {
			return session
		}
	}
	return parts[0] + "-" + parts[1]
}

func isHex(text string) bool {
	for i := 0; i < len(text); i++ {
		c := text[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return len(text) > 0
}

// In verified installations start and land must agree on the base until the
// approved tip is installed. Take the lock before fetching or reading refs.
func (r *repository) syncForStart(m Machine, name string) ([]string, error) {
	if m.verify == nil || r.remote == "" {
		return r.latestMain(name)
	}
	release, note, err := r.lockLanding(m, name)
	if err != nil {
		return nil, refuse(codeOf(err), "%s", strings.ReplaceAll(err.Error(), "carson land "+name, "carson start "+name))
	}
	defer release()
	notes, err := r.latestMain(name)
	if note != "" {
		notes = append([]string{note}, notes...)
	}
	return notes, err
}

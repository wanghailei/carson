package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f *fixture) readRecord(dir string) Record {
	f.t.Helper()
	record, found, err := readOwner(f.git(dir, "rev-parse", "--absolute-git-dir"))
	if err != nil || !found {
		f.t.Fatalf("no owner record in %s: %v", dir, err)
	}
	return record
}

func (f *fixture) exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (f *fixture) taskFolder(task string) string {
	return filepath.Join(f.root, ".worktrees", "local", task)
}

var claudeRunning = stranger{4121: "Wed Sep 30 09:00:00 2026", 700: "Wed Sep 30 08:00:00 2026", 800: "Wed Sep 30 08:30:00 2026"}

func TestStartMakesTheTaskWorktreeAndItsOwnerRecord(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	dir := f.taskFolder("fix-login")
	expectLine(t, out, "Started fix-login from local main at "+f.git(f.local, "rev-parse", "--short", "main")+" in "+dir+", owned by Claude session 9cb74d03-a065.")
	if branch := f.git(dir, "symbolic-ref", "--short", "HEAD"); branch != "fix-login" {
		t.Errorf("the worktree is on %q", branch)
	}
	record := f.readRecord(dir)
	if record.Task != "fix-login" || record.Harness != "claude" || record.Session != "9cb74d03-a065-48ca" || record.PID != 4121 ||
		record.Started != "Wed Sep 30 09:00:00 2026" {
		t.Errorf("owner record: %+v", record)
	}
}

func TestStartThenStatusShowsTheTaskLive(t *testing.T) {
	f := newFixture(t)
	f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	out, _ := f.runIn(inClaude, f.local, claudeRunning, "status")
	expectLine(t, out, "Claude session 9cb74d03-a065, live:")
	expectLine(t, out, "fix-login at "+f.taskFolder("fix-login")+": clean, nothing main lacks.")
}

func TestStartBringsLocalMainForwardToGitHubs(t *testing.T) {
	f := newFixture(t)
	f.otherMachine()
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Local main was 1 commit behind GitHub's and is brought forward to it.")
	if local, remote := f.git(f.local, "rev-parse", "main"), f.git(f.github, "rev-parse", "main"); local != remote {
		t.Errorf("local main %s, GitHub's %s", local, remote)
	}
	if f.git(f.taskFolder("fix-login"), "rev-parse", "HEAD") != f.git(f.github, "rev-parse", "main") {
		t.Error("the task did not start from the latest main")
	}
}

func TestStartPushesMergedWorkGitHubLacks(t *testing.T) {
	f := newFixture(t)
	f.commit(f.local, "merged.txt")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Pushed 1 commit of local main that GitHub lacked; GitHub's main is now "+f.git(f.local, "rev-parse", "--short", "main")+".")
	if local, remote := f.git(f.local, "rev-parse", "main"), f.git(f.github, "rev-parse", "main"); local != remote {
		t.Errorf("local main %s, GitHub's %s", local, remote)
	}
}

func TestStartWhenMainsDivergedSaysTheMergeWillJoinThem(t *testing.T) {
	f := newFixture(t)
	f.commit(f.local, "here.txt")
	f.git(f.local, "config", "remote.github.pushurl", filepath.Join(f.root, "no-push.git")) // the earlier push failed and still fails
	f.otherMachine()
	f.otherMachine()
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Local main and GitHub's have diverged: 1 commit here, 2 there. Landing this task will bring GitHub's commits in.")
}

func TestStartRefusesWhenGitHubCannotBeReached(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "remote", "set-url", "github", filepath.Join(f.root, "no-such-repository.git"))
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not started: GitHub could not be reached (")
	if f.exists(f.taskFolder("fix-login")) || f.git(f.local, "branch", "--list", "fix-login") != "" {
		t.Error("something was made although GitHub could not be reached")
	}
}

// From wanghailei/carson#541: a repository GitHub does not have was said to be a GitHub that could not be reached, to be tried again.
func TestStartSaysGitHubHasNoSuchRepository(t *testing.T) {
	f := newFixture(t)
	address := f.noSuchRepositoryOnGitHub()
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not started: GitHub has no repository at "+address+" that this machine can see (ERROR: Repository not found.); a person must settle it, by making the repository on GitHub or by deciding to keep main on this machine only; run carson start fix-login again once it is settled. Nothing was changed.")
	expectNoLine(t, out, "git remote")
	if f.exists(f.taskFolder("fix-login")) {
		t.Error("a task was started")
	}
}

func TestStartRefusesANameThatIsNotLowercaseWordsJoinedByHyphens(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "Fix_Login")
	expectCode(t, code, 2)
	expectLine(t, out, `Not started: "Fix_Login" is not a task name: use lowercase words joined by hyphens, like fix-login.`)
}

func TestStartWithoutANameShowsHow(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: name the task, as in carson start fix-login.")
}

func TestStartRefusesANameALiveSessionHolds(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "4e7a91d2-other", "CLAUDE_PID": "5000"}, f.local, stranger{5000: "Wed Sep 30 07:00:00 2026"}, "start", "fix-login")
	out, code := f.runIn(inClaude, f.local, stranger{5000: "Wed Sep 30 07:00:00 2026", 4121: "Wed Sep 30 09:00:00 2026"}, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: fix-login is taken by Claude session 4e7a91d2-other, which is live; its worktree is at "+f.taskFolder("fix-login")+". Choose another name.")
}

func TestStartSaysATaskIsAlreadyYours(t *testing.T) {
	f := newFixture(t)
	f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: fix-login is already yours, at "+f.taskFolder("fix-login")+"; work there.")
}

// The trial of 2026-09-30: a Pi started from inside a Claude session inherits Claude's variables, and was recorded as Claude.
func TestStartUnderPiInsideClaudeRecordsPi(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "9cb74d03-a065-48ca", "CLAUDE_PID": "4121", "PI_SESSION_ID": "01a0f100-a845"}, f.local, claudeRunning, "start", "fix-login")
	if record := f.readRecord(f.taskFolder("fix-login")); record.Harness != "pi" || record.PID != 700 {
		t.Errorf("owner record of Pi inside Claude: %+v", record)
	}
}

func TestStartUnderClaudeInsidePiRecordsClaude(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "9cb74d03-a065-48ca", "CLAUDE_PID": "800", "PI_SESSION_ID": "01a0f100-a845"}, f.local, claudeRunning, "start", "fix-login")
	if record := f.readRecord(f.taskFolder("fix-login")); record.Harness != "claude" || record.PID != 800 {
		t.Errorf("owner record of Claude inside Pi: %+v", record)
	}
}

func TestStartRefusesALeftoverBranchWhoseWorkIsOnMain(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "branch", "fix-login")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: branch fix-login already exists, and its work is on main. Remove it with: carson remove fix-login")
}

func TestStartRefusesABranchThatHoldsWork(t *testing.T) {
	f := newFixture(t)
	dir := f.worktree("fix-login")
	f.commit(dir, "work.txt")
	f.git(f.local, "worktree", "remove", dir)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: branch fix-login already exists, with 1 commit not on main. Adopt it with: carson adopt fix-login")
}

func TestStartRefusesWhenMainTreeIsOffMainAndGitHubIsAhead(t *testing.T) {
	f := newFixture(t)
	f.otherMachine()
	f.git(f.local, "switch", "-q", "-c", "elsewhere")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: GitHub's main is 1 commit ahead, and the main working tree is on elsewhere, not main, so local main cannot be brought forward there. GitHub's main was fetched; nothing else was changed.")
	if f.exists(f.taskFolder("fix-login")) {
		t.Error("a worktree was made")
	}
}

func TestStartUnderPiFindsThePiProcess(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"PI_SESSION_ID": "01a0f100-a845"}, f.local, claudeRunning, "start", "fix-login")
	record := f.readRecord(f.taskFolder("fix-login"))
	if record.Harness != "pi" || record.Session != "01a0f100-a845" || record.PID != 700 || record.Started != "Wed Sep 30 08:00:00 2026" {
		t.Errorf("owner record under Pi: %+v", record)
	}
}

func TestStartInATerminalRecordsItsShell(t *testing.T) {
	f := newFixture(t)
	out, _ := f.runIn(environment{}, f.local, claudeRunning, "start", "fix-login")
	record := f.readRecord(f.taskFolder("fix-login"))
	if record.Harness != "terminal" || record.PID != 800 || record.Started != "Wed Sep 30 08:30:00 2026" {
		t.Errorf("owner record in a terminal: %+v", record)
	}
	expectLine(t, out, "Started fix-login from local main at ")
	expectLine(t, out, "This task is owned by your shell process; once that shell ends, another session can adopt it. Set CARSON_SESSION to keep ownership across shells.")
}

// customTree is a test Processes whose parent chain is explicit, for testing Codex and CARSON_SESSION process discovery.
type customTree struct {
	started map[int]string
	tree    map[int]struct {
		ppid    int
		command string
	}
}

func (c customTree) Started(pid int) (string, error) {
	if s, ok := c.started[pid]; ok {
		return s, nil
	}
	return "", errNotRunning
}

func (c customTree) Process(pid int) (int, string, error) {
	if p, ok := c.tree[pid]; ok {
		return p.ppid, p.command, nil
	}
	return 0, "", errNotRunning
}

func (c customTree) Inside(dir string) ([]string, error) { return nil, nil }

func TestStartUnderCodexFindsTheCodexProcess(t *testing.T) {
	f := newFixture(t)
	procs := customTree{
		started: map[int]string{700: "Wed Sep 30 08:00:00 2026", 800: "Wed Sep 30 08:30:00 2026"},
		tree: map[int]struct {
			ppid    int
			command string
		}{900: {800, "carson"}, 800: {700, "bash"}, 700: {1, "codex"}},
	}
	env := environment{"CODEX_THREAD_ID": "019a0f10-aa18-73e7-9fc4-d1b7c9197b0d"}
	out, code := f.runIn(env, f.local, procs, "start", "--codex-layout", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Started fix-login from local main at ")
	if !strings.Contains(out, "owned by Codex session 019a0f10-aa18.") {
		t.Errorf("unexpected owner in start output:\n%s", out)
	}
	record := f.readRecord(filepath.Join(f.root, ".codex", "worktrees", "fix-login", "local"))
	if record.Harness != "codex" || record.Session != "019a0f10-aa18-73e7-9fc4-d1b7c9197b0d" || record.PID != 700 || record.Started != "Wed Sep 30 08:00:00 2026" {
		t.Errorf("owner record under Codex: %+v", record)
	}
}

func TestStartUnderCodexInsidePiRecordsCodex(t *testing.T) {
	f := newFixture(t)
	procs := customTree{
		started: map[int]string{600: "Wed Sep 30 07:00:00 2026", 700: "Wed Sep 30 08:00:00 2026", 800: "Wed Sep 30 08:30:00 2026"},
		tree: map[int]struct {
			ppid    int
			command string
		}{900: {800, "carson"}, 800: {700, "bash"}, 700: {600, "codex"}, 600: {1, "pi"}},
	}
	env := environment{"PI_SESSION_ID": "01a0f100-a845", "CODEX_THREAD_ID": "019a0f10-aa18-73e7-9fc4-d1b7c9197b0d"}
	out, code := f.runIn(env, f.local, procs, "start", "fix-login")
	expectCode(t, code, 0)
	if record := f.readRecord(f.taskFolder("fix-login")); record.Harness != "codex" || record.PID != 700 {
		t.Errorf("owner record of Codex inside Pi: %+v\n%s", record, out)
	}
}

// A harness declaring CARSON_SESSION tracks ownership by session identity alone, without guessing an ancestor PID (so a transient
// wrapper such as timeout exiting after the command never makes a live session adoptable); the same CARSON_SESSION lands and removes
// the task from any later shell, while other sessions cannot adopt it.
func TestStartWithCarsonSessionSurvivesTransientWrappersAndOneShotShells(t *testing.T) {
	f := newFixture(t)
	wrapped := customTree{
		started: map[int]string{700: "Wed Sep 30 08:00:00 2026", 750: "Wed Sep 30 08:29:00 2026", 800: "Wed Sep 30 08:30:00 2026"},
		tree: map[int]struct {
			ppid    int
			command string
		}{900: {800, "carson"}, 800: {750, "sh"}, 750: {700, "timeout"}, 700: {1, "agent-runner"}},
	}
	env := environment{"CARSON_SESSION": "marktone-release-worker-3"}
	out, code := f.runIn(env, f.local, wrapped, "start", "fix-login")
	expectCode(t, code, 0)
	if !strings.Contains(out, "owned by session marktone-release-worker-3.") {
		t.Errorf("unexpected owner in start output:\n%s", out)
	}
	dir := f.taskFolder("fix-login")
	record := f.readRecord(dir)
	if record.Harness != "session" || record.Session != "marktone-release-worker-3" || record.PID != 0 {
		t.Errorf("owner record: %+v", record)
	}
	// Both the one-shot shell (800) and the transient timeout wrapper (750) have exited; another session still cannot steal the task.
	afterWrapperExited := customTree{
		started: map[int]string{700: "Wed Sep 30 08:00:00 2026", 801: "Wed Sep 30 08:31:00 2026", 4121: "Wed Sep 30 09:00:00 2026"},
		tree: map[int]struct {
			ppid    int
			command string
		}{900: {801, "carson"}, 801: {700, "bash"}, 700: {1, "agent-runner"}},
	}
	out, code = f.runIn(inClaude, f.local, afterWrapperExited, "adopt", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not adopted: fix-login belongs to session marktone-release-worker-3, whose state is unknown")
	// The same CARSON_SESSION lands and removes from the new shell.
	f.commit(dir, "work.txt")
	out, code = f.runIn(env, dir, afterWrapperExited, "land", "fix-login")
	expectCode(t, code, 0)
	out, code = f.runIn(env, f.local, afterWrapperExited, "remove", "fix-login")
	expectCode(t, code, 0)
}

// A stale CLAUDE_PID falls back to the real claude ancestor in the process tree, so a nearer claude running inside an outer codex
// still records claude rather than the outer codex thread.
func TestStartUnderClaudeWithStalePIDInsideCodexRecordsClaude(t *testing.T) {
	f := newFixture(t)
	procs := customTree{
		started: map[int]string{600: "Wed Sep 30 07:00:00 2026", 700: "Wed Sep 30 08:00:00 2026", 800: "Wed Sep 30 08:30:00 2026"},
		tree: map[int]struct {
			ppid    int
			command string
		}{900: {800, "carson"}, 800: {700, "bash"}, 700: {600, "claude"}, 600: {1, "codex"}},
	}
	env := environment{"CLAUDE_CODE_SESSION_ID": "9cb74d03-a065-48ca", "CLAUDE_PID": "99999", "CODEX_THREAD_ID": "019a0f10-aa18-73e7-9fc4-d1b7c9197b0d"}
	out, code := f.runIn(env, f.local, procs, "start", "fix-login")
	expectCode(t, code, 0)
	if record := f.readRecord(f.taskFolder("fix-login")); record.Harness != "claude" || record.PID != 700 {
		t.Errorf("owner record of Claude with stale CLAUDE_PID inside Codex: %+v\n%s", record, out)
	}
}

// Invalid UTF-8 or control characters in CARSON_SESSION are refused before making any worktree, since JSON persistence would alter
// invalid bytes and break sameOwner matching.
func TestStartRefusesInvalidCarsonSessionID(t *testing.T) {
	f := newFixture(t)
	for _, bad := range []string{"bad\xffutf8", "line1\nline2"} {
		out, code := f.runIn(environment{"CARSON_SESSION": bad}, f.local, claudeRunning, "start", "fix-login")
		expectCode(t, code, 2)
		expectLine(t, out, "Not started: the session ID is not valid printable UTF-8 text")
		if f.exists(f.taskFolder("fix-login")) {
			t.Errorf("worktree created for invalid CARSON_SESSION %q", bad)
		}
	}
}

// Bringing local main forward never overwrites what the main working tree holds that main does not: modified, untracked or ignored.
func TestStartRefusesAFastForwardThatWouldOverwriteAnIgnoredFile(t *testing.T) {
	f := newFixture(t)
	f.write(f.local, ".gitignore", "build/\n")
	f.git(f.local, "add", ".gitignore")
	f.git(f.local, "commit", "-q", "-m", "ignore build")
	f.git(f.local, "push", "-q", "github", "main")
	os.Mkdir(filepath.Join(f.local, "build"), 0o755)
	f.write(filepath.Join(f.local, "build"), "out.txt", "my local output\n")
	other := f.otherClone()
	os.Mkdir(filepath.Join(other, "build"), 0o755)
	f.write(filepath.Join(other, "build"), "out.txt", "from the other machine\n")
	f.git(other, "add", "-f", "build/out.txt")
	f.git(other, "commit", "-q", "-m", "track build output")
	f.git(other, "push", "-q", "origin", "main")
	before := f.git(f.local, "rev-parse", "main")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: bringing local main forward would overwrite what the main working tree holds in build/out.txt (ignored, changed ")
	if !strings.Contains(out, "). carson did not touch them and cannot tell whose they are. GitHub's main was fetched; nothing else was changed.") {
		t.Errorf("the refusal does not say what was and was not changed:\n%s", out)
	}
	if content, _ := os.ReadFile(filepath.Join(f.local, "build", "out.txt")); string(content) != "my local output\n" {
		t.Errorf("the ignored file now holds %q", content)
	}
	if f.git(f.local, "rev-parse", "main") != before || f.exists(f.taskFolder("fix-login")) {
		t.Error("local main moved, or a worktree was made")
	}
}

func TestStartNamesModifiedAndUntrackedFilesInTheWay(t *testing.T) {
	f := newFixture(t)
	other := f.otherClone()
	f.write(other, "first.txt", "changed there\n")
	f.write(other, "new.txt", "new there\n")
	f.git(other, "add", "first.txt", "new.txt")
	f.git(other, "commit", "-q", "-m", "change and add")
	f.git(other, "push", "-q", "origin", "main")
	f.write(f.local, "first.txt", "changed here\n")
	f.write(f.local, "new.txt", "made here\n")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	for _, want := range []string{"first.txt (modified, changed ", "new.txt (untracked, changed "} {
		if !strings.Contains(out, want) {
			t.Errorf("%q not named in:\n%s", want, out)
		}
	}
}

// When git worktree add fails, carson looks at what is there rather than guessing.
func TestStartReportsAWorktreeMadeDespiteAFailingHook(t *testing.T) {
	f := newFixture(t)
	hook := filepath.Join(f.local, ".git", "hooks", "post-checkout")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho hook refuses >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Started fix-login from local main at ")
	if !strings.Contains(out, "but git reported a failure after making it (hook refuses)") {
		t.Errorf("the hook's failure is not reported:\n%s", out)
	}
	if record := f.readRecord(f.taskFolder("fix-login")); record.Harness != "claude" {
		t.Errorf("the worktree carson made has no owner record: %+v", record)
	}
}

func TestAfterAFailedAddANameTakenMeanwhileIsNamed(t *testing.T) {
	f := newFixture(t)
	repo, err := openRepository(f.local)
	if err != nil {
		t.Fatal(err)
	}
	winner := f.worktree("fix-login")
	f.own(winner, Record{Task: "fix-login", Harness: "claude", Session: "4e7a91d2-other", PID: 5000, Started: "Wed Sep 30 07:00:00 2026"})
	var machine Machine
	machine.Env, machine.Processes = environment{}.get, stranger{5000: "Wed Sep 30 07:00:00 2026"}
	repo, _ = openRepository(f.local)
	err = repo.afterFailedAdd(machine, "fix-login", f.taskFolder("fix-login"), errors.New("fatal: a branch named 'fix-login' already exists"))
	if err == nil || !strings.Contains(err.Error(), "fix-login was taken meanwhile by Claude session 4e7a91d2-other, which is live; its worktree is at ") {
		t.Errorf("got %v", err)
	}
}

func TestStartRecordsAndSaysWhenTheHarnessProcessCannotBeObserved(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "9cb74d03-a065-48ca", "CLAUDE_PID": "99999"}, f.local, stranger{}, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Its process, 99999, could not be observed (not running), so status will show this task's owner as unknown.")
	status, _ := f.run(f.local, stranger{}, "status")
	expectLine(t, status, "Claude session 9cb74d03-a065, unknown (the record has no start time for process 99999):")
}

func TestStartRefusesTheTrunkAsATaskName(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"main", "master"} {
		out, code := f.runIn(inClaude, f.local, claudeRunning, "start", name)
		expectCode(t, code, 2)
		expectLine(t, out, "Not started: "+name+" is a trunk's name, not a task's.")
	}
}

func TestStartWithAHomeEndingInASlash(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"HOME": f.root + "/", "CLAUDE_CODE_SESSION_ID": "9cb74d03-a065-48ca", "CLAUDE_PID": "4121"}, f.local, claudeRunning, "start", "fix-login")
	if !f.exists(f.taskFolder("fix-login")) {
		t.Errorf("the worktree is not at %s", f.taskFolder("fix-login"))
	}
}

func TestStartRefusesWithoutAHome(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(environment{"HOME": ""}, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not started: HOME does not name a folder, so there is no ~/.worktrees to start the task in.")
}

func TestStartRefusesARelativeHome(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(environment{"HOME": "relative/home"}, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not started: HOME does not name a folder, so there is no ~/.worktrees to start the task in.")
}

func TestStartRefusesAnUnobservedTerminalOwner(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(environment{}, f.local, stranger{}, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not started: your terminal process could not be observed")
	if f.exists(f.taskFolder("fix-login")) || f.git(f.local, "branch", "--list", "fix-login") != "" {
		t.Error("a worktree or branch was made for an unobserved terminal")
	}
}

func TestStartRefusesAFolderInTheWay(t *testing.T) {
	f := newFixture(t)
	os.MkdirAll(f.taskFolder("fix-login"), 0o755)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: "+f.taskFolder("fix-login")+" already exists, and is not a worktree of this task. Nothing was changed; move that folder out of the way, or choose another name.")
}

func TestStartRefusesANameHeldByAnEndedSession(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "4e7a91d2-other", "CLAUDE_PID": "5000"}, f.local, stranger{5000: "Wed Sep 30 07:00:00 2026"}, "start", "fix-login")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: fix-login is held by Claude session 4e7a91d2-other, which has ended. Adopt it with: carson adopt fix-login")
}

func TestStartRefusesANameWhoseOwnerCannotBeTold(t *testing.T) {
	f := newFixture(t)
	dir := f.worktree("fix-login")
	f.own(dir, Record{Task: "fix-login", Harness: "claude", Session: "4e7a91d2-other", PID: 5000})
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: fix-login is held by Claude session 4e7a91d2-other, whose state is unknown (the record has no start time for process 5000).")
}

func TestStartRefusesANameHeldByAWorktreeMadeOutsideCarson(t *testing.T) {
	f := newFixture(t)
	dir := f.worktree("fix-login")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: fix-login is held by a worktree made outside carson, at "+dir+", whose owner cannot be told. Choose another name.")
}

func TestStartPushesMainToAGitHubThatHasNone(t *testing.T) {
	f := newFixture(t)
	empty := filepath.Join(f.root, "empty.git")
	f.git(f.root, "init", "-q", "--bare", "-b", "main", empty)
	f.git(f.local, "remote", "set-url", "github", empty)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "GitHub had no main; local main is pushed there, and GitHub's main is now "+f.git(f.local, "rev-parse", "--short", "main")+".")
}

func TestStartWithoutARemoteStartsFromLocalMain(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "remote", "remove", "github")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "No GitHub remote: the task starts from local main.")
}

// From carson#529: a repository made empty on GitHub and cloned had no main to start from, so its first commit had to bypass carson.
func TestStartMakesTheFirstTaskOfAnEmptyRepository(t *testing.T) {
	f := newEmptyFixture(t)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	dir := f.taskFolder("fix-login")
	expectLine(t, out, "Started fix-login in "+dir+", owned by Claude session 9cb74d03-a065. The repository has no commit yet, so the task starts empty; landing it makes main and pushes it to GitHub.")
	if branch := f.git(dir, "symbolic-ref", "--short", "HEAD"); branch != "fix-login" {
		t.Errorf("the worktree is on %q", branch)
	}
	if record := f.readRecord(dir); record.Task != "fix-login" {
		t.Errorf("owner record: %+v", record)
	}
	if answer := f.git(f.local, "ls-remote", "github"); answer != "" {
		t.Errorf("GitHub was changed: %s", answer)
	}
}

func TestStartMakesTheFirstTaskOfAnEmptyRepositoryWithoutARemote(t *testing.T) {
	f := newEmptyFixture(t)
	f.git(f.local, "remote", "remove", "github")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Started fix-login in "+f.taskFolder("fix-login")+", owned by Claude session 9cb74d03-a065. The repository has no commit yet, so the task starts empty; landing it makes main.")
	expectNoLine(t, out, "No GitHub remote: the task starts from local main.")
}

// pushFirstCommit gives GitHub a main from the other machine, after this one cloned it empty.
func (f *fixture) pushFirstCommit() string {
	f.t.Helper()
	other := f.otherClone()
	f.commit(other, "readme.md")
	f.git(other, "push", "-q", "origin", "main")
	return f.git(other, "rev-parse", "--short", "main")
}

// Cloned empty, while GitHub has since been given a main: the task starts from that main, not as an unrelated history beside it.
func TestStartBringsInTheMainGitHubWasGivenSinceTheEmptyClone(t *testing.T) {
	f := newEmptyFixture(t)
	github := f.pushFirstCommit()
	out, _ := f.run(f.local, stranger{}, "status")
	expectLine(t, out, "main: no commit yet here; GitHub's main is at "+github+", which the next carson start or carson land brings here.")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Local main was 1 commit behind GitHub's and is brought forward to it.")
	expectLine(t, out, "Started fix-login from local main at "+github+" in "+f.taskFolder("fix-login"))
	if held := f.git(f.local, "status", "--porcelain"); held != "" || !f.exists(filepath.Join(f.local, "readme.md")) {
		t.Errorf("the main working tree does not hold GitHub's main: %q", held)
	}
}

// Without main, and with the main working tree on another branch, the repository's trunk has another name.
func TestStartInARepositoryWhoseTrunkIsNotMainSaysHowToRenameIt(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "remote", "remove", "github")
	f.git(f.local, "branch", "-m", "main", "master")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not started: this repository has no main, which carson starts every task from; the main working tree is on master. If master is its trunk, rename it with: git branch -m master main. Nothing was changed.")
}

func TestStartWithoutMainOnADetachedHeadSaysHowToMakeMain(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "remote", "remove", "github")
	f.git(f.local, "switch", "-q", "--detach")
	f.git(f.local, "branch", "-D", "main")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not started: this repository has no main, which carson starts every task from; the main working tree is on a detached HEAD. If its commit is where main belongs, make main there with: git switch -c main. Nothing was changed.")
}

// From the review of 2bfec0f: a main deleted where GitHub's is not known looked like one never made, and the first landing would have
// made an unrelated main in its place.
func TestStartRefusesWhereMainWasDeletedAndGitHubsIsNotKnown(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "remote", "remove", "github")
	last := f.short(f.local, "main")
	f.git(f.local, "update-ref", "-d", "refs/heads/main")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not started: local main is missing; it was last at "+last+"; bring it back with: git branch main "+last+". Nothing was changed.")
	if f.exists(f.taskFolder("fix-login")) {
		t.Error("a task was started")
	}
}

// loseMain deletes local main where no reflog remembers it, as when reflogs are off or expired, and returns where main was.
func (f *fixture) loseMain() string {
	f.t.Helper()
	last := f.short(f.local, "main")
	f.git(f.local, "update-ref", "-d", "refs/heads/main")
	f.git(f.local, "reflog", "expire", "--expire=all", "--all")
	return last
}

// From wanghailei/carson#537: with main lost where no reflog remembers it and GitHub's main known here, main's own files, still staged
// in the main working tree exactly as GitHub's main has them, were taken for someone's changes, and carson said to ask a person whose
// they were. They are what arrives, and main is brought back from GitHub.
func TestStartBringsBackFromGitHubAMainLostWithoutAReflog(t *testing.T) {
	f := newFixture(t)
	last := f.loseMain()
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Local main was 1 commit behind GitHub's and is brought forward to it.")
	expectLine(t, out, "Started fix-login from local main at "+last+" in "+f.taskFolder("fix-login"))
	if held := f.git(f.local, "status", "--porcelain"); held != "" {
		t.Errorf("the main working tree holds changes: %q", held)
	}
}

// From wanghailei/carson#537: a stash pushed and popped leaves commits no branch reaches, which must not be taken for a main lost; the
// first task of a new repository, and another started after the stash, still start, and the first lands.
func TestTheFirstTaskStartsAndLandsAfterAStashIsPushedAndPopped(t *testing.T) {
	f := newEmptyFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.write(dir, "login.rb", "draft\n")
	f.git(dir, "stash", "push", "-q")
	f.git(dir, "stash", "pop", "-q")
	f.git(dir, "commit", "-q", "-am", "draft login.rb")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "dark-mode")
	expectCode(t, code, 0)
	expectLine(t, out, "Started dark-mode in "+f.taskFolder("dark-mode")+", owned by Claude session 9cb74d03-a065. The repository has no commit yet, so the task starts empty; landing it makes main and pushes it to GitHub.")
	out, code = f.land(dir)
	expectCode(t, code, 0)
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+f.short(dir, "HEAD"))
}

// Two sessions starting one name aim at one folder; the winner's record must survive the loser's failed add.
func TestAfterAFailedAddTheWinnersWorktreeInTheSameFolderIsNotTakenOver(t *testing.T) {
	f := newFixture(t)
	folder := f.taskFolder("fix-login")
	f.git(f.local, "worktree", "add", "-q", "-b", "fix-login", folder, "main")
	f.own(folder, Record{Task: "fix-login", Harness: "claude", Session: "bbbb2222-winner", PID: 5000, Started: "Wed Sep 30 07:00:00 2026"})
	repo, _ := openRepository(f.local)
	var machine Machine
	machine.Env, machine.Processes = environment{}.get, stranger{5000: "Wed Sep 30 07:00:00 2026"}
	err := repo.afterFailedAdd(machine, "fix-login", folder, errors.New("cannot lock ref 'refs/heads/fix-login'"))
	if err == nil || !strings.Contains(err.Error(), "fix-login was taken meanwhile by Claude session bbbb2222-winner, which is live; its worktree is at ") {
		t.Errorf("got %v", err)
	}
	if record := f.readRecord(folder); record.Session != "bbbb2222-winner" {
		t.Errorf("the winner's record was replaced: %+v", record)
	}
}

// An owner record is created only where none is: of two creators, one wins and the other learns it.
func TestAnOwnerRecordIsCreatedOnlyOnce(t *testing.T) {
	admin := t.TempDir()
	if err := createOwner(admin, Record{Task: "fix-login", Session: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := createOwner(admin, Record{Task: "fix-login", Session: "second"}); !errors.Is(err, errOwned) {
		t.Errorf("second creation: %v, wanted errOwned", err)
	}
	record, _, _ := readOwner(admin)
	if record.Session != "first" {
		t.Errorf("the record is %+v", record)
	}
	if entries, _ := os.ReadDir(admin); len(entries) != 1 {
		t.Errorf("left behind in the administrative folder: %v", entries)
	}
}

// A push that went through but could not be checked afterwards is said as such, not as a failed push.
func TestAPushThatCouldNotBeCheckedIsNotCalledFailed(t *testing.T) {
	f := newFixture(t)
	f.commit(f.local, "merged.txt")
	f.git(f.local, "config", "remote.github.pushurl", f.github)
	f.git(f.local, "remote", "set-url", "github", filepath.Join(f.root, "no-such-repository.git"))
	f.git(f.local, "config", "remote.github.pushurl", f.github)
	repo, _ := openRepository(f.local)
	_, err := repo.bringUpToDate("refs/remotes/github/main", 1, 0, "GitHub's main was fetched; nothing else was changed.", "fix-login")
	if err == nil || !strings.Contains(err.Error(), "local main was pushed, but GitHub's main could not be checked afterwards (") || !strings.Contains(err.Error(), "GitHub's main had been fetched first") {
		t.Errorf("got %v", err)
	}
	if f.git(f.github, "rev-parse", "main") != f.git(f.local, "rev-parse", "main") {
		t.Error("the push did not go through")
	}
}

func TestStartNamesAStagedRenamesOriginInTheWay(t *testing.T) {
	f := newFixture(t)
	other := f.otherClone()
	f.write(other, "first.txt", "changed there\n")
	f.git(other, "commit", "-q", "-am", "change first")
	f.git(other, "push", "-q", "origin", "main")
	f.git(f.local, "mv", "first.txt", "moved.txt")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	if !strings.Contains(out, "first.txt (modified") {
		t.Errorf("the renamed file's origin is not named:\n%s", out)
	}
}

func TestStartNamesAnUntrackedFolderWhereAFileArrives(t *testing.T) {
	f := newFixture(t)
	other := f.otherClone()
	f.write(other, "docs", "a file named docs\n")
	f.git(other, "add", "docs")
	f.git(other, "commit", "-q", "-m", "add docs")
	f.git(other, "push", "-q", "origin", "main")
	os.Mkdir(filepath.Join(f.local, "docs"), 0o755)
	f.write(filepath.Join(f.local, "docs"), "a.md", "mine\n")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	if !strings.Contains(out, "docs (untracked") {
		t.Errorf("the untracked folder is not named:\n%s", out)
	}
}

// git refused the branch because it already existed: git made nothing for this session, whatever the folder holds.
func TestAfterABranchConflictTheWorktreeInTheFolderIsNotClaimed(t *testing.T) {
	f := newFixture(t)
	folder := f.taskFolder("fix-login")
	f.git(f.local, "worktree", "add", "-q", "-b", "fix-login", folder, "main")
	repo, _ := openRepository(f.local)
	err := repo.afterFailedAdd(Machine{Env: environment{}.get, Processes: stranger{}}, "fix-login", folder, errors.New("fatal: a branch named 'fix-login' already exists"))
	if err == nil || !strings.Contains(err.Error(), "fix-login was taken meanwhile by a session that has not recorded itself yet, at "+folder+".") {
		t.Errorf("got %v", err)
	}
}

// From the second trial: a task started under a name whose earlier work was abandoned gave no word of it.
func TestStartMentionsEarlierAbandonedWork(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "branch", "abandoned/fix-login")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Earlier work on fix-login, declared abandoned, is kept as branch abandoned/fix-login; this task starts afresh from main.")
}

// From the second trial: "abandoned" collided with the abandoned/<task> branches in git's raw words, and a remote's name was taken.
func TestStartRefusesNamesGitCannotTellApart(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "abandoned")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: abandoned is where carson keeps the branches of abandoned tasks, not a task's name.")
	out, code = f.runIn(inClaude, f.local, claudeRunning, "start", "github")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: github is a remote's name, not a task's: git could not tell the two apart.")
}

// From the re-review of 2f003da: a hand-made branch Fix-Login made carson start fix-login say fix-login existed.
func TestStartRefusesANameGitCannotTellFromABranchByCase(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "branch", "Fix-Login")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: branch Fix-Login exists, and differs from fix-login only in case, which git cannot always tell apart; choose another name.")
}

// cloneAt clones f.github into path with the remote named github, matching f.local.
func (f *fixture) cloneAt(path string) string {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	f.git(f.root, "clone", "-q", f.github, path)
	f.git(path, "remote", "rename", "origin", "github")
	return path
}

func expectPiCloneRefused(t *testing.T, out string, code int, cloneTop, task string) {
	t.Helper()
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: "+cloneTop+" is a Pi-managed package clone:")
	for _, want := range []string{
		"git metadata",
		"Nothing was changed; run carson start " + task + " from your regular development checkout instead.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in:\n%s", want, out)
		}
	}
}

func TestStartRefusesPiManagedUserCloneWithoutSideEffectsOrNetwork(t *testing.T) {
	f := newFixture(t)
	clone := f.cloneAt(filepath.Join(f.root, ".pi", "agent", "git", "github.com", "example", "pkg"))
	// Advance GitHub's main so any fetch or fast-forward would move refs, and also test in a plain terminal without PI_SESSION_ID.
	f.otherMachine()
	beforeRefs := f.git(clone, "for-each-ref")
	beforeWorktrees := f.git(clone, "worktree", "list", "--porcelain")

	out, code := f.runIn(environment{}, clone, claudeRunning, "start", "fix-login")
	expectPiCloneRefused(t, out, code, clone, "fix-login")

	if afterRefs := f.git(clone, "for-each-ref"); afterRefs != beforeRefs {
		t.Errorf("refs changed on refused start:\nbefore:\n%s\nafter:\n%s", beforeRefs, afterRefs)
	}
	if afterWorktrees := f.git(clone, "worktree", "list", "--porcelain"); afterWorktrees != beforeWorktrees {
		t.Errorf("worktrees changed on refused start:\nbefore:\n%s\nafter:\n%s", beforeWorktrees, afterWorktrees)
	}
	if f.exists(filepath.Join(f.root, ".worktrees")) {
		t.Error("~/.worktrees was created on refused start")
	}
	if f.exists(filepath.Join(clone, ".git", "worktrees")) {
		t.Error("worktree administrative metadata or owner record was created on refused start")
	}

	// Even when the Pi clone has no main branch (detached HEAD) and an unreachable remote, refusal happens before mainMissing and network calls.
	f.git(clone, "remote", "set-url", "github", filepath.Join(f.root, "no-such-repository.git"))
	f.git(clone, "switch", "-q", "--detach")
	f.git(clone, "branch", "-D", "main")
	out, code = f.runIn(inClaude, clone, claudeRunning, "start", "fix-login")
	expectPiCloneRefused(t, out, code, clone, "fix-login")
}

func TestStartRefusesLinkedWorktreeOutsidePiWhoseCommonDirIsInsidePiClone(t *testing.T) {
	f := newFixture(t)
	clone := f.cloneAt(filepath.Join(f.root, ".pi", "agent", "git", "github.com", "example", "pkg"))
	outside := filepath.Join(f.root, "outside-worktree")
	f.git(clone, "worktree", "add", "-q", "-b", "existing-task", outside, "main")

	out, code := f.runIn(inClaude, outside, claudeRunning, "start", "fix-login")
	expectPiCloneRefused(t, out, code, clone, "fix-login")
	if f.git(clone, "branch", "--list", "fix-login") != "" {
		t.Error("branch fix-login was created")
	}
}

func TestStartRefusesNestedSubdirectoryInsidePiClone(t *testing.T) {
	f := newFixture(t)
	clone := f.cloneAt(filepath.Join(f.root, ".pi", "agent", "git", "github.com", "example", "pkg"))
	nested := filepath.Join(clone, "skills", "nested", "deep")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	out, code := f.runIn(inClaude, nested, claudeRunning, "start", "fix-login")
	expectPiCloneRefused(t, out, code, clone, "fix-login")
	if f.git(clone, "branch", "--list", "fix-login") != "" {
		t.Error("branch fix-login was created")
	}
}

func TestStartRefusesPiCloneAccessedThroughSymlinks(t *testing.T) {
	t.Run("symlink pointing into clone", func(t *testing.T) {
		f := newFixture(t)
		clone := f.cloneAt(filepath.Join(f.root, ".pi", "agent", "git", "github.com", "example", "pkg"))
		link := filepath.Join(f.root, "link-to-pkg")
		if err := os.Symlink(clone, link); err != nil {
			t.Fatal(err)
		}

		out, code := f.runIn(inClaude, link, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})

	t.Run("symlinked HOME", func(t *testing.T) {
		f := newFixture(t)
		realHome := filepath.Join(f.root, "real-home")
		clone := f.cloneAt(filepath.Join(realHome, ".pi", "agent", "git", "github.com", "example", "pkg"))
		homeLink := filepath.Join(f.root, "home-link")
		if err := os.Symlink(realHome, homeLink); err != nil {
			t.Fatal(err)
		}

		out, code := f.runIn(environment{"HOME": homeLink, "CLAUDE_CODE_SESSION_ID": "9cb74d03-a065-48ca", "CLAUDE_PID": "4121"}, clone, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})

	t.Run("symlinked .pi/agent", func(t *testing.T) {
		f := newFixture(t)
		externalAgent := filepath.Join(f.root, "external-pi-agent")
		clone := f.cloneAt(filepath.Join(externalAgent, "git", "github.com", "example", "pkg"))
		if err := os.MkdirAll(filepath.Join(f.root, ".pi"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(externalAgent, filepath.Join(f.root, ".pi", "agent")); err != nil {
			t.Fatal(err)
		}

		out, code := f.runIn(inClaude, clone, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})
}

func TestStartRefusesCustomPiCodingAgentDirClones(t *testing.T) {
	t.Run("absolute PI_CODING_AGENT_DIR with trailing slash", func(t *testing.T) {
		f := newFixture(t)
		customAgent := filepath.Join(f.root, "custom-pi")
		clone := f.cloneAt(filepath.Join(customAgent, "git", "github.com", "example", "pkg"))

		env := environment{"PI_CODING_AGENT_DIR": customAgent + "/"}
		out, code := f.runIn(env, clone, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})

	t.Run("tilde-prefixed PI_CODING_AGENT_DIR", func(t *testing.T) {
		f := newFixture(t)
		clone := f.cloneAt(filepath.Join(f.root, "my-pi-agent", "git", "github.com", "example", "pkg"))

		env := environment{"PI_CODING_AGENT_DIR": "~/my-pi-agent/"}
		out, code := f.runIn(env, clone, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})

	t.Run("bare tilde PI_CODING_AGENT_DIR", func(t *testing.T) {
		f := newFixture(t)
		clone := f.cloneAt(filepath.Join(f.root, "git", "github.com", "example", "pkg"))

		env := environment{"PI_CODING_AGENT_DIR": "~"}
		out, code := f.runIn(env, clone, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})

	t.Run("relative PI_CODING_AGENT_DIR", func(t *testing.T) {
		f := newFixture(t)
		clone := f.cloneAt(filepath.Join(f.root, "rel-pi", "git", "github.com", "example", "pkg"))

		env := environment{"PI_CODING_AGENT_DIR": "../../../../../rel-pi/"}
		out, code := f.runIn(env, clone, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})
}

func TestStartRefusesTemporaryPiGitPackageClones(t *testing.T) {
	t.Run("under default agent dir", func(t *testing.T) {
		f := newFixture(t)
		clone := f.cloneAt(filepath.Join(f.root, ".pi", "agent", "tmp", "extensions", "git-github.com", "deadbeef", "pkg"))

		out, code := f.runIn(inClaude, clone, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})

	t.Run("under PI_CODING_AGENT_DIR", func(t *testing.T) {
		f := newFixture(t)
		customAgent := filepath.Join(f.root, "custom-pi")
		clone := f.cloneAt(filepath.Join(customAgent, "tmp", "extensions", "git-gitlab.com", "cafebabe", "pkg"))

		env := environment{"PI_CODING_AGENT_DIR": customAgent}
		out, code := f.runIn(env, clone, claudeRunning, "start", "fix-login")
		expectPiCloneRefused(t, out, code, clone, "fix-login")
	})
}

func TestStartRefusesProjectScopedPiGitPackageClone(t *testing.T) {
	f := newFixture(t)
	project := f.cloneAt(filepath.Join(f.root, "Dev", "app"))
	clone := f.cloneAt(filepath.Join(project, ".pi", "git", "github.com", "example", "pkg"))

	out, code := f.runIn(environment{}, clone, claudeRunning, "start", "fix-login")
	expectPiCloneRefused(t, out, code, clone, "fix-login")

	// The enclosing project repository itself is still a regular checkout and starts normally.
	out, code = f.runIn(inClaude, project, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Started fix-login from local main at ")
}

func TestStartAllowsRegularCheckoutOfSameRemoteAndUnrelatedRepository(t *testing.T) {
	f := newFixture(t)
	// Both a Pi-managed clone and a regular development checkout share f.github as their upstream remote.
	_ = f.cloneAt(filepath.Join(f.root, ".pi", "agent", "git", "github.com", "example", "pkg"))
	regular := f.cloneAt(filepath.Join(f.root, "Dev", "pkg"))

	env := environment{
		"PI_SESSION_ID":          "01a0f100-a845",
		"PI_CODING_AGENT_DIR":    filepath.Join(f.root, "custom-pi"),
		"CLAUDE_CODE_SESSION_ID": "9cb74d03-a065-48ca",
		"CLAUDE_PID":             "4121",
	}
	out, code := f.runIn(env, regular, claudeRunning, "start", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Started fix-login from local main at ")

	// An unrelated repository starts normally as well.
	out, code = f.runIn(env, f.local, claudeRunning, "start", "other-task")
	expectCode(t, code, 0)
	expectLine(t, out, "Started other-task from local main at ")
}

func TestStatusAndRecoveryCommandsStillWorkOnPiManagedClone(t *testing.T) {
	f := newFixture(t)
	clone := f.cloneAt(filepath.Join(f.root, ".pi", "agent", "git", "github.com", "example", "pkg"))

	out, code := f.runIn(inClaude, clone, claudeRunning, "status")
	expectCode(t, code, 0)
	expectLine(t, out, "main: at "+f.short(clone, "main")+", the same as GitHub's.")
	expectLine(t, out, "Main working tree: on main, clean.")

	// Existing worktrees rooted in a Pi clone can still be adopted, landed, removed, or abandoned for recovery.
	recoveryWorktree := filepath.Join(f.root, "recovery-worktree")
	f.git(clone, "worktree", "add", "-q", "-b", "recover-work", recoveryWorktree, "main")
	f.own(recoveryWorktree, Record{Task: "recover-work", Harness: "claude", Session: "4e7a91d2-ended", PID: 5000, Started: "Wed Sep 30 07:00:00 2026"})
	f.commit(recoveryWorktree, "recover.txt")

	out, code = f.runIn(inClaude, clone, claudeRunning, "adopt", "recover-work")
	expectCode(t, code, 0)
	out, code = f.runIn(inClaude, recoveryWorktree, claudeRunning, "land", "recover-work")
	expectCode(t, code, 0)
	out, code = f.runIn(inClaude, clone, claudeRunning, "remove", "recover-work")
	expectCode(t, code, 0)

	abandonWorktree := filepath.Join(f.root, "abandon-worktree")
	f.git(clone, "worktree", "add", "-q", "-b", "leave-work", abandonWorktree, "main")
	f.own(abandonWorktree, Record{Task: "leave-work", Harness: "claude", Session: "9cb74d03-a065-48ca", PID: 4121, Started: "Wed Sep 30 09:00:00 2026"})
	f.commit(abandonWorktree, "draft.txt")

	out, code = f.runIn(inClaude, clone, claudeRunning, "abandon", "leave-work")
	expectCode(t, code, 0)
}

// The conversation a task was made for by the Claude app is told the task is already its own, not that its owner is unknown (found by
// the audit of the fix for app-made tasks, 2026-12-06).
func TestStartSaysAnAppMadeTaskIsTheConversationsOwn(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "154d2d93-app"}, f.local, stranger{}, "start", "fix-login")
	out, code := f.runIn(conversation, f.local, inConversation, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: fix-login is already yours, at "+f.taskFolder("fix-login")+"; work there.")
}

// carson start records the conversation's host, without the app's local_ prefix, beside its session.
func TestStartRecordsTheHostOfAClaudeSession(t *testing.T) {
	f := newFixture(t)
	f.runIn(conversation, f.local, inConversation, "start", "fix-login")
	record := f.readRecord(f.taskFolder("fix-login"))
	if record.Session != "ba3da88f-thread" || record.Host != "154d2d93-app" {
		t.Errorf("the owner record of a conversation's task: %+v", record)
	}
}

// A task whose owner's state is unknown is held from others with the way a person settles it.
func TestStartRefusesANameHeldByAnOwnerWhoseStateIsUnknown(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "154d2d93-app"}, f.local, stranger{}, "start", "fix-login")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "start", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not started: fix-login is held by Claude session 154d2d93-app, whose state is unknown (the record names no process). Choose another name; if that session is gone, a person settles it by running carson adopt fix-login in a terminal.")
}

func TestCodexLayoutRejectsRedirectedTaskFolder(t *testing.T) {
	f := newFixture(t)
	root := filepath.Join(f.root, ".codex", "worktrees")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.local, filepath.Join(root, "fix-login")); err != nil {
		t.Fatal(err)
	}
	_, code := f.runIn(environment{"CODEX_THREAD_ID": "thread"}, f.local, claudeRunning, "start", "--codex-layout", "fix-login")
	expectCode(t, code, 2)
	if f.git(f.local, "branch", "--list", "fix-login") != "" {
		t.Fatal("branch created")
	}
}

func TestCodexLayoutChecksAncestors(t *testing.T) {
	for _, rel := range []string{".codex", ".codex/worktrees"} {
		t.Run(rel, func(t *testing.T) {
			f := newFixture(t)
			path := filepath.Join(f.root, rel)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(f.local, path); err != nil {
				t.Fatal(err)
			}
			_, code := f.runIn(environment{"CODEX_THREAD_ID": "thread"}, f.local, claudeRunning, "start", "--codex-layout", "fix-login")
			expectCode(t, code, 2)
			if f.git(f.local, "branch", "--list", "fix-login") != "" {
				t.Fatal("branch created")
			}
		})
	}
}

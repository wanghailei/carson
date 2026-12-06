package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// startTask starts a task as this test's Claude session and returns its worktree.
func (f *fixture) startTask(name string) string {
	f.t.Helper()
	if out, code := f.runIn(inClaude, f.local, claudeRunning, "start", name); code != 0 {
		f.t.Fatalf("carson start %s: %s", name, out)
	}
	return f.taskFolder(name)
}

func (f *fixture) land(dir string) (string, int) {
	f.t.Helper()
	return f.runIn(inClaude, dir, claudeRunning, "land", filepath.Base(dir))
}

func (f *fixture) short(dir, revision string) string {
	return f.git(dir, "rev-parse", "--short", revision)
}

func TestLandFastForwardsMainAndPushes(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.commit(dir, "login_test.rb")
	tip := f.git(dir, "rev-parse", "HEAD")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	short := f.short(dir, "HEAD")
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+short+" (2 commits) and pushed; GitHub's main is "+short+". Remove it with: carson remove fix-login (from outside its worktree).")
	if f.git(f.local, "rev-parse", "main") != tip || f.git(f.github, "rev-parse", "main") != tip {
		t.Error("main, here or on GitHub, is not the task's tip")
	}
	if record := f.readRecord(dir); record.Landed != tip {
		t.Errorf("the owner record does not name the merge: %+v", record)
	}
}

func TestLandRebasesOntoANewerMainFirst(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.otherMachine()
	out, code := f.land(dir)
	expectCode(t, code, 0)
	short := f.short(dir, "HEAD")
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+short+" (1 commit, rebased onto main first) and pushed; GitHub's main is "+short+".")
	if f.git(f.github, "rev-parse", "main") != f.git(dir, "rev-parse", "HEAD") {
		t.Error("GitHub's main is not the rebased task")
	}
}

func TestLandRefusesUncommittedFiles(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.write(dir, "notes.txt", "unsaved\n")
	f.write(dir, "login.rb", "changed\n")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: 2 files are uncommitted in fix-login's worktree — login.rb, notes.txt. Commit them there, then run carson land fix-login again.")
}

func TestLandRefusesATaskWithNothingMainLacks(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fix-login has no commits that main lacks: its tip, "+f.short(f.local, "fix-login")+", is on main and on GitHub; remove it with: carson remove fix-login")
}

func TestLandUndoesAConflictingRebase(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.write(dir, "first.txt", "the task's line\n")
	f.git(dir, "commit", "-q", "-am", "change first here")
	before := f.git(dir, "rev-parse", "HEAD")
	other := f.otherClone()
	f.write(other, "first.txt", "the other machine's line\n")
	f.git(other, "commit", "-q", "-am", "change first there")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: rebasing onto main ("+f.short(f.local, "main")+") conflicts in first.txt. The rebase was undone; fix-login is as it was, at "+f.short(dir, "HEAD")+". Run git rebase --reapply-cherry-picks --empty=keep main in fix-login's worktree, resolve, then run carson land fix-login again.")
	if f.git(dir, "rev-parse", "HEAD") != before || f.git(dir, "status", "--porcelain") != "" || f.exists(filepath.Join(f.git(dir, "rev-parse", "--absolute-git-dir"), "rebase-merge")) {
		t.Error("the task is not as it was")
	}
}

// On the master's order of 2026-11-17, carson land runs no check of the repository's: a bin/check there is left alone.
func TestLandDoesNotRunTheRepositorysBinCheck(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	ran := filepath.Join(f.root, "check-ran")
	os.MkdirAll(filepath.Join(dir, "bin"), 0o755)
	f.write(dir, "bin/check", "#!/bin/sh\ntouch "+ran+"\nexit 1\n")
	if err := os.Chmod(filepath.Join(dir, "bin", "check"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.git(dir, "add", "bin/check")
	f.git(dir, "commit", "-q", "-m", "add bin/check")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	short := f.short(dir, "HEAD")
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+short+" (1 commit) and pushed; GitHub's main is "+short+". Remove it with: carson remove fix-login (from outside its worktree).")
	if f.exists(ran) {
		t.Error("bin/check was run")
	}
}

func TestLandWhosePushFailsSaysSoAndIsPushedByTheNextMerge(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.git(f.local, "config", "remote.github.pushurl", filepath.Join(f.root, "no-push.git"))
	out, code := f.land(dir)
	expectCode(t, code, 1)
	short := f.short(dir, "HEAD")
	expectLine(t, out, "Landed fix-login on local main at "+short+". Not on GitHub (")
	if !strings.Contains(out, "Run carson land fix-login again to push.") {
		t.Errorf("the way to push is not named:\n%s", out)
	}
	f.git(f.local, "config", "--unset", "remote.github.pushurl")
	out, code = f.land(dir)
	expectCode(t, code, 0)
	expectLine(t, out, "fix-login had already landed on local main at "+short+"; pushed it now. GitHub's main is "+short+".")
}

func TestLandRefusesAnotherSessionsTask(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "4e7a91d2-other", "CLAUDE_PID": "5000"}, f.local, stranger{5000: "Wed Sep 30 07:00:00 2026"}, "start", "fix-login")
	dir := f.taskFolder("fix-login")
	f.commit(dir, "login.rb")
	out, code := f.runIn(inClaude, dir, stranger{5000: "Wed Sep 30 07:00:00 2026", 4121: "Wed Sep 30 09:00:00 2026"}, "land", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fix-login belongs to Claude session 4e7a91d2-other, which is live. Only its owner lands it; leave it to that session.")
}

// carson land runs from anywhere in the repository: the main working tree as well as the task's worktree.
func TestLandFromTheMainWorkingTree(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	out, code := f.runIn(inClaude, f.local, claudeRunning, "land", "fix-login")
	expectCode(t, code, 0)
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+f.short(f.local, "main")+" (1 commit) and pushed")
}

func TestLandRefusesAnUnknownTask(t *testing.T) {
	f := newFixture(t)
	out, code := f.runIn(inClaude, f.local, claudeRunning, "land", "no-such-task")
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: no task is named no-such-task; carson status lists them.")
}

func TestLandRefusesATaskMadeOutsideCarson(t *testing.T) {
	f := newFixture(t)
	dir := f.worktree("fix-login")
	f.commit(dir, "login.rb")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fix-login was made outside carson, so whose it is cannot be told; a person must settle it; leave it until then.")
}

// From wanghailei/carson#543: after the repository's folder moved, land run in the task's worktree said the folder was not inside a git
// repository, with no cause and no way on.
func TestLandNamesAdoptAfterTheRepositoryMoved(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	old := f.moveRepository()
	main := f.git(f.local, "rev-parse", "main")
	// Run in the worktree, in a folder inside it, and in the repository.
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	for _, here := range []string{dir, filepath.Join(dir, "sub"), f.local} {
		out, code := f.runIn(inClaude, here, claudeRunning, "land", "fix-login")
		expectCode(t, code, 1)
		expectLine(t, out, "Not landed: "+linkedToGone(dir, old))
	}
	if f.git(f.local, "rev-parse", "main") != main {
		t.Error("main moved")
	}
}

func TestLandRefusesWhenGitHubCannotBeReached(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.git(f.local, "remote", "set-url", "github", filepath.Join(f.root, "no-such-repository.git"))
	main := f.git(f.local, "rev-parse", "main")
	out, code := f.land(dir)
	expectCode(t, code, 1)
	expectLine(t, out, "Not landed: GitHub could not be reached (")
	if !strings.Contains(out, "Nothing was changed; fix-login still holds its 1 commit.") || f.git(f.local, "rev-parse", "main") != main {
		t.Errorf("not refused before any change:\n%s", out)
	}
}

func TestLandRefusesWhileARebaseIsInProgress(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.write(dir, "first.txt", "here\n")
	f.git(dir, "commit", "-q", "-am", "here")
	f.git(f.local, "commit", "-q", "--allow-empty", "-m", "on main") // a commit main has and the task lacks
	f.write(f.local, "first.txt", "main's\n")
	f.git(f.local, "commit", "-q", "-am", "main changes first")
	f.git(f.local, "push", "-q", "github", "main")
	command := []string{"rebase", "main"}
	if out, err := git(dir, command...); err == nil {
		t.Fatalf("the staged rebase did not stop: %s", out)
	}
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: a rebase is in progress in fix-login's worktree. Finish it with git rebase --continue, or give it up with git rebase --abort, then run carson land fix-login again.")
}

func TestLandRefusesWhenTheMainTreeIsOffMain(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.git(f.local, "switch", "-q", "-c", "elsewhere")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: the main working tree is on elsewhere, not main, so main cannot be fast-forwarded there. Nothing was changed; fix-login still holds its 1 commit.")
}

func TestLandRefusesToOverwriteWhatTheMainTreeHolds(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "notes.md")
	f.write(f.local, "notes.md", "the master's own notes\n")
	main := f.git(f.local, "rev-parse", "main")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fast-forwarding main would overwrite what the main working tree holds in notes.md (untracked, changed ")
	if content, _ := os.ReadFile(filepath.Join(f.local, "notes.md")); string(content) != "the master's own notes\n" || f.git(f.local, "rev-parse", "main") != main {
		t.Error("the main working tree's file or main was changed")
	}
}

func TestLandRefusesToOverwriteAnIgnoredFileWhereAFolderArrives(t *testing.T) {
	f := newFixture(t)
	f.write(f.local, ".gitignore", "/build\n")
	f.git(f.local, "add", ".gitignore")
	f.git(f.local, "commit", "-q", "-m", "ignore build")
	f.git(f.local, "push", "-q", "github", "main")
	dir := f.startTask("fix-login")
	if err := os.MkdirAll(filepath.Join(dir, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.write(dir, "build/output.txt", "from task\n")
	f.git(dir, "add", "-f", "build/output.txt")
	f.git(dir, "commit", "-q", "-m", "add build/output.txt")
	f.write(f.local, "build", "local ignored file\n")
	main := f.git(f.local, "rev-parse", "main")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fast-forwarding main would overwrite what the main working tree holds in build/output.txt (ignored")
	if content, _ := os.ReadFile(filepath.Join(f.local, "build")); string(content) != "local ignored file\n" || f.git(f.local, "rev-parse", "main") != main {
		t.Errorf("the ignored file or main was changed: %q", content)
	}
}

func TestLandJoinsDivergedMains(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.commit(f.local, "merged-here.txt") // merged here, not yet pushed
	f.otherMachine()
	theirs := f.git(f.github, "rev-parse", "main")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	if !strings.Contains(out, "GitHub's main had diverged; its commits are merged into fix-login first.") {
		t.Errorf("the divergence is not reported:\n%s", out)
	}
	for _, file := range []string{"merged-here.txt", "login.rb"} {
		if _, err := git(f.github, "cat-file", "-e", "main:"+file); err != nil {
			t.Errorf("GitHub's main lacks %s", file)
		}
	}
	if _, err := git(f.github, "merge-base", "--is-ancestor", theirs, "main"); err != nil {
		t.Error("GitHub's main lost the other machine's commit")
	}
}

func TestLandRefusesWhileALiveMergeHoldsTheLockAndTakesOverAStaleOne(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	lock := filepath.Join(f.git(f.local, "rev-parse", "--path-format=absolute", "--git-common-dir"), landingLockFile)
	held := Record{Task: "other-task", Harness: "claude", Session: "4e7a91d2-other", PID: 5000, Started: "Wed Sep 30 07:00:00 2026"}
	if err := writeRecordFile(lock, held); err != nil {
		t.Fatal(err)
	}
	running := stranger{5000: "Wed Sep 30 07:00:00 2026", 4121: "Wed Sep 30 09:00:00 2026"}
	out, code := f.runIn(inClaude, dir, running, "land", "fix-login")
	expectCode(t, code, 1)
	expectLine(t, out, "Not landed: another landing is running in this repository — other-task, by Claude session 4e7a91d2-other. Run carson land fix-login again when it has finished. Nothing was changed.")
	out, code = f.land(dir) // process 5000 has ended
	expectCode(t, code, 0)
	expectLine(t, out, "The landing lock left by an ended carson (other-task, by Claude session 4e7a91d2-other) is taken over.")
	if f.exists(lock) {
		t.Error("the merge lock was not released")
	}
}

// Two concurrent landings in one repository are serialised by kernel flock: while the first holds the lock, the second is refused
// naming the live holder, and once released the next caller acquires it cleanly.
func TestLockLandingSerialisesConcurrentCallers(t *testing.T) {
	f := newFixture(t)
	repo, err := openRepository(f.local)
	if err != nil {
		t.Fatal(err)
	}
	firstMachine := Machine{Dir: f.local, Env: inClaude.get, PID: 900, Processes: stranger{900: "Wed Sep 30 09:00:00 2026", 4121: "Wed Sep 30 09:00:00 2026"}}
	release, _, err := repo.lockLanding(firstMachine, "first-task")
	if err != nil {
		t.Fatalf("first lock failed: %v", err)
	}
	secondMachine := Machine{Dir: f.local, Env: inClaude.get, PID: 901, Processes: stranger{900: "Wed Sep 30 09:00:00 2026", 901: "Wed Sep 30 09:01:00 2026", 4121: "Wed Sep 30 09:00:00 2026"}}
	if _, _, err := repo.lockLanding(secondMachine, "second-task"); err == nil || !strings.Contains(err.Error(), "another landing is running in this repository — first-task") {
		t.Errorf("concurrent lock got %v; wanted refusal naming first-task", err)
	}
	release()
	release2, note, err := repo.lockLanding(secondMachine, "second-task")
	if err != nil || note != "" {
		t.Fatalf("lock after release got note=%q err=%v", note, err)
	}
	release2()
}

func TestLandWithoutARemoteMergesLocally(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "remote", "remove", "github")
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+f.short(dir, "HEAD")+" (1 commit). No GitHub remote: main is on this machine only.")
}

// From carson#529 and #528: in a repository made empty on GitHub, the first landing makes main and pushes it.
func TestLandOfTheFirstTaskMakesMainAndPushesIt(t *testing.T) {
	f := newEmptyFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.commit(dir, "login_test.rb")
	tip := f.git(dir, "rev-parse", "HEAD")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	short := f.short(dir, "HEAD")
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+short+" (2 commits) and pushed; GitHub's main is "+short+".")
	if f.git(f.local, "rev-parse", "main") != tip || f.git(f.github, "rev-parse", "main") != tip {
		t.Error("main, here or on GitHub, is not the task's tip")
	}
	if held := f.git(f.local, "status", "--porcelain"); held != "" || !f.exists(filepath.Join(f.local, "login.rb")) {
		t.Errorf("the main working tree does not hold main: %q", held)
	}
}

func TestLandOfTheFirstTaskWithoutARemoteMakesMain(t *testing.T) {
	f := newEmptyFixture(t)
	f.git(f.local, "remote", "remove", "github")
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+f.short(dir, "HEAD")+" (1 commit). No GitHub remote: main is on this machine only.")
}

// A folder may hold files before its first commit; making main must not overwrite them.
func TestLandOfTheFirstTaskRefusesToOverwriteAFileInTheMainTree(t *testing.T) {
	f := newEmptyFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.write(f.local, "login.rb", "someone's draft\n")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fast-forwarding main would overwrite what the main working tree holds in login.rb (untracked")
	if f.git(f.local, "for-each-ref", "refs/heads/main") != "" {
		t.Error("main was made")
	}
}

func TestLandOfAFirstTaskWithNoCommitSaysToCommit(t *testing.T) {
	f := newEmptyFixture(t)
	dir := f.startTask("fix-login")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fix-login has no commit yet. Commit its work in its worktree, then run carson land fix-login again.")
}

// The first task started empty, and GitHub was given a main meanwhile: the task lands on top of that main, which it then carries.
func TestLandOfTheFirstTaskAfterGitHubWasGivenAMain(t *testing.T) {
	f := newEmptyFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.pushFirstCommit()
	github := f.git(f.github, "rev-parse", "main")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	expectLine(t, out, "Local main was 1 commit behind GitHub's and is brought forward to it.")
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+f.short(dir, "HEAD")+" (1 commit, rebased onto main first) and pushed")
	f.git(f.local, "merge-base", "--is-ancestor", github, "main") // fails the test when main does not carry GitHub's main
}

// From the review of 2bfec0f: once GitHub's first main was fetched, a landing refused for a file in the way could not be run again.
func TestLandOfTheFirstTaskRunsAgainOnceAFileIsOutOfTheWayOfGitHubsMain(t *testing.T) {
	f := newEmptyFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.pushFirstCommit()
	github := f.git(f.github, "rev-parse", "main")
	f.write(f.local, "readme.md", "someone's draft\n")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: bringing local main forward would overwrite what the main working tree holds in readme.md (untracked")
	if err := os.Rename(filepath.Join(f.local, "readme.md"), filepath.Join(f.root, "readme.md")); err != nil {
		t.Fatal(err)
	}
	out, code = f.land(dir)
	expectCode(t, code, 0)
	expectLine(t, out, "Landed fix-login on main by fast-forward at "+f.short(dir, "HEAD"))
	tip := f.git(dir, "rev-parse", "HEAD")
	if f.git(f.local, "rev-parse", "main") != tip || f.git(f.github, "rev-parse", "main") != tip {
		t.Error("main, here or on GitHub, is not the task's tip")
	}
	f.git(f.local, "merge-base", "--is-ancestor", github, "main") // fails the test when main does not carry GitHub's first main
	if !f.exists(filepath.Join(f.local, "login.rb")) || !f.exists(filepath.Join(f.local, "readme.md")) {
		t.Error("the main working tree does not hold both GitHub's first commit and the task's work")
	}
}

// Cases from the review of cca4a81, each staged there against the slice before it was fixed.

func TestLandRetryAfterAFailedPushJoinsAGitHubThatMovedOn(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.git(f.local, "config", "remote.github.pushurl", filepath.Join(f.root, "no-push.git"))
	if _, code := f.land(dir); code != 1 {
		t.Fatal("the first merge's push did not fail")
	}
	f.git(f.local, "config", "--unset", "remote.github.pushurl")
	f.otherMachine()
	theirs := f.git(f.github, "rev-parse", "main")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	if !strings.Contains(out, "and pushed; GitHub's main is ") {
		t.Errorf("not merged and pushed:\n%s", out)
	}
	for _, commit := range []string{theirs, f.git(dir, "rev-parse", "HEAD^1")} {
		if _, err := git(f.github, "merge-base", "--is-ancestor", commit, "main"); err != nil {
			t.Errorf("GitHub's main lacks %s", commit)
		}
	}
}

func TestLandConflictJoiningGitHubSaysTheTaskWasRebased(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.write(dir, "shared.txt", "the task's\n")
	f.git(dir, "add", "shared.txt")
	f.git(dir, "commit", "-q", "-m", "task adds shared")
	original := f.short(dir, "HEAD")
	f.commit(f.local, "merged-here.txt") // local main moves on: the task will be rebased
	other := f.otherClone()
	f.write(other, "shared.txt", "the other machine's\n")
	f.git(other, "add", "shared.txt")
	f.git(other, "commit", "-q", "-m", "other adds shared")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	if !strings.Contains(out, "The merge was undone; fix-login is rebased onto main at "+f.short(dir, "HEAD")+" (it was at "+original+" before carson).") {
		t.Errorf("the rebase is not said:\n%s", out)
	}
}

func TestGitGivesTheReasonNotTheURLLine(t *testing.T) {
	f := newFixture(t)
	_, err := git(f.local, "-c", `alias.reject=!printf 'To /x/github.git\n ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs\n' >&2; exit 1`, "reject")
	if err == nil || reason(err) != "! [rejected]        main -> main (fetch first)" {
		t.Errorf("reason: %q", reason(err))
	}
}

func TestLandWhosePushIsCutOffDoesNotClaimItFailed(t *testing.T) {
	f := newSerialFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	bin := filepath.Join(f.root, "bin")
	os.Mkdir(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "git-remote-silent"), []byte("#!/bin/sh\nsleep 20\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	f.git(f.local, "config", "remote.github.pushurl", "silent::nowhere")
	limit := networkLimit
	networkLimit = 2 * time.Second
	t.Cleanup(func() { networkLimit = limit })
	out, code := f.land(dir)
	expectCode(t, code, 1)
	expectLine(t, out, "Landed fix-login on local main at "+f.short(dir, "HEAD")+". Whether it reached GitHub is unknown (no answer within 2s). Run carson land fix-login again to push or confirm it.")
}

func TestLandKeepsATaskThatCarriesAJoinUnflattened(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.commit(f.local, "merged-here.txt")
	f.otherMachine()
	// A file in the main working tree stops the first landing after the task has joined GitHub's main.
	f.write(f.local, "login.rb", "someone's draft\n")
	if _, code := f.land(dir); code != 2 {
		t.Fatal("the file in the way did not stop the first landing")
	}
	if err := os.Rename(filepath.Join(f.local, "login.rb"), filepath.Join(f.root, "login.rb")); err != nil {
		t.Fatal(err)
	}
	f.commit(f.local, "merged-here-2.txt")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	if n := f.git(f.github, "log", "main", "--format=%s"); strings.Count(n, "add other-") != 1 {
		t.Errorf("GitHub's main holds the other machine's commit more than once:\n%s\n%s", n, out)
	}
}

// interruptDuring makes the repository's git hook named send carson a Ctrl-C and then hold its git step until the signal has arrived,
// so the interrupt falls during that step whatever the machine's speed.
func (f *fixture) interruptDuring(hook string) {
	f.t.Helper()
	hooks := filepath.Join(f.git(f.local, "rev-parse", "--path-format=absolute", "--git-common-dir"), "hooks")
	os.MkdirAll(hooks, 0o755)
	script := "#!/bin/sh\nkill -INT " + strconv.Itoa(os.Getpid()) + "\nsleep 1\n"
	if err := os.WriteFile(filepath.Join(hooks, hook), []byte(script), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func TestLandInterruptedWhileJoiningGitHubsMainEndsInOneLineAndGivesBackTheLock(t *testing.T) {
	f := newSerialFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.commit(f.local, "merged-here.txt") // merged here, not yet pushed
	f.otherMachine()
	main, github := f.git(f.local, "rev-parse", "main"), f.git(f.github, "rev-parse", "main")
	f.interruptDuring("pre-merge-commit")
	out, code := f.land(dir)
	expectCode(t, code, 1)
	expectLine(t, out, "Not landed: interrupted before main was fast-forwarded. fix-login still holds its 1 commit, now rebased onto main, with GitHub's main merged in")
	lock := filepath.Join(f.git(f.local, "rev-parse", "--path-format=absolute", "--git-common-dir"), landingLockFile)
	if f.exists(lock) || f.git(f.local, "rev-parse", "main") != main || f.git(f.github, "rev-parse", "main") != github {
		t.Error("the lock is still held, or main moved, here or on GitHub")
	}
}

func TestLandInterruptedWhileBringingTheTaskUpToMainEndsInOneLineAndGivesBackTheLock(t *testing.T) {
	f := newSerialFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.otherMachine()
	github := f.git(f.github, "rev-parse", "main")
	f.interruptDuring("pre-rebase")
	out, code := f.land(dir)
	expectCode(t, code, 1)
	expectLine(t, out, "Not landed: interrupted while bringing fix-login up to main.")
	lock := filepath.Join(f.git(f.local, "rev-parse", "--path-format=absolute", "--git-common-dir"), landingLockFile)
	if f.exists(lock) || f.git(f.local, "rev-parse", "main") != github || f.git(f.github, "rev-parse", "main") != github {
		t.Error("the lock is still held, or the task reached main")
	}
}

func TestLandRefusesToOverwriteAModifiedFileInTheMainTree(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.write(dir, "first.txt", "the task's\n")
	f.git(dir, "commit", "-q", "-am", "task changes first")
	f.write(f.local, "first.txt", "the master's edit\n")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fast-forwarding main would overwrite what the main working tree holds in first.txt (modified, changed ")
}

func TestLandRefusesALockWhoseHolderCannotBeChecked(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	lock := filepath.Join(f.git(f.local, "rev-parse", "--path-format=absolute", "--git-common-dir"), landingLockFile)
	writeRecordFile(lock, Record{Task: "other-task", Harness: "claude", Session: "4e7a91d2-other", PID: 5000})
	out, code := f.land(dir)
	expectCode(t, code, 1)
	expectLine(t, out, "Not landed: the landing lock is held by other-task's landing, by Claude session 4e7a91d2-other, whose state is unknown (the record has no start time for process 5000). Nothing was changed; run carson land fix-login again when that landing has finished, and if its session is gone, a person must settle it.")
}

// From the review of fdb5297: a task already on local main, and a re-run over a join already made.
func TestLandOfATaskAlreadyOnMainSaysItHoldsNothingOfItsOwn(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.git(f.local, "config", "remote.github.pushurl", filepath.Join(f.root, "no-push.git"))
	if _, code := f.land(dir); code != 1 {
		t.Fatal("the first merge's push did not fail")
	}
	f.git(f.local, "config", "--unset", "remote.github.pushurl")
	// A file in the main working tree, where the other machine's commit would put one, stops the landing after the join.
	f.write(f.local, f.otherMachine(), "someone's draft\n")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	if !strings.Contains(out, "fix-login holds nothing of its own that main lacks, with GitHub's main merged in") {
		t.Errorf("the task's state is not said truly:\n%s", out)
	}
}

func TestLandRerunOverAJoinAlreadyMadeCountsOnlyTheTasksOwnCommits(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.commit(dir, "login_test.rb")
	f.commit(f.local, "merged-here.txt")
	f.otherMachine()
	// A file in the main working tree stops the first landing after the task has joined GitHub's main.
	f.write(f.local, "login.rb", "someone's draft\n")
	if _, code := f.land(dir); code != 2 {
		t.Fatal("the file in the way did not stop the first landing")
	}
	if err := os.Rename(filepath.Join(f.local, "login.rb"), filepath.Join(f.root, "login.rb")); err != nil {
		t.Fatal(err)
	}
	out, code := f.land(dir)
	expectCode(t, code, 0)
	if strings.Contains(out, "its commits are merged into fix-login first") {
		t.Errorf("a join that changed nothing is reported as made:\n%s", out)
	}
	if !strings.Contains(out, "fix-login already carries GitHub's main.") || !strings.Contains(out, "(2 commits, ") {
		t.Errorf("not said that the task carries GitHub's main, or its own commits miscounted:\n%s", out)
	}
}

// The land checks of 5.4.0 were taken out in 5.5.0: carson land judges no commit's message. A machine's ~/.carson/config.json keeps
// its Carson 4 settings, with no land key, and the landing goes through.
func TestLandLandsACommitThatBundlesTwoChangesWithAConfigurationThatHasNoLandKey(t *testing.T) {
	f := newFixture(t)
	os.MkdirAll(filepath.Join(f.root, ".carson"), 0o755)
	f.write(f.root, ".carson/config.json", `{"govern": {"repos": ["`+f.local+`"]}, "git": {"remote": "github"}}`+"\n")
	dir := f.startTask("sign-in")
	f.write(dir, "login.rb", "signs a user in\n")
	f.write(dir, "logout.rb", "signs a user out\n")
	f.git(dir, "add", "login.rb", "logout.rb")
	f.git(dir, "commit", "-q", "-m", "Add login and logout")
	tip := f.git(dir, "rev-parse", "HEAD")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	short := f.short(dir, "HEAD")
	expectLine(t, out, "Landed sign-in on main by fast-forward at "+short+" (1 commit) and pushed; GitHub's main is "+short+". Remove it with: carson remove sign-in (from outside its worktree).")
	if f.git(f.local, "rev-parse", "main") != tip || f.git(f.github, "rev-parse", "main") != tip {
		t.Error("main, here or on GitHub, is not the task's tip")
	}
}

// landedSaying checks a landing that carried every commit of the task to main and GitHub, and said what it says.
func (f *fixture) landedSaying(dir, out string, code int, want ...string) {
	f.t.Helper()
	expectCode(f.t, code, 0)
	for _, line := range want {
		expectLine(f.t, out, line)
	}
	if tip := f.git(dir, "rev-parse", "HEAD"); f.git(f.local, "rev-parse", "main") != tip || f.git(f.github, "rev-parse", "main") != tip {
		f.t.Error("main, here or on GitHub, is not the task's tip")
	}
}

// S14: two tasks stepped the version alike; the first landed. The second's step lands too, changing nothing, with its message and
// its "Fixes", and carson says so, where git's rebase would drop it without a word.
func TestLandLandsACommitWhoseChangesMainAlreadyHoldsAndSaysSo(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.write(dir, "first.txt", "version 2\n")
	f.git(dir, "commit", "-q", "-am", "Step the version", "-m", "Fixes #193")
	other := f.otherClone()
	f.write(other, "first.txt", "version 2\n")
	f.git(other, "commit", "-q", "-am", "Step the version for #183")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	tip := f.short(dir, "HEAD")
	f.landedSaying(dir, out, code,
		"Landed fix-login on main by fast-forward at "+tip+" (2 commits, rebased onto main first) and pushed",
		`1 of fix-login's 2 commits landed changing nothing: `+tip+` "Step the version". If it was a version step, main already held that step: step the version again in a new task.`)
	if message := f.git(f.github, "log", "-1", "--format=%B", "main"); message != "Step the version\n\nFixes #193" {
		t.Errorf("the step's message did not reach GitHub's main whole: %q", message)
	}
	if f.git(f.github, "rev-parse", "main^{tree}") != f.git(f.github, "rev-parse", "main~1^{tree}") {
		t.Error("the step changed something on main")
	}
}

// S14: a landing refused after the rebase, here by a file in the main working tree, names the commit that changes nothing when it
// is run again, though the rebase is not.
func TestLandRunAgainNamesACommitTheEarlierRebaseLeftEmpty(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.write(dir, "first.txt", "version 2\n")
	f.git(dir, "commit", "-q", "-am", "Step the version")
	other := f.otherClone()
	f.write(other, "first.txt", "version 2\n")
	f.git(other, "commit", "-q", "-am", "Step the version for #183")
	f.git(other, "push", "-q", "origin", "main")
	f.write(f.local, "login.rb", "someone's draft\n")
	if _, code := f.land(dir); code != 2 {
		t.Fatal("the file in the way did not stop the first landing")
	}
	if err := os.Rename(filepath.Join(f.local, "login.rb"), filepath.Join(f.root, "login.rb")); err != nil {
		t.Fatal(err)
	}
	out, code := f.land(dir)
	f.landedSaying(dir, out, code, `1 of fix-login's 2 commits landed changing nothing: `+f.short(dir, "HEAD")+` "Step the version".`)
}

// S14: main made the task's change too, but elsewhere in the file, where the lines around it read the same, and then changed the
// task's place otherwise. The change is not main's, though its patch-id is alike: the conflict is named, and nothing is lost.
func TestLandDoesNotTakeAChangeMadeElsewhereForTheTasks(t *testing.T) {
	f := newFixture(t)
	block := "keep\nkeep\nkeep\nvalue = 1\nkeep\nkeep\nkeep\n"
	f.write(f.local, "settings.txt", "start\n"+block+"middle\n"+block+"end\n")
	f.git(f.local, "add", "settings.txt")
	f.git(f.local, "commit", "-q", "-m", "Add settings")
	f.git(f.local, "push", "-q", "github", "main")
	dir := f.startTask("fix-login")
	f.write(dir, "settings.txt", "start\n"+strings.Replace(block, "value = 1", "value = 2", 1)+"middle\n"+block+"end\n")
	f.git(dir, "commit", "-q", "-am", "Set the first value")
	before := f.git(dir, "rev-parse", "HEAD")
	other := f.otherClone()
	f.write(other, "settings.txt", "start\n"+block+"middle\n"+strings.Replace(block, "value = 1", "value = 2", 1)+"end\n")
	f.git(other, "commit", "-q", "-am", "Set the second value")
	f.write(other, "settings.txt", "start\n"+strings.Replace(block, "value = 1", "value = 3", 1)+"middle\n"+strings.Replace(block, "value = 1", "value = 2", 1)+"end\n")
	f.git(other, "commit", "-q", "-am", "Set the first value otherwise")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: rebasing onto main ("+f.short(f.local, "main")+") conflicts in settings.txt.")
	if f.git(dir, "rev-parse", "HEAD") != before {
		t.Error("the task is not as it was")
	}
}

// S14: main moved on past the step the task repeats, as when a third task stepped the version again. The step meets main's newer
// version, keeps it, and lands changing nothing; no conflict stops the landing.
func TestLandLandsACommitWhoseChangesMainHoldsAndHasMovedPast(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.write(dir, "first.txt", "version 2\n")
	f.git(dir, "commit", "-q", "-am", "Step the version, fixes #193")
	other := f.otherClone()
	for _, version := range []string{"2", "3"} {
		f.write(other, "first.txt", "version "+version+"\n")
		f.git(other, "commit", "-q", "-am", "Step the version to "+version)
	}
	f.git(other, "push", "-q", "origin", "main")
	// git's check that a plan drops no commit holds the plan that keeps main's side to account too.
	f.git(f.local, "config", "rebase.missingCommitsCheck", "error")
	out, code := f.land(dir)
	f.landedSaying(dir, out, code, `1 of fix-login's 2 commits landed changing nothing: `+f.short(dir, "HEAD")+` "Step the version, fixes #193".`)
	if version := f.git(f.local, "show", "main:first.txt"); version != "version 3" {
		t.Errorf("main's version is %q, not main's own version 3", version)
	}
}

// S14: main holds the task's change inside a larger commit of its own, so the patches differ, and only the rebase shows that the
// task's commit changes nothing now. It lands, and carson says so.
func TestLandLandsACommitTheRebaseLeavesEmptyAndSaysSo(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.write(dir, "first.txt", "version 2\n")
	f.git(dir, "commit", "-q", "-am", "Step the version")
	other := f.otherClone()
	f.write(other, "first.txt", "version 2\n")
	f.write(other, "notes.txt", "what changed\n")
	f.git(other, "add", "notes.txt")
	f.git(other, "commit", "-q", "-am", "Step the version and note it")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	f.landedSaying(dir, out, code, `fix-login's commit landed changing nothing: `+f.short(dir, "HEAD")+` "Step the version".`)
}

// S14: whether a commit still changes something is decided by replaying it on the new main, not by its likeness to a commit of
// main's. A task that steps the version, steps it back and steps it again lands at the version it meant, and only the first step,
// which main had already made, lands changing nothing.
func TestLandReplaysEveryCommitOnTheNewMain(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	for i, content := range []string{"version 2\n", "first.txt\n", "version 2\n"} {
		f.write(dir, "first.txt", content)
		f.git(dir, "commit", "-q", "-am", "Step "+strconv.Itoa(i+1))
	}
	other := f.otherClone()
	f.write(other, "first.txt", "version 2\n")
	f.git(other, "commit", "-q", "-am", "Step the version")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	f.landedSaying(dir, out, code, `1 of fix-login's 3 commits landed changing nothing: `+f.short(dir, "HEAD~2")+` "Step 1".`)
	if version := f.git(f.local, "show", "main:first.txt"); version != "version 2" {
		t.Errorf("main's version is %q, not the task's version 2", version)
	}
}

// S14: the rebase moves no branch but the task's, though git's rebase.updateRefs would move every branch pointing into it.
func TestLandMovesNoOtherBranch(t *testing.T) {
	f := newFixture(t)
	f.git(f.local, "config", "rebase.updateRefs", "true")
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.git(dir, "branch", "backup")
	backup := f.git(dir, "rev-parse", "backup")
	f.commit(dir, "logout.rb")
	f.otherMachine()
	out, code := f.land(dir)
	f.landedSaying(dir, out, code, "Landed fix-login on main by fast-forward at "+f.short(dir, "HEAD")+" (2 commits, rebased onto main first)")
	if now := f.git(dir, "rev-parse", "backup"); now != backup {
		t.Errorf("the branch backup moved from %s to %s", backup, now)
	}
}

// S14: the task's line differs from main's only by its indentation, which is other content in Python, YAML or a Makefile. git's own
// matching of commits, which ignores whitespace, would drop it as already on main; it is replayed, and its conflict named.
func TestLandDoesNotDropACommitThatDiffersFromMainsOnlyInWhitespace(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.write(dir, "first.txt", "\tversion 2\n")
	f.git(dir, "commit", "-q", "-am", "Step the version, indented")
	before := f.git(dir, "rev-parse", "HEAD")
	other := f.otherClone()
	f.write(other, "first.txt", "version 2\n")
	f.git(other, "commit", "-q", "-am", "Step the version")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: rebasing onto main ("+f.short(f.local, "main")+") conflicts in first.txt. The rebase was undone; fix-login is as it was, at "+f.short(dir, "HEAD")+". Run git rebase --reapply-cherry-picks --empty=keep main in fix-login's worktree, resolve, then run carson land fix-login again.")
	if f.git(dir, "rev-parse", "HEAD") != before || f.git(dir, "status", "--porcelain") != "" {
		t.Error("the task is not as it was")
	}
	// The rebase carson names meets the same conflict; git's plain rebase would drop the commit instead.
	rebase := exec.Command("git", "-C", dir, "rebase", "-q", "--reapply-cherry-picks", "--empty=keep", "main")
	if err := rebase.Run(); err == nil || f.git(dir, "diff", "--name-only", "--diff-filter=U") != "first.txt" {
		t.Errorf("the rebase carson names does not stop on the conflict in first.txt (%v)", err)
	}
}

// S14: the rebase's plan is named to the shell, so a folder's name with a quotation mark in it, as in Pat's projects, reaches it
// as it is.
func TestShellQuotedIsReadLiterally(t *testing.T) {
	for _, text := range []string{"/Users/pat/Pat's projects/.git/carson-rebase-plan", "it's 'quoted'", "$HOME `date`"} {
		out, err := exec.Command("sh", "-c", "printf %s "+shellQuoted(text)).Output()
		if err != nil || string(out) != text {
			t.Errorf("the shell read %q as %q (%v)", text, out, err)
		}
	}
}

// On a diverged landing, an empty commit already on GitHub's main is GitHub's, not the local task's, so it must not be reported as
// the task landing a commit that changes nothing.
func TestLandDoesNotBlameTheTaskForAnEmptyCommitOnADivergedGitHubMain(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.commit(dir, "login.rb")
	f.commit(f.local, "merged-here.txt")
	other := f.otherClone()
	f.git(other, "commit", "-q", "--allow-empty", "-m", "empty commit on GitHub")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	expectCode(t, code, 0)
	expectNoLine(t, out, "landed changing nothing")
}

// Task foo landed on local main while offline, then task bar also landed on local main, and GitHub moved on meanwhile. Retrying
// carson land foo must advance foo to main cleanly and join GitHub rather than running an empty interactive rebase plan.
func TestLandAlreadyLandedTaskBehindNewerLocalMainJoinsDivergedGitHub(t *testing.T) {
	f := newFixture(t)
	foo := f.startTask("foo")
	f.commit(foo, "foo.rb")
	f.git(f.local, "config", "remote.github.pushurl", filepath.Join(f.root, "no-push.git"))
	if _, code := f.land(foo); code != 1 {
		t.Fatal("foo's push did not fail")
	}
	f.commit(f.local, "bar.rb") // a second landing moved local main ahead of foo while still offline
	f.git(f.local, "config", "--unset", "remote.github.pushurl")
	f.otherMachine()
	out, code := f.land(foo)
	expectCode(t, code, 0)
	expectLine(t, out, "Landed foo on main by fast-forward at ")
	if f.git(f.local, "rev-parse", "main") != f.git(f.github, "rev-parse", "main") {
		t.Error("local main and GitHub's main differ after join")
	}
}

// On a diverged retry where a later local landing force-added an ignored file, advancing the older task to main must not overwrite the
// task worktree's local ignored copy.
func TestLandAlreadyLandedTaskDoesNotOverwriteIgnoredFileWhenAdvancingToMain(t *testing.T) {
	f := newFixture(t)
	f.write(f.local, ".gitignore", "local.env\n")
	f.git(f.local, "add", ".gitignore")
	f.git(f.local, "commit", "-q", "-m", "ignore local.env")
	f.git(f.local, "push", "-q", "github", "main")
	foo := f.startTask("foo")
	f.commit(foo, "foo.rb")
	f.git(f.local, "config", "remote.github.pushurl", filepath.Join(f.root, "no-push.git"))
	if _, code := f.land(foo); code != 1 {
		t.Fatal("foo's push did not fail")
	}
	f.write(foo, "local.env", "MY_LOCAL_SECRET=1\n")
	f.write(f.local, "local.env", "TRACKED=1\n")
	f.git(f.local, "add", "-f", "local.env")
	f.git(f.local, "commit", "-q", "-m", "force-add local.env on main")
	f.git(f.local, "config", "--unset", "remote.github.pushurl")
	f.otherMachine()
	out, code := f.land(foo)
	expectCode(t, code, 1)
	if !strings.Contains(out, "bringing foo up to main failed") {
		t.Errorf("wanted refusal protecting ignored file:\n%s", out)
	}
	if got, err := os.ReadFile(filepath.Join(foo, "local.env")); err != nil || string(got) != "MY_LOCAL_SECRET=1\n" {
		t.Errorf("the ignored file in foo's worktree was overwritten: %q (%v)", got, err)
	}
}

// When a commit alike to one on main hits a modify/delete conflict during exec git cherry-pick -X ours, aborting the rebase must not
// leave CHERRY_PICK_HEAD behind in the worktree.
func TestLandAbortsNestedCherryPickConflictCleanly(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("fix-login")
	f.write(dir, "first.txt", "version 2\n")
	f.git(dir, "commit", "-q", "-am", "edit first")
	before := f.git(dir, "rev-parse", "HEAD")
	other := f.otherClone()
	f.write(other, "first.txt", "version 2\n")
	f.git(other, "commit", "-q", "-am", "same edit on main")
	f.git(other, "rm", "-q", "first.txt")
	f.git(other, "commit", "-q", "-m", "delete first on main")
	f.git(other, "push", "-q", "origin", "main")
	out, code := f.land(dir)
	expectCode(t, code, 2)
	gitdir := f.git(dir, "rev-parse", "--absolute-git-dir")
	if f.exists(filepath.Join(gitdir, "CHERRY_PICK_HEAD")) {
		t.Errorf("CHERRY_PICK_HEAD was left behind after aborting:\n%s", out)
	}
	if f.git(dir, "rev-parse", "HEAD") != before || f.git(dir, "status", "--porcelain") != "" {
		t.Errorf("the worktree was not restored cleanly:\n%s", out)
	}
}

// Two unobserved terminal records (PID 0, empty start time) must never match as the same owner.
func TestSameOwnerRefusesTwoUnobservedTerminalRecords(t *testing.T) {
	a := Record{Task: "fix-login", Harness: "terminal"}
	b := Record{Task: "fix-login", Harness: "terminal"}
	if sameOwner(a, b) {
		t.Error("two unobserved terminal records matched as the same owner")
	}
}

// The Claude app makes a task's worktree before the conversation's own session exists: its WorktreeCreate hook runs carson start under
// the app's id for the conversation, with no process, and the conversation then runs under an id of its own, naming the app's id in
// CLAUDE_CODE_HOST_SESSION_ID as local_<id>. The conversation owns the task (found 2026-12-06: every such task refused its own thread's
// landing and adoption, as belonging to a session whose state is unknown).
func TestLandAConversationsTaskMadeByTheClaudeApp(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "154d2d93-app"}, f.local, stranger{}, "start", "fix-login")
	dir := f.taskFolder("fix-login")
	f.commit(dir, "login.rb")
	out, code := f.runIn(conversation, dir, inConversation, "land", "fix-login")
	f.landedSaying(dir, out, code, "Landed fix-login on main")
}

// Another conversation of the app's names another id, and is not the owner.
func TestLandRefusesAnotherConversationsTaskMadeByTheClaudeApp(t *testing.T) {
	f := newFixture(t)
	f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "154d2d93-app"}, f.local, stranger{}, "start", "fix-login")
	dir := f.taskFolder("fix-login")
	f.commit(dir, "login.rb")
	other := environment{"CLAUDE_CODE_SESSION_ID": "c0ffee00-thread", "CLAUDE_PID": "4121", "CLAUDE_CODE_HOST_SESSION_ID": "local_77aa0000-app"}
	out, code := f.runIn(other, dir, claudeRunning, "land", "fix-login")
	expectCode(t, code, 2)
	expectLine(t, out, "Not landed: fix-login belongs to Claude session 154d2d93-app, whose state is unknown (the record names no process). Only its owner lands it; leave it to that session, and if it is gone, a person settles it by running carson adopt fix-login in a terminal.")
}

// From the audit of the fix for app-made tasks: two conversations that both name one host are not one owner. A claude run from inside a
// conversation inherits its CLAUDE_CODE_HOST_SESSION_ID, and is a session of its own; only the record the app made under the host's id
// itself belongs to the conversation.
func TestSameOwnerKeepsApartTwoSessionsThatNameOneHost(t *testing.T) {
	conversation := Record{Task: "fix-login", Harness: "claude", Session: "ba3da88f-thread", Host: "154d2d93-app"}
	nested := Record{Task: "fix-login", Harness: "claude", Session: "c0ffee00-nested", Host: "154d2d93-app"}
	if sameOwner(conversation, nested) || sameOwner(nested, conversation) {
		t.Error("two sessions that name one host matched as the same owner")
	}
	app := Record{Task: "fix-login", Harness: "claude", Session: "154d2d93-app"}
	if !sameOwner(app, conversation) || !sameOwner(conversation, app) {
		t.Error("the app's record and its conversation did not match as the same owner")
	}
	if sameOwner(Record{Harness: "claude", Session: "aa00", Host: ""}, Record{Harness: "claude", Session: "bb00", Host: ""}) {
		t.Error("two sessions without a host matched as the same owner")
	}
}

// processTree is a machine whose process tree the test describes, each process with its parent and its command name; started times
// are the stranger's. A process not in the tree cannot be observed.
type processTree struct {
	stranger
	parents map[int]process
}

type process struct {
	ppid    int
	command string
}

func (p processTree) Process(pid int) (int, string, error) {
	if found, ok := p.parents[pid]; ok {
		return found.ppid, found.command, nil
	}
	return 0, "", errNotRunning
}

var claudesStarted = stranger{750: "Wed Sep 30 09:30:00 2026", 730: "Wed Sep 30 09:00:00 2026"}

// inConversation is carson run from a conversation's own claude, 730, which the Claude app, 500, started under its helper, 600: the app is
// named Claude, and is not counted as a claude.
var inConversation = processTree{claudesStarted, map[int]process{900: {800, "carson"}, 800: {730, "bash"}, 730: {600, "claude"}, 600: {500, "disclaimer"}, 500: {1, "Claude"}}}

// inNestedClaude is carson run from a claude, 750, started inside the conversation's own claude, 730.
var inNestedClaude = processTree{claudesStarted, map[int]process{900: {800, "carson"}, 800: {750, "bash"}, 750: {740, "claude"}, 740: {730, "bash"}, 730: {600, "claude"}, 600: {500, "disclaimer"}, 500: {1, "Claude"}}}

// unobservedAbove is carson run from a claude, 750, whose parent cannot be observed: whether a claude is above it cannot be told.
var unobservedAbove = processTree{claudesStarted, map[int]process{900: {800, "carson"}, 800: {750, "bash"}, 750: {740, "claude"}}}

var conversation = environment{"CLAUDE_CODE_SESSION_ID": "ba3da88f-thread", "CLAUDE_CODE_HOST_SESSION_ID": "local_154d2d93-app"}

// A claude started inside a conversation inherits the conversation's variables, and is a session of its own: it does not own the task
// the app made for the conversation, whatever CLAUDE_PID it inherited (found 2026-12-06 in the release check of 5.12.0: such a session
// abandoned it; and by the audit of its fix: an inherited CLAUDE_PID naming the conversation's claude passed).
func TestLandRefusesANestedSessionTheTaskTheAppMadeForItsConversation(t *testing.T) {
	for _, c := range []struct {
		name      string
		claudePID string
		processes Processes
	}{
		{"no CLAUDE_PID", "", inNestedClaude},
		{"its own CLAUDE_PID", "750", inNestedClaude},
		{"the conversation's CLAUDE_PID", "730", inNestedClaude},
		{"a CLAUDE_PID no longer running", "4999", inNestedClaude},
		{"a process above it that cannot be observed", "750", unobservedAbove},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "154d2d93-app"}, f.local, stranger{}, "start", "fix-login")
			dir := f.taskFolder("fix-login")
			f.commit(dir, "login.rb")
			nested := environment{"CLAUDE_CODE_SESSION_ID": "deadbeef-nested", "CLAUDE_CODE_HOST_SESSION_ID": "local_154d2d93-app", "CLAUDE_PID": c.claudePID}
			out, code := f.runIn(nested, dir, c.processes, "land", "fix-login")
			expectCode(t, code, 2)
			expectLine(t, out, "Not landed: fix-login belongs to Claude session 154d2d93-app, whose state is unknown (the record names no process). Only its owner lands it; leave it to that session, and if it is gone, a person settles it by running carson adopt fix-login in a terminal.")
		})
	}
}

// The conversation's own claude, which the app started, has no claude above it, and keeps its host, with or without CLAUDE_PID.
func TestLandAConversationsTaskMadeByTheClaudeAppFromItsOwnProcess(t *testing.T) {
	for _, claudePID := range []string{"", "730"} {
		t.Run("CLAUDE_PID "+claudePID, func(t *testing.T) {
			f := newFixture(t)
			f.runIn(environment{"CLAUDE_CODE_SESSION_ID": "154d2d93-app"}, f.local, stranger{}, "start", "fix-login")
			dir := f.taskFolder("fix-login")
			f.commit(dir, "login.rb")
			env := environment{"CLAUDE_PID": claudePID}
			for name, value := range conversation {
				env[name] = value
			}
			out, code := f.runIn(env, dir, inConversation, "land", "fix-login")
			f.landedSaying(dir, out, code, "Landed fix-login on main")
		})
	}
}

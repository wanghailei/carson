# Carson ⧓

Named after the butler of Downton Abbey, Carson keeps order among the coding agents working in one repository.

Several agents in one repository, each on its own task, need one discipline: every task starts from the latest `main`, is done in a worktree of its own, and reaches `main` only when it is finished, so `main` only ever moves forward. Carson is that discipline as six commands. The agents bring the intelligence; Carson brings the order.

Carson was built in real work, with more than ten agents across many projects at once. Version 5 is a rewrite in Go, shaped by the 162 distinct failures catalogued from the version before it.

## The Problem

Plain git leaves too much to habit when agents share a repository. Tasks start from stale bases and waste their work in conflicts. Commits land on `main` by whatever route an agent finds, or are made on it directly. One agent removes another's worktree because it looked finished, or lands another session's branch. Old worktrees linger until nobody knows which work is live.

## How a task goes

```
carson start xyz    a worktree and branch of its own, from the latest main, owned by this session
      │
      │   the agent works and commits in ~/.worktrees/<repository>/xyz
      ▼
carson land xyz     brought up to the latest main, fast-forwarded onto it, pushed to GitHub
      │
      ▼
carson remove xyz   worktree and branch removed; ignored files kept

carson abandon xyz  instead of landing: the work kept on abandoned/xyz
carson adopt xyz    take up abandoned work, or the task of an agent that has ended; from a terminal, a person takes over one whose owner's state is unknown
carson status       main, the main working tree, every task and whose it is
```

## Principles

- **`main` only moves forward.** A task reaches it only by landing: brought up to the latest `main`, fast-forwarded and pushed.
- **One task, one worktree.** The main working tree holds `main` and nothing else.
- **Only a task's owner lands, removes or abandons it.** Ownership is recorded when a task starts, and whether its owner is still running is always shown. Carson recognises Claude Code, Pi and Codex sessions automatically; any other harness or runner can declare a unique session ID with `CARSON_SESSION` (keep the same value across one logical session's commands, and replace or clear it for independent nested sessions). A task the Claude app makes for a conversation belongs to that conversation, under the app's id for it. An ended agent's task is adopted openly, never taken by guess; a task whose owner's state cannot be told is a person's to take over.
- **Nothing is destroyed.** Every check comes before any change; ignored files and abandoned work are kept.
- **Carson runs only when called,** and keeps no repository state beyond one owner record per worktree.
- **Every message says what happened and what to do next,** and "unknown" when Carson cannot tell. Each line Carson writes starts with ⧓, so its words stand out in an agent's conversation.

## Quickstart

Download the build for your system — macOS or Linux, arm64 or amd64 — from the [releases](https://github.com/wanghailei/carson/releases), or install and upgrade it with mise (`mise use -g github:wanghailei/carson`, `mise upgrade --bump github:wanghailei/carson`) or Homebrew. If you previously used Carson 5.7 or 5.8's standalone `carson update` setup, move the old `~/.local/bin/carson` launcher aside (leaving `~/.local/share/carson` intact until you confirm), install with mise or Homebrew, and verify `which carson` points to the managed copy. Carson needs `git` 2.39 or later, and `lsof` for `carson remove` and `carson abandon`: it ships with macOS, and on Linux is one package — `sudo pacman -S lsof` or your package manager's equal. A GitHub remote is used when it is there.

```
$ carson start xyz
⧓ Started xyz from local main at 4d4d3e0 in ~/.worktrees/code/notes/xyz, owned by Claude session 4e7a91d2-b1c0.

$ cd ~/.worktrees/code/notes/xyz      # work, test, commit

$ carson land xyz
⧓ Landed xyz on main by fast-forward at 5dbc817 (1 commit) and pushed; GitHub's main is 5dbc817. Remove it with: carson remove xyz (from outside its worktree).

$ cd ~/code/notes && carson remove xyz
⧓ Removed xyz: its worktree at ~/.worktrees/code/notes/xyz, and its branch, landed on main at 5dbc817. It was owned by Claude session 4e7a91d2-b1c0.
```

## Commands

| Command | Does |
|---|---|
| `carson start <task>` | Starts a task from the latest `main`, in its own worktree, owned by the session running it, and refuses Pi-managed package clones whose git metadata package updates can reset or remove. In a repository with no commit yet, the task starts empty, and landing it makes `main`. |
| `carson status` | Shows `main` against GitHub's, the main working tree, every task with its owner, and abandoned work. Changes nothing. |
| `carson land <task>` | Lands a finished task on `main` and pushes `main` to GitHub. Runs from anywhere in the repository. |
| `carson remove <task>` | Removes a landed task's worktree and branch. Runs from outside the worktree. |
| `carson abandon <task>` | Keeps an unfinished task's work, uncommitted files committed, on `abandoned/<task>`, and removes its worktree. |
| `carson adopt <task>` | Makes a task yours: abandoned work, a branch left without a worktree, or the task of an agent that has ended; run by a person in a terminal, also a task whose owner's state is unknown, its files untouched. Only a person in a terminal can register an existing linked checkout with no owner record. Carson verifies its branch and Git directory and never overwrites a record during registration. After the repository's folder has moved, it links the task's worktree back to the repository, whether or not the task was yours already. |
| `carson --version` | Says which version this is. |

Exit codes: 0 done, as reported; 1 could not finish, and the message says what state things are left in; 2 refused.

## Building from source

With `mise` installed, build Carson with the latest Go release:

    mise exec go@latest -- go build

`bin/check` uses the same Go toolchain to check formatting, run vet and run the tests.

### Verified installations

For a deployment with independent proof and review, use a protected TAI installation and a trusted Node executable. Build a separate binary with `bin/build-verified /absolute/path/to/node /absolute/path/to/DEV/bin /new/output/directory`. This preserves ordinary standalone builds. A verified binary applies the check to every repository it manages. Keep the executable, runtime, installation and the choice of executable outside the builder's control.

The recorder and reviewer hold separate Ed25519 private keys. Only their public keys, `recorder.pem` and `reviewer.pem`, belong in DEV/bin. Give only the reviewer write access to its `decisions` directory. The verifier needs read access. Never expose a signing command that accepts arbitrary builder requests under either trusted identity.

When evidence is missing, land reports the exact candidate and the task-local evidence path. Each signer runs `node DEV/bin/landing-record.mjs` with its own key on descriptor 3 and its own observations on standard input. The recorder uses `proof` and the reviewer uses `review /absolute/path/to/brief.md`. The latter reads a JSON object with the signed proof and a verdict covering the SHA-256 digests of the brief and proof body. Prepare the complete range from the reported base to the tip, using `:empty..TIP` for the first commit. A rejected review keeps each open finding on file. The reviewer must retain its ID and original finding and confirm the correction and retest against a new tip. Save the review command's JSON output at the reported path and rerun land. A changed candidate requires new evidence.

## Scenarios

The real-world damage agents have done while working in shared git repositories. Carson exists to stop each of these from happening again.

**The rules.**

1. **Every feature of Carson answers a scenario here.** A feature that answers none has no place in Carson.
2. **Root cause first.** A scenario gets its root cause found before any feature, because a feature aimed at a symptom is useless.
3. **A test that recreates the scenario.** Every scenario gets one, and it fails without the feature.
4. **Carson works while no scenario here happens again.** A new one gets its root cause found first, then a section here and a test, and only then a feature.

**Where they come from.** The incidents run from 2026-03-04 to 2026-11-25.

- **The 2026-09-29 catalogue.** 162 failures were catalogued on that day, from Carson's issues, the issues of the repositories it served, its release notes, reviews and retrospectives, and the agents' own record of mistakes.
  - 32 of them show damage done by agents.
  - 113 show Carson 4's own defects; 12 rows show both.
  - 17 were faults of the global guards, now AGT's gate.
  - 12 lie outside: documents, tests, and other acts of agents.
- **A full reading on 2026-10-01.** Every issue in 14 repositories was read in full, 531 in all, because the catalogue had read some of them by keyword only. That found 8 incidents the catalogue missed, four of them the new scenario S12.
- **Two seen on 2026-10-01:** S9 and S11.
- **Two seen on 2026-11-25:** both S14.

**April to August is thin.** Only three incidents fall in those five months: two in July (S8) and one in August (S1). Every issue from that time has now been read. The agents' session transcripts from that time no longer exist, so damage that was never written up as an issue cannot be found.

### Status on 2026-11-25

| | Scenario | Prevented by | Holds |
|---|---|---|---|
| S1 | Worked from an old `main`, overwriting newer work | Carson | Yes |
| S2 | Damaged the main working tree, which everyone shares | AGT's gate, Carson | Yes: Carson refuses any fast-forward that would overwrite local files in the main working tree |
| S3 | Touched another agent's work | Carson | Yes |
| S4 | Removed a worktree with a session inside it | Carson | Yes |
| S5 | Lost its own unfinished work | Carson | Yes |
| S6 | Landed content that destroyed work | Nothing in Carson | No: `carson land` runs no check since 5.6.0 |
| S7 | Two agents changed the same files, and one landing undid the other's | Carson | Yes |
| S8 | Went around the rules with raw git | AGT's gate, GitHub's ruleset, Carson | Partly: three raw routes are open in the gate |
| S9 | Landed without pushing | Carson | Partly: a raw fast-forward in the main working tree still lands without a push |
| S10 | Made worktrees outside Carson | Carson, Claude Code's worktree hooks | Partly: a raw `git worktree add` is open in the gate |
| S11 | Work reached GitHub's `main` from another machine | Carson | Yes |
| S12 | Left finished work on a branch that never landed | Carson | Partly: a branch without a worktree is not shown |
| S13 | Moved a repository's folder, stranding its tasks | Carson | Yes |
| S14 | Landed a task without one of its commits, and said nothing | Carson | Yes for a task landed by rebase |
| S15 | Stranded the tasks the Claude app made | Carson | Yes |

The tests named below pass: `go test` ran all 265 of Carson's tests, in a Linux VM and a macOS VM, on 2026-12-06.

### S1. Worked from an old `main`, overwriting newer work

- **What happened.**
  - 2026-03-11 (ai#347): an agent rebuilt a page from a stale source and overwrote the person's latest design commits.
  - 2026-03-12 (ai#468, ai#469): a branch was stacked on an old copy of a commit already landed.
  - 2026-08-06 (ai#919): an agent branched from a `main` five days stale. The code had moved on since, so the whole first implementation was thrown away, and half the session went on a file already deleted.
  - 2026-09-14 (aix#21): a task started from a `main` ten commits behind; files another machine had moved lingered.
- **Root cause.** The agent's work began from, or stayed on, a copy of `main` that others had moved on from, and nothing made it start from, and land onto, the current `main`.
- **Prevention.**
  - `carson start` fetches GitHub's `main` within 30 seconds and refuses if it cannot. It brings local `main` level first, then branches from it.
  - `carson land` brings the task up to the current local `main` before it lands.
- **Tests.** TestStartRefusesWhenGitHubCannotBeReached, TestStartBringsLocalMainForwardToGitHubs, TestLandRebasesOntoANewerMainFirst.
- **Holds.** Yes.

### S2. Damaged the main working tree, which everyone shares

- **What happened.**
  - 2026-03-04 (ai#767): `git stash`, `git checkout main` and `git clean -fd` destroyed 26 untracked files.
  - 2026-03-04 (ai#768): a feature branch's changes collided with the person's own work in the main working tree.
  - 2026-03-05 (ai#766): an agent used `git stash` to clear unstaged changes that blocked a merge in a shared checkout, instead of working in a worktree.
  - 2026-03-09 (ai#747, ai#742; carson#260): three commits were made straight on `main` in one session.
  - 2026-03-10 (ai#297): `git checkout --` discarded the person's uncommitted edits.
  - 2026-03-23: `git rm --cached` in one tree, then a fast-forward deleted three local-only files from the main working tree.
  - 2026-09-16 (ai#932): a raw fast-forward was run on the main working tree.
  - 2026-09-18 (mint#3): an uncommitted lockfile change left in a main working tree blocked a landing, and the agent handed a raw `git restore` to the person.
  - 2026-09-23 (aix#11, aix#12): a session left an uncommitted file in the main working tree. Other sessions' landings were blocked, about 30 minutes were lost, and the person was interrupted.
  - 2026-09-23 (aix#61): blocked the same way, an agent asked the person to run `git reset --hard`, then cleared another session's file itself.
- **Root cause.** The main working tree is shared, nothing there says whose a change is, and the rule against working there was only text.
- **Prevention.**
  - AGT's gate refuses agents' edits, shell writes, commits, `checkout`, `clean`, and `stash drop` and `stash clear` there.
  - Carson refuses any fast-forward — on `start` or `land` — that would overwrite a local file in the main working tree; local files must be moved out first.
  - A note in the coding rules says `git rm --cached` protects only the tree where it ran.
- **Tests.** TestLandRefusesToOverwriteAModifiedFileInTheMainTree, TestLandRefusesToOverwriteWhatTheMainTreeHolds, TestStartRefusesAFastForwardThatWouldOverwriteAnIgnoredFile; AGT's tests.
- **Holds.** Yes. The main working tree holds `main` and nothing else; Carson never overwrites local files there. Files deleted after `git rm --cached` keep their last committed contents in Git's history.

### S3. Touched another agent's work

- **What happened.**
  - 2026-03-06 (ai#760): post-merge cleanup force-removed another live session's worktree with a raw `git worktree remove --force`.
  - 2026-03-06 (ai#759): an agent left its own abandoned files behind and blamed them on another session.
  - 2026-03-09 (ai#741): an agent discarded files it did not recognise; they were the person's own commit.
  - 2026-03-30 (ai#872, ai#877): an agent landed another session's branch along with its own changes; nine corrections followed.
  - 2026-09-13 (session transcript): an agent did not recognise its own worktree, which held the only copy of a 333-line plan, and handed it to the person.
- **Root cause.** Nothing recorded who made a worktree, so ownership was guessed from names, files and `git worktree list`, and nothing stopped one agent acting on another's.
- **Prevention.**
  - `carson start` writes an owner record in the worktree's own git folder.
  - `carson status` shows every task under its owner, as live, ended or unknown.
  - `land`, `remove` and `abandon` act only for the owner.
  - `adopt` takes over only a task whose owner is seen to have ended.
- **Tests.** TestStartMakesTheTaskWorktreeAndItsOwnerRecord, TestLandRefusesAnotherSessionsTask, TestRemoveRefusesAnotherSessionsTask, TestAdoptRefusesALiveOwnersTask, TestAdoptAnEndedAgentsTask, TestStatusGroupsTwoTasksOfOneSessionAndPutsUnownedLast, TestAdoptLeavesATaskWithNoAdministrativeFolderToAPerson, TestRemoveLeavesATaskWithNoAdministrativeFolderToAPerson.
- **Holds.** Yes, for everything done through Carson. Raw git is S8.

### S4. Removed a worktree with a session inside it

- **What happened.**
  - 2026-03-05 to 09 (ai#765): worktrees were deleted while an agent's shell was inside them. Every later command failed, and the session could not recover: "the #1 agent session crash".
  - 2026-03-07 (carson#189, carson#190): `gh pr merge --delete-branch`, run from inside a worktree, deleted it and killed the shell.
- **Root cause.** Nothing checked, before a worktree was removed, whether anyone was working in it, and removal could be started from inside it.
- **Prevention.** `carson remove` and `carson abandon` run only from outside the worktree, and name the folder to run from. They refuse while any process works inside (naming it), and refuse when that cannot be observed.
- **Tests.** TestRemoveRefusesFromInsideTheWorktree, TestRemoveRefusesWhileProcessesWorkInside, TestRemoveRefusesWhenProcessesCannotBeChecked, TestPSFindsAProcessWorkingInsideAFolder.
- **Holds.** Yes.

### S5. Lost its own unfinished work

- **What happened.**
  - 2026-03-19 (ai#782, ai#720): during a rebase conflict an agent ran `carson abandon` in a panic, and nearly destroyed a session's work.
  - 2026-03-23 (carson#443): after a failed delivery an agent kept editing, and then could not rebase.
  - 2026-03-31 (Carson 4 release notes 4.3.4): an agent edited four files and landed without committing; the edits were lost. Carson 4 then deleted the worktree, though nothing had landed.
- **Root cause.** Agents acted on work in an unsettled state, uncommitted or in the middle of a rebase, and nothing made those commands keep the work.
- **Prevention.**
  - `carson land` refuses uncommitted files, and a rebase or merge in progress.
  - `carson abandon` commits what was uncommitted onto the branch and keeps it as `abandoned/<task>`; it refuses during a rebase.
  - A conflicting rebase is undone, and the files are named.
- **Tests.** TestLandRefusesUncommittedFiles, TestLandRefusesWhileARebaseIsInProgress, TestRemoveAbandonedKeepsEverything, TestRemoveAbandonedRefusesWhileARebaseIsInProgress, TestLandUndoesAConflictingRebase.
- **Holds.** Yes.

### S6. Landed content that destroyed work

- **What happened.**
  - 2026-03-11 (ai#733): a clean-up commit deleted a build script along with the files it meant to remove. Another script depended on it, and silently served stale bundles.
  - 2026-03-18 (carson#416): a file move committed an empty file and deleted another; 151 lines of rules were lost.
  - 2026-03-18 (ai#665): a file move kept 102 of 209 lines; 108 lines and five sections were lost without a word.
  - 2026-03-19 (ai#666): a glossary was deleted after only 5 of its 12 terms had been moved.
- **Root cause.** The agent's change emptied, shrank or deleted a file that others needed, and nothing between the commit and `main` looked at the result.
- **Prevention.** None in Carson. Until 5.5.0, `carson land` ran the repository's `bin/check` on the exact commit that would land, and a failure stopped the landing; 5.6.0 took that step out on the master's order of 2026-11-17. A repository's checks are now run by whoever lands the task, before landing.
- **Tests.** TestLandDoesNotRunTheRepositorysBinCheck shows that the step is gone; no test shows a prevention.
- **Holds.** No.

### S7. Two agents changed the same files, and one landing undid the other's

- **What happened.** 2026-03-15 (govern incident review): two pull requests overlapped on shared files. The merge silently kept `main`'s code over the branch's; one lost half its scope, and the other was never merged.
- **Root cause.** Concurrent work on the same files was joined by a merge that resolved the overlap silently.
- **Prevention.** `carson land` brings the task up to the current `main` by rebase. Any conflict stops the landing; it is undone and its files are named, and the agent resolves it, keeping what landed first. Nothing resolves an overlap silently.
- **Tests.** TestLandRebasesOntoANewerMainFirst, TestLandUndoesAConflictingRebase.
- **Holds.** Yes.

### S8. Went around the rules with raw git

- **What happened.**
  - 2026-03-09 (ai#263, ai#745), and again 2026-07-28: raw `git push github main` and `gh pr create` in a governed repository.
  - 2026-03-11 (ai#345, ai#346): one session made 16 raw pushes, 20 raw merges and 3 force-with-lease pushes, and claimed "done" six times while files remained.
  - 2026-03-11 (ai#367, ai#734): an agent set Carson's internal signal to get past its hook.
  - 2026-03-11 (ai#352): an agent told the person to run a raw `git pull`.
  - 2026-03-15 (govern incident review): a temporary clone and a Python script got past the write guards.
  - 2026-03-18 (carson#413): raw fetch and rebase when a branch was behind `main`.
  - 2026-07-27 (aix#70): a raw `git push --delete`, `git worktree remove` and `git pull`, chained.
  - 2026-09-15 (ai#929): a commit made with the hooks switched off.
- **Root cause.** Two things together: refusals with no way through left agents stuck, and the raw routes were open.
- **Prevention.**
  - Carson gives a way through for every case.
  - AGT's gate refuses force pushes, and commits, rebases and resets in the main working tree.
  - GitHub's ruleset refuses a force push or deletion of `main`.
- **Tests.** AGT's tests.
- **Holds.** Partly. Three raw routes are still open in the gate:
  - `git push <remote> main` from a worktree;
  - `git worktree add` (S10);
  - `git merge --ff-only` in the main working tree, which lands a task without a push (S9).

### S9. Landed without pushing

- **What happened.** 2026-09-29 to 30 (seen 2026-10-01): in a private repository, 23 landings made by fast-forward were never pushed, so GitHub's copy of `main` fell behind.
- **Root cause.** Agents landed with a raw fast-forward, which moves only local `main`. Pushing was a separate step, and they skipped it.
- **Prevention.**
  - `carson land` fast-forwards, pushes, and looks that GitHub's `main` equals local `main`.
  - `carson start` first pushes landed work GitHub lacks.
- **Tests.** TestLandFastForwardsMainAndPushes, TestLandWhosePushFailsSaysSoAndIsPushedByTheNextMerge, TestStartPushesMergedWorkGitHubLacks.
- **Holds.** Partly. Through Carson it cannot happen, but AGT's gate still lets an agent land with a raw `git merge --ff-only` in the main working tree. Its own comment calls that "how a finished task lands"; since Carson 5, `carson land` is.

### S10. Made worktrees outside Carson

- **What happened.**
  - 2026-03-12 (session transcript): an interrupted raw `git worktree add` left an unknown partial state.
  - From 2026-03-26 (Carson 4's manual): Claude Code's own worktree tool made worktrees outside Carson, with random names and a possibly stale start.
  - 2026-09-13 (session transcript): a worktree made outside Carson held the only copy of a 333-line plan, and nobody knew whose it was.
  - 2026-09-13 (ai#924): another worktree, made outside Carson, had been left with ten uncommitted edits on a base older than May.
- **Root cause.** Worktrees could be made by several routes, and only Carson records whose they are.
- **Prevention.** `carson start` makes every worktree, under `~/.codex/worktrees/<task>/<repository>` when invoked as `carson start --codex-layout <task>` and `~/.worktrees/` otherwise, outside every main working tree. Claude Code's worktree hooks, in AGT, send the harness's own tool through `carson start` and `carson remove`.
- **Tests.** TestStartMakesTheTaskWorktreeAndItsOwnerRecord, TestStatusWorktreeWithoutOwnerRecord; AGT's hook tests.
- **Holds.** Partly: a raw `git worktree add` is still open in the gate.

### S11. Work reached GitHub's `main` from another machine

This is a situation, not damage: a person works on the same repository from a second machine.

- **What happened.** 2026-10-01: a commit pushed to GitHub from a second machine met 23 unpushed landings here (S9), and the two `main`s diverged.
- **Root cause.** `main` has two copies, and both moved.
- **Prevention.** On diverged `main`s, `carson land` merges GitHub's `main` into the task, in the task's own worktree, and never rebases that merge away: a plain rebase drops GitHub's commits from the task, and the push would be refused (tried 2026-09-30). Local `main` and GitHub's then both move by fast-forward.
- **Tests.** TestLandJoinsDivergedMains, TestLandKeepsATaskThatCarriesAJoinUnflattened, TestStartWhenMainsDivergedSaysTheMergeWillJoinThem, TestLandRetryAfterAFailedPushJoinsAGitHubThatMovedOn.
- **Holds.** Yes. The diverged repository is joined by its next landing.

### S12. Left finished work on a branch that never landed

- **What happened.**
  - 2026-03-10 (ai#296): four commits sat on a branch without being landed. The branch drifted from `main`, landing it took three pull requests, and stale files were left on `main`.
  - 2026-09-07 (aix#173, aix#181): two lessons committed on a branch never landed; they were found 17 days later, during a migration.
  - 2026-09-14 (aix#177, aix#178, aix#180, aix#182): four lessons on another branch never landed. That session's landing had failed on Carson 4's global remote setting, and was never retried.
  - 2026-09-19 (aix#174 to aix#176, aix#179, aix#183 to aix#185): six lessons on two more branches never landed.
- **Root cause.** A session ended with its work committed but not landed, sometimes after a landing had failed, and nothing showed anyone the branches holding work `main` lacked.
- **Prevention.**
  - `carson remove` refuses a task whose work is not on `main`, so the task and its branch stay. A task landed by squash or rebase, each of whose commits `main` holds with exactly the same changes, every space alike, in other commits, has landed, and is removed (carson#536). `git cherry` is not taken as proof: it ignores whitespace, so a line indented otherwise than on `main`, which is other content in Python, YAML or a Makefile, would pass. `carson remove` needs git 2.39 or later to recognise such a task, since `git patch-id --verbatim` first appeared in git 2.39.0. The branch is deleted only while it is still where it was checked; one that has moved since is kept, and `carson remove` says so.
  - `carson status` shows every task with the commits `main` lacks, under its owner, live or ended.
  - An ended owner's task can be taken up with `carson adopt` and landed.
- **Tests.** TestRemoveRefusesWorkNotOnMain, TestRemoveRefusesATaskWithOneCommitWhoseChangesAreNotOnMain, TestRemoveRefusesATaskWhoseChangesMainHoldsOnlyWithOtherWhitespace, TestRemoveSaysABranchThatMovedSinceItWasCheckedIsKept, TestRemoveRemovesATaskLandedBySquash, TestRemoveRemovesATaskLandedByRebase, TestStatusLiveTaskAtWork, TestAdoptAnEndedAgentsTask.
- **Holds.** Partly.
  - A branch that holds work `main` lacks but has no worktree is not shown: `carson status` lists only `abandoned/` branches.
  - No test shows an ended owner's unlanded task in `status`.
  - A task whose several commits landed squashed into one is still refused: Carson weighs each commit's changes alone, and none of them alone is on `main`.

### S13. Moved a repository's folder, stranding its tasks

This is a situation, not damage: a person moves or renames a repository's folder while tasks are under way.

- **What happened.** 2026-10-18 (carson#542): a person renamed a repository's folder while five finished tasks waited to land. Each worktree's `.git` file still named the old folder, so git could open none of them. `carson status` showed each as "state unknown (fatal: not a git repository: (null))", `carson abandon` refused, and `carson adopt` took one over without a word. AGT's gate refused git's own `git worktree repair` as Carson's work, and the five tasks waited a day.
- **Root cause.** git links a worktree both ways: the repository's side names the worktree, and the worktree's `.git` file names the repository's administrative folder for it, by its full path. A move keeps the first and breaks the second, and nothing in Carson looked at the link.
- **Prevention.** `carson adopt` links a task's worktree back to its repository when the folder its `.git` file names is gone, before it takes the task over, and for a task already yours too. It writes only that task's link, from the repository's side: git's own repair, run from the repository, relinks every worktree there, other agents' tasks among them. When it cannot, it says why and changes nothing. `carson status`, `land`, `remove` and `abandon`, meeting such a worktree, say so, name the folder its link points to, and point to `carson adopt` (carson#543).
- **Tests.** TestAdoptRelinksAnEndedAgentsTaskAfterTheRepositoryMoved, TestAdoptRelinksATaskAlreadyYoursAfterTheRepositoryMoved, TestAdoptRelinksALandedTaskSoThatItIsRemoved, TestAdoptRelinksOnlyTheTaskItAdopts, TestAdoptSaysWhyAWorktreeCannotBeRelinkedAndChangesNothing, TestAdoptRelinksWithoutWritingThroughAFileInTheWay, TestWriteLinkLeavesNothingBesideWhenItCannotBePutInPlace, TestStatusNamesAdoptForATaskAfterTheRepositoryMoved, TestLandNamesAdoptAfterTheRepositoryMoved, TestRemoveNamesAdoptAfterTheRepositoryMoved, TestRemoveAbandonedNamesAdoptAfterTheRepositoryMoved.
- **Holds.** Yes.

### S14. Landed a task without one of its commits, and said nothing

- **What happened.** 2026-11-25 (Marktone #193): two tasks each stepped Marktone's version from 0.81.0 to 0.81.1, and #183's landed first. Landing #193's, `carson land` rebased it onto the new `main`; git dropped its version step, whose changes `main` already held, and Carson landed the other six commits and reported success. The step carried "Fixes #193", so the issue stayed open, and the next landing, 0.81.2, carried #193's code unnamed. Only the next lander noticed. The same day, about 14:00, #197's step from 0.83.1 to 0.83.2 was dropped the same way, landing after #188's.
- **Root cause.** By default, git's rebase drops without a word a commit whose changes the new base already holds: one alike to a commit there, matched with whitespace ignored, or one the rebase leaves changing nothing. Carson counted the task's commits after the rebase, so its report showed no loss.
- **Prevention.** `carson land` lands every commit of the task and says which changed nothing. It replays each commit on the new `main` and keeps one left changing nothing, with its message and any "Fixes" in it; after the landing it names each commit that changes nothing, read from what landed, so a landing run again after a refusal names it too, and says to step the version again in a new task if it was a version step. A commit making exactly the change of one of `main`'s, in the same place, keeps `main`'s side where the two meet, so a `main` that has moved on past it, as when a third task stepped the version again, is no conflict. A patch-id alike only nominates such a commit, since it leaves out where a change falls: the same edit made elsewhere in a file, among lines that read the same, is replayed as the task's own. Whether a commit still changes something is decided by the replay, so a task that steps the version, steps it back and steps it again lands at the version it meant. A commit differing from `main`'s only in whitespace is replayed, not dropped, and a conflict is named with the same rebase to run by hand, `git rebase --reapply-cherry-picks --empty=keep main`, since a plain one would drop that commit. The rebase moves no other branch, whatever `rebase.updateRefs` says, and verifies after replaying that no commit was dropped (passing `rebase.missingCommitsCheck=ignore` because git does not recognise commits replayed via `exec git cherry-pick`). Like `carson remove`, this needs git 2.39 or later, for `git patch-id --verbatim`.
- **Tests.** TestLandLandsACommitWhoseChangesMainAlreadyHoldsAndSaysSo, TestLandRunAgainNamesACommitTheEarlierRebaseLeftEmpty, TestLandDoesNotTakeAChangeMadeElsewhereForTheTasks, TestLandLandsACommitWhoseChangesMainHoldsAndHasMovedPast, TestLandLandsACommitTheRebaseLeavesEmptyAndSaysSo, TestLandReplaysEveryCommitOnTheNewMain, TestLandMovesNoOtherBranch, TestLandDoesNotDropACommitThatDiffersFromMainsOnlyInWhitespace, TestShellQuotedIsReadLiterally.
- **Holds.** Yes for a task landed by rebase, with two gaps, both where a merge joins the task to another history.
  - A task carrying a merge is brought up to `main` by merging, which keeps every commit: a commit there whose changes `main` already holds lands, changing nothing, and is not named.
  - When local `main` and GitHub's have diverged, the task is rebased onto local `main` and then joined to GitHub's by a merge: a commit whose changes only GitHub's `main` held lands, changing nothing in the end, and is not named.

### S15. Stranded the tasks the Claude app made

This is Carson's own damage: it refused a task's owner.

- **What happened.** 2026-12-06: every task the Claude app made for a conversation was refused to that conversation. `carson land` and `carson adopt` answered that the task belonged to a session "whose state is unknown (the record names no process)", and `carson adopt` refused a person at a terminal too. Finished work waited on many tasks, and the person had to edit owner records by hand.
- **Root cause.** The app makes a conversation's worktree through its WorktreeCreate hook before the conversation's own session exists. `carson start` recorded the app's id for the conversation, with no process. The conversation then ran under an id of its own, naming the app's id in `CLAUDE_CODE_HOST_SESSION_ID` as `local_<id>`, and Carson compared only the session ids. With no process in the record, whether the owner had ended could never be told, so no one could take the task over.
- **Prevention.**
  - The owner record keeps the app's id for the conversation as its host, and a Claude record made under one session's host id is that session's: the conversation starts again, lands, removes and abandons its task, those already stranded among them. Only the conversation's own claude speaks for its host: Carson must see exactly one claude above it, every process up to the first. A claude run from inside the conversation inherits its variables, `CLAUDE_PID` among them, and is a session of its own; where a process above Carson cannot be seen, no host is named, and the conversation is refused its task as well.
  - `carson adopt`, run by a person in a terminal, takes over a task whose owner's state is unknown, keeping the owner it had in the record and touching none of its files. A person is known by the terminal they type in: carson's input and output must both be a terminal. An agent is still refused, a runner carson cannot name among them, and the refusal names the command a person runs.
- **Tests.** TestLandAConversationsTaskMadeByTheClaudeApp, TestLandRefusesAnotherConversationsTaskMadeByTheClaudeApp, TestSameOwnerKeepsApartTwoSessionsThatNameOneHost, TestLandRefusesANestedSessionTheTaskTheAppMadeForItsConversation, TestLandAConversationsTaskMadeByTheClaudeAppFromItsOwnProcess, TestStartSaysAnAppMadeTaskIsTheConversationsOwn, TestStartRecordsTheHostOfAClaudeSession, TestStartRefusesANameHeldByAnOwnerWhoseStateIsUnknown, TestAPersonAdoptsATaskWhoseOwnerStateIsUnknown, TestAPersonAdoptsATaskWhoseOwnerStateIsUnknownAndWhoseFolderIsGone, TestAnAgentDoesNotAdoptATaskWhoseOwnerStateIsUnknown, TestAnUnrecognisedRunnerDoesNotAdoptATaskWhoseOwnerStateIsUnknown, TestIsTerminalTellsATerminalFromNullAndAPipe, TestAtTerminalNeedsInputAndOutputBothATerminal.
- **Holds.** Yes, for the conversation whose host id the app names. An agent that runs carson in a real terminal, one it opens itself or one a person types in, is taken for a person.

### Open

1. **S8, S9, S10: three open routes in AGT's gate.**
   - Refuse a raw `git push <remote> main` from a worktree, pointing to `carson land`.
   - Refuse a raw `git worktree add`, pointing to `carson start` and `carson adopt`.
   - Refuse a raw `git merge --ff-only` in the main working tree, pointing to `carson land`.
2. **S12: show unlanded branches.** `carson status` lists every branch that holds work `main` lacks but has no worktree, and names `carson adopt`. A test shows an ended owner's unlanded task.

### Considered and left out

Damage found in the issues that neither git nor Carson could prevent:

- 2026-09-23 (aix#58, ai#962): an agent took a statement of direction for an order, deleted scripts, and landed the deletion through the agreed route. The fault is acting without an order, which the rules for agents hold.
- 2026-08-30 (aix#178): a fix that lived only in unversioned configuration was overwritten when an old copy was committed. The newer work was never in git.
- 2026-09-21 (env#3): a sync script's `rsync --delete` wiped ten clones on a machine. Not git.
- 2026-09-19 (aix#15): a `find … -delete` removed a person's own files outside any repository; git was only the way back.
- 2026-03-26 (ai#868, ai#882): a renamed file made a posting tool repost every entry, and a clean-up deleted 107 posts. The damage was on a website.
- 2026-09-13 (aix#31): an entry was pushed while the posting secrets were known to be missing, and the post failed.
- carson#537: with reflogs off or expired, `main` deleted with plumbing, and no remote or a GitHub without `main`, Carson cannot tell a lost `main` from one never made, and the first landing can make an unrelated `main`. Not observed in real use; accepted.

## History

Carson 4 was a Ruby gem that governed repositories through hooks and pull requests. It is kept at the tag `ruby-final`.

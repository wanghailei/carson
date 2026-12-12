package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLandingRechecksTheExactCandidateUnderLock(t *testing.T) {
	for _, scenario := range []string{"missing", "rebased", "remote", "late-commit", "dirty", "verified"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t)
			dir := f.startTask("work")
			f.commit(dir, "change")
			approved := f.git(dir, "rev-parse", "HEAD")
			if scenario == "rebased" {
				f.commit(f.local, "earlier")
			}
			if scenario == "remote" {
				f.otherMachine()
			}
			base := f.git(f.local, "rev-parse", "main")
			index := filepath.Join(f.local, ".git", "index")
			before, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			var log bytes.Buffer
			owner := f.readRecord(dir)
			machine := Machine{Dir: dir, Env: inClaude.get, Out: &log, Processes: claudeRunning, PID: 900}
			checked := false
			machine.verify = func(c candidate) error {
				checked = true
				if !f.exists(filepath.Join(f.local, ".git", landingLockFile)) || c.Repository != f.local || c.Task != "work" || c.Base != base || c.Builder != owner.Session || c.Tip != f.git(dir, "rev-parse", "HEAD") {
					t.Fatalf("wrong candidate or missing lock: %+v", c)
				}
				if (scenario == "rebased" || scenario == "remote") && c.Tip == approved {
					t.Fatal("did not rebase")
				}
				if scenario == "missing" || c.Tip != approved {
					return errors.New("proof missing")
				}
				if scenario == "late-commit" {
					f.commit(dir, "late")
				}
				if scenario == "dirty" {
					f.write(dir, "draft", "unsaved")
				}
				return nil
			}
			code := Main([]string{"land", "work"}, machine)
			if !checked {
				t.Fatal(log.String())
			}
			if scenario == "verified" {
				if code != done || f.git(f.local, "rev-parse", "main") != approved {
					t.Fatal(log.String())
				}
				return
			}
			after, err := os.ReadFile(index)
			if err != nil || code != refused || !bytes.Equal(before, after) || f.git(f.local, "rev-parse", "main") != base || f.exists(filepath.Join(f.local, "change")) || f.git(f.local, "status", "--porcelain") != "" || f.readRecord(dir).Landed != "" || !strings.Contains(log.String(), "Not landed") {
				t.Fatal(log.String())
			}
		})
	}
}

func TestVerificationExcludesStartSync(t *testing.T) {
	f := newFixture(t)
	base := f.short(f.local, "main")
	dir := f.startTask("work")
	f.commit(dir, "workfile")
	var out bytes.Buffer
	m := Machine{Dir: f.local, Env: environment{"HOME": f.root, "CLAUDE_CODE_SESSION_ID": inClaude["CLAUDE_CODE_SESSION_ID"], "CLAUDE_PID": "4121"}.get, Out: &out, Processes: claudeRunning, PID: 900}
	m.verify = func(c candidate) error {
		f.otherMachine()
		if Main([]string{"start", "concurrent"}, m) == done || f.short(f.local, "main") != base || !strings.Contains(out.String(), "carson start concurrent") {
			t.Fatalf("start ran during verification: %s", out.String())
		}
		return errors.New("stop")
	}
	if Main([]string{"land", "work"}, m) != refused || f.short(f.local, "main") != base || !strings.Contains(out.String(), "carson start concurrent") {
		t.Fatal(out.String())
	}
}

func TestRemoteJoinPreservesIgnoredFiles(t *testing.T) {
	f := newFixture(t)
	dir := f.startTask("work")
	f.commit(dir, "workfile")
	f.write(f.local, ".git/info/exclude", "private.txt\n")
	f.write(dir, "private.txt", "preserve me")
	other := f.otherClone()
	f.commit(other, "private.txt")
	f.git(other, "push", "-q", "origin", "main")
	var out bytes.Buffer
	m := Machine{Dir: dir, Env: inClaude.get, Out: &out, Processes: claudeRunning, PID: 900, verify: func(candidate) error { return errors.New("not approved") }}
	Main([]string{"land", "work"}, m)
	if data, err := os.ReadFile(filepath.Join(dir, "private.txt")); err != nil || string(data) != "preserve me" {
		t.Fatal(out.String())
	}
}

func TestAdoptionPreservesFindingsButChangesSignerBinding(t *testing.T) {
	f := newFixture(t)
	dir := f.otherSession("work")
	original := f.readRecord(dir)
	f.commit(dir, "file")
	intermediate := environment{"CLAUDE_CODE_SESSION_ID": "intermediate", "CLAUDE_PID": "6000"}
	if out, code := f.runIn(intermediate, f.local, stranger{6000: "Wed Sep 30 08:00:00 2026"}, "adopt", "work"); code != done {
		t.Fatal(out)
	}
	out, code := f.adopt(claudeRunning, "work")
	if code != done {
		t.Fatal(out)
	}
	var log bytes.Buffer
	seen := false
	m := Machine{Dir: dir, Env: inClaude.get, Out: &log, Processes: claudeRunning, PID: 900}
	m.verify = func(c candidate) error {
		seen = true
		if len(c.EarlierBuilders) != 2 || c.EarlierBuilders[0] != original.Session || c.EarlierBuilders[1] != "intermediate" || !c.Created.Equal(original.Created) || c.Builder == original.Session || c.Builder != f.readRecord(dir).Session {
			t.Fatalf("journal lost or signer unchanged: %+v", c)
		}
		return errors.New("stop")
	}
	if Main([]string{"land", "work"}, m) != refused || !seen {
		t.Fatal(log.String())
	}
}

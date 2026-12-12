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

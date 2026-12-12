package main

import (
	"path/filepath"
	"testing"
)

// The second machine can publish either before start or after the task has
// begun. Both updates must survive in the history shared by the two clones.
func TestTwoClonesKeepBothUpdates(t *testing.T) {
	for _, when := range []string{"before-start", "during-work"} {
		t.Run(when, func(t *testing.T) {
			f := newFixture(t)
			initial := f.git(f.local, "rev-parse", "main")
			var file string
			if when == "before-start" {
				file = f.otherMachine()
			}
			dir := f.startTask("work")
			start := f.git(dir, "rev-parse", "HEAD")
			if want := f.git(f.github, "rev-parse", "main"); start != want {
				t.Errorf("start used %s, remote main was %s", start, want)
			}
			f.commit(dir, "my-change")
			if when == "during-work" {
				file = f.otherMachine()
			}
			pushed := f.git(f.github, "rev-parse", "main")
			out, code := f.land(dir)
			local := f.git(f.local, "rev-parse", "main")
			remote := f.git(f.github, "rev-parse", "main")
			t.Logf("initial=%s start=%s other=%s local=%s remote=%s\n%s", initial, start, pushed, local, remote, out)
			if code != done || local != remote || local != f.git(dir, "rev-parse", "HEAD") {
				t.Fatalf("land did not publish the integrated task: %s", out)
			}
			f.git(f.local, "merge-base", "--is-ancestor", pushed, local)
			other := f.otherClone()
			for _, clone := range []string{f.local, other} {
				for _, name := range []string{file, "my-change"} {
					if !f.exists(filepath.Join(clone, name)) {
						t.Errorf("%s is missing %s", clone, name)
					}
				}
			}
		})
	}
}

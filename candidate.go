package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The creation time distinguishes a new task from an old one with the same
// branch name. The administrative directory is local, never part of the proof.
type candidate struct {
	Repository      string    `json:"repository"`
	Task            string    `json:"task"`
	Base            string    `json:"base"`
	Tip             string    `json:"tip"`
	Builder         string    `json:"builder"`
	Created         time.Time `json:"created"`
	OwnerSince      time.Time `json:"ownerSince"`
	EarlierBuilders []string  `json:"earlierBuilders,omitempty"`
	admin           string
}

func (g *landing) candidate(m Machine, record Record, tip string) (candidate, error) {
	t := g.task
	current, err := m.ownRecord(t, "lands it")
	if err != nil {
		return candidate{}, err
	}
	if current.Task != t.branch || !sameOwner(current, record) || !current.Created.Equal(record.Created) {
		return candidate{}, errors.New("task ownership changed. Check carson status.")
	}
	if err := t.readyToLand(); err != nil {
		return candidate{}, err
	}
	branch, err := git(t.path, "symbolic-ref", "-q", "HEAD")
	if err != nil || branch != "refs/heads/"+t.branch {
		return candidate{}, errors.New("task checkout changed. Check carson status.")
	}
	if head, err := git(t.path, "rev-parse", "HEAD"); err != nil || head != tip {
		return candidate{}, errors.New("task commit changed. Repeat proof and independent review.")
	}
	base := "unborn"
	if !g.repo.noMainYet() {
		base, err = git(g.repo.top, "rev-parse", "--verify", "refs/heads/main")
		if err != nil {
			return candidate{}, errors.New("cannot establish the local main commit. Check carson status.")
		}
		if _, err := git(g.repo.top, "merge-base", "--is-ancestor", base, tip); err != nil {
			return candidate{}, errors.New("local main moved. Update the task and repeat verification.")
		}
	}
	var earlier []string
	for _, owner := range current.Previous {
		earlier = append(earlier, builderIdentity(owner))
	}
	// Adoption changes the reviewer exclusion and invalidates prior proof,
	// but must not start a fresh history of findings for the same task.
	created := current.Created
	if len(current.Previous) > 0 {
		created = current.Previous[0].Created
	}
	return candidate{Repository: g.repo.top, Task: t.branch, Base: base, Tip: tip, Builder: builderIdentity(current), EarlierBuilders: earlier, Created: created, admin: t.admin, OwnerSince: current.Created}, nil
}

func builderIdentity(owner Record) string {
	if owner.Harness == "terminal" {
		return fmt.Sprintf("terminal:%d:%s", owner.PID, owner.Started)
	}
	return owner.Session
}

// Only an installation built with -X main.landingVerifier=/absolute/path
// delegates acceptance. Neither a checkout nor an environment variable
// can select the verifier or turn it off at invocation time.
var landingVerifier string
var verifierRuntime string

func verifyEvidence(c candidate) error {
	if !filepath.IsAbs(landingVerifier) {
		return errors.New("the installed verifier path must be absolute")
	}
	path := filepath.Join(c.admin, "tai-review.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		identity, _ := json.Marshal(c)
		return fmt.Errorf("missing signed proof and independent review at %s. Candidate %s", path, identity)
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	const maximum = 16 << 20
	body, err := io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil || len(body) > maximum || !json.Valid(body) {
		return errors.New("invalid or oversized review evidence. Supply a valid record of at most 16 MiB.")
	}
	request, err := json.Marshal(struct {
		Candidate candidate       `json:"candidate"`
		Evidence  json.RawMessage `json:"evidence"`
	}{c, body})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, landingVerifier)
	if verifierRuntime != "" {
		if !filepath.IsAbs(verifierRuntime) {
			return errors.New("the installed runtime path must be absolute")
		}
		command = exec.CommandContext(ctx, verifierRuntime, landingVerifier)
	}
	command.Dir = "/"
	command.Env = []string{"PATH=/usr/bin:/bin"}
	command.Stdin = bytes.NewReader(request)
	var diagnostic bytes.Buffer
	command.Stderr = &diagnostic
	response, err := command.Output()
	if err != nil {
		return fmt.Errorf("TAI cannot confirm this candidate (%v). %s", err, strings.TrimSpace(diagnostic.String()))
	}
	if string(response) != fmt.Sprintf("%x", sha256.Sum256(request)) {
		return errors.New("TAI did not confirm the submitted evidence. Check the installed verifier.")
	}
	return nil
}

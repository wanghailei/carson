package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const releaseWorkflowPath = ".github/workflows/release.yml"

func TestWhenReleaseWorkflowIsCheckedItSeparatesPermissionsAndPassesBashSyntax(t *testing.T) {
	content := readReleaseWorkflow(t)

	// YAML forbids tab indentation; catch any accidental tab before GitHub rejects the workflow.
	if strings.Contains(content, "\t") {
		t.Fatalf("%s contains tab characters; YAML requires spaces for indentation", releaseWorkflowPath)
	}

	required := []string{
		"- 'v[0-9]+.[0-9]+.[0-9]+'",
		"permissions: {}",
		"cancel-in-progress: false",
		"contents: read",
		"needs: build",
		"contents: write",
		"fetch-depth: 0",
		"go-version-file: go.mod",
	}
	for _, needle := range required {
		if !strings.Contains(content, needle) {
			t.Errorf("%s is missing required workflow setting %q", releaseWorkflowPath, needle)
		}
	}

	steps := extractWorkflowSteps(t, content)
	if len(steps) < 5 {
		t.Fatalf("%s has %d run steps; expected at least 5", releaseWorkflowPath, len(steps))
	}
	dir := t.TempDir()
	for name, script := range steps {
		path := filepath.Join(dir, "step.bash")
		if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := exec.Command("bash", "-n", path).CombinedOutput(); err != nil {
			t.Errorf("step %q failed bash -n: %v\n%s", name, err, output)
		}
	}
}

func TestWhenReleaseVerifyStepRunsItAcceptsValidAndSignedTagsAndRejectsInvalidOnes(t *testing.T) {
	script := extractWorkflowSteps(t, readReleaseWorkflow(t))["Verify release tag, version, ancestry and notes"]
	if script == "" {
		t.Fatal("missing verify step in release workflow")
	}

	setupRepo := func(t *testing.T) (repo string, origin string) {
		t.Helper()
		root := t.TempDir()
		origin = filepath.Join(root, "origin.git")
		repo = filepath.Join(root, "repo")
		runCmd(t, root, nil, "git", "init", "-q", "--bare", "-b", "main", origin)
		runCmd(t, root, nil, "git", "clone", "-q", origin, repo)
		writeFile(t, filepath.Join(repo, "carson.go"), fmt.Sprintf("package main\n\nconst Version = %q\n", Version))
		runCmd(t, repo, nil, "git", "add", "carson.go")
		runCmd(t, repo, nil, "git", "commit", "-q", "-m", "initial")
		runCmd(t, repo, nil, "git", "push", "-q", "-u", "origin", "main")
		return repo, origin
	}

	runVerify := func(t *testing.T, repo, refType, refName string) (string, string, string, error) {
		t.Helper()
		tempDir := t.TempDir()
		ghEnv := filepath.Join(tempDir, "github.env")
		ghOut := filepath.Join(tempDir, "github.out")
		writeFile(t, ghEnv, "")
		writeFile(t, ghOut, "")
		scriptPath := filepath.Join(tempDir, "verify.bash")
		writeFile(t, scriptPath, script)
		cmd := exec.Command("bash", scriptPath)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GITHUB_REF_TYPE="+refType,
			"GITHUB_REF_NAME="+refName,
			"RUNNER_TEMP="+tempDir,
			"GITHUB_ENV="+ghEnv,
			"GITHUB_OUTPUT="+ghOut,
		)
		out, err := cmd.CombinedOutput()
		notesBytes, _ := os.ReadFile(filepath.Join(tempDir, "release-notes.md"))
		outBytes, _ := os.ReadFile(ghOut)
		return string(out), string(notesBytes), string(outBytes), err
	}

	t.Run("valid annotated tag on main succeeds", func(t *testing.T) {
		repo, _ := setupRepo(t)
		tag := "v" + Version
		runCmd(t, repo, nil, "git", "tag", "-a", tag, "-m", "Release headline\n\n- bullet one\n- bullet two")
		tagObject := strings.TrimSpace(runCmd(t, repo, nil, "git", "rev-parse", "refs/tags/"+tag))
		runCmd(t, repo, nil, "git", "push", "-q", "origin", "refs/tags/"+tag)
		runCmd(t, repo, nil, "git", "checkout", "-q", tag)

		out, notes, ghOut, err := runVerify(t, repo, "tag", tag)
		if err != nil {
			t.Fatalf("expected valid tag to pass, got %v:\n%s", err, out)
		}
		if !strings.Contains(notes, "- bullet one\n- bullet two") {
			t.Fatalf("release notes lost markdown formatting: %q", notes)
		}
		if !strings.Contains(ghOut, "tag_object="+tagObject) {
			t.Fatalf("GITHUB_OUTPUT missing tag_object=%s: %q", tagObject, ghOut)
		}
	})

	t.Run("annotated tag overwritten by checkout commit refspec succeeds", func(t *testing.T) {
		repo, origin := setupRepo(t)
		tag := "v" + Version
		runCmd(t, repo, nil, "git", "tag", "-a", tag, "-m", "Release headline\n\n- fetched from origin")
		tagObject := strings.TrimSpace(runCmd(t, repo, nil, "git", "rev-parse", "refs/tags/"+tag))
		commit := strings.TrimSpace(runCmd(t, repo, nil, "git", "rev-parse", "HEAD"))
		runCmd(t, repo, nil, "git", "push", "-q", "origin", "refs/tags/"+tag)

		// Reproduce actions/checkout@v4 on a tag push: it fetches +<commit>:refs/tags/<tag>,
		// leaving the local tag ref pointing to the commit object instead of the remote tag object.
		checkout := filepath.Join(t.TempDir(), "checkout")
		if err := os.Mkdir(checkout, 0o755); err != nil {
			t.Fatal(err)
		}
		runCmd(t, checkout, nil, "git", "init", "-q")
		runCmd(t, checkout, nil, "git", "remote", "add", "origin", origin)
		runCmd(t, checkout, nil, "git", "-c", "protocol.version=2", "fetch", "--no-tags", "--prune", "--no-recurse-submodules", "origin", "+"+commit+":refs/tags/"+tag)
		runCmd(t, checkout, nil, "git", "checkout", "-q", "--force", "refs/tags/"+tag)
		if got := strings.TrimSpace(runCmd(t, checkout, nil, "git", "cat-file", "-t", "refs/tags/"+tag)); got != "commit" {
			t.Fatalf("precondition failed: expected local tag ref to be overwritten as commit, got %q", got)
		}

		out, notes, ghOut, err := runVerify(t, checkout, "tag", tag)
		if err != nil {
			t.Fatalf("expected annotated tag on origin to pass after checkout commit fetch, got %v:\n%s", err, out)
		}
		if !strings.Contains(notes, "- fetched from origin") {
			t.Fatalf("release notes missing annotated tag body: %q", notes)
		}
		if !strings.Contains(ghOut, "tag_object="+tagObject) {
			t.Fatalf("GITHUB_OUTPUT missing tag_object=%s: %q", tagObject, ghOut)
		}
	})

	t.Run("signed annotated tag strips signature from notes", func(t *testing.T) {
		repo, _ := setupRepo(t)
		tag := "v" + Version
		commit := strings.TrimSpace(runCmd(t, repo, nil, "git", "rev-parse", "HEAD"))
		signedTag := fmt.Sprintf("object %s\ntype commit\ntag %s\ntagger Tester <tester@example.com> 1700000000 +0000\n\nSigned headline\n\n- change one\n\n-----BEGIN SSH SIGNATURE-----\nAAAA\n-----END SSH SIGNATURE-----\n", commit, tag)
		hash := strings.TrimSpace(runCmdWithStdin(t, repo, signedTag, "git", "hash-object", "-t", "tag", "-w", "--stdin"))
		runCmd(t, repo, nil, "git", "update-ref", "refs/tags/"+tag, hash)
		runCmd(t, repo, nil, "git", "push", "-q", "origin", "refs/tags/"+tag)
		runCmd(t, repo, nil, "git", "checkout", "-q", tag)

		out, notes, _, err := runVerify(t, repo, "tag", tag)
		if err != nil {
			t.Fatalf("expected signed tag to pass, got %v:\n%s", err, out)
		}
		if strings.Contains(notes, "BEGIN SSH SIGNATURE") {
			t.Fatalf("signature leaked into release notes: %q", notes)
		}
		if !strings.Contains(notes, "Signed headline") || !strings.Contains(notes, "- change one") {
			t.Fatalf("release notes missing content: %q", notes)
		}
	})

	t.Run("signed annotated tag with empty message is rejected", func(t *testing.T) {
		repo, _ := setupRepo(t)
		tag := "v" + Version
		commit := strings.TrimSpace(runCmd(t, repo, nil, "git", "rev-parse", "HEAD"))
		emptySignedTag := fmt.Sprintf("object %s\ntype commit\ntag %s\ntagger Tester <tester@example.com> 1700000000 +0000\n\n-----BEGIN SSH SIGNATURE-----\nAAAA\n-----END SSH SIGNATURE-----\n", commit, tag)
		hash := strings.TrimSpace(runCmdWithStdin(t, repo, emptySignedTag, "git", "hash-object", "-t", "tag", "-w", "--stdin"))
		runCmd(t, repo, nil, "git", "update-ref", "refs/tags/"+tag, hash)
		runCmd(t, repo, nil, "git", "push", "-q", "origin", "refs/tags/"+tag)
		runCmd(t, repo, nil, "git", "checkout", "-q", tag)

		out, _, _, err := runVerify(t, repo, "tag", tag)
		if err == nil || !strings.Contains(out, "empty release notes") {
			t.Fatalf("expected empty signed tag rejection, got err=%v output=%q", err, out)
		}
	})

	t.Run("lightweight tag is rejected", func(t *testing.T) {
		repo, _ := setupRepo(t)
		tag := "v" + Version
		runCmd(t, repo, nil, "git", "tag", tag)
		runCmd(t, repo, nil, "git", "push", "-q", "origin", "refs/tags/"+tag)
		runCmd(t, repo, nil, "git", "checkout", "-q", tag)

		out, _, _, err := runVerify(t, repo, "tag", tag)
		if err == nil || !strings.Contains(out, "annotated tag") {
			t.Fatalf("expected lightweight tag rejection, got err=%v output=%q", err, out)
		}
	})

	t.Run("moved remote tag is rejected", func(t *testing.T) {
		repo, origin := setupRepo(t)
		tag := "v" + Version
		firstCommit := strings.TrimSpace(runCmd(t, repo, nil, "git", "rev-parse", "HEAD"))
		runCmd(t, repo, nil, "git", "tag", "-a", tag, "-m", "Original release")
		runCmd(t, repo, nil, "git", "push", "-q", "origin", "refs/tags/"+tag)

		// Move the tag on origin to a newer commit while the checkout remains on the first commit.
		mover := filepath.Join(t.TempDir(), "mover")
		runCmd(t, t.TempDir(), nil, "git", "clone", "-q", origin, mover)
		writeFile(t, filepath.Join(mover, "moved.txt"), "moved\n")
		runCmd(t, mover, nil, "git", "add", "moved.txt")
		runCmd(t, mover, nil, "git", "commit", "-q", "-m", "second commit")
		runCmd(t, mover, nil, "git", "push", "-q", "origin", "main")
		runCmd(t, mover, nil, "git", "tag", "-f", "-a", tag, "-m", "Moved release")
		runCmd(t, mover, nil, "git", "push", "-q", "--force", "origin", "refs/tags/"+tag)

		runCmd(t, repo, nil, "git", "checkout", "-q", firstCommit)

		out, _, _, err := runVerify(t, repo, "tag", tag)
		if err == nil || !strings.Contains(out, "does not match tag") {
			t.Fatalf("expected moved remote tag rejection, got err=%v output=%q", err, out)
		}
	})

	t.Run("off-main tag is rejected", func(t *testing.T) {
		repo, _ := setupRepo(t)
		tag := "v" + Version
		runCmd(t, repo, nil, "git", "checkout", "-q", "-b", "off-main")
		writeFile(t, filepath.Join(repo, "unlanded.txt"), "not on main\n")
		runCmd(t, repo, nil, "git", "add", "unlanded.txt")
		runCmd(t, repo, nil, "git", "commit", "-q", "-m", "off main")
		runCmd(t, repo, nil, "git", "tag", "-a", tag, "-m", "Off-main release")
		runCmd(t, repo, nil, "git", "push", "-q", "origin", "refs/tags/"+tag)

		out, _, _, err := runVerify(t, repo, "tag", tag)
		if err == nil || !strings.Contains(out, "not reachable from origin/main") {
			t.Fatalf("expected off-main rejection, got err=%v output=%q", err, out)
		}
	})

	t.Run("mismatched version tag is rejected", func(t *testing.T) {
		repo, _ := setupRepo(t)
		tag := "v99.99.99"
		runCmd(t, repo, nil, "git", "tag", "-a", tag, "-m", "Wrong version")
		runCmd(t, repo, nil, "git", "checkout", "-q", tag)

		out, _, _, err := runVerify(t, repo, "tag", tag)
		if err == nil || !strings.Contains(out, "does not match carson.go const Version") {
			t.Fatalf("expected version mismatch rejection, got err=%v output=%q", err, out)
		}
	})

	t.Run("non-semver tag is rejected", func(t *testing.T) {
		repo, _ := setupRepo(t)
		tag := "v" + Version + "-rc1"
		runCmd(t, repo, nil, "git", "tag", "-a", tag, "-m", "Pre-release")
		runCmd(t, repo, nil, "git", "checkout", "-q", tag)

		out, _, _, err := runVerify(t, repo, "tag", tag)
		if err == nil || !strings.Contains(out, "must be a release tag") {
			t.Fatalf("expected non-semver rejection, got err=%v output=%q", err, out)
		}
	})
}

func TestWhenReleaseBuildStepRunsItPacksFourTargetsAndChecksums(t *testing.T) {
	script := extractWorkflowSteps(t, readReleaseWorkflow(t))["Build archives and checksums"]
	if script == "" {
		t.Fatal("missing build step in release workflow")
	}

	tempDir := t.TempDir()
	workDir := filepath.Join(tempDir, "repo")
	if err := os.Mkdir(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(workDir, "LICENSE"), "MIT\n")
	writeFile(t, filepath.Join(workDir, "README.md"), "# Carson\n")
	notesFile := filepath.Join(tempDir, "notes.md")
	writeFile(t, notesFile, "Release notes\n")
	ghEnv := filepath.Join(tempDir, "github.env")
	writeFile(t, ghEnv, "")

	tools := filepath.Join(tempDir, "tools")
	if err := os.Mkdir(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	buildLog := filepath.Join(tempDir, "go-builds.log")
	stubGo := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
printf 'GOOS=%%s GOARCH=%%s CGO_ENABLED=%%s ARGS=%%s\n' "$GOOS" "$GOARCH" "$CGO_ENABLED" "$*" >> %q
out=""
while [[ $# -gt 0 ]]; do
	if [[ "$1" == "-o" ]]; then out="$2"; shift 2; continue; fi
	shift
done
printf '#!/bin/sh\necho carson\n' > "$out"
chmod 755 "$out"
`, buildLog)
	writeExecutable(t, filepath.Join(tools, "go"), stubGo)
	if _, err := exec.LookPath("sha256sum"); err != nil {
		// Provide sha256sum via stock macOS shasum so the Linux workflow step can execute directly on macOS too.
		writeExecutable(t, filepath.Join(tools, "sha256sum"), "#!/bin/sh\nexec shasum -a 256 \"$@\"\n")
	}

	scriptPath := filepath.Join(tempDir, "build.bash")
	writeFile(t, scriptPath, script)
	cmd := exec.Command("bash", scriptPath)
	cmd.Dir = workDir
	cmd.Env = append(os.Environ(),
		"PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"),
		"COPYFILE_DISABLE=1",
		"RUNNER_TEMP="+tempDir,
		"CARSON_VERSION="+Version,
		"CARSON_NOTES_FILE="+notesFile,
		"GITHUB_ENV="+ghEnv,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build step failed: %v\n%s", err, out)
	}

	logged, err := os.ReadFile(buildLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct{ os, arch string }{
		{"darwin", "arm64"},
		{"darwin", "amd64"},
		{"linux", "arm64"},
		{"linux", "amd64"},
	} {
		wantLine := fmt.Sprintf("GOOS=%s GOARCH=%s CGO_ENABLED=0 ARGS=build -trimpath -ldflags -s -w -o ", target.os, target.arch)
		if !strings.Contains(string(logged), wantLine) {
			t.Errorf("build log missing %q:\n%s", wantLine, logged)
		}
		archive := filepath.Join(tempDir, "carson-release", Version, fmt.Sprintf("carson-%s-%s-%s.tar.gz", Version, target.os, target.arch))
		listing := runCmd(t, tempDir, nil, "tar", "-tzf", archive)
		prefix := fmt.Sprintf("carson-%s-%s-%s", Version, target.os, target.arch)
		wantListing := fmt.Sprintf("%s/\n%s/carson\n%s/LICENSE\n%s/README.md\n", prefix, prefix, prefix, prefix)
		if listing != wantListing {
			t.Errorf("%s listing = %q; want %q", archive, listing, wantListing)
		}
	}

	checksums, err := os.ReadFile(filepath.Join(tempDir, "carson-release", Version, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(checksums)), "\n")
	if len(lines) != 4 {
		t.Fatalf("checksums.txt has %d lines; want 4:\n%s", len(lines), checksums)
	}
	linePattern := regexp.MustCompile(`^[0-9a-f]{64}  carson-` + regexp.QuoteMeta(Version) + `-(darwin|linux)-(arm64|amd64)\.tar\.gz$`)
	for _, line := range lines {
		if !linePattern.MatchString(line) {
			t.Errorf("unexpected checksums.txt line: %q", line)
		}
	}
}

func TestWhenReleasePublishStepRunsItChecksRemoteTagObjectAndChecksumsBeforePublishing(t *testing.T) {
	script := extractWorkflowSteps(t, readReleaseWorkflow(t))["Verify remote tag and publish GitHub Release"]
	if script == "" {
		t.Fatal("missing publish step in release workflow")
	}

	setupBundle := func(t *testing.T, remoteRef string) (tempDir, tools, ghLog string) {
		t.Helper()
		tempDir = t.TempDir()
		dist := filepath.Join(tempDir, "carson-release")
		if err := os.Mkdir(dist, 0o755); err != nil {
			t.Fatal(err)
		}
		tools = filepath.Join(tempDir, "tools")
		if err := os.Mkdir(tools, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := exec.LookPath("sha256sum"); err != nil {
			writeExecutable(t, filepath.Join(tools, "sha256sum"), "#!/bin/sh\nexec shasum -a 256 \"$@\"\n")
		}
		var archives []string
		for _, target := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
			name := fmt.Sprintf("carson-%s-%s.tar.gz", Version, target)
			writeFile(t, filepath.Join(dist, name), "archive-"+target+"\n")
			archives = append(archives, name)
		}
		writeFile(t, filepath.Join(dist, "release-notes.md"), "Release notes\n")
		shaEnv := append(os.Environ(), "PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"))
		sums := runCmd(t, dist, shaEnv, "sha256sum", archives...)
		writeFile(t, filepath.Join(dist, "checksums.txt"), sums)

		ghLog = filepath.Join(tempDir, "gh.log")
		stubGH := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
if [[ "$1" == "api" ]]; then
	printf '%%s\n' %q
	exit 0
fi
printf '%%s\n' "$*" >> %q
`, remoteRef, ghLog)
		writeExecutable(t, filepath.Join(tools, "gh"), stubGH)
		return tempDir, tools, ghLog
	}

	runPublish := func(t *testing.T, tempDir, tools, expectedTagObject string) (string, error) {
		t.Helper()
		scriptPath := filepath.Join(tempDir, "publish.bash")
		writeFile(t, scriptPath, script)
		cmd := exec.Command("bash", scriptPath)
		cmd.Env = append(os.Environ(),
			"PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"),
			"RUNNER_TEMP="+tempDir,
			"GITHUB_REPOSITORY=wanghailei/carson",
			"CARSON_TAG=v"+Version,
			"CARSON_VERSION="+Version,
			"CARSON_TAG_OBJECT="+expectedTagObject,
		)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	t.Run("publishes when remote tag object and checksums match", func(t *testing.T) {
		wantObject := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		tempDir, tools, ghLog := setupBundle(t, "tag "+wantObject)
		out, err := runPublish(t, tempDir, tools, wantObject)
		if err != nil {
			t.Fatalf("expected publish to succeed, got %v:\n%s", err, out)
		}
		logged, err := os.ReadFile(ghLog)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(logged), "release create v"+Version) || !strings.Contains(string(logged), "--verify-tag") {
			t.Fatalf("unexpected gh release invocation: %q", logged)
		}
	})

	t.Run("refuses publication when remote tag moved during build", func(t *testing.T) {
		tempDir, tools, ghLog := setupBundle(t, "tag bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
		out, err := runPublish(t, tempDir, tools, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
		if err == nil || !strings.Contains(out, "changed during build") {
			t.Fatalf("expected moved tag refusal, got err=%v output=%q", err, out)
		}
		if _, statErr := os.Stat(ghLog); !os.IsNotExist(statErr) {
			t.Fatalf("gh release create ran despite moved remote tag")
		}
	})

	t.Run("refuses publication when an archive fails checksum verification", func(t *testing.T) {
		wantObject := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		tempDir, tools, ghLog := setupBundle(t, "tag "+wantObject)
		writeFile(t, filepath.Join(tempDir, "carson-release", fmt.Sprintf("carson-%s-linux-amd64.tar.gz", Version)), "tampered\n")
		out, err := runPublish(t, tempDir, tools, wantObject)
		if err == nil {
			t.Fatalf("expected checksum mismatch failure, got output=%q", out)
		}
		if _, statErr := os.Stat(ghLog); !os.IsNotExist(statErr) {
			t.Fatalf("gh release create ran despite checksum mismatch")
		}
	})
}

func readReleaseWorkflow(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(releaseWorkflowPath)
	if err != nil {
		t.Fatalf("read %s: %v", releaseWorkflowPath, err)
	}
	return string(data)
}

// extractWorkflowSteps maps each step name to its multi-line "run: |" shell script.
func extractWorkflowSteps(t *testing.T, yaml string) map[string]string {
	t.Helper()
	lines := strings.Split(yaml, "\n")
	steps := map[string]string{}
	currentName := ""
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "- name: ") {
			currentName = strings.TrimSpace(strings.TrimPrefix(trimmed, "- name: "))
			continue
		}
		if trimmed != "run: |" && trimmed != "run: |-" {
			continue
		}
		if currentName == "" {
			t.Fatalf("found run block on line %d without preceding step name", i+1)
		}
		keyIndent := len(lines[i]) - len(strings.TrimLeft(lines[i], " "))
		var block []string
		blockIndent := -1
		for j := i + 1; j < len(lines); j++ {
			line := lines[j]
			if strings.TrimSpace(line) == "" {
				block = append(block, "")
				i = j
				continue
			}
			indent := len(line) - len(strings.TrimLeft(line, " "))
			if indent <= keyIndent {
				break
			}
			if blockIndent < 0 {
				blockIndent = indent
			}
			if indent >= blockIndent {
				block = append(block, line[blockIndent:])
			} else {
				block = append(block, strings.TrimLeft(line, " "))
			}
			i = j
		}
		steps[currentName] = strings.Join(block, "\n") + "\n"
	}
	return steps
}

func runCmd(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out)
}

func runCmdWithStdin(t *testing.T, dir, stdin, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

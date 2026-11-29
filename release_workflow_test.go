package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const releaseWorkflowPath = ".github/workflows/release.yml"

func TestWhenReleaseWorkflowIsCheckedItEnforcesTagVersionAncestryAndArchiveRules(t *testing.T) {
	data, err := os.ReadFile(releaseWorkflowPath)
	if err != nil {
		t.Fatalf("read %s: %v", releaseWorkflowPath, err)
	}
	content := string(data)

	// YAML forbids tab indentation; catch any accidental tab before GitHub rejects the workflow.
	if strings.Contains(content, "\t") {
		t.Fatalf("%s contains tab characters; YAML requires spaces for indentation", releaseWorkflowPath)
	}

	required := []string{
		"v[0-9]+.[0-9]+.[0-9]+",
		"^v[0-9]+\\.[0-9]+\\.[0-9]+$",
		"contents: write",
		"ubuntu-latest",
		"fetch-depth: 0",
		"carson.go",
		"merge-base --is-ancestor",
		"origin/main",
		"gofmt -l .",
		"go vet ./...",
		"go test -count=1 ./...",
		"lsof",
		"darwin/arm64",
		"darwin/amd64",
		"linux/arm64",
		"linux/amd64",
		"CGO_ENABLED=0",
		"-trimpath",
		`-ldflags "-s -w"`,
		"tar --format=ustar --no-recursion",
		"sha256sum",
		"checksums.txt",
		"git for-each-ref --format='%(contents)'",
		"gh release create",
	}
	for _, needle := range required {
		if !strings.Contains(content, needle) {
			t.Errorf("%s is missing required release step or check %q", releaseWorkflowPath, needle)
		}
	}
}

func TestWhenReleaseWorkflowShellStepsAreCheckedBashAcceptsTheirSyntax(t *testing.T) {
	data, err := os.ReadFile(releaseWorkflowPath)
	if err != nil {
		t.Fatalf("read %s: %v", releaseWorkflowPath, err)
	}
	scripts := extractWorkflowRunBlocks(string(data))
	if len(scripts) == 0 {
		t.Fatalf("%s has no multi-line run blocks to syntax-check", releaseWorkflowPath)
	}
	dir := t.TempDir()
	for i, script := range scripts {
		path := filepath.Join(dir, "step.bash")
		if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := exec.Command("bash", "-n", path).CombinedOutput(); err != nil {
			t.Errorf("run block %d failed bash -n: %v\n%s", i+1, err, output)
		}
	}
}

// extractWorkflowRunBlocks pulls YAML literal block scalars after "run: |" so each shell step can be syntax-checked with bash -n.
func extractWorkflowRunBlocks(yaml string) []string {
	lines := strings.Split(yaml, "\n")
	var blocks []string
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed != "run: |" && trimmed != "run: |-" {
			continue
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
		if len(block) > 0 {
			blocks = append(blocks, strings.Join(block, "\n")+"\n")
		}
	}
	return blocks
}

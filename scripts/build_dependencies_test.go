package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var releaseAndDebugTargets = []string{
	"build/linux-amd64/eino-agent",
	"build/darwin-amd64/eino-agent",
	"build/darwin-arm64/eino-agent",
	"build/windows-amd64/eino-agent.exe",
	"build/debug/eino-agent",
	"build/evaluation/eino-agent" + evaluationExecutableSuffix(),
}

func evaluationExecutableSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func TestBuildDependencies(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Fatalf("make is required to validate build dependencies: %v", err)
	}

	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	makefile := filepath.Clean(filepath.Join(workingDir, "..", "Makefile"))
	if _, err := os.Stat(makefile); err != nil {
		t.Fatalf("locate repository Makefile: %v", err)
	}

	for _, sourceRoot := range []string{"cmd", "engine", "internal", "server", "tools"} {
		t.Run(sourceRoot, func(t *testing.T) {
			dir := t.TempDir()
			now := time.Now()
			source := createSourceFixture(t, dir, sourceRoot, now.Add(-2*time.Hour))
			createArtifacts(t, dir, now.Add(time.Hour))

			assertTargetsState(t, dir, makefile, 0)

			createArtifacts(t, dir, now.Add(-time.Hour))
			if err := os.WriteFile(source, []byte("package fixture\n\nconst updated = true\n"), 0o644); err != nil {
				t.Fatalf("update %s source: %v", sourceRoot, err)
			}
			assertTargetsState(t, dir, makefile, 1)
		})
	}
}

func TestEvaluationBaselineRemainsOptIn(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Fatalf("make is required to validate evaluation isolation: %v", err)
	}
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	repositoryRoot := filepath.Clean(filepath.Join(workingDir, ".."))
	makefile := filepath.Join(repositoryRoot, "Makefile")
	cmd := exec.Command(
		"make", "--no-print-directory", "--file", makefile,
		"--dry-run", "--always-make",
		"GO=true", "GOFM=true", "GOLINT=true", "GOTEST=true", "DLV=true",
		"verify",
	)
	cmd.Dir = repositoryRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("render verify commands: %v: %s", err, out)
	}
	if strings.Contains(string(out), "scripts/evaluation") || strings.Contains(string(out), "eval-baseline") {
		t.Fatalf("verify admitted the opt-in evaluation target: %s", out)
	}

	workflowRoot := filepath.Join(repositoryRoot, ".github", "workflows")
	if err := filepath.Walk(workflowRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if strings.Contains(string(data), "eval-baseline") || strings.Contains(string(data), "scripts/evaluation") {
			t.Fatalf("required workflow admitted opt-in evaluation through %s", filepath.Base(path))
		}
		return nil
	}); err != nil {
		t.Fatalf("inspect required workflows: %v", err)
	}
}

func TestChangeEvidenceReadyMakeContract(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Makefile uses a POSIX shell")
	}
	if _, err := exec.LookPath("make"); err != nil {
		t.Fatalf("make is required to validate iteration evidence: %v", err)
	}

	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	repositoryRoot := filepath.Clean(filepath.Join(workingDir, ".."))
	makefile := filepath.Join(repositoryRoot, "Makefile")
	fixtureRoot := t.TempDir()
	journal := filepath.Join(fixtureRoot, "go-argv.log")
	fakeGo := filepath.Join(fixtureRoot, "go")
	const fakeGoScript = `#!/bin/sh
set -eu
if [ "$#" -eq 2 ] && [ "$1" = "env" ]; then
	case "$2" in
		GOPATH) printf '%s\n' "${EINO_TEST_GOPATH:?}" ;;
		GOHOSTOS) printf '%s\n' "darwin" ;;
		*) exit 2 ;;
	esac
	exit 0
fi
printf '%s\n' "$*" >>"${EINO_TEST_JOURNAL:?}"
exit "${EINO_TEST_GO_EXIT:-0}"
`
	if err := os.WriteFile(fakeGo, []byte(fakeGoScript), 0o700); err != nil {
		t.Fatalf("write fake go: %v", err)
	}

	runTarget := func(exitCode, sliceID string) ([]byte, error) {
		t.Helper()
		if err := os.WriteFile(journal, nil, 0o600); err != nil {
			t.Fatalf("reset journal: %v", err)
		}
		cmd := exec.Command(
			"make", "--no-print-directory", "--file", makefile,
			"GO="+fakeGo,
			"ITERATION_BASE=upstream/main",
			"ITERATION_FORMAT=json",
			"ITERATION_SLICE_ID="+sliceID,
			"change-evidence-ready",
		)
		cmd.Dir = repositoryRoot
		cmd.Env = append(os.Environ(),
			"EINO_TEST_GOPATH="+fixtureRoot,
			"EINO_TEST_JOURNAL="+journal,
			"EINO_TEST_GO_EXIT="+exitCode,
		)
		return cmd.CombinedOutput()
	}

	if out, err := runTarget("0", "s5-f0"); err != nil {
		t.Fatalf("ready evidence target failed: %v: %s", err, out)
	}
	argv, err := os.ReadFile(journal)
	if err != nil {
		t.Fatalf("read fake go journal: %v", err)
	}
	want := "run ./scripts/iteration --base upstream/main --head HEAD --format json --slice-id s5-f0 evidence --require-ready\n"
	if got := string(argv); got != want {
		t.Fatalf("change-evidence-ready argv = %q, want %q", got, want)
	}

	if out, err := runTarget("0", ""); err != nil {
		t.Fatalf("ready evidence target without slice failed: %v: %s", err, out)
	}
	argv, err = os.ReadFile(journal)
	if err != nil {
		t.Fatalf("read fake go journal without slice: %v", err)
	}
	want = "run ./scripts/iteration --base upstream/main --head HEAD --format json evidence --require-ready\n"
	if got := string(argv); got != want {
		t.Fatalf("change-evidence-ready argv without slice = %q, want %q", got, want)
	}

	if out, err := runTarget("19", "s5-f0"); err == nil {
		t.Fatalf("non-ready evidence target succeeded: %s", out)
	}
}

func createSourceFixture(t *testing.T, dir, sourceRoot string, dependencyTime time.Time) string {
	t.Helper()

	for _, root := range []string{"cmd", "engine", "internal", "server", "tools"} {
		if err := os.MkdirAll(filepath.Join(dir, root), 0o755); err != nil {
			t.Fatalf("mkdir source root %s: %v", root, err)
		}
	}

	source := filepath.Join(dir, sourceRoot, "fixture", "source.go")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatalf("mkdir source fixture: %v", err)
	}
	if err := os.WriteFile(source, []byte("package fixture\n"), 0o644); err != nil {
		t.Fatalf("write source fixture: %v", err)
	}

	for _, path := range []string{filepath.Join(dir, "go.mod"), filepath.Join(dir, "go.sum")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", path, err)
		}
		if err := os.WriteFile(path, []byte("fixture\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		if err := os.Chtimes(path, dependencyTime, dependencyTime); err != nil {
			t.Fatalf("set mtime for %s: %v", path, err)
		}
	}

	return source
}

func createArtifacts(t *testing.T, dir string, mtime time.Time) {
	t.Helper()
	for _, target := range releaseAndDebugTargets {
		path := filepath.Join(dir, target)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", target, err)
		}
		if err := os.WriteFile(path, []byte("artifact\n"), 0o755); err != nil {
			t.Fatalf("write artifact %s: %v", target, err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatalf("set mtime for %s: %v", target, err)
		}
	}
}

func assertTargetsState(t *testing.T, dir, makefile string, wantCode int) {
	t.Helper()
	for _, target := range releaseAndDebugTargets {
		if code := runMakeQuestion(t, dir, makefile, target); code != wantCode {
			t.Fatalf("make --question %s exited %d, want %d", target, code, wantCode)
		}
	}
}

func runMakeQuestion(t *testing.T, dir, makefile, target string) int {
	t.Helper()
	args := []string{
		"--no-print-directory",
		"--file", makefile,
		"--question",
		"GO=go",
		"GOFM=gofumpt",
		"GOLINT=golangci-lint",
		"GOTEST=gotestsum",
		"DLV=dlv",
		target,
	}
	cmd := exec.Command("make", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("make --question failed unexpectedly: %v, output: %s", err, string(out))
	}
	return exitErr.ExitCode()
}

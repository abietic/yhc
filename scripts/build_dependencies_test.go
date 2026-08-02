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

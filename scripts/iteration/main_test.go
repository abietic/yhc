package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeSliceResolver struct {
	result *SliceRef
	err    error
	calls  []string
}

func (resolver *fakeSliceResolver) Resolve(_ context.Context, id string) (*SliceRef, error) {
	resolver.calls = append(resolver.calls, id)
	return cloneSliceRef(resolver.result), resolver.err
}

func TestRunPlanDefaultsToOriginMasterAndMarkdown(t *testing.T) {
	deps, git, _ := testRunDependencies(t)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"plan"}, &stdout, &stderr, deps); code != 0 {
		t.Fatalf("run(plan) = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "# Change Plan") {
		t.Fatalf("plan output = %q", stdout.String())
	}
	if git.mergeLeft != "origin/master" || git.resolveCalls[0] != "HEAD" {
		t.Fatalf("default git inputs = merge left %q, resolve calls %v", git.mergeLeft, git.resolveCalls)
	}
}

func TestRunPlanJSONUsesLockedSchema(t *testing.T) {
	deps, _, _ := testRunDependencies(t)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--format", "json", "plan"}, &stdout, &stderr, deps); code != 0 {
		t.Fatalf("run(plan json) = %d, stderr = %q", code, stderr.String())
	}
	var plan Plan
	if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.SchemaVersion != 1 || plan.PolicyVersion != 1 || len(plan.Changed) != 1 {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestRunEvidenceLoadsPersistedStateWithoutExecutingGates(t *testing.T) {
	deps, git, _ := testRunDependencies(t)
	git.nameStatus = []byte("M\x00scripts/tool.go\x00")
	runner := &recordingTargetRunner{}
	deps.runnerFactory = func(Plan) TargetRunner { return runner }
	var verifyOutput, verifyError bytes.Buffer
	if code := run([]string{"--format", "json", "verify", "--level", "focused"}, &verifyOutput, &verifyError, deps); code != 0 {
		t.Fatalf("run(verify focused) = %d, stderr = %q", code, verifyError.String())
	}
	executed := len(runner.calls)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"--format", "json", "evidence"}, &stdout, &stderr, deps); code != 0 {
		t.Fatalf("run(evidence) = %d, stderr = %q", code, stderr.String())
	}
	evidence, err := decodeEvidence(bytes.NewReader(stdout.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if evidence.State != "focused_verified" || len(evidence.Gates) == 0 {
		t.Fatalf("evidence = %#v", evidence)
	}
	for _, gate := range evidence.Gates {
		if gate.Status != GatePass {
			t.Fatalf("persisted evidence gate = %#v", gate)
		}
	}
	if len(runner.calls) != executed {
		t.Fatalf("evidence executed gates: before %d, after %d", executed, len(runner.calls))
	}
}

func TestRunExplicitHeadUsesCommittedComparison(t *testing.T) {
	deps, git, _ := testRunDependencies(t)
	git.resolved["feature"] = strings.Repeat("d", 40)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--head", "feature", "plan"}, &stdout, &stderr, deps); code != 0 {
		t.Fatalf("run(--head) = %d, stderr = %q", code, stderr.String())
	}
	if git.nameStatusHead != strings.Repeat("d", 40) || git.untrackedCalls != 0 {
		t.Fatalf("explicit head comparison = %q, untracked calls %d", git.nameStatusHead, git.untrackedCalls)
	}
}

func TestRunSliceIDResolvesExactlyOnce(t *testing.T) {
	deps, _, slices := testRunDependencies(t)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--slice-id", "P1.0", "--format", "json", "plan"}, &stdout, &stderr, deps); code != 0 {
		t.Fatalf("run(--slice-id) = %d, stderr = %q", code, stderr.String())
	}
	if !reflectStrings(slices.calls, []string{"P1.0"}) {
		t.Fatalf("slice calls = %v", slices.calls)
	}
}

func TestRunPolicyCheckUsesInjectedTrackedFiles(t *testing.T) {
	deps, git, _ := testRunDependencies(t)
	deps.trackedFiles = func(context.Context) ([]string, error) {
		return []string{"Makefile", "scripts/tool.go"}, nil
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"policy-check"}, &stdout, &stderr, deps); code != 0 {
		t.Fatalf("run(policy-check) = %d, stderr = %q", code, stderr.String())
	}
	if stdout.Len() != 0 || len(git.resolveCalls) != 0 {
		t.Fatalf("policy-check output = %q, git calls = %v", stdout.String(), git.resolveCalls)
	}

	deps.trackedFiles = func(context.Context) ([]string, error) {
		return []string{"Makefile", "unknown/file.xyz"}, nil
	}
	if code := run([]string{"policy-check"}, &stdout, &stderr, deps); code != 1 ||
		!strings.Contains(stderr.String(), "unknown/file.xyz") {
		t.Fatalf("run(policy-check unknown) = %d, stderr = %q", code, stderr.String())
	}
}

func TestRunUsageErrorsReturnTwo(t *testing.T) {
	for _, args := range [][]string{
		{"unknown"},
		{"--format", "yaml", "plan"},
		{"plan", "extra"},
		{"policy-check", "extra"},
		{"verify"},
		{"verify", "--level", "deep"},
	} {
		deps, _, _ := testRunDependencies(t)
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr, deps); code != 2 {
			t.Errorf("run(%v) = %d, stderr = %q", args, code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("run(%v) wrote partial stdout %q", args, stdout.String())
		}
	}
}

func TestRunVerifyFocusedPersistsAndRendersEvidence(t *testing.T) {
	deps, git, _ := testRunDependencies(t)
	git.nameStatus = []byte("M\x00scripts/tool.go\x00")
	runner := &recordingTargetRunner{}
	deps.runnerFactory = func(Plan) TargetRunner { return runner }
	deps.storeFactory = func(root string) EvidenceStore { return newFileEvidenceStore(root) }

	var stdout, stderr bytes.Buffer
	code := run([]string{"--format", "json", "verify", "--level", "focused"}, &stdout, &stderr, deps)
	if code != 0 {
		t.Fatalf("run(verify focused) = %d, stderr = %q", code, stderr.String())
	}
	evidence, err := decodeEvidence(bytes.NewReader(stdout.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if evidence.State != "focused_verified" {
		t.Fatalf("evidence state = %q, want focused_verified", evidence.State)
	}
	if !reflectStrings(runner.calls, []string{"focused/tooling"}) {
		t.Fatalf("runner calls = %v", runner.calls)
	}
}

func TestRunVerifyRequiresFactories(t *testing.T) {
	deps, _, _ := testRunDependencies(t)
	deps.runnerFactory = nil
	deps.storeFactory = nil
	assertRunFailure(t, []string{"verify", "--level", "focused"}, deps)
}

func TestRunEvidenceRequiresStoreFactory(t *testing.T) {
	deps, _, _ := testRunDependencies(t)
	deps.storeFactory = nil
	assertRunFailure(t, []string{"evidence"}, deps)
}

func TestRunOperationalFailuresReturnOneWithoutPartialOutput(t *testing.T) {
	t.Run("policy", func(t *testing.T) {
		deps, _, _ := testRunDependencies(t)
		assertRunFailure(t, []string{"--policy", "missing.yaml", "plan"}, deps)
	})
	t.Run("git", func(t *testing.T) {
		deps, git, _ := testRunDependencies(t)
		git.resolveErr = errors.New("unavailable")
		assertRunFailure(t, []string{"plan"}, deps)
	})
	t.Run("slice", func(t *testing.T) {
		deps, _, slices := testRunDependencies(t)
		slices.err = errors.New("not executable")
		assertRunFailure(t, []string{"--slice-id", "P1.0", "plan"}, deps)
	})
	t.Run("classification", func(t *testing.T) {
		deps, git, _ := testRunDependencies(t)
		git.nameStatus = []byte("M\x00unknown/file.xyz\x00")
		assertRunFailure(t, []string{"plan"}, deps)
	})
}

func assertRunFailure(t *testing.T, args []string, deps dependencies) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr, deps); code != 1 {
		t.Fatalf("run(%v) = %d, stderr = %q", args, code, stderr.String())
	}
	if stdout.Len() != 0 || strings.Count(strings.TrimSpace(stderr.String()), "\n") != 0 {
		t.Fatalf("run(%v) stdout = %q, stderr = %q", args, stdout.String(), stderr.String())
	}
}

func testRunDependencies(t *testing.T) (dependencies, *fakeGitSource, *fakeSliceResolver) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "quality"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "quality", "iteration.yaml"), []byte(validPolicyYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Makefile"), []byte("test:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "owner.md"), []byte("# Owner\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git := &fakeGitSource{
		resolved:       map[string]string{"HEAD": strings.Repeat("b", 40)},
		mergeBase:      strings.Repeat("a", 40),
		nameStatus:     []byte("M\x00Makefile\x00"),
		binaryDiff:     []byte("patch"),
		untrackedCount: 0,
		trackedClean:   true,
	}
	slices := &fakeSliceResolver{result: &SliceRef{
		ID: "P1.0", State: "ready", Contract: "plans/p1.md", Outcome: "Ship P1.",
	}}
	return dependencies{
		git:          git,
		slices:       slices,
		root:         root,
		storeFactory: func(string) EvidenceStore { return newFileEvidenceStore(root) },
		openRoot: func(string) (*os.Root, error) {
			return os.OpenRoot(root)
		},
		goos: "linux",
		trackedFiles: func(context.Context) ([]string, error) {
			return []string{"Makefile", "scripts/tool.go"}, nil
		},
	}, git, slices
}

func reflectStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

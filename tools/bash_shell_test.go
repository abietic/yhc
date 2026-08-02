package tools

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/containment"
)

func TestShellManagerTimeoutRetiresShellAndRecovers(t *testing.T) {
	mgr := NewShellManager()
	t.Cleanup(func() { _ = mgr.KillAll() })

	original, err := mgr.GetOrCreate("")
	if err != nil {
		t.Fatal(err)
		return
	}

	start := time.Now()
	result, err := mgr.Execute(context.Background(), "", "sleep 10", 50*time.Millisecond)
	if err != nil {
		t.Fatalf("timed command failed: %v", err)
		return
	}
	if !result.TimedOut || result.Canceled {
		t.Fatalf("unexpected cancellation flags: timed_out=%v canceled=%v", result.TimedOut, result.Canceled)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timeout retirement took too long: %v", time.Since(start))
	}

	commands := []string{"true", "echo recovered", "pwd", "sleep 0.01"}
	for _, command := range commands {
		assertShellCommandCompletes(t, mgr, command)
	}

	replacement, err := mgr.GetOrCreate("")
	if err != nil {
		t.Fatal(err)
		return
	}
	if replacement == original {
		t.Fatal("timed-out shell was reused")
	}
}

func TestShellManagerContextCancellationRetiresShell(t *testing.T) {
	mgr := NewShellManager()
	t.Cleanup(func() { _ = mgr.KillAll() })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := mgr.Execute(ctx, "", "sleep 10", 10*time.Second)
	if err != nil {
		t.Fatalf("canceled command failed: %v", err)
		return
	}
	if result.TimedOut || !result.Canceled {
		t.Fatalf("unexpected cancellation flags: timed_out=%v canceled=%v", result.TimedOut, result.Canceled)
	}
	if !strings.Contains(result.Stdout, "canceled") {
		t.Fatalf("cancellation result was mislabeled: %q", result.Stdout)
	}

	assertShellCommandCompletes(t, mgr, "echo after-cancel")
}

func TestShellManagerRepeatedTimeoutRecovery(t *testing.T) {
	mgr := NewShellManager()
	t.Cleanup(func() { _ = mgr.KillAll() })

	for i := 0; i < 5; i++ {
		result, err := mgr.Execute(context.Background(), "", "sleep 10", 30*time.Millisecond)
		if err != nil {
			t.Fatalf("cycle %d timeout failed: %v", i, err)
			return
		}
		if !result.TimedOut {
			t.Fatalf("cycle %d did not time out", i)
		}
		assertShellCommandCompletes(t, mgr, "echo cycle-recovered")
	}
}

func TestShellManagerWaitingCallerUsesReplacementShell(t *testing.T) {
	mgr := NewShellManager()
	t.Cleanup(func() { _ = mgr.KillAll() })

	timedOut := make(chan error, 1)
	go func() {
		result, err := mgr.Execute(context.Background(), "", "sleep 10", 100*time.Millisecond)
		if err == nil && !result.TimedOut {
			err = context.DeadlineExceeded
		}
		timedOut <- err
	}()

	time.Sleep(20 * time.Millisecond)
	recovered := make(chan error, 1)
	go func() {
		result, err := mgr.Execute(context.Background(), "", "echo concurrent-recovery", time.Second)
		if err == nil && !strings.Contains(result.Stdout, "concurrent-recovery") {
			err = context.Canceled
		}
		recovered <- err
	}()

	if err := <-timedOut; err != nil {
		t.Fatalf("timed command failed: %v", err)
		return
	}
	select {
	case err := <-recovered:
		if err != nil {
			t.Fatalf("waiting caller did not recover: %v", err)
			return
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiting caller hung on retired shell")
	}
}

func TestShellManagerSuccessfulCommandsReuseShell(t *testing.T) {
	mgr := NewShellManager()
	t.Cleanup(func() { _ = mgr.KillAll() })

	before, err := mgr.GetOrCreate("")
	if err != nil {
		t.Fatal(err)
		return
	}
	assertShellCommandCompletes(t, mgr, "export EINO_BASH_REUSE=preserved")
	result, err := mgr.Execute(context.Background(), "", "echo \"$EINO_BASH_REUSE\"", time.Second)
	if err != nil {
		t.Fatal(err)
		return
	}
	if result.Stdout != "preserved" {
		t.Fatalf("persistent state was not preserved: %q", result.Stdout)
	}
	after, err := mgr.GetOrCreate("")
	if err != nil {
		t.Fatal(err)
		return
	}
	if after != before {
		t.Fatal("successful command replaced the persistent shell")
	}
}

func TestP420ShellPinsPolicyBeforeSpawnAndRejectsLateReplacement(t *testing.T) {
	cwd := t.TempDir()
	policy := containment.DisabledCompatibilitySnapshot(cwd, containment.EntrypointHeadless)
	mgr := NewShellManagerWithExecutionPolicy(policy)
	t.Cleanup(func() { _ = mgr.KillAll() })
	shell, err := mgr.GetOrCreateAt("p42", cwd)
	if err != nil {
		t.Fatal(err)
	}
	if shell.ExecutionPolicyDigest() != policy.Digest() || mgr.ExecutionPolicyDigest() != policy.Digest() {
		t.Fatalf("shell policy=%q manager=%q want=%q", shell.ExecutionPolicyDigest(), mgr.ExecutionPolicyDigest(), policy.Digest())
	}
	replacement := containment.DisabledCompatibilitySnapshot(cwd, containment.EntrypointPlain)
	if err := mgr.BindExecutionPolicy(replacement); err == nil {
		t.Fatal("late shell execution policy replacement succeeded")
	}
	ctx := containment.WithSnapshot(context.Background(), replacement)
	if _, err := mgr.ExecuteAt(ctx, "p42", cwd, "true", time.Second); err == nil {
		t.Fatal("mismatched dispatch policy reached the pinned shell")
	}
}

func TestP420ShellFirstSpawnCannotRacePolicyBinding(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("persistent shell assertions require bash")
	}
	cwd := t.TempDir()
	first := containment.DisabledCompatibilitySnapshot(cwd, containment.EntrypointHeadless)
	second := containment.DisabledCompatibilitySnapshot(cwd, containment.EntrypointPlain)
	mgr := NewShellManager()
	t.Cleanup(func() { _ = mgr.KillAll() })

	reachedCommitGap := make(chan struct{})
	releaseCommitGap := make(chan struct{})
	mgr.beforeFirstPolicyCommitForTest = func() {
		close(reachedCommitGap)
		<-releaseCommitGap
	}

	firstResult := make(chan error, 1)
	go func() {
		_, err := mgr.getOrCreateAt("first", cwd, first)
		firstResult <- err
	}()
	select {
	case <-reachedCommitGap:
	case <-time.After(time.Second):
		t.Fatal("first spawn did not reach the policy commit barrier")
	}
	if err := mgr.BindExecutionPolicy(second); err != nil {
		t.Fatalf("concurrent root bind failed: %v", err)
	}
	close(releaseCommitGap)
	select {
	case err := <-firstResult:
		if err == nil || !strings.Contains(err.Error(), "execution policy mismatch") {
			t.Fatalf("racing first spawn error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("racing first spawn did not return")
	}

	mgr.mu.RLock()
	spawned := len(mgr.shells)
	mgr.mu.RUnlock()
	if spawned != 0 {
		t.Fatalf("mismatched first policy spawned %d shells", spawned)
	}
	mgr.beforeFirstPolicyCommitForTest = nil
	shell, err := mgr.getOrCreateAt("second", cwd, second)
	if err != nil {
		t.Fatal(err)
	}
	if shell.ExecutionPolicyDigest() != second.Digest() ||
		mgr.ExecutionPolicyDigest() != second.Digest() {
		t.Fatalf(
			"winning policy shell=%q manager=%q want=%q",
			shell.ExecutionPolicyDigest(),
			mgr.ExecutionPolicyDigest(),
			second.Digest(),
		)
	}
}

func assertShellCommandCompletes(t *testing.T, mgr *ShellManager, command string) {
	t.Helper()
	start := time.Now()
	result, err := mgr.Execute(context.Background(), "", command, time.Second)
	if err != nil {
		t.Fatalf("command %q failed: %v", command, err)
		return
	}
	if result.TimedOut || result.Canceled || result.ExitCode != 0 {
		t.Fatalf("command %q did not complete: %+v", command, result)
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("command %q completed too slowly: %v", command, time.Since(start))
	}
}

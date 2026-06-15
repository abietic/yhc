package tools

import (
	"context"
	"strings"
	"testing"
	"time"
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

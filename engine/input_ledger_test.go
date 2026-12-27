package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeInputLedgerCloseSerializesFirstWrite(t *testing.T) {
	cfg := RuntimeInputCoordinatorConfig{SessionID: "race", Path: filepath.Join(t.TempDir(), "new", "inputs.json")}
	open := func() *RuntimeInputCoordinator {
		c, err := NewRuntimeInputCoordinator(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	closing, other := open(), open()
	lock, err := closing.takeClosingLease()
	if err != nil || lock == nil {
		t.Fatalf("closing without an existing ledger: lock=%v err=%v", lock, err)
	}
	defer lock.Close()
	if _, err := other.Enqueue(runtimePromptTestItem("stale", RuntimePriorityNext, false)); !errors.Is(err, errRuntimeInputChanged) {
		t.Fatalf("first ledger writer crossed the closing checkpoint: %v", err)
	}
	lock.Close()
	if _, err := open().Enqueue(runtimePromptTestItem("fresh", RuntimePriorityNext, false)); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeInputLedgerOnlyOneWriterCommitsARevision(t *testing.T) {
	cfg := RuntimeInputCoordinatorConfig{SessionID: "race", Path: filepath.Join(t.TempDir(), "inputs.json")}
	open := func() *RuntimeInputCoordinator {
		c, err := NewRuntimeInputCoordinator(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	first, second := open(), open()
	start := make(chan struct{})
	done := make(chan error, 2)
	for id, c := range map[string]*RuntimeInputCoordinator{"left": first, "right": second} {
		go func() {
			<-start
			_, err := c.Enqueue(runtimePromptTestItem(id, RuntimePriorityNext, false))
			done <- err
		}()
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil && !errors.Is(err, errRuntimeInputChanged) {
			t.Fatal(err)
		}
	}
	if first.stale.Load() == second.stale.Load() {
		t.Fatal("exactly one writer must lose the revision")
	}
	current := open()
	if got := current.Snapshot(current.scope); len(got) != 1 || current.Revision() != 1 {
		t.Fatalf("committed inputs = %v at revision %d", got, current.Revision())
	}
	if _, err := current.Enqueue(runtimePromptTestItem("fresh", RuntimePriorityNext, false)); err != nil {
		t.Fatalf("reloaded writer cannot continue: %v", err)
	}
}

func TestGraphDecisionStaleClaimCannotDispatch(t *testing.T) {
	q, calls, item := pendingGraphBatch(t)
	path := q.inputCoordinator.path
	// A newly opened host has already reclaimed the processing item.
	current, err := NewRuntimeInputCoordinator(RuntimeInputCoordinatorConfig{
		SessionID: item.Scope.SessionID, ThreadID: item.Scope.ThreadID, Path: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	events, _ := q.SubmitRuntimeItem(t.Context(), item)
	got := collectGraphHITLEvents(events)
	if got.terminal == nil || !errors.Is(got.terminal.Err, errRuntimeInputChanged) || calls.Load() != 0 {
		t.Fatalf("stale dispatch: terminal=%+v calls=%d", got.terminal, calls.Load())
	}
	q.Close()
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("stale writer replaced current ledger: %v", err)
	}
	if _, ok, err := current.claimByID(item.ID); err != nil || !ok {
		t.Fatalf("current writer cannot recover claim: ok=%t err=%v", ok, err)
	}
}

func TestRuntimeInputLedgerRejectsReplacementWithSameRevision(t *testing.T) {
	q, _, item := pendingGraphBatch(t)
	c := q.inputCoordinator
	original, err := os.ReadFile(c.path)
	if err != nil {
		t.Fatal(err)
	}
	// A restored copy can reuse the revision counter for different content.
	replaced := bytes.Replace(original, []byte(`"state": "processing"`), []byte(`"state": "dispatching"`), 1)
	if bytes.Equal(original, replaced) {
		t.Fatal("missing processing decision")
	}
	if err := os.WriteFile(c.path, replaced, 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Release(item.ID); ok || !errors.Is(err, ErrToolExecutionUncertain) {
		t.Fatalf("replaced ledger released: %t, %v", ok, err)
	}
	if got, err := os.ReadFile(c.path); err != nil || !bytes.Equal(got, replaced) {
		t.Fatalf("release overwrote dispatch evidence: %v", err)
	}
}

func TestRuntimeInputLedgerRejectsUnsafeLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inputs.json")
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path+".lock"); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	c, err := NewRuntimeInputCoordinator(RuntimeInputCoordinatorConfig{SessionID: "test", Path: path}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Enqueue(runtimePromptTestItem("text", RuntimePriorityNext, false)); err == nil {
		t.Fatal("symlinked lock accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("ledger committed without a safe lock: %v", err)
	}
}

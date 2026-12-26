package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
)

// Both permissions must be collected before the first hook or tool runs.
func pendingGraphBatch(t *testing.T) (*QueryEngine, *atomic.Int32, RuntimeItem) {
	t.Helper()
	q, count := newP501ProjectGraphCancellationEngine(t, "dispatch")
	events, _ := q.SubmitMessage(t.Context(), "run both")
	for _, id := range []string{"cancel-a", "cancel-b"} {
		got := collectGraphHITLEvents(events)
		if got.terminal == nil || got.terminal.Reason != TerminalWaitingInput ||
			got.request == nil || got.request.ToolUseID != id || count.Load() != 0 {
			t.Fatalf("waiting for %q: terminal=%+v request=%+v tools=%d", id, got.terminal, got.request, count.Load())
		}
		resolveAndClaimGraphDecision(t, q, id)
		if id == "cancel-a" {
			events, _ = q.SubmitRuntimeItem(t.Context(), mustClaimGraphDecision(t, q))
		}
	}
	return q, count, mustClaimGraphDecision(t, q)
}

func TestGraphDecisionRequiresExactClaimBeforeResuming(t *testing.T) {
	q, count, item := pendingGraphBatch(t)
	c := q.inputCoordinator
	if ok, err := c.Release(item.ID); err != nil || !ok {
		t.Fatalf("release before submission: %t, %v", ok, err)
	}
	if _, ok, err := c.ClaimNextIdle(item.Scope); err != nil || ok {
		t.Fatalf("idle queue claimed graph decision: %t, %v", ok, err)
	}
	if got, err := c.ClaimSafePoint(item.Scope, true, true); err != nil || len(got) != 0 {
		t.Fatalf("safe point claimed graph decision: %v, %v", got, err)
	}
	reject := func(copy RuntimeItem) {
		t.Helper()
		events, _ := q.SubmitRuntimeItem(t.Context(), copy)
		got := collectGraphHITLEvents(events)
		if got.terminal == nil || got.terminal.Reason != TerminalPersistenceError || count.Load() != 0 {
			t.Fatalf("unauthorized submission: terminal=%+v tools=%d", got.terminal, count.Load())
		}
	}
	reject(item)
	item = mustClaimGraphDecision(t, q)
	altered := cloneRuntimeItem(item)
	altered.PermissionDecision.Result.Decision = PermissionDeny
	reject(altered)
	altered = cloneRuntimeItem(item)
	altered.ID = "unrelated"
	reject(altered)

	var before atomic.Int32
	q.config.HookExecutor.RegisterPreTool(func(context.Context, string, string, map[string]any) *hooks.PreToolHookResult {
		before.Add(1)
		ledger, err := loadRuntimeInputEnvelope(c.path)
		if err != nil || len(ledger.Items) != 1 || ledger.Items[0].ID != item.ID || ledger.Items[0].State != RuntimeItemDispatching {
			t.Errorf("pre-tool hook ran without durable dispatch: %v, err=%v", ledger.Items, err)
		}
		if ok, err := c.Release(item.ID); ok || err != nil {
			t.Errorf("release during dispatch: %t, %v", ok, err)
		}
		if _, pending := q.PendingProjectGraphPermissionRequest(); pending ||
			q.ResolvePermissionInteraction(item.PermissionDecision.RequestID, item.PermissionDecision.Result) {
			t.Error("dispatching decision became actionable")
		}
		late, _ := q.SubmitRuntimeItem(t.Context(), item)
		got := collectGraphHITLEvents(late)
		if got.terminal == nil || got.terminal.Reason != TerminalPersistenceError {
			t.Errorf("duplicate submission during hook: %+v", got.terminal)
		}
		return nil
	})
	events, _ := q.SubmitRuntimeItem(t.Context(), item)
	got := collectGraphHITLEvents(events)
	if got.terminal == nil || got.terminal.Reason != TerminalCompleted || count.Load() != 2 || before.Load() != 2 {
		t.Fatalf("terminal=%+v tools=%d hooks=%d", got.terminal, count.Load(), before.Load())
	}
	ledger, err := loadRuntimeInputEnvelope(c.path)
	if err != nil || len(ledger.Items) != 0 {
		t.Fatalf("completed decision still present: %v, %v", ledger.Items, err)
	}
}

func TestGraphDecisionInterruptedWhileCollectingBatch(t *testing.T) {
	q, calls := newP501ProjectGraphCancellationEngine(t, "collect")
	events, _ := q.SubmitMessage(t.Context(), "run both")
	if first := collectGraphHITLEvents(events); first.request == nil || first.request.ToolUseID != "cancel-a" {
		t.Fatal("missing first request")
	}
	resolveAndClaimGraphDecision(t, q, "cancel-a")
	item := mustClaimGraphDecision(t, q)
	path := q.inputCoordinator.path
	claim, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	events, _ = q.SubmitRuntimeItem(t.Context(), item)
	if second := collectGraphHITLEvents(events); second.request == nil || second.request.ToolUseID != "cancel-b" || calls.Load() != 0 {
		t.Fatal("batch did not stop for the next approval")
	}
	id := q.SessionID()
	cfg := QueryEngineConfig{CWD: q.GetCWD(), TranscriptDir: filepath.Dir(path), PermissionPrompt: q.config.PermissionPrompt}
	q.Close()

	// Recreate the on-disk cut between saving interrupt B and settling A.
	if err := os.WriteFile(path, claim, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bootstrapID := range []string{"empty", id} {
		cfg.SessionID = bootstrapID
		host, err := OpenQueryEngine(cfg)
		if err != nil {
			t.Fatal(err)
		}
		_, err = host.ResumeSession(t.Context(), id)
		if !errors.Is(err, errGraphDecisionUnbound) {
			t.Errorf("bootstrap %s: %v", bootstrapID, err)
		}
		if _, pending := host.PendingProjectGraphPermissionRequest(); pending {
			t.Error("exposed an unanswerable prompt")
		}
		host.Close()
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, claim) {
			t.Fatalf("unmatched decision rewritten: %v", err)
		}
	}
}

func TestGraphDecisionLedgerFailure(t *testing.T) {
	for _, phase := range []string{"dispatch", "settlement"} {
		t.Run(phase, func(t *testing.T) {
			q, count, item := pendingGraphBatch(t)
			c := q.inputCoordinator
			path := c.path
			// The ledger is a regular file. Using it as a parent fails even
			// for privileged test runners, without destroying the last write.
			failWrites := func() {
				c.mu.Lock()
				c.path = filepath.Join(path, "unwritable")
				c.mu.Unlock()
			}
			if phase == "dispatch" {
				failWrites()
			}
			var before atomic.Int32
			q.config.HookExecutor.RegisterPreTool(func(context.Context, string, string, map[string]any) *hooks.PreToolHookResult {
				before.Add(1)
				failWrites()
				return nil
			})
			events, _ := q.SubmitRuntimeItem(t.Context(), item)
			got := collectGraphHITLEvents(events)
			if got.terminal == nil || got.terminal.Reason != TerminalPersistenceError || got.terminal.Err == nil {
				t.Fatalf("ledger failure terminal=%+v", got.terminal)
			}
			if _, ok, err := q.ClaimNextRuntimeItem(); err == nil || ok {
				t.Fatalf("claim after failed commit: ok=%t err=%v", ok, err)
			}
			reopened, err := NewRuntimeInputCoordinator(RuntimeInputCoordinatorConfig{
				SessionID: item.Scope.SessionID, ThreadID: item.Scope.ThreadID, Path: path,
			}, nil)
			if phase == "settlement" {
				if count.Load() != 2 || before.Load() != 2 || !errors.Is(err, ErrToolExecutionUncertain) {
					t.Fatalf("failed settlement: tools=%d hooks=%d recovery=%v", count.Load(), before.Load(), err)
				}
				return
			}
			if !errors.Is(got.terminal.Err, errGraphDispatchNotRecorded) || count.Load() != 0 || before.Load() != 0 {
				t.Fatalf("failed dispatch: tools=%d hooks=%d terminal=%+v", count.Load(), before.Load(), got.terminal)
			}
			if _, ok := q.projectGraphCheckpoint.ActiveInterrupt(); !ok || err != nil {
				t.Fatalf("lost resumable interrupt: active=%t err=%v", ok, err)
			}
			if got := reopened.Snapshot(item.Scope); len(got) != 1 || got[0].ID != item.ID {
				t.Fatalf("unstarted decision was lost: %v", got)
			}
		})
	}
}

func TestGraphDecisionRecoveryKeepsUncertainLedgerIntact(t *testing.T) {
	q, _, claim := pendingGraphBatch(t)
	for _, tc := range []struct {
		name    string
		version int
		state   RuntimeItemState
	}{
		{"legacy-pending", 1, RuntimeItemPending},
		{"legacy-processing", 1, RuntimeItemProcessing},
		{"unsettled", projectGraphHITLDecisionVersion, RuntimeItemDispatching},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := cloneRuntimeItem(claim)
			item.PermissionDecision.Version = tc.version
			item.State = tc.state
			path := filepath.Join(t.TempDir(), "inputs.json")
			data, err := json.Marshal(runtimeInputEnvelope{
				Version: runtimeInputEnvelopeVersion, NextSequence: item.Sequence, Items: []RuntimeItem{item},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, staged := range []bool{false, true} {
				cfg := RuntimeInputCoordinatorConfig{
					SessionID: q.SessionID(), ThreadID: item.Scope.ThreadID,
					Path: path, DeferRecoveryPersistence: staged,
				}
				// Even a matching generic prompt receipt cannot settle a tool.
				if _, err := NewRuntimeInputCoordinator(cfg, map[string]struct{}{item.ID: {}}); !errors.Is(err, ErrToolExecutionUncertain) {
					t.Fatalf("staged=%t: %v", staged, err)
				}
				if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
					t.Fatalf("rewrote ledger during review: %v", err)
				}
			}
		})
	}
}

func TestGraphDecisionBootstrapCannotBypassBlockedResume(t *testing.T) {
	q, _, item := pendingGraphBatch(t)
	if err := q.reserveGraphDecision(item); err != nil {
		t.Fatal(err)
	}
	active, _ := q.projectGraphCheckpoint.ActiveInterrupt()
	if err := q.inputCoordinator.beginGraphDispatch(active, *item.PermissionDecision); err != nil {
		t.Fatal(err)
	}
	path := q.transcript.Path()
	cfg := QueryEngineConfig{
		CWD: q.GetCWD(), SessionID: q.SessionID(), TranscriptDir: filepath.Dir(path),
		CommandEntrypoint: commands.EntrypointAppServer, PermissionPrompt: q.config.PermissionPrompt,
	}
	q.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The desktop factory opens the target ID and then explicitly resumes it.
	host, err := OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	if _, err := host.ResumeSession(t.Context(), cfg.SessionID); !errors.Is(err, ErrToolExecutionUncertain) {
		t.Fatalf("desktop resume: %v", err)
	}
	if _, ok := host.PendingProjectGraphPermissionRequest(); ok ||
		host.ResolvePermissionInteraction(active.RequestID, item.PermissionDecision.Result) {
		t.Fatal("bootstrap exposed the previous approval")
	}
	if _, ok, err := host.ClaimNextRuntimeItem(); ok || !errors.Is(err, ErrToolExecutionUncertain) {
		t.Fatalf("bootstrap claim: ok=%t err=%v", ok, err)
	}
	events, _ := host.SubmitRuntimeItem(t.Context(), item)
	if got := collectGraphHITLEvents(events); got.terminal == nil || !errors.Is(got.terminal.Err, ErrToolExecutionUncertain) {
		t.Fatalf("late decision: %+v", got.terminal)
	}
	events, _ = host.SubmitMessage(t.Context(), "continue")
	if got := collectGraphHITLEvents(events); got.terminal == nil || !errors.Is(got.terminal.Err, ErrToolExecutionUncertain) {
		t.Fatalf("bootstrap prompt: %+v", got.terminal)
	}
	host.Close()
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("rejected activation rewrote source transcript: %v", err)
	}
}

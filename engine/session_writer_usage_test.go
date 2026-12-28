package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

// A background child can outlive the root turn's lease. A new owner may
// already have recovered its pending usage or changed the session controls.
func TestSessionWriterLateUsage(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		backend, cut := os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"), os.Getenv("YHC_TEST_GOAL_GRAPH_CUT")
		stage := os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE")
		model := &canonicalScriptModel{}
		config := sessionWriterConfig(t, dir, backend, model, tools.NewRegistry())
		config.SessionID = "late-reader"
		eng := NewQueryEngine(config)
		defer eng.Close()
		resumed, err := eng.ResumeSession(t.Context(), goalGraphSession)
		if err != nil {
			t.Fatal(err)
		}
		if model.callCount != 0 {
			t.Fatal("recovery dispatched a request")
		}
		if stage == "edit" {
			if cut == "admit" {
				if _, err := eng.goalService.setBudget(50); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err := eng.SetPermissionMode(permission.ModePlan); err != nil {
				t.Fatal(err)
			}
			rec := eng.GetTranscript()
			switch cut {
			case "replaced":
				meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, rec))
				meta.GoalState.PendingUsageAdmission.ProviderCallID = "a-new-call"
				if err := session.WriteSessionMetadata(rec, meta); err != nil {
					t.Fatal(err)
				}
				if err := rec.Flush(); err != nil {
					t.Fatal(err)
				}
			case "duplicate", "conflict":
				receipt := p242bGoalUsageRecordForAdmission(eng.goalService.snapshot().PendingUsageAdmission, lateUsageTokens(cut))
				if err := rec.RecordGoalUsage(receipt); err != nil {
					t.Fatal(err)
				}
			}
			return
		}
		state := eng.goalService.snapshot()
		if state == nil || (cut != "unchanged" && cut != "admit" && resumed.Metadata.PermissionMode != string(permission.ModePlan)) {
			t.Fatalf("late callback replaced the new owner: mode=%s, goal=%v", resumed.Metadata.PermissionMode, state != nil)
		}
		records := sessionWriterProjection(t, eng.GetTranscript()).GoalUsageRecords
		switch cut {
		case "record", "unchanged", "duplicate", "conflict":
			if len(records) != 1 || state.TokensUsed != lateUsageTokens(cut) || state.UsageLedgerRevision != 1 || state.PendingUsageAdmission != nil || (cut != "unchanged" && state.Status != goalStatusPaused) {
				t.Fatalf("late usage: records=%d tokens=%d ledger=%d status=%s pending=%t", len(records), state.TokensUsed, state.UsageLedgerRevision, state.Status, state.PendingUsageAdmission != nil)
			}
		case "admit":
			if state.TokenBudget == nil || *state.TokenBudget != 50 || state.PendingUsageAdmission != nil || len(records) != 0 {
				t.Fatal("stale reporter changed the budget or admitted a call")
			}
		default:
			if state.Status != goalStatusUsageLimited || state.PendingUsageAdmission == nil || state.TokensUsed != 0 || len(records) != 0 {
				t.Fatal("unverified usage was cleared or charged")
			}
		}
		return
	}
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, cut := range []string{"admit", "record", "release", "ambiguous", "replaced", "duplicate", "conflict", "unchanged"} {
				t.Run(cut, func(t *testing.T) { testLateUsage(t, backend, cut) })
			}
		})
	}
}

func lateUsageTokens(cut string) uint64 {
	if cut == "conflict" {
		return 11
	}
	return 25
}

func testLateUsage(t *testing.T, backend, cut string) {
	t.Helper()
	dir := t.TempDir()
	config := sessionWriterConfig(t, dir, backend, &canonicalScriptModel{}, tools.NewRegistry())
	eng := NewQueryEngine(config)
	t.Cleanup(eng.Close)
	events, _ := eng.SubmitMessage(t.Context(), "seed")
	if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted {
		t.Fatal(terminal)
	}
	budget := uint64(100)
	if _, err := eng.goalService.create(goalCreateRequest{Objective: "settle late usage", TokenBudget: &budget}); err != nil {
		t.Fatal(err)
	}
	emitter := beginP242aGoalTurn(t, eng, make(chan QueryEvent, 16), "root-turn", false, eng.goalUsageNow())
	t.Cleanup(emitter.Close)
	child := eng.bindGoalUsageReporterForChild(eng.currentGoalExecutionIdentity(), goalUsageSubject{
		SessionID: "child", ThreadID: "child", AgentID: "child", AgentGeneration: 1,
	})
	admit := func() (execution.ProviderUsageCall, error) {
		return child.AdmitProviderUsage(t.Context(), execution.ProviderUsageDescriptor{LogicalRoundID: child.NewLogicalRoundID()})
	}
	var call execution.ProviderUsageCall
	var err error
	if cut != "admit" {
		call, err = admit()
		if err != nil {
			t.Fatal(err)
		}
	}
	if !emitter.Emit(QueryEvent{Type: EventTerminal, TerminalInfo: &Terminal{Reason: TerminalCompleted}}) {
		t.Fatal("root terminal failed")
	}
	eng.endPlanTurn("root-turn")
	rec := eng.GetTranscript()
	peer := func(stage string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		if backend == "sqlite" && stage != "edit" {
			if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")); err != nil {
				t.Fatal(err)
			}
		}
		if out, err := sessionWriterChild(ctx, "TestSessionWriterLateUsage", dir, backend, cut, stage).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", stage, err, out)
		}
	}
	if cut != "unchanged" {
		peer("edit")
	}
	before := session.ReadSessionMetadataFull(sessionWriterProjection(t, rec))
	switch cut {
	case "admit":
		_, err = admit()
	case "release":
		err = call.ReleaseProviderUsageBeforeDispatch()
	case "ambiguous":
		err = call.MarkProviderUsageAmbiguous(errors.New("response lost"))
	default:
		err = call.CompleteProviderUsage(&schema.TokenUsage{PromptTokens: 25, TotalTokens: 25})
	}
	if cut == "unchanged" {
		if err != nil {
			t.Fatal(err)
		}
	} else {
		after := session.ReadSessionMetadataFull(sessionWriterProjection(t, rec))
		if err == nil || !reflect.DeepEqual(before, after) {
			t.Errorf("late callback overwrote a recovered checkpoint or reported success: %v", err)
		}
	}
	eng.Close()
	peer("open")
	peer("reopen")
}

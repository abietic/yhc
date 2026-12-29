package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/notify"
	"github.com/abietic/yhc/engine/session"
)

// The handler is synchronous. Keep it in the first completion while the
// consumer acts on the terminal, without waiting for the channel to close.
type handoffNotification struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (*handoffNotification) IsSupported() bool { return true }

func (n *handoffNotification) Notify(_ context.Context, event *notify.Notification) error {
	if event.Type == notify.NotificationCompletion && n.calls.Add(1) == 1 {
		close(n.started)
		<-n.release
	}
	return nil
}

func TestTerminalHandoff(t *testing.T) {
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, next := range []string{"queued", "goal", "process"} {
				t.Run(next, func(t *testing.T) {
					if dir := sessionWriterChildDir(t); dir != "" {
						checkHandoffPeer(t, dir, backend, os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE"))
						return
					}
					runTerminalHandoff(t, t.TempDir(), backend, next)
				})
			}
		})
	}
}

func runTerminalHandoff(t *testing.T, dir, backend, next string) {
	t.Helper()
	reply := canonicalModelResponse{chunks: []*schema.Message{{
		Role: schema.Assistant, Content: "done", ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 8, CompletionTokens: 3, TotalTokens: 11}},
	}}}
	model := &canonicalScriptModel{responses: []canonicalModelResponse{reply, reply}}
	cfg := turnEndConfig(t, dir, backend, model)
	cfg.GoalCapability = &GoalCapabilityConfig{Enabled: next == "goal"}
	n := &handoffNotification{started: make(chan struct{}), release: make(chan struct{})}
	cfg.NotifyManager = notify.NewNotificationManager()
	cfg.NotifyManager.AddHandler(n)
	eng := NewQueryEngine(cfg)
	defer eng.Close()
	if next == "goal" {
		budget := uint64(22)
		if _, err := eng.goalService.create(goalCreateRequest{Objective: "use two turns", TokenBudget: &budget}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	events, admission := eng.SubmitMessage(ctx, "first")
	if admission.Reason != "" {
		t.Fatal(admission)
	}
	finish := sync.OnceFunc(func() {
		close(n.release)
		for range events {
			t.Error("event after terminal")
		}
	})
	defer finish()
	previous, last := waitHandoffTerminal(ctx, t, events, n)
	if last.SessionID != cfg.SessionID {
		t.Fatalf("session=%q, want %q", last.SessionID, cfg.SessionID)
	}
	if next == "process" {
		runPeer := func(stage string) {
			t.Helper()
			out, err := sessionWriterChild(ctx, t.Name(), dir, backend, next, stage).CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v\n%s", stage, err, out)
			}
		}
		runPeer("write")
		finish()
		eng.Close()
		if backend == "sqlite" {
			// Require recovery from the database, not the writer's projection.
			if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")); err != nil {
				t.Fatal(err)
			}
		}
		runPeer("read")
		return
	}
	checkLocalHandoff(ctx, t, eng, next, previous, last)
	if model.callCount != 2 || n.calls.Load() != 2 {
		t.Fatalf("calls=%d notifications=%d", model.callCount, n.calls.Load())
	}
}

func waitHandoffTerminal(ctx context.Context, t *testing.T, events <-chan QueryEvent, n *handoffNotification) (QueryEvent, QueryEvent) {
	t.Helper()
	var last, previous QueryEvent
read:
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("closed before terminal")
			}
			previous, last = last, event
			if event.Type == EventTerminal {
				break read
			}
		case <-ctx.Done():
			t.Fatal("terminal blocked behind completion handler")
		}
	}
	if last.TerminalInfo == nil || last.TerminalInfo.Reason != TerminalCompleted {
		t.Fatalf("first terminal=%+v", last.TerminalInfo)
	}
	select {
	case <-n.started:
	case <-ctx.Done():
		t.Fatal("notification did not start")
	}
	return previous, last
}

func checkLocalHandoff(ctx context.Context, t *testing.T, eng *QueryEngine, next string, previous, last QueryEvent) {
	t.Helper()
	var follow <-chan QueryEvent
	var admission Terminal
	if next == "goal" {
		if previous.GoalLifecycle == nil || previous.GoalLifecycle.Phase != GoalLifecycleTurnFinished || previous.Sequence+1 != last.Sequence {
			t.Fatalf("Goal before terminal=%s", previous.Type)
		}
		item, ok, err := eng.ClaimNextGoalContinuation()
		if err != nil || !ok {
			t.Fatalf("claim continuation at terminal: ok=%v err=%v", ok, err)
		}
		follow, admission = eng.SubmitGoalContinuation(ctx, item)
	} else {
		if _, err := eng.EnqueueUserInput(UserTurnInput{Prompt: "next", Delivery: PromptDeliveryNextTurn}); err != nil {
			t.Fatal(err)
		}
		item, ok, err := eng.ClaimNextRuntimeItem()
		if err != nil || !ok {
			t.Fatalf("claim at terminal: ok=%v err=%v", ok, err)
		}
		follow, admission = eng.SubmitRuntimeItem(ctx, item)
	}
	if admission.Reason != "" || admission.Err != nil {
		t.Fatalf("follow-up rejected at terminal: %+v", admission)
	}
	var terminals int
	sequence := last.Sequence
	for event := range follow {
		// Usage changes can advance the Goal projection without a stream event.
		if event.Sequence <= sequence || event.TurnID == last.TurnID || event.SessionID != last.SessionID || event.ThreadID != last.ThreadID || terminals != 0 {
			t.Errorf("follow-up identity=%+v after %d", event.RuntimeEventEnvelope, sequence)
		}
		sequence = event.Sequence
		if event.Type == EventTerminal {
			terminals++
			if event.TerminalInfo == nil || event.TerminalInfo.Reason != TerminalCompleted {
				t.Fatalf("follow-up terminal=%+v", event.TerminalInfo)
			}
		}
	}
	if terminals != 1 || eng.RuntimeStateError() != nil {
		t.Fatalf("terminals=%d reduction=%v", terminals, eng.RuntimeStateError())
	}
	loaded, err := eng.GetTranscript().LoadFull()
	if err != nil {
		t.Fatal(err)
	}
	meta := session.ReadSessionMetadataFull(loaded)
	if meta == nil || meta.Status != "completed" {
		t.Fatal("lost committed follow-up")
	}
	if next == "goal" {
		goal := meta.GoalState
		if goal == nil || goal.TokensUsed != 22 || goal.UsageLedgerRevision != 2 || len(loaded.GoalUsageRecords) != 2 || goal.LastTerminalSequence != sequence || goal.Status != string(goalStatusBudgetLimited) {
			t.Fatalf("Goal=%+v records=%d", goal, len(loaded.GoalUsageRecords))
		}
		if _, ok, err := eng.ClaimNextGoalContinuation(); err != nil || ok {
			t.Fatalf("unexpected extra continuation: ok=%v err=%v", ok, err)
		}
	}
}

func TestTerminalHandoffOrder(t *testing.T) {
	for _, tc := range submittedTurnCases {
		t.Run(string(tc.reason), func(t *testing.T) {
			eng := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
			defer eng.Close()
			events := make(chan QueryEvent, 1)
			emitter := newTurnEventEmitter(t.Context(), eng, events, "turn")
			releases := 0
			emitter.release = func() {
				releases++
				thread := eng.RuntimeSnapshot().Threads[emitter.identity.ThreadID]
				meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, eng.GetTranscript()))
				if thread.LastTerminal == nil || thread.LastTerminal.Reason != tc.reason || thread.Status != tc.status || meta == nil || meta.Status != string(tc.reason) || len(events) != 0 {
					t.Errorf("release outside checkpoint, reduction and delivery order: thread=%s terminal=%+v buffered=%d", thread.Status, thread.LastTerminal, len(events))
				}
			}
			if !emitter.Emit(QueryEvent{Type: EventTerminal, TerminalInfo: &Terminal{Reason: tc.reason}}) {
				t.Fatalf("terminal rejected: %v", eng.RuntimeStateError())
			}
			emitter.Close()
			if releases != 1 || len(events) != 1 {
				t.Fatalf("releases=%d buffered=%d", releases, len(events))
			}
		})
	}
	t.Run("closed without terminal", func(t *testing.T) {
		eng := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
		defer eng.Close()
		emitter := newTurnEventEmitter(t.Context(), eng, make(chan QueryEvent, 1), "turn")
		releases := 0
		emitter.release = func() { releases++ }
		emitter.Close()
		emitter.Close()
		if releases != 1 {
			t.Fatalf("releases=%d", releases)
		}
	})
}

func checkHandoffPeer(t *testing.T, dir, backend, stage string) {
	model := &canonicalScriptModel{}
	cfg := turnEndConfig(t, dir, backend, model)
	cfg.SessionID = "peer"
	eng := NewQueryEngine(cfg)
	resumed, err := eng.ResumeSession(t.Context(), goalGraphSession)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Metadata.Status != "completed" || model.callCount != 0 {
		t.Fatalf("status=%s calls=%d", resumed.Metadata.Status, model.callCount)
	}
	if stage == "write" {
		if len(resumed.Messages) != 2 {
			t.Fatalf("before follow-up: %d messages", len(resumed.Messages))
		}
		events, _ := eng.SubmitMessage(t.Context(), "next")
		if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted || model.callCount != 1 {
			t.Fatalf("peer terminal=%+v calls=%d", terminal, model.callCount)
		}
		return // Exit before Close can add a checkpoint.
	}
	if len(resumed.Messages) != 4 || resumed.Messages[2].Content != "next" || resumed.Messages[3].Content != "done" {
		t.Fatalf("lost or repeated follow-up after old host closed: %d messages", len(resumed.Messages))
	}
}

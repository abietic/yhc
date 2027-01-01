package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/notify"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

type turnNotifications struct{ completed int }

type turnEndJournal struct {
	refuseReason      TerminalReason
	crashOnRetirement bool
	rollbackClaim     []byte
	retiring          bool
	*transcript.Recorder
	refuseGoal          bool
	cancelAfterCommit   context.CancelFunc
	completing          bool
	oversizedCompletion bool
}

func (j *turnEndJournal) RecordMetadata(key, value string) error {
	if key == "session_metadata_full" {
		var m session.SessionMetadataFull
		if err := json.Unmarshal([]byte(value), &m); err != nil {
			return err
		}
		if j.refuseReason != "" && m.Status == string(j.refuseReason) {
			return errGoalGraphWrite
		}
		j.completing = m.Status == string(TerminalCompleted)
		if j.completing && j.oversizedCompletion {
			return transcript.ErrRecordTooLarge
		}
		j.retiring = m.Status == "interrupted"
		if j.refuseGoal && m.GoalState != nil && m.GoalState.LastTerminalSequence != 0 {
			return errGoalGraphWrite
		}
	}
	return j.Recorder.RecordMetadata(key, value)
}

func (j *turnEndJournal) Flush() error {
	if err := j.Recorder.Flush(); err != nil {
		return err
	}
	if j.crashOnRetirement && j.retiring {
		if j.rollbackClaim != nil {
			// Only the input ledger reverts to its pre-cancellation copy.
			if err := os.WriteFile(RuntimeInputPersistencePath(j.Path()), j.rollbackClaim, 0o600); err != nil {
				return err
			}
		}
		os.Exit(goalGraphExit)
	}
	if j.completing && j.cancelAfterCommit != nil {
		j.cancelAfterCommit()
		j.cancelAfterCommit = nil
	}
	return nil
}

func TestGoalEndRefusalDoesNotAnnounceCompletion(t *testing.T) {
	model := &canonicalScriptModel{responses: []canonicalModelResponse{{chunks: []*schema.Message{{
		Role: schema.Assistant, Content: "answer", ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 8, CompletionTokens: 3, TotalTokens: 11}},
	}}}}}
	cfg := sessionWriterConfig(t, t.TempDir(), "jsonl", model, tools.NewRegistry())
	cfg.GoalCapability = &GoalCapabilityConfig{Enabled: true}
	n := &turnNotifications{}
	cfg.NotifyManager = notify.NewNotificationManager()
	cfg.NotifyManager.AddHandler(n)
	eng := NewQueryEngine(cfg)
	defer eng.Close()
	budget := uint64(40)
	if _, err := eng.goalService.create(goalCreateRequest{Objective: "continue", TokenBudget: &budget}); err != nil {
		t.Fatal(err)
	}
	wrapped, err := transcript.NewRecorderWithJournal(cfg.SessionID, cfg.TranscriptDir, &turnEndJournal{Recorder: eng.GetTranscript(), refuseGoal: true})
	if err != nil {
		t.Fatal(err)
	}
	eng.transcript = wrapped
	events := drainRuntimeEvents(t, eng, "start")
	last := events[len(events)-1]
	if last.TerminalInfo == nil || last.TerminalInfo.Reason != TerminalPersistenceError || !errors.Is(last.TerminalInfo.Err, errGoalGraphWrite) {
		t.Fatalf("terminal=%+v", last.TerminalInfo)
	}
	meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, wrapped))
	if meta == nil {
		t.Fatal("missing Goal checkpoint")
	}
	if meta.Status == string(TerminalCompleted) || meta.GoalState == nil || meta.GoalState.LastTerminalSequence != 0 || n.completed != 0 {
		t.Fatalf("uncommitted Goal announced: notifications=%d, status=%s", n.completed, meta.Status)
	}
}

func (n *turnNotifications) IsSupported() bool { return true }

func (n *turnNotifications) Notify(_ context.Context, item *notify.Notification) error {
	if item.Type == notify.NotificationCompletion {
		n.completed++
	}
	return nil
}

func turnEndConfig(t *testing.T, dir, backend string, model *canonicalScriptModel) QueryEngineConfig {
	t.Helper()
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{
		Info:       &schema.ToolInfo{Name: "GraphWrite"},
		ExecuteCtx: func(context.Context, string) (string, error) { t.Error("dispatched before approval"); return "", nil },
	})
	return sessionWriterConfig(t, dir, backend, model, registry)
}

func submitTestTurn(t *testing.T, dir, backend string, reason TerminalReason, now time.Time) (*QueryEngine, QueryEvent, *turnNotifications) {
	t.Helper()
	model := &canonicalScriptModel{}
	cfg := turnEndConfig(t, dir, backend, model)
	cfg.Clock = func() time.Time { return now }
	n := &turnNotifications{}
	cfg.NotifyManager = notify.NewNotificationManager()
	cfg.NotifyManager.AddHandler(n)
	var barrier *queuedFollowUpBarrierModel
	switch reason {
	case TerminalHookStopped:
		cfg.HookExecutor = hooks.NewExecutor()
		cfg.HookExecutor.RegisterUserPromptSubmit(func(context.Context, string) *hooks.UserPromptSubmitHookResult {
			return &hooks.UserPromptSubmitHookResult{Reject: true, RejectReason: "blocked by policy"}
		})
	case TerminalModelError:
		model.responses = []canonicalModelResponse{{err: errors.New("model refused request")}}
	case TerminalWaitingInput:
		model.responses = []canonicalModelResponse{{chunks: []*schema.Message{{
			Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "wait", Type: "function", Function: schema.FunctionCall{Name: "GraphWrite", Arguments: "{}"}}},
			ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"},
		}}}}
	case TerminalAbortedStreaming:
		barrier = &queuedFollowUpBarrierModel{firstStarted: make(chan struct{}), firstRelease: make(chan struct{})}
		cfg.ChatModel = barrier
	}
	eng := NewQueryEngine(cfg)
	events, admission := eng.SubmitMessage(t.Context(), "turn")
	if admission.Reason != "" || admission.Err != nil {
		t.Fatal(admission)
	}
	if barrier != nil {
		select {
		case <-barrier.firstStarted:
			eng.Interrupt()
			close(barrier.firstRelease)
		case <-time.After(5 * time.Second):
			close(barrier.firstRelease)
			t.Fatal("model never started")
		}
	}
	var last QueryEvent
	var terminals int
	for evt := range events {
		last = evt
		if evt.Type == EventTerminal {
			terminals++
		}
	}
	if terminals != 1 || last.Type != EventTerminal || last.TerminalInfo == nil || last.TerminalInfo.Reason != reason {
		t.Fatalf("terminals=%d last=%+v", terminals, last.TerminalInfo)
	}
	return eng, last, n
}

var submittedTurnCases = []struct {
	reason        TerminalReason
	status        RuntimeThreadStatus
	notifications int
}{
	{TerminalCompleted, RuntimeThreadCompleted, 1},
	{TerminalModelError, RuntimeThreadFailed, 0},
	{TerminalHookStopped, RuntimeThreadFailed, 0},
	{TerminalAbortedStreaming, RuntimeThreadAborted, 0},
	{TerminalWaitingInput, RuntimeThreadWaitingInput, 0},
}

// Check the actual metadata published before Close can add its own checkpoint.
func TestSubmittedTurnEnd(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for _, tc := range submittedTurnCases {
		t.Run(string(tc.reason), func(t *testing.T) {
			eng, last, n := submitTestTurn(t, t.TempDir(), "jsonl", tc.reason, now)
			defer eng.Close()
			snap := eng.RuntimeSnapshot()
			thread := snap.Threads[last.ThreadID]
			reduced := thread.LastTerminal
			if eng.RuntimeStateError() != nil || thread.Status != tc.status || reduced == nil || last.TurnID == "" || last.SessionID != goalGraphSession ||
				reduced.Reason != tc.reason || reduced.Sequence != last.Sequence || reduced.TurnID != last.TurnID || !last.Timestamp.Equal(now) || !reduced.Timestamp.Equal(now) {
				t.Errorf("thread=%s terminal=%+v event=%+v err=%v", thread.Status, reduced, last.RuntimeEventEnvelope, eng.RuntimeStateError())
			}
			waiting := tc.reason == TerminalWaitingInput
			if thread.CompletedAt.IsZero() != waiting || (len(thread.PendingInteractions) > 0) != waiting {
				t.Errorf("completed at %v with %d pending", thread.CompletedAt, len(thread.PendingInteractions))
			}
			if n.completed != tc.notifications {
				t.Errorf("completion notifications=%d, want %d", n.completed, tc.notifications)
			}
			loaded := sessionWriterProjection(t, eng.GetTranscript())
			meta := session.ReadSessionMetadataFull(loaded)
			if tc.reason == TerminalHookStopped {
				messages := eng.GetMessages()
				if len(messages) != 1 || messages[0].Content != "blocked by policy" || len(loaded.Messages) != 1 || loaded.Messages[0].Content != messages[0].Content {
					t.Errorf("expected only the hook rejection: memory=%d transcript=%d", len(messages), len(loaded.Messages))
				}
			}
			if meta == nil || meta.Status != string(tc.reason) || meta.MessageCount != len(loaded.Messages) {
				t.Fatalf("checkpoint does not match terminal %s", tc.reason)
			}
			var writes int
			for _, r := range loaded.Metadata {
				if r.Key == "session_metadata_full" {
					var m session.SessionMetadataFull
					if err := json.Unmarshal([]byte(r.Value), &m); err != nil {
						t.Fatal(err)
					}
					if m.Status == string(tc.reason) {
						writes++
					}
				}
			}
			if writes != 1 {
				t.Errorf("terminal checkpoints=%d, want 1", writes)
			}
		})
	}
}

func TestTerminalDecisionPrecedesReduction(t *testing.T) {
	for _, reason := range []TerminalReason{TerminalCompleted, TerminalAbortedTools, TerminalAbortedStreaming, TerminalModelError, TerminalWaitingInput} {
		t.Run(string(reason), func(t *testing.T) {
			eng := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
			defer eng.Close()
			if err := os.Mkdir(eng.GetTranscript().Path(), 0o700); err != nil {
				t.Fatal(err)
			}
			events := make(chan QueryEvent, 3)
			emitter := newTurnEventEmitter(t.Context(), eng, events, "turn")
			candidate := Terminal{Reason: reason, TurnCount: 3, MaxTurns: 5}
			if !emitter.Emit(QueryEvent{Type: EventTerminal, TerminalInfo: &candidate}) {
				t.Fatal("terminal not delivered")
			}
			if emitter.Emit(QueryEvent{Type: EventTerminal, TerminalInfo: &Terminal{Reason: TerminalCompleted}}) {
				t.Error("second terminal delivered")
			}
			emitter.Close()
			close(events)
			evt := <-events
			snap := eng.RuntimeSnapshot()
			thread := snap.Threads[evt.ThreadID]
			if got := evt.TerminalInfo; got == nil || got.Reason != TerminalPersistenceError || got.Err == nil || got.TurnCount != 3 || got.MaxTurns != 5 || len(events) != 0 ||
				thread.Status != RuntimeThreadFailed || thread.LastTerminal == nil || thread.LastTerminal.Sequence != evt.Sequence || thread.LastTerminal.Reason != TerminalPersistenceError {
				t.Fatalf("terminal=%+v reduced=%+v count=%d", got, thread.LastTerminal, len(events)+1)
			}
		})
	}
}

// Cancel between the durable acknowledgement and terminal publication.
func TestTurnEndSurvivesCancellationAfterCommit(t *testing.T) {
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			cfg := sessionWriterConfig(t, t.TempDir(), backend, &canonicalScriptModel{}, tools.NewRegistry())
			eng := NewQueryEngine(cfg)
			defer eng.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			j := &turnEndJournal{Recorder: eng.GetTranscript(), cancelAfterCommit: cancel}
			wrapped, err := transcript.NewRecorderWithJournal(cfg.SessionID, cfg.TranscriptDir, j)
			if err != nil {
				t.Fatal(err)
			}
			eng.transcript = wrapped
			events, _ := eng.SubmitMessage(ctx, "answer")
			var last QueryEvent
			var terminals int
			for event := range events {
				last = event
				if event.Type == EventTerminal {
					terminals++
				}
			}
			if ctx.Err() == nil || terminals != 1 || last.Type != EventTerminal || last.TerminalInfo == nil || last.TerminalInfo.Reason != TerminalCompleted {
				t.Fatalf("ctx=%v terminals=%d last=%+v", ctx.Err(), terminals, last.TerminalInfo)
			}
			thread := eng.RuntimeSnapshot().Threads[last.ThreadID]
			meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, wrapped))
			if thread.Status != RuntimeThreadCompleted || thread.LastTerminal == nil || thread.LastTerminal.Sequence != last.Sequence || meta == nil || meta.Status != string(TerminalCompleted) {
				t.Fatalf("status=%s terminal=%+v after committed completion", thread.Status, thread.LastTerminal)
			}
		})
	}
}

// A command finishes when its input is settled, even if the model failed.
// A rejected session write must withhold completion but retain a durable
// answer for repair, unlike a rejected transcript record.
func TestTurnItemCompletionAfterSettlement(t *testing.T) {
	for _, tc := range []struct {
		reason        TerminalReason
		notifications int
	}{{TerminalCompleted, 1}, {TerminalModelError, 0}, {TerminalPersistenceError, 0}} {
		reason := tc.reason
		t.Run(string(reason), func(t *testing.T) {
			model := &canonicalScriptModel{}
			if reason == TerminalModelError {
				model.responses = []canonicalModelResponse{{err: errors.New("model refused request")}}
			}
			cfg := turnEndConfig(t, t.TempDir(), "jsonl", model)
			n := &turnNotifications{}
			cfg.NotifyManager = notify.NewNotificationManager()
			cfg.NotifyManager.AddHandler(n)
			eng := NewQueryEngine(cfg)
			defer eng.Close()
			if reason == TerminalPersistenceError {
				j := &turnEndJournal{Recorder: eng.GetTranscript(), oversizedCompletion: true}
				wrapped, err := transcript.NewRecorderWithJournal(cfg.SessionID, cfg.TranscriptDir, j)
				if err != nil {
					t.Fatal(err)
				}
				eng.transcript = wrapped
			}

			events, admission := eng.SubmitMessageWithMetadata(t.Context(), "turn", map[string]any{"runtime_item_id": "item"})
			if admission.Reason != "" || admission.Err != nil {
				t.Fatal(admission)
			}
			var last QueryEvent
			var phases []CommandLifecyclePhase
			var terminals int
			for evt := range events {
				last = evt
				if evt.Type == EventTerminal {
					terminals++
				}
				if cmd := evt.CommandLifecycle; cmd != nil && cmd.CommandUUID == "item" {
					phases = append(phases, cmd.Phase)
				}
			}
			if terminals != 1 || last.TerminalInfo == nil || last.TerminalInfo.Reason != reason {
				t.Fatalf("terminals=%d last=%+v", terminals, last.TerminalInfo)
			}
			want := []CommandLifecyclePhase{CommandLifecycleStarted}
			if reason != TerminalPersistenceError {
				want = append(want, CommandLifecycleCompleted)
			}
			if !slices.Equal(phases, want) || n.completed != tc.notifications {
				t.Fatalf("lifecycle=%v notifications=%d", phases, n.completed)
			}
			if reason == TerminalPersistenceError {
				if !errors.Is(last.TerminalInfo.Err, transcript.ErrRecordTooLarge) || errors.Is(last.TerminalInfo.Err, errGraphTurnCommit) {
					t.Fatalf("metadata failure=%v", last.TerminalInfo.Err)
				}
				if len(eng.GetMessages()) != 2 || eng.inputCoordinatorErr != nil || !eng.transcriptCheckpointRequired {
					t.Fatal("metadata failure lost the answer or blocked repair")
				}
			}
		})
	}
}

func TestTurnEndGraphCleanupFailure(t *testing.T) {
	cfg := sessionWriterConfig(t, t.TempDir(), "jsonl", &canonicalScriptModel{}, tools.NewRegistry())
	eng := NewQueryEngine(cfg)
	defer eng.Close()
	// Refuse removal without changing transcript write permissions.
	path := eng.projectGraphCheckpoint.path
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "busy"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	events := drainRuntimeEvents(t, eng, "answer")
	last := events[len(events)-1]
	if last.TerminalInfo == nil || last.TerminalInfo.Reason != TerminalPersistenceError || last.TerminalInfo.Err == nil {
		t.Fatalf("terminal=%+v", last.TerminalInfo)
	}
	meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, eng.GetTranscript()))
	if meta == nil || meta.Status == string(TerminalCompleted) {
		t.Fatal("published completion before graph cleanup succeeded")
	}
}

// Stop before Close can repair the session. Distinguish a dispatched batch
// from a cancelled claim and an unrelated, missing live checkpoint.
func TestTurnEndRecoveryAfterSettlement(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		runFailedTurnEnd(t, dir, os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"), os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE"), os.Getenv("YHC_TEST_GOAL_GRAPH_CUT"))
		return
	}
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, cut := range []string{"model-error", "cancel-before-delete", "cancel-after-delete", "retired-bootstrap", "missing-live", "rolled-back-claim"} {
				t.Run(cut, func(t *testing.T) {
					dir := t.TempDir()
					stages := []string{"write", "open", "reopen"}
					if cut == "cancel-before-delete" {
						stages = []string{"write", "staged", "open", "reopen", "reapproved"}
					} else if cut == "retired-bootstrap" {
						stages = []string{"write", "bootstrap"}
					}
					for _, stage := range stages {
						if stage != "write" && backend == "sqlite" {
							if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")); err != nil {
								t.Fatal(err)
							}
						}
						ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
						cmd := sessionWriterChild(ctx, "TestTurnEndRecoveryAfterSettlement", dir, backend, cut, stage)
						out, err := cmd.CombinedOutput()
						cancel()
						if stage == "write" && (cut == "cancel-before-delete" || cut == "rolled-back-claim") {
							if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != goalGraphExit {
								t.Fatalf("missed retirement: %v\n%s", err, out)
							}
						} else if err != nil {
							t.Fatalf("%s: %v\n%s", stage, err, out)
						}
						data, err := os.ReadFile(filepath.Join(dir, "writes"))
						if cut == "model-error" {
							if err != nil || string(data) != "A" {
								t.Fatalf("tool writes after %s: %s %v", stage, data, err)
							}
						} else if !os.IsNotExist(err) {
							t.Fatalf("unexpected dispatch after %s: %s %v", stage, data, err)
						}
					}
				})
			}
		})
	}
}

func runFailedTurnEnd(t *testing.T, dir, backend, stage, cut string) {
	t.Helper()
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "GraphWrite"},
		ExecuteCtx: func(context.Context, string) (string, error) {
			f, err := os.OpenFile(filepath.Join(dir, "writes"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				return "", err
			}
			_, err = f.WriteString("A")
			return "written", errors.Join(err, f.Close())
		},
	})
	model := &canonicalScriptModel{}
	cfg := sessionWriterConfig(t, dir, backend, model, registry)
	if stage != "write" {
		if cut == "retired-bootstrap" {
			capture := &pairingCaptureModel{}
			cfg.ChatModel = capture
			eng := NewQueryEngine(cfg)
			if _, ok := eng.PendingProjectGraphPermissionRequest(); ok {
				t.Fatal("retired approval is still pending")
			}
			events, _ := eng.SubmitMessage(t.Context(), "a new request")
			if got := drainQueuedFollowUpTerminal(t, events); got.Reason != TerminalCompleted || len(capture.inputs) != 1 {
				t.Fatalf("after retirement: %+v calls=%d", got, len(capture.inputs))
			}
			pairs := 0
			for i, msg := range capture.inputs[0] {
				if strings.Contains(msg.Content, ContinuationPrompt) {
					t.Fatal("requested continuation after cancellation")
				}
				if msg.Role == schema.Tool && msg.ToolCallID == "write" && i > 0 && capture.inputs[0][i-1].Role == schema.Assistant {
					pairs++
				}
			}
			if pairs != 1 {
				t.Fatalf("got %d pairs for the retired call", pairs)
			}
			return
		}
		if cut == "rolled-back-claim" && stage == "reopen" {
			eng := NewQueryEngine(cfg)
			defer eng.Close()
			if _, ok, err := eng.ClaimNextRuntimeItem(); ok || !errors.Is(err, errGraphDecisionUnbound) {
				t.Fatalf("bootstrap accepted retired decision: claimed=%t err=%v", ok, err)
			}
			return
		}
		cfg.SessionID = "reader"
		if stage == "staged" {
			eng := NewRestoreStagingQueryEngine(cfg)
			if _, err := eng.ResumeSession(t.Context(), goalGraphSession); err != nil {
				t.Fatal(err)
			}
			if err := eng.CommitRestoreStaging(); err != nil {
				t.Fatal(err)
			}
			meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, eng.GetTranscript()))
			if meta == nil || meta.Status != "waiting_input" || meta.GraphInterrupt == nil || meta.GraphInterrupt.RetiredDecisionSequence == 0 {
				t.Fatal("staged wait lost the retired approval sequence")
			}
			return
		}
		eng := NewQueryEngine(cfg)
		defer eng.Close()
		resumed, err := eng.ResumeSession(t.Context(), goalGraphSession)
		if cut == "rolled-back-claim" {
			if !errors.Is(err, errGraphDecisionUnbound) {
				t.Fatalf("resume accepted retired decision: %v", err)
			}
			return
		}
		if cut == "missing-live" {
			if err == nil || !strings.Contains(err.Error(), "session metadata has no opaque checkpoint") {
				t.Fatalf("missing live checkpoint should block restore: %v", err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if eng.sessionStatus == "interrupted" {
			if thread := eng.RuntimeSnapshot().Threads[eng.ThreadID()]; thread.Status != RuntimeThreadFailed || thread.LastTerminal != nil || !thread.CompletedAt.IsZero() {
				t.Errorf("interrupted checkpoint projected as %s, terminal=%+v", thread.Status, thread.LastTerminal)
			}
		}
		if stage == "reapproved" {
			item := mustClaimGraphDecision(t, eng)
			if saved := resumed.Metadata.GraphInterrupt; saved == nil || saved.RetiredDecisionSequence == 0 ||
				item.Sequence <= saved.RetiredDecisionSequence || model.callCount != 0 {
				t.Fatalf("new approval lost its ordering: sequence=%d, calls=%d", item.Sequence, model.callCount)
			}
			return
		}
		if cut != "model-error" {
			request, pending := eng.PendingProjectGraphPermissionRequest()
			if model.callCount != 0 || len(eng.RuntimeItems()) != 0 ||
				(cut == "cancel-before-delete" && (!pending || request.ToolUseID != "write" || resumed.Metadata.GraphInterrupt == nil)) ||
				(cut == "cancel-after-delete" && (pending || resumed.Metadata.GraphInterrupt != nil || eng.sessionStatus != "interrupted")) {
				t.Fatalf("cancelled decision: pending=%t status=%s calls=%d items=%d", pending, eng.sessionStatus, model.callCount, len(eng.RuntimeItems()))
			}
			if pending && stage == "reopen" {
				resolveAndClaimGraphDecision(t, eng, request.ToolUseID)
			}
			return
		}
		if len(resumed.Messages) < 3 || resumed.Messages[2].Role != schema.Tool || resumed.Messages[2].Content != "written" || resumed.Metadata.GraphInterrupt != nil ||
			eng.sessionStatus != "interrupted" || model.callCount != 0 || len(eng.RuntimeItems()) != 0 {
			t.Fatalf("recovery: messages=%d status=%s calls=%d items=%d", len(resumed.Messages), eng.sessionStatus, model.callCount, len(eng.RuntimeItems()))
		}
		return
	}
	model.responses = []canonicalModelResponse{
		{chunks: []*schema.Message{{
			Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "write", Type: "function", Function: schema.FunctionCall{Name: "GraphWrite", Arguments: "{}"}}},
			ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"},
		}}},
		{err: errors.New("follow-up failed")},
	}
	eng := NewQueryEngine(cfg)
	events, _ := eng.SubmitMessage(t.Context(), "write")
	if got := drainQueuedFollowUpTerminal(t, events); got.Reason != TerminalWaitingInput {
		t.Fatal(got)
	}
	if cut == "missing-live" {
		if err := eng.persistSessionCheckpoint("interrupted"); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(eng.projectGraphCheckpoint.path); err != nil {
			t.Fatal(err)
		}
		return
	}
	j := &turnEndJournal{Recorder: eng.GetTranscript(), refuseReason: TerminalModelError}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if cut != "model-error" {
		cancel()
		j.crashOnRetirement = cut == "cancel-before-delete" || cut == "rolled-back-claim"
		j.refuseReason = TerminalAbortedStreaming
	}
	wrapped, err := transcript.NewRecorderWithJournal(cfg.SessionID, cfg.TranscriptDir, j)
	if err != nil {
		t.Fatal(err)
	}
	eng.transcript = wrapped
	resolveAndClaimGraphDecision(t, eng, "write")
	item := mustClaimGraphDecision(t, eng)
	if cut == "rolled-back-claim" {
		j.rollbackClaim, err = os.ReadFile(eng.inputCoordinator.path)
		if err != nil {
			t.Fatal(err)
		}
	}
	events, _ = eng.SubmitRuntimeItem(ctx, item)
	got := drainQueuedFollowUpTerminal(t, events)
	if got.Reason != TerminalPersistenceError || !errors.Is(got.Err, errGoalGraphWrite) {
		t.Fatalf("missing write failure: %+v", got)
	}
}

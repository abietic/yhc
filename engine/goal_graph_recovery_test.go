package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/internal/filelease"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

const (
	goalGraphSession = "872a040e-bf25-4da3-858d-6bf6c5e9e958"
	goalGraphExit    = 85
)

// The writer and each reader are independent hosts. Drop the SQLite
// projection before every restart so the database has to supply the answer.
func TestGoalGraphRecovery(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		runGoalGraphProcess(t, dir, os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"),
			os.Getenv("YHC_TEST_GOAL_GRAPH_CUT"), os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE"))
		return
	}
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, cut := range []string{
				"confirmed", "marker-refused", "refused", "lost-ack",
				"settled", "retired", "published", "admitted", "metered",
				"usage-ack", "aggregate-refused",
				"limited", "complete", "steering", "contended", "continuing", "waiting-edit", "waiting-stop", "stop-before-delivery",
			} {
				t.Run(cut, func(t *testing.T) {
					dir := t.TempDir()
					stages := []string{"write", "open", "reopen"}
					if cut == "contended" {
						stages = append(stages, "after-claim")
					}
					for _, stage := range stages {
						if backend == "sqlite" && stage != "write" {
							path := filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")
							if err := os.Remove(path); err != nil {
								t.Fatal(err)
							}
						}
						ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
						cmd := goalGraphChild(ctx, dir, backend, cut, stage)
						out, err := cmd.CombinedOutput()
						cancel()
						if stage == "write" && (cut == "settled" || cut == "retired" || cut == "published" ||
							cut == "admitted" || cut == "metered") {
							exit, ok := errors.AsType[*exec.ExitError](err)
							if !ok || exit.ExitCode() != goalGraphExit {
								t.Fatalf("missed %s: %v\n%s", cut, err, out)
							}
						} else if err != nil {
							t.Fatalf("%s: %v\n%s", stage, err, out)
						}
						effect, err := os.ReadFile(filepath.Join(dir, "effects"))
						if cut == "waiting-edit" || cut == "waiting-stop" {
							if !errors.Is(err, os.ErrNotExist) {
								t.Fatalf("%s: stale decision ran the tool: %q, %v", stage, effect, err)
							}
						} else if err != nil || string(effect) != "A" {
							t.Fatalf("%s: tool writes %q, %v", stage, effect, err)
						}
					}
				})
			}
		})
	}
}

func goalGraphChild(ctx context.Context, dir, backend, cut, stage string) *exec.Cmd {
	return sessionWriterChild(ctx, "TestGoalGraphRecovery", dir, backend, cut, stage)
}

// Inject failures at the Journal boundary while preserving the real storage
// provider's transactions, locks and independent reads.
type goalGraphJournal struct {
	*transcript.Recorder
	cut     string
	compete func(string) error
}

func (j *goalGraphJournal) RecordGoalUsage(record transcript.GoalUsageRecord) error {
	if j.cut == "admitted" && record.LedgerRevision == 2 {
		os.Exit(goalGraphExit)
	}
	err := j.Recorder.RecordGoalUsage(record)
	if err == nil && j.cut == "continuing" && record.LedgerRevision == 3 {
		return j.compete("accounting")
	}
	if err == nil && j.cut == "metered" && record.LedgerRevision == 2 {
		os.Exit(goalGraphExit)
	}
	if err == nil && j.cut == "usage-ack" && record.LedgerRevision == 2 {
		return &transcript.DurabilityUncertainError{Operation: "Goal usage", Err: errGoalGraphWrite}
	}
	return err
}

var errGoalGraphWrite = errors.New("injected Goal terminal storage failure")

func (j *goalGraphJournal) RecordMetadata(key, value string) error {
	// Catch the old separate completed checkpoint as well.
	if (j.cut == "refused" || j.cut == "aggregate-refused" || j.cut == "continuing") && key == "session_metadata_full" {
		var meta session.SessionMetadataFull
		if err := json.Unmarshal([]byte(value), &meta); err != nil {
			return err
		}
		if j.cut == "aggregate-refused" && meta.GoalState != nil && meta.GoalState.UsageLedgerRevision == 2 {
			return errGoalGraphWrite
		}
		if j.cut == "refused" && meta.Status == "completed" {
			return errGoalGraphWrite
		}
		if j.cut == "continuing" && meta.GoalState != nil && meta.GoalState.Continuation != nil &&
			meta.GoalState.Continuation.Disposition == goalContinuationDispositionAdmitting {
			if err := j.Recorder.RecordMetadata(key, value); err != nil {
				return err
			}
			if err := j.Recorder.Flush(); err != nil {
				return err
			}
			return j.compete("admitting")
		}
	}
	return j.Recorder.RecordMetadata(key, value)
}

func (j *goalGraphJournal) CommitTurn(turn transcript.TurnCommit) error {
	if j.cut == "marker-refused" {
		return errGoalGraphWrite
	}
	retire := turn.Retire
	turn.Retire = func() error {
		if j.cut == "settled" {
			os.Exit(goalGraphExit)
		}
		if j.cut == "contended" {
			if err := j.compete("append"); err != nil {
				return err
			}
		}
		if err := retire(); err != nil {
			return err
		}
		switch j.cut {
		case "retired":
			os.Exit(goalGraphExit)
		case "refused":
			return errGoalGraphWrite
		}
		return nil
	}
	if err := j.Recorder.CommitTurn(turn); err != nil {
		return err
	}
	switch j.cut {
	case "contended":
		// The transcript write lock has gone, but the original writer
		// still owns the ledger until the dormant item has been queued.
		return j.compete("restore")
	case "published":
		os.Exit(goalGraphExit)
	case "lost-ack":
		return &transcript.DurabilityUncertainError{Operation: "Goal commit", Err: errGoalGraphWrite}
	}
	return nil
}

func runGoalGraphProcess(t *testing.T, dir, backend, cut, stage string) {
	t.Helper()
	var writer *QueryEngine
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "GraphWrite"},
		ExecuteCtx: func(context.Context, string) (string, error) {
			if cut == "complete" || cut == "steering" {
				if _, err := writer.executeGoalTool(tools.UpdateGoalToolName, `{"status":"complete"}`); err != nil {
					return "", err
				}
				if cut == "steering" {
					if _, err := writer.EnqueueUserInput(UserTurnInput{Prompt: "check the write", Delivery: PromptDeliveryNextTurn}); err != nil {
						return "", err
					}
				}
			}
			f, err := os.OpenFile(filepath.Join(dir, "effects"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				return "", err
			}
			if _, err := f.WriteString("A"); err != nil {
				_ = f.Close()
				return "", err
			}
			return "ok", f.Close()
		},
	})
	model := &canonicalScriptModel{}
	config := sessionWriterConfig(t, dir, backend, model, registry)
	config.GoalCapability = &GoalCapabilityConfig{Enabled: true}
	if stage == "append" || stage == "restore" || stage == "admitting" || stage == "accounting" {
		verifyCompetingGoalWriter(t, config, stage)
		return
	}
	if stage == "write" {
		var competed []string
		store := config.RuntimeProfile.StorageProvider()
		module := plugins.NewPersistenceModule("test.goal", func(id, dir string) *transcript.Recorder {
			rec, err := store.OpenRecorder(id, dir)
			if err != nil {
				t.Fatal(err)
			}
			journal := &goalGraphJournal{Recorder: rec, cut: cut, compete: func(phase string) error {
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()
				if out, err := goalGraphChild(ctx, dir, backend, cut, phase).CombinedOutput(); err != nil {
					return fmt.Errorf("competitor %s: %w\n%s", phase, err, out)
				}
				competed = append(competed, phase)
				return nil
			}}
			wrapped, err := transcript.NewRecorderWithJournal(id, dir, journal)
			if err != nil {
				t.Fatal(err)
			}
			return wrapped
		})
		profile, err := plugins.NewRuntimeProfile(module)
		if err != nil {
			t.Fatal(err)
		}
		config.RuntimeProfile, err = profile.WithCore(plugins.CoreSelection{Persistence: module.Name})
		if err != nil {
			t.Fatal(err)
		}
		writer = NewQueryEngine(config)
		defer writer.Close()
		writeGoalGraph(t, writer, model, cut)
		if cut == "stop-before-delivery" {
			stopBeforeGoalDelivery(t, writer, model)
		}
		if cut == "continuing" {
			item, ok, err := writer.ClaimNextGoalContinuation()
			if !ok || err != nil {
				t.Fatalf("live claim: %v %v", ok, err)
			}
			submitGoalGraphContinuation(t, writer, model, item)
			if len(competed) != 2 || competed[0] != "admitting" || competed[1] != "accounting" {
				t.Fatalf("missing competitors: %v", competed)
			}
		}
		if cut == "contended" && (len(competed) != 2 || competed[0] != "append" || competed[1] != "restore") {
			t.Fatalf("missing competitors: %v", competed)
		}
		return
	}
	// Construction with an existing ID loads messages but does not perform
	// a full Goal restore. Even opening and immediately closing that host
	// must leave the Goal, its admission and its cursor intact.
	if cut == "metered" || cut == "published" {
		if stage == "open" {
			passive := NewQueryEngine(config)
			if _, ok, err := passive.ClaimNextGoalContinuation(); ok || err == nil {
				t.Errorf("bootstrap accepted an unrestored Goal: %t %v", ok, err)
			}
			if err := passive.persistSessionCheckpoint(""); err == nil {
				t.Error("bootstrap checkpoint replaced an unrestored Goal")
			}
			passive.Close()
		}
	} else {
		config.SessionID = "cold-reader"
	}
	eng := NewQueryEngine(config)
	defer eng.Close()
	resumed, err := eng.ResumeSession(t.Context(), goalGraphSession)
	if err != nil {
		t.Fatal(err)
	}
	if cut == "waiting-edit" || cut == "waiting-stop" {
		if stage == "edit" {
			if _, err := eng.goalService.setBudget(50); err != nil {
				t.Fatal(err)
			}
			return
		}
		state := eng.goalService.snapshot()
		if state == nil || state.Status != goalStatusPaused || state.TokenBudget == nil || *state.TokenBudget != 50 ||
			state.TokensUsed != 11 || state.UsageLedgerRevision != 1 || state.PendingUsageAdmission != nil ||
			state.Continuation != nil || resumed.Metadata.GraphInterrupt == nil || model.callCount != 0 {
			t.Fatalf("stale approval replaced the saved goal: %+v, calls=%d", state, model.callCount)
		}
		return
	}
	if stage == "after-claim" || cut == "continuing" {
		verifyConsumedGoal(t, eng, model)
		return
	}
	if cut == "contended" && stage == "reopen" {
		raceGoalClaims(t, dir, backend)
		// After the winner exits, neither this stale claim nor Close may
		// overwrite its result.
		if _, ok, err := eng.ClaimNextGoalContinuation(); ok || !errors.Is(err, errRuntimeInputChanged) || model.callCount != 0 {
			t.Fatalf("stale claim: %v %v, calls=%d", ok, err, model.callCount)
		}
		return
	}
	verifyGoalGraphRecovery(t, eng, resumed, model, cut, stage)
	if stage == "reopen" {
		switch cut {
		case "usage-ack", "aggregate-refused":
			state, err := eng.goalService.resume()
			if err != nil || state.Status != goalStatusActive || state.TokensUsed != 33 || state.Continuation != nil || model.callCount != 0 {
				t.Fatalf("manual resume after reconciliation: %+v %v", state, err)
			}
		case "admitted":
			if _, err := eng.goalService.resume(); !errors.Is(err, errGoalUsageAdmissionPending) {
				t.Fatalf("resumed without a receipt: %v", err)
			}
		}
	}
	if cut == "limited" {
		switch stage {
		case "open":
			// Cover a stale Goal edit, an unrelated checkpoint and idle
			// Close after both normal and staged activation.
			openGoalBudgetReader(t, config, "idle-host", false)
			openGoalBudgetReader(t, config, "staged-host", true)
			settings := openGoalBudgetReader(t, config, "settings-host", false)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			if out, err := goalGraphChild(ctx, dir, backend, cut, "budget").CombinedOutput(); err != nil {
				t.Fatalf("budget writer: %v\n%s", err, out)
			}
			// The other process did not need to change any input items.
			if _, err := eng.goalService.setBudget(42); !errors.Is(err, errGoalSnapshotChanged) {
				t.Errorf("stale budget change: %v", err)
			}
			if err := eng.persistSessionCheckpoint(""); !errors.Is(err, errGoalSnapshotChanged) {
				t.Errorf("stale checkpoint: %v", err)
			}
			if err := settings.persistSessionCheckpoint(""); !errors.Is(err, errGoalSnapshotChanged) {
				t.Errorf("unrelated checkpoint replaced the new budget: %v", err)
			}
		case "budget":
			if _, err := eng.goalService.setBudget(50); err != nil {
				t.Fatal(err)
			}
		case "reopen":
			if got := eng.goalService.snapshot().TokenBudget; got == nil || *got != 50 {
				t.Fatal("stale Close overwrote the new budget")
			}
		}
	}
}

func openGoalBudgetReader(t *testing.T, config QueryEngineConfig, id string, staged bool) *QueryEngine {
	t.Helper()
	config.SessionID = id
	newEngine := NewQueryEngine
	if staged {
		newEngine = NewRestoreStagingQueryEngine
	}
	reader := newEngine(config)
	t.Cleanup(reader.Close)
	if _, err := reader.ResumeSession(t.Context(), goalGraphSession); err != nil {
		t.Fatal(err)
	}
	if staged {
		if err := reader.CommitRestoreStaging(); err != nil {
			t.Fatal(err)
		}
	}
	return reader
}

// Load the same cursor in two independent processes first. One pipe write
// releases both readers, so this test never relies on scheduling delays.
func raceGoalClaims(t *testing.T, dir, backend string) {
	t.Helper()
	start, release, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer start.Close()
	defer release.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	var waiters []func() bool
	for range 2 {
		cmd := goalGraphChild(ctx, dir, backend, "contended", "claim")
		cmd.Stdin = start
		cmd.Stderr = os.Stderr
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(stdout)
		line, err := reader.ReadString('\n')
		if err != nil || line != "ready\n" {
			cancel()
			_ = cmd.Wait()
			t.Fatalf("claim barrier: %q %v", line, err)
		}
		waiters = append(waiters, func() bool {
			result, err := io.ReadAll(reader)
			if exit := cmd.Wait(); err != nil || exit != nil {
				t.Errorf("claim contender: %v %v\n%s", err, exit, result)
			}
			return len(result) > 0 && result[0] == '1'
		})
	}
	if _, err := release.Write([]byte{1, 1}); err != nil {
		t.Fatal(err)
	}
	if waiters[0]() == waiters[1]() {
		t.Fatal("expected exactly one continuation claim")
	}
}

func verifyCompetingGoalWriter(t *testing.T, config QueryEngineConfig, stage string) {
	t.Helper()
	rec, err := config.RuntimeProfile.StorageProvider().OpenRecorder(goalGraphSession, config.TranscriptDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	before, err := rec.LoadRefProjection()
	if err != nil {
		t.Fatal(err)
	}
	if stage == "append" {
		if err := rec.RecordMetadata("competitor", "lost"); !errors.Is(err, filelease.ErrBusy) {
			t.Errorf("append crossed settlement lock: %v", err)
		}
	} else {
		config.SessionID = "contending-reader"
		eng := NewQueryEngine(config)
		_, err := eng.ResumeSession(t.Context(), goalGraphSession)
		eng.Close()
		if !errors.Is(err, errRuntimeInputChanged) {
			t.Errorf("restore crossed owner lease: %v", err)
		}
	}
	if stage == "restore" {
		config.SessionID = "staged-reader"
		staged := NewRestoreStagingQueryEngine(config)
		if _, err := staged.ResumeSession(t.Context(), goalGraphSession); err != nil {
			t.Fatal(err)
		}
		if err := staged.CommitRestoreStaging(); !errors.Is(err, ErrRestoreStagingTransition) || !errors.Is(err, errRuntimeInputChanged) {
			t.Errorf("staged restore crossed owner lease: %v", err)
		}
		staged.Close()
	}
	after, err := rec.LoadRefProjection()
	if err != nil || before.Revision != after.Revision {
		t.Fatalf("competitor changed durable Goal: %v", err)
	}
}

func writeGoalGraph(t *testing.T, eng *QueryEngine, model *canonicalScriptModel, cut string) {
	t.Helper()
	model.responses = []canonicalModelResponse{
		{chunks: []*schema.Message{{
			Role:         schema.Assistant,
			ToolCalls:    []schema.ToolCall{{ID: "goal-write", Type: "function", Function: schema.FunctionCall{Name: "GraphWrite", Arguments: "{}"}}},
			ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls", Usage: &schema.TokenUsage{PromptTokens: 8, CompletionTokens: 3, TotalTokens: 11}},
		}}},
		{chunks: []*schema.Message{{
			Role: schema.Assistant, Content: "done",
			ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 17, CompletionTokens: 5, TotalTokens: 22}},
		}}},
	}
	budget := uint64(40)
	if cut == "limited" {
		budget = 33
	}
	if _, err := eng.goalService.create(goalCreateRequest{Objective: "one verified write", TokenBudget: &budget}); err != nil {
		t.Fatal(err)
	}
	initial, _ := eng.SubmitMessage(t.Context(), "write after approval")
	// The UI may act on waiting_input without first waiting for channel close.
	for {
		event, ok := <-initial
		if !ok {
			t.Fatal("missing permission wait terminal")
		}
		if event.Type == EventTerminal {
			if event.TerminalInfo == nil || event.TerminalInfo.Reason != TerminalWaitingInput {
				t.Fatalf("initial terminal: %+v", event.TerminalInfo)
			}
			break
		}
	}
	defer func() {
		for event := range initial {
			t.Errorf("unexpected event after permission wait: %s", event.Type)
		}
	}()
	if cut == "waiting-edit" || cut == "waiting-stop" {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := goalGraphChild(ctx, eng.GetCWD(), os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"), cut, "edit")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("edit during permission wait: %v\n%s", err, out)
		}
		if cut == "waiting-stop" {
			if err := eng.RequestStop(RuntimeStopImmediate, "stale cancel"); !errors.Is(err, errGoalSnapshotChanged) {
				t.Errorf("cancel replaced the newer budget: %v", err)
			}
			return
		}
	}
	if !eng.ResolvePermissionInteraction("goal-write", PermissionInteractionResult{Decision: PermissionAllowOnce}) {
		t.Fatal("approval rejected")
	}
	item := mustClaimGraphDecision(t, eng)
	events, _ := eng.SubmitRuntimeItem(t.Context(), item)
	var stream []QueryEvent
	var finished, terminals, completed int
	for event := range events {
		stream = append(stream, event)
		if event.Type == EventCommandLifecycle && event.CommandLifecycle.Phase == CommandLifecycleCompleted && event.CommandLifecycle.CommandUUID == item.ID {
			completed++
		}
		if event.Type == EventGoalLifecycle && event.GoalLifecycle.Phase == GoalLifecycleTurnFinished {
			finished++
		}
		if event.Type == EventTerminal {
			terminals++
		}
	}
	if cut == "waiting-edit" {
		if terminals != 1 || finished != 0 || completed != 0 || model.callCount != 1 {
			t.Fatalf("stale decision: terminals=%d finished=%d completed=%d calls=%d", terminals, finished, completed, model.callCount)
		}
		last := stream[len(stream)-1].TerminalInfo
		if last == nil || last.Reason != TerminalPersistenceError || !errors.Is(last.Err, errGoalSnapshotChanged) {
			t.Fatalf("stale decision: %+v", last)
		}
		return
	}
	if terminals != 1 || len(stream) < 2 || stream[len(stream)-1].Type != EventTerminal || model.callCount != 2 {
		t.Fatalf("terminals=%d events=%d calls=%d", terminals, len(stream), model.callCount)
	}
	last := stream[len(stream)-1]
	state := eng.goalService.snapshot()
	if cut == "usage-ack" || cut == "aggregate-refused" {
		if last.TerminalInfo.Reason != TerminalModelError || state.PendingUsageAdmission == nil ||
			state.TokensUsed != 11 || state.UsageLedgerRevision != 1 || state.Continuation != nil || eng.currentGoalExecutionIdentity() != nil {
			t.Fatalf("unconfirmed usage: terminal=%+v state=%+v", last.TerminalInfo, state)
		}
		return
	}
	if state.TokensUsed != 33 || state.UsageLedgerRevision != 2 || state.PendingUsageAdmission != nil || eng.currentGoalExecutionIdentity() != nil {
		t.Fatalf("usage or Goal turn ownership: %+v", state)
	}
	if cut == "refused" || cut == "marker-refused" || cut == "lost-ack" {
		if last.TerminalInfo.Reason != TerminalPersistenceError || !errors.Is(last.TerminalInfo.Err, errGoalGraphWrite) {
			t.Fatalf("missing storage failure: %+v", last.TerminalInfo)
		}
		if completed != 0 || finished != 0 || state.LastTerminalSequence != 0 || state.Continuation != nil || len(eng.GetMessages()) != 3 {
			t.Errorf("unconfirmed Goal published: finished=%d sequence=%d messages=%d", finished, state.LastTerminalSequence, len(eng.GetMessages()))
		}
		if _, err := eng.EnqueueUserInput(UserTurnInput{Prompt: "requires reopen", Delivery: PromptDeliveryNextTurn}); err == nil {
			t.Error("failed writer still accepted input")
		}
		return
	}
	if completed != 1 || len(stream) < 3 || stream[len(stream)-3].Type != EventCommandLifecycle || stream[len(stream)-3].Sequence+2 != last.Sequence {
		t.Fatalf("out-of-order command completion: %d", completed)
	}
	if cut == "steering" && (state.Status != goalStatusActive || state.PendingCompleteTurnID != last.GoalTurnID || state.Continuation != nil) {
		t.Fatalf("completion ignored user steering: %+v", state)
	}
	prev := stream[len(stream)-2]
	if finished != 1 || prev.Type != EventGoalLifecycle || prev.GoalLifecycle.Phase != GoalLifecycleTurnFinished || prev.GoalTurnID != last.GoalTurnID ||
		prev.Sequence+1 != last.Sequence || state.LastTerminalSequence != last.Sequence || last.TerminalInfo.Reason != TerminalCompleted {
		t.Fatalf("invalid terminal pair: finished=%d seq=%d terminal=%+v", finished, state.LastTerminalSequence, last.TerminalInfo)
	}
}

func stopBeforeGoalDelivery(t *testing.T, eng *QueryEngine, model *canonicalScriptModel) {
	t.Helper()
	item, ok, err := eng.ClaimNextGoalContinuation()
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	stop := eng.BindTurnStop(&item)
	// Running is observed after durable admission but before the prompt
	// is written. Hold that boundary until the other goroutine stops it.
	running, release := make(chan struct{}), make(chan struct{})
	eng.currentSessionRunState().sessionState.OnStateChanged(func(state session.State, _ *session.RequiresActionDetails) {
		if state == session.StateRunning {
			close(running)
			<-release
		}
	})
	before := model.callCount
	events, admission := eng.SubmitGoalContinuation(t.Context(), item)
	if admission.Reason != "" {
		t.Fatalf("admission: %+v", admission)
	}
	select {
	case <-running:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("continuation did not start")
	}
	err = stop(RuntimeStopGraceful, "stop before prompt delivery")
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	var previous, last QueryEvent
	var terminals int
	for event := range events {
		previous, last = last, event
		if event.Type == EventTerminal {
			terminals++
		}
	}
	state := eng.goalService.snapshot()
	if terminals != 1 || last.TerminalInfo == nil || last.TerminalInfo.Reason != TerminalAbortedStreaming ||
		previous.GoalLifecycle == nil || previous.GoalLifecycle.Phase != GoalLifecycleTurnFinished ||
		previous.Sequence+1 != last.Sequence || state.LastTerminalSequence != last.Sequence || model.callCount != before {
		t.Fatalf("stop outcome=%+v terminals=%d sequence=%d/%d model calls=%d", last.TerminalInfo, terminals, last.Sequence, state.LastTerminalSequence, model.callCount-before)
	}
}

func verifyGoalGraphRecovery(t *testing.T, eng *QueryEngine, resumed *session.ResumedSession, model *canonicalScriptModel, cut, stage string) {
	t.Helper()
	state := eng.goalService.snapshot()
	loaded, err := eng.GetTranscript().LoadFull()
	if err != nil {
		t.Fatal(err)
	}
	status, count, records, used := goalStatusPaused, 3, 2, uint64(33)
	switch cut {
	case "confirmed", "lost-ack", "published", "contended":
		status, count = goalStatusActive, 4
	case "limited":
		status, count = goalStatusBudgetLimited, 4
	case "complete":
		status, count = goalStatusComplete, 4
	case "steering", "usage-ack", "aggregate-refused", "stop-before-delivery":
		count = 4
	case "admitted":
		status, records, used = goalStatusUsageLimited, 1, 11
	}
	if state == nil || state.Status != status || state.UsageLedgerRevision != uint64(records) || state.TokensUsed != used ||
		len(loaded.GoalUsageRecords) != records || (state.PendingUsageAdmission != nil) != (cut == "admitted") {
		t.Fatalf("reopened usage: %d records, %+v", len(loaded.GoalUsageRecords), state)
	}
	if stage == "reopen" && state.Revision != resumed.Metadata.GoalState.Revision {
		t.Fatalf("reopen mutated settled Goal revision %d to %d", resumed.Metadata.GoalState.Revision, state.Revision)
	}
	wantStatus := "interrupted"
	if cut == "stop-before-delivery" {
		wantStatus = string(TerminalAbortedStreaming)
	} else if cut == "usage-ack" || cut == "aggregate-refused" {
		wantStatus = string(TerminalModelError)
	} else if count == 4 {
		wantStatus = string(TerminalCompleted)
	}
	if len(loaded.Messages) != count || len(resumed.Messages) != count || resumed.Metadata.MessageCount != count ||
		resumed.Metadata.GraphInterrupt != nil || len(resumed.Metadata.PendingRequestIDs) != 0 || model.callCount != 0 ||
		resumed.Metadata.Status != wantStatus || (wantStatus == string(TerminalCompleted) && loaded.Messages[3].Content != "done") {
		t.Fatalf("messages=%d/%d status=%s reads=%d", len(loaded.Messages), len(resumed.Messages), resumed.Metadata.Status, model.callCount)
	}
	usageTurn := state.LastGoalTurnID
	if cut == "stop-before-delivery" {
		cursor := state.Continuation
		if cursor == nil || cursor.Disposition != goalContinuationDispositionRejected || cursor.ContinuationTurnID != state.LastGoalTurnID ||
			state.LastTerminalSequence <= cursor.PredecessorTerminalSequence || len(eng.RuntimeItems()) != 0 {
			t.Fatal("cancelled continuation was lost or requeued")
		}
		usageTurn = cursor.PredecessorGoalTurnID
	}
	for i, record := range loaded.GoalUsageRecords {
		if record.LedgerRevision != uint64(i+1) || record.BillableTokens != uint64(11*(i+1)) || record.GoalTurnID != usageTurn {
			t.Fatalf("unexpected usage record %d: %+v", i, record)
		}
	}
	items := eng.RuntimeItems()
	if cut == "stop-before-delivery" {
		if _, claimed, err := eng.ClaimNextGoalContinuation(); err != nil || claimed {
			t.Fatalf("cancelled claim: %t %v", claimed, err)
		}
		return
	}
	if cut == "steering" {
		queued := eng.QueuedUserInputs()
		if len(items) != 1 || len(queued) != 1 || queued[0].Prompt != "check the write" || state.Continuation != nil || state.LastTerminalSequence == 0 {
			t.Fatalf("user input lost or replaced: %+v", items)
		}
		return
	}
	if status != goalStatusActive {
		if len(items) != 0 || state.Continuation != nil || (state.LastTerminalSequence != 0) != (count == 4) {
			t.Fatal("unexpected cursor or terminal sequence")
		}
		return
	}
	cursor := state.Continuation
	if len(items) != 1 || cursor == nil || !runtimeGoalContinuationMatchesCursor(items[0], cursor) || cursor.TokensUsed != used ||
		cursor.PredecessorTerminalSequence != state.LastTerminalSequence || state.LastTerminalSequence == 0 || cursor.ContinuationOrdinal != 1 ||
		cursor.UsageLedgerRevision != 2 || cursor.RuntimeRevision+1 != eng.inputCoordinator.Revision() {
		t.Fatalf("continuation after %s: %d items, rev=%d, cursor=%+v", stage, len(items), eng.inputCoordinator.Revision(), cursor)
	}
	if stage == "reopen" || stage == "claim" {
		if stage == "claim" {
			fmt.Println("ready")
			if _, err := io.ReadFull(os.Stdin, make([]byte, 1)); err != nil {
				t.Fatal(err)
			}
		}
		item, ok, err := eng.ClaimNextGoalContinuation()
		if stage == "claim" && !ok && errors.Is(err, errRuntimeInputChanged) {
			fmt.Println("0")
			return
		}
		if err != nil || !ok || item.ID != cursor.ItemID {
			t.Fatalf("dedicated claim: %v %v", ok, err)
		}
		if stage == "claim" {
			fmt.Println("1")
		}
		submitGoalGraphContinuation(t, eng, model, item)
	}
}

func submitGoalGraphContinuation(t *testing.T, eng *QueryEngine, model *canonicalScriptModel, item RuntimeItem) {
	t.Helper()
	before := model.callCount
	model.responses = append(model.responses, canonicalModelResponse{chunks: []*schema.Message{{Role: schema.Assistant, Content: "continued", ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{TotalTokens: 7}}}}})
	events, _ := eng.SubmitGoalContinuation(t.Context(), item)
	for event := range events {
		if event.Type == EventTerminal && event.TerminalInfo.Reason != TerminalCompleted {
			t.Fatalf("continued terminal: %+v", event.TerminalInfo)
		}
	}
	next := eng.goalService.snapshot()
	if next.UsageLedgerRevision != 3 || next.TokensUsed != 40 || next.Status != goalStatusBudgetLimited || model.callCount != before+1 {
		t.Fatalf("continuation usage: %+v calls=%d", next, model.callCount)
	}
	if _, ok, err := eng.ClaimNextGoalContinuation(); err != nil || ok {
		t.Fatalf("duplicate continuation: %v %v", ok, err)
	}
}

func verifyConsumedGoal(t *testing.T, eng *QueryEngine, model *canonicalScriptModel) {
	t.Helper()
	state := eng.goalService.snapshot()
	loaded, err := eng.GetTranscript().LoadFull()
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.Status != goalStatusBudgetLimited || state.UsageLedgerRevision != 3 || state.TokensUsed != 40 ||
		len(loaded.GoalUsageRecords) != 3 || loaded.GoalUsageRecords[2].BillableTokens != 7 || len(eng.RuntimeItems()) != 0 || model.callCount != 0 {
		t.Fatalf("reopened after competing claim: %d records, %+v", len(loaded.GoalUsageRecords), state)
	}
	if _, ok, err := eng.ClaimNextGoalContinuation(); err != nil || ok {
		t.Fatalf("consumed cursor: %v %v", ok, err)
	}
}

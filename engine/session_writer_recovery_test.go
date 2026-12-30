package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/internal/filelease"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

func sessionWriterChildDir(t *testing.T) string {
	t.Helper()
	requested := os.Getenv("YHC_TEST_GOAL_GRAPH_DIR")
	if requested == "" {
		return ""
	}
	dir := filepath.Clean(os.TempDir())
	if !filepath.IsAbs(dir) || dir != filepath.Clean(requested) || dir == filepath.Dir(dir) {
		t.Fatal("child must use the isolated temporary directory")
	}
	return dir
}

func sessionWriterChild(ctx context.Context, test, dir, backend, cut, stage string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+test+"$")
	cmd.Env = []string{
		"YHC_TEST_GOAL_GRAPH_DIR=" + dir, "YHC_TEST_GOAL_GRAPH_STORE=" + backend,
		"YHC_TEST_GOAL_GRAPH_CUT=" + cut, "YHC_TEST_GOAL_GRAPH_STAGE=" + stage,
		"HOME=" + dir, "USERPROFILE=" + dir, "TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir,
		"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "TERM=dumb",
	}
	return cmd
}

func sessionWriterConfig(t *testing.T, dir, backend string, model *canonicalScriptModel, registry *tools.Registry) QueryEngineConfig {
	t.Helper()
	config := projectGraphEngineConfig(t, dir, goalGraphSession, model, registry, &tools.ToolSelection{Names: []string{"GraphWrite"}})
	config.CWD = dir
	config.CommandEntrypoint = commands.EntrypointPlain
	config.PermissionMode = permission.ModeDefault
	config.PermissionPrompt = func(context.Context, PermissionPromptRequest) PermissionInteractionResult {
		return PermissionInteractionResult{Decision: PermissionDeny}
	}
	if backend == "sqlite" {
		pkg, err := filepath.Abs(filepath.Join("..", "examples", "plugins", "sqlite-session"))
		if err != nil {
			t.Fatal(err)
		}
		config.RuntimeProfile, err = config.RuntimeProfile.ConfigureInstalled("", plugins.Selection{
			Packages: map[string]plugins.SelectedPackage{"sqlite-session": {Path: pkg, Enabled: true}},
			Core:     plugins.CoreSelection{Persistence: "package.sqlite-session.persistence"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return config
}

// An engine that opened the session before another host wrote it must not
// publish its old view. No queue item is needed to create a Goal, start a
// normal turn or stop at the first permission request.
func TestSessionWriterRecovery(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		runSessionWriter(t, dir, os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"),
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
			for _, cut := range []string{"goal", "waiting", "answer", "approved", "same-count", "mode", "status", "split", "busy", "crash", "legacy"} {
				t.Run(cut, func(t *testing.T) {
					dir := t.TempDir()
					stages := []string{"stale", "open", "reopen"}
					if cut == "crash" {
						stages = []string{"stale", "history", "staged", "open", "reopen"}
					}
					for _, stage := range stages {
						if backend == "sqlite" && stage != "stale" {
							if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")); err != nil {
								t.Fatal(err)
							}
						}
						checkSessionWriterChild(t, dir, backend, cut, stage)
						effect, err := os.ReadFile(filepath.Join(dir, "effect"))
						if cut == "approved" {
							if err != nil || string(effect) != "A" {
								t.Fatalf("%s: tool executions %q, %v", stage, effect, err)
							}
						} else if !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("%s: unexpected tool executions %q, %v", stage, effect, err)
						}
					}
				})
			}
		})
	}
}

// The reader opens during the model call, then acquires the same revision
// after the writer dies. A control edit must not erase the interrupted turn.
func TestSessionWriterTakeover(t *testing.T) {
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			cmd := sessionWriterChild(ctx, "TestSessionWriterRecovery", dir, backend, "takeover", "stale")
			cmd.Stderr = os.Stderr
			start, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			stop, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var signal [1]byte
			if _, err := io.ReadFull(start, signal[:]); err != nil || signal[0] != '!' {
				stop.Close()
				t.Fatalf("writer failed to start: %v, %v", err, cmd.Wait())
			}
			cfg := turnEndConfig(t, dir, backend, &canonicalScriptModel{})
			reader := NewQueryEngine(cfg)
			defer reader.Close()
			if thread := reader.RuntimeSnapshot().Threads[reader.ThreadID()]; isRuntimeTerminalStatus(thread.Status) {
				t.Errorf("announced %s while writer is live", thread.Status)
			}
			stop.Close()
			if exit, ok := errors.AsType[*exec.ExitError](cmd.Wait()); !ok || exit.ExitCode() != goalGraphExit {
				t.Fatal("writer missed interruption")
			}
			if err := reader.SetPermissionMode(permission.ModeAcceptEdits); err != nil {
				t.Fatal(err)
			}
			if thread := reader.RuntimeSnapshot().Threads[reader.ThreadID()]; thread.Status != RuntimeThreadFailed || thread.LastTerminal != nil {
				t.Errorf("reader after takeover: status=%s terminal=%+v", thread.Status, thread.LastTerminal)
			}
			next := NewQueryEngine(cfg)
			defer next.Close()
			meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, next.GetTranscript()))
			if meta == nil || meta.Status != "interrupted" || meta.PermissionMode != string(permission.ModeAcceptEdits) ||
				next.RuntimeSnapshot().Threads[next.ThreadID()].Status != RuntimeThreadFailed {
				t.Errorf("control edit lost interrupted outcome: %s", next.sessionStatus)
			}
		})
	}
}

func checkSessionWriterChild(t *testing.T, dir, backend, cut, stage string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := sessionWriterChild(ctx, "TestSessionWriterRecovery", dir, backend, cut, stage)
	out, err := cmd.CombinedOutput()
	if cut == "crash" && stage == "stale" {
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != goalGraphExit {
			t.Fatalf("missed live interruption: %v\n%s", err, out)
		}
	} else if err != nil {
		t.Errorf("%s: %v\n%s", stage, err, out)
	}
}

func sessionWriterTools(dir string) *tools.Registry {
	registry := tools.NewRegistry()
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "GraphWrite"},
		ExecuteCtx: func(context.Context, string) (string, error) {
			f, err := os.OpenFile(filepath.Join(dir, "effect"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				return "", err
			}
			_, err = f.WriteString("A")
			return "written", errors.Join(err, f.Close())
		},
	})
	return registry
}

func runSessionWriter(t *testing.T, dir, backend, cut, stage string) {
	t.Helper()
	registry := sessionWriterTools(dir)
	model := &canonicalScriptModel{}
	config := sessionWriterConfig(t, dir, backend, model, registry)
	if stage == "legacy" {
		appendLegacyAnswer(t, dir, backend)
		return
	}
	if stage == "busy" {
		verifyCompetingSessionWriter(t, config)
		return
	}
	if stage == "history" {
		eng := NewQueryEngine(config)
		rec := eng.GetTranscript()
		before := sessionWriterProjection(t, rec)
		thread := eng.RuntimeSnapshot().Threads[eng.ThreadID()]
		if eng.sessionStatus != "interrupted" || thread.Status != RuntimeThreadFailed || thread.LastTerminal != nil || model.callCount != 0 {
			t.Errorf("unanswered prompt: session=%s thread=%s terminal=%+v calls=%d", eng.sessionStatus, thread.Status, thread.LastTerminal, model.callCount)
		}
		eng.Close()
		next := NewQueryEngine(config)
		defer next.Close()
		if after := sessionWriterProjection(t, next.GetTranscript()); after.Revision != before.Revision {
			t.Error("passive open rewrote the interrupted session")
		}
		return
	}
	if stage == "stale" {
		eng := NewQueryEngine(config)
		defer eng.Close()
		events, _ := eng.SubmitMessage(t.Context(), "original")
		if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted {
			t.Fatal(terminal)
		}
		if cut == "busy" || cut == "crash" || cut == "takeover" || cut == "legacy" {
			testBusySessionWriter(t, dir, backend, cut, config)
			return
		}
		if cut == "split" {
			testSplitSessionRead(t, dir, backend, config)
			return
		}
		checkStaleSessionWriters(t, dir, backend, cut, eng, config, model)
		return
	}
	config.SessionID = "other"
	config.GoalCapability = &GoalCapabilityConfig{Enabled: true}
	if stage == "staged" {
		// Make staging the first reader. Neither an earlier direct resume
		// nor Close may repair its checkpoint.
		eng := NewRestoreStagingQueryEngine(config)
		if _, err := eng.ResumeSession(t.Context(), goalGraphSession); err != nil {
			t.Fatal(err)
		}
		if err := eng.CommitRestoreStaging(); err != nil {
			t.Fatal(err)
		}
		thread := eng.RuntimeSnapshot().Threads[eng.ThreadID()]
		meta := session.ReadSessionMetadataFull(sessionWriterProjection(t, eng.GetTranscript()))
		if meta == nil || meta.Status != "interrupted" || eng.inputCoordinator.controls.status != "interrupted" ||
			eng.sessionStatus != "interrupted" || thread.Status != RuntimeThreadFailed || model.callCount != 0 {
			t.Errorf("staged interrupt: session=%s controls=%s thread=%s calls=%d", eng.sessionStatus, eng.inputCoordinator.controls.status, thread.Status, model.callCount)
		}
		return
	}
	eng := NewQueryEngine(config)
	defer eng.Close()
	resumed, err := eng.ResumeSession(t.Context(), goalGraphSession)
	if err != nil {
		t.Fatal(err)
	}
	if stage == "winner" {
		writeSessionWinner(t, eng, model, cut)
		return
	}
	verifySessionWinner(t, eng, resumed, model, cut)
}

func writeSessionWinner(t *testing.T, eng *QueryEngine, model *canonicalScriptModel, cut string) {
	t.Helper()
	if cut == "status" {
		if err := eng.persistSessionCheckpoint("interrupted"); err != nil {
			t.Fatal(err)
		}
		return
	}
	if cut == "mode" {
		if err := eng.SetPermissionMode(permission.ModePlan); err != nil {
			t.Fatal(err)
		}
		return
	}
	if cut == "same-count" {
		events, _ := eng.SubmitMessage(t.Context(), "/clear")
		if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted {
			t.Fatal(terminal)
		}
	}
	if cut == "goal" {
		if _, err := eng.goalService.create(goalCreateRequest{Objective: "preserve me"}); err != nil {
			t.Fatal(err)
		}
		return
	}
	if cut == "approved" || cut == "waiting" {
		model.responses = []canonicalModelResponse{{chunks: []*schema.Message{{
			Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "one", Type: "function", Function: schema.FunctionCall{Name: "GraphWrite", Arguments: "{}"}}},
			ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"},
		}}}}
	}
	events, _ := eng.SubmitMessage(t.Context(), "winner")
	terminal := drainQueuedFollowUpTerminal(t, events)
	if cut == "approved" || cut == "waiting" {
		if terminal.Reason != TerminalWaitingInput {
			t.Fatal(terminal)
		}
		if cut == "waiting" {
			return
		}
		if !eng.ResolvePermissionInteraction("one", PermissionInteractionResult{Decision: PermissionAllowOnce}) {
			t.Fatal("approval rejected")
		}
		events, _ = eng.SubmitRuntimeItem(t.Context(), mustClaimGraphDecision(t, eng))
		terminal = drainQueuedFollowUpTerminal(t, events)
	}
	if terminal.Reason != TerminalCompleted {
		t.Fatal(terminal)
	}
}

func verifySessionWinner(t *testing.T, eng *QueryEngine, resumed *session.ResumedSession, model *canonicalScriptModel, cut string) {
	t.Helper()
	n := map[string]int{"goal": 2, "waiting": 4, "answer": 4, "approved": 6, "same-count": 2, "mode": 2, "status": 2, "split": 4, "busy": 4, "crash": 3, "legacy": 4}[cut]
	if len(resumed.Messages) != n || model.callCount != 0 {
		t.Fatalf("messages=%d want %d calls=%d", len(resumed.Messages), n, model.callCount)
	}
	if cut == "legacy" && resumed.Messages[n-1].Content != "foreign" {
		t.Error("a foreign answer was overwritten")
	}
	if cut == "mode" && eng.PlanState().Phase != PlanPhaseActive {
		t.Error("the newer Plan mode was lost")
	}
	if cut == "status" && resumed.Metadata.Status != "interrupted" {
		t.Errorf("the newer status was lost: %q", resumed.Metadata.Status)
	}
	if cut == "same-count" && resumed.Messages[0].Content != "winner" {
		t.Error("old history restored despite the reset")
	}
	if cut == "busy" && (resumed.Messages[n-1].Content != queuedFollowUpFirstAssistant || len(eng.RuntimeItems()) != 1) {
		t.Error("owner lost its answer or queued follow-up")
	}
	if cut == "crash" && (resumed.Messages[n-1].Content != "live" || eng.sessionStatus != "interrupted") {
		t.Errorf("last prompt or interruption lost: status=%q", eng.sessionStatus)
	}
	if cut == "approved" && (resumed.Messages[4].Role != schema.Tool || resumed.Messages[4].Content != "written" || resumed.Messages[5].Content != "done") {
		t.Error("expected one successful tool result and final answer")
	}
	if _, ok := eng.PendingProjectGraphPermissionRequest(); ok != (cut == "waiting") {
		t.Fatalf("pending=%t", ok)
	}
	if goal, ok := eng.GoalSnapshot(); ok != (cut == "goal") || ok && goal.Objective != "preserve me" {
		t.Fatalf("goal=%+v", goal)
	}
}

func sessionWriterProjection(t *testing.T, rec *transcript.Recorder) *transcript.LoadResult {
	t.Helper()
	loaded, err := rec.LoadRefProjection()
	if err != nil || loaded.Revision == "" {
		t.Fatalf("open durable transcript: %v", err)
	}
	return loaded
}

// Open each handle before the competing write. One refusal must not mask a
// missing check on a different entrypoint or the optional Close checkpoint.
func checkStaleSessionWriters(t *testing.T, dir, backend, cut string, eng *QueryEngine, config QueryEngineConfig, model *canonicalScriptModel) {
	t.Helper()
	idle := NewQueryEngine(config)
	defer idle.Close()
	checkpoint := NewQueryEngine(config)
	defer checkpoint.Close()
	direct := NewQueryEngine(config)
	defer direct.Close()
	compact := NewQueryEngine(config)
	defer compact.Close()
	typed := NewQueryEngine(config)
	defer typed.Close()
	mode := NewQueryEngine(config)
	defer mode.Close()
	var fork *QueryEngine
	if cut == "same-count" || cut == "mode" {
		fork = NewQueryEngine(config)
		defer fork.Close()
	}
	config.SessionID = "staging"
	staged := NewRestoreStagingQueryEngine(config)
	defer staged.Close()
	if _, err := staged.ResumeSession(t.Context(), goalGraphSession); err != nil {
		t.Fatal(err)
	}
	checkSessionWriterChild(t, dir, backend, cut, "winner")
	rec := eng.GetTranscript()
	before := sessionWriterProjection(t, rec)
	if cut == "mode" {
		// A desktop host can open the ID to inspect history and then close
		// before explicit activation. Its default config has no Plan.
		config.SessionID = goalGraphSession
		NewQueryEngine(config).Close()
		unrestored := NewQueryEngine(config)
		events, _ := unrestored.SubmitMessage(t.Context(), "before Plan restore")
		if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Err == nil || !strings.Contains(terminal.Err.Error(), "requires ResumeSession") {
			t.Errorf("bootstrap skipped saved Plan: %+v", terminal)
		}
		unrestored.Close()
	}
	if err := staged.CommitRestoreStaging(); !errors.Is(err, ErrRestoreStagingTransition) {
		t.Errorf("stale staging activated: %v", err)
	}
	staged.Close()
	idle.Close()
	if err := checkpoint.persistSessionCheckpoint(""); err == nil {
		t.Error("old checkpoint succeeded")
	}
	checkpoint.Close()
	if fork != nil {
		if _, err := fork.SessionService().CreateFork(t.Context(), SessionForkRequest{OperationID: "old"}); !errors.Is(err, transcript.ErrTranscriptRevisionChanged) {
			t.Errorf("fork mixed live controls with a newer source: %v", err)
		}
		fork.Close()
	}
	state := mode.PlanState()
	if err := mode.SetPermissionMode(permission.ModeAcceptEdits); err == nil || mode.PlanState() != state {
		t.Errorf("old permission change returned %v, revision=%d", err, mode.PlanState().Revision)
	}
	mode.Close()
	events, _ := typed.SubmitPromptInput(t.Context(), NewUntrustedPromptInput(NewPromptTextPart("stale typed prompt")))
	if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalPersistenceError || terminal.Err == nil {
		t.Errorf("stale typed prompt: %+v", terminal)
	}
	typed.Close()
	for _, test := range []struct {
		owner *QueryEngine
		input string
	}{{direct, "another prompt"}, {compact, "/compact"}, {eng, "/clear"}} {
		events, _ := test.owner.SubmitMessage(t.Context(), test.input)
		terminal := drainQueuedFollowUpTerminal(t, events)
		if terminal.Reason != TerminalPersistenceError || terminal.Err == nil {
			t.Errorf("stale %s: %+v", test.input, terminal)
		}
		test.owner.Close()
	}
	if model.callCount != 1 {
		t.Errorf("stale model requests: %d", model.callCount-1)
	}
	if after := sessionWriterProjection(t, rec); after.Revision != before.Revision {
		t.Fatalf("stale host changed history: messages %d -> %d", len(before.Messages), len(after.Messages))
	}
}

type interleavedSessionStorage struct {
	session.Storage
	afterRead func(string)
}

func (s interleavedSessionStorage) Resume(ctx context.Context, opts session.ResumeOptions) (*session.ResumedSession, error) {
	resumed, err := s.Storage.Resume(ctx, opts)
	if err == nil {
		s.afterRead(resumed.SessionID)
	}
	return resumed, err
}

func testSplitSessionRead(t *testing.T, dir, backend string, config QueryEngineConfig) {
	t.Helper()
	storage := interleavedSessionStorage{config.RuntimeProfile.StorageProvider(), func(string) {
		checkSessionWriterChild(t, dir, backend, "split", "winner")
	}}
	config.RuntimeProfile = storageProfile(t, "test.interleaved", storage)
	config.SessionID = "original-host"
	eng := NewQueryEngine(config)
	defer eng.Close()
	if _, err := eng.ResumeSession(t.Context(), goalGraphSession); !errors.Is(err, transcript.ErrTranscriptRevisionChanged) || eng.SessionID() != config.SessionID {
		t.Fatalf("mixed transcript revisions: session=%s err=%v", eng.SessionID(), err)
	}
}

func TestSessionWriterNewSessionHandoff(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		config := sessionWriterConfig(t, dir, os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"), &canonicalScriptModel{}, tools.NewRegistry())
		config.SessionID = "peer"
		peer := NewQueryEngine(config)
		defer peer.Close()
		resumed, err := peer.ResumeSession(t.Context(), os.Getenv("YHC_TEST_GOAL_GRAPH_CUT"))
		if err != nil {
			t.Fatal(err)
		}
		if os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE") == "write" {
			events, _ := peer.SubmitMessage(t.Context(), "first message")
			if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted {
				t.Fatal(terminal)
			}
		} else if len(resumed.Messages) != 2 || resumed.Messages[0].Content != "first message" || resumed.Messages[1].Content != "done" {
			t.Fatalf("missing peer's confirmed turn: %d messages", len(resumed.Messages))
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
			dir := t.TempDir()
			config := sessionWriterConfig(t, dir, backend, &canonicalScriptModel{}, tools.NewRegistry())
			var target string
			peer := func(stage string) {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
				defer cancel()
				if out, err := sessionWriterChild(ctx, "TestSessionWriterNewSessionHandoff", dir, backend, target, stage).CombinedOutput(); err != nil {
					t.Fatalf("%s: %v\n%s", stage, err, out)
				}
			}
			store := interleavedSessionStorage{config.RuntimeProfile.StorageProvider(), func(id string) {
				target = id
				peer("write")
			}}
			config.RuntimeProfile = storageProfile(t, "test.handoff", store)
			host := NewQueryEngine(config)
			defer host.Close()
			host.planActiveTurnID = "new-turn"
			_, err := host.startNewSessionForCommandTurn(t.Context(), "new-turn")
			host.endPlanTurn("new-turn")
			if target == "" || !errors.Is(err, transcript.ErrTranscriptRevisionChanged) || host.SessionID() != config.SessionID {
				t.Fatalf("activation after competing commit: target=%q active=%q err=%v", target, host.SessionID(), err)
			}
			if backend == "sqlite" {
				if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", target+".jsonl")); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			}
			peer("reopen")
		})
	}
}

func testBusySessionWriter(t *testing.T, dir, backend, cut string, config QueryEngineConfig) {
	t.Helper()
	model := &queuedFollowUpBarrierModel{firstStarted: make(chan struct{}), firstRelease: make(chan struct{})}
	config.ChatModel = model
	config.SessionID = "active-host"
	eng := NewQueryEngine(config)
	defer eng.Close()
	if _, err := eng.ResumeSession(t.Context(), goalGraphSession); err != nil {
		t.Fatal(err)
	}
	events, _ := eng.SubmitMessage(t.Context(), "live")
	select {
	case <-model.firstStarted:
	case <-time.After(10 * time.Second):
		close(model.firstRelease)
		t.Fatal("owner did not reach the model")
	}
	if cut == "takeover" {
		_, _ = os.Stdout.WriteString("!")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(goalGraphExit)
	}
	if cut == "crash" {
		os.Exit(goalGraphExit)
	}
	if cut == "legacy" {
		checkSessionWriterChild(t, dir, backend, cut, "legacy")
		rec := eng.GetTranscript()
		before := sessionWriterProjection(t, rec)
		close(model.firstRelease)
		terminal := drainQueuedFollowUpTerminal(t, events)
		if terminal.Reason != TerminalPersistenceError || !errors.Is(terminal.Err, transcript.ErrTranscriptRevisionChanged) {
			t.Errorf("reported success despite an intervening legacy write: %+v", terminal)
		}
		if after := sessionWriterProjection(t, rec); after.Revision != before.Revision {
			t.Error("wrote past another client's reply")
		}
		return
	}
	checkSessionWriterChild(t, dir, backend, "busy", "busy")
	_, err := eng.EnqueueUserInput(UserTurnInput{Prompt: "follow-up", Delivery: PromptDeliveryNextTurn})
	close(model.firstRelease)
	if terminal := drainQueuedFollowUpTerminal(t, events); err != nil || terminal.Reason != TerminalCompleted {
		t.Fatalf("owner lost its turn: %+v %v", terminal, err)
	}
	fork, err := eng.SessionService().CreateFork(t.Context(), SessionForkRequest{OperationID: "after"})
	if err != nil {
		t.Fatal(err)
	}
	if fork.Branch.MessagesCopied != 4 || fork.Branch.ParentSessionID != goalGraphSession || fork.Info.SessionID == "" || fork.Info.SessionID == goalGraphSession {
		t.Fatalf("fork after turn = %+v", fork.Branch)
	}
}

// Reproduce an older binary that does not take the shared session lease.
// Write through the SQLite provider itself so its projection cannot hide a
// change to the authoritative transcript.
func appendLegacyAnswer(t *testing.T, dir, backend string) {
	t.Helper()
	appendLegacyTranscriptLine(t, dir, backend, `{"kind":"assistant","message":{"role":"assistant","content":"foreign"}}`+"\n")
}

func appendLegacyTranscriptLine(t *testing.T, dir, backend, line string) {
	t.Helper()
	if backend == "sqlite" {
		cmd := exec.CommandContext(t.Context(), "python3", "-B", "-c", `
import sys
from backend import Store
store = Store(sys.argv[1])
store.hydrate()
with (store.directory / sys.argv[2]).open("ab") as output:
    output.write(sys.stdin.buffer.read())
store.commit()
`, filepath.Join(dir, ".yhc-storage", "sqlite-session"), goalGraphSession+".jsonl")
		cmd.Dir = filepath.Join("..", "examples", "plugins", "sqlite-session")
		cmd.Stdin = strings.NewReader(line)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("append: %v\n%s", err, out)
		}
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, goalGraphSession+".jsonl"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(line)
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
}

func TestSessionWriterRestoreWhileForkWaitsForPlan(t *testing.T) {
	dir := t.TempDir()
	config := sessionWriterConfig(t, dir, "jsonl", &canonicalScriptModel{}, tools.NewRegistry())
	src := NewQueryEngine(config)
	events, _ := src.SubmitMessage(t.Context(), "before fork")
	terminal := drainQueuedFollowUpTerminal(t, events)
	src.Close()
	if terminal.Reason != TerminalCompleted {
		t.Fatal(terminal)
	}
	config.SessionID = "original-host"
	host := NewQueryEngine(config)
	defer host.Close()
	// CreateFork serializes fork results before waiting for planMu. Resume
	// already holds planMu when it reads the fork's legacy task snapshot.
	svc := host.SessionService()
	svc.forkMu.Lock()
	defer svc.forkMu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, err := host.ResumeSession(t.Context(), goalGraphSession)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("restore waited for the fork operation that needs its plan lock")
	}
}

func verifyCompetingSessionWriter(t *testing.T, config QueryEngineConfig) {
	t.Helper()
	reader := NewQueryEngine(config)
	if thread := reader.RuntimeSnapshot().Threads[reader.ThreadID()]; isRuntimeTerminalStatus(thread.Status) {
		t.Errorf("passive reader announced %s while writer is live", thread.Status)
	}
	reader.Close()
	config.SessionID = "competitor"
	other := NewQueryEngine(config)
	defer other.Close()
	if _, err := other.ResumeSession(t.Context(), goalGraphSession); !errors.Is(err, errRuntimeInputChanged) {
		t.Errorf("another host activated the live turn: %v", err)
	}
	staged := NewRestoreStagingQueryEngine(config)
	defer staged.Close()
	if _, err := staged.ResumeSession(t.Context(), goalGraphSession); err != nil {
		t.Fatal(err)
	}
	if err := staged.CommitRestoreStaging(); !errors.Is(err, errRuntimeInputChanged) {
		t.Errorf("staging crossed the live turn: %v", err)
	}
	store := config.RuntimeProfile.StorageProvider()
	rec, err := store.OpenRecorder(goalGraphSession, config.TranscriptDir)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	before := sessionWriterProjection(t, rec)
	source := session.SessionInfo{SessionID: goalGraphSession, CWD: config.CWD, TranscriptDir: filepath.Dir(rec.Path()), TranscriptPath: rec.Path()}
	if _, err := other.SessionService().CreateFork(t.Context(), SessionForkRequest{Source: &source, OperationID: "busy"}); !errors.Is(err, filelease.ErrBusy) {
		t.Errorf("fork during a live turn: %v", err)
	}
	if err := rec.ReplaceWithReplacements(nil, nil); !errors.Is(err, filelease.ErrBusy) {
		t.Errorf("replace during a live turn: %v", err)
	}
	if _, err := store.Delete(session.DeleteOptions{SessionID: goalGraphSession, Dir: config.TranscriptDir}); !errors.Is(err, filelease.ErrBusy) {
		t.Errorf("delete during a live turn: %v", err)
	}
	if err := rec.RecordMessages([]*schema.Message{schema.UserMessage("stray")}); !errors.Is(err, filelease.ErrBusy) {
		t.Errorf("direct append during a live turn: %v", err)
	}
	if err := rec.RecordMetadata("session_metadata_full", "{}"); !errors.Is(err, filelease.ErrBusy) {
		t.Errorf("metadata during a live turn: %v", err)
	}
	if after := sessionWriterProjection(t, rec); after.Revision != before.Revision {
		t.Errorf("competitor changed the durable session")
	}
}

func TestSessionWriterUnavailableBeforeAdmission(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(path, []byte("obstruct the lease"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := &canonicalScriptModel{}
	tasks, work := p311bBoundLogicalWorkFixture(t, "no-lease")
	eng := NewQueryEngine(QueryEngineConfig{SessionID: "no-lease", CWD: dir, TranscriptDir: path, ChatModel: model, TaskManager: tasks, logicalWorkAdapter: work})
	defer eng.Close()
	eng.config.HookExecutor.RegisterUserPromptSubmit(func(context.Context, string) *hooks.UserPromptSubmitHookResult {
		t.Error("hook ran without the session lease")
		return nil
	})
	events, _ := eng.SubmitMessage(t.Context(), "no effects")
	if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalPersistenceError || terminal.Err == nil || model.callCount != 0 {
		t.Fatalf("terminal=%+v calls=%d", terminal, model.callCount)
	}
}

func TestSessionWriterSharedRecorder(t *testing.T) {
	dir := t.TempDir()
	rec := transcript.NewRecorder("shared", dir)
	storage := session.NewJSONLStorage(func(string, string) *transcript.Recorder { return rec })
	model := &canonicalScriptModel{}
	config := QueryEngineConfig{
		SessionID: "shared", CWD: dir, TranscriptDir: dir, ChatModel: model,
		RuntimeProfile: storageProfile(t, "test.shared-writer", storage),
	}
	owner := NewQueryEngine(config)
	defer owner.Close()
	events, _ := owner.SubmitMessage(t.Context(), "first")
	if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted {
		t.Fatal(terminal)
	}
	other := NewQueryEngine(config)
	defer other.Close()
	events, _ = owner.SubmitMessage(t.Context(), "second")
	if terminal := drainQueuedFollowUpTerminal(t, events); terminal.Reason != TerminalCompleted {
		t.Fatal(terminal)
	}
	owner.Close()
	events, rejected := other.SubmitMessage(t.Context(), "stale")
	if rejected.Reason != TerminalPersistenceError || !IsSessionWriterConflict(rejected.Err) {
		t.Fatalf("expected synchronous writer rejection, got %+v", rejected)
	}
	if terminal := drainQueuedFollowUpTerminal(t, events); !errors.Is(terminal.Err, transcript.ErrTranscriptRevisionChanged) || model.callCount != 2 {
		t.Fatalf("shared recorder granted the wrong host authority: %+v calls=%d", terminal, model.callCount)
	}
}

func TestSessionWriterConflictRequiresTypedCause(t *testing.T) {
	for _, err := range []error{errRuntimeInputChanged, errGoalSnapshotChanged, errSessionHistoryChanged} {
		if !IsSessionWriterConflict(err) || IsSessionWriterConflict(errors.New(err.Error())) {
			t.Fatalf("writer conflict classification for %v", err)
		}
	}
}

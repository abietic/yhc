package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/notify"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

const (
	graphCrashSession = "eaaec4a1-d00b-4a70-aea5-dc22951cbd35"
	graphCrashExit    = 73
)

// The producer exits without shutting down the engine. Count independently
// synced writes, including any performed by the idle TUI in the next process.
func TestGraphDecisionCrashRecovery(t *testing.T) {
	if cut := os.Getenv("YHC_TEST_GRAPH_CRASH"); cut != "" {
		runGraphCrashProcess(t, cut)
		return
	}
	for _, tc := range []struct {
		cut           string
		before, after string
	}{
		{"awaiting", "", ""},
		{"accepted", "", "A"},
		{"denied", "", ""},
		{"claimed", "", "A"},
		{"policy-change", "", ""},
		{"cancelled", "", ""},
		{"pre-hook", "H", "H"},
		{"entered-tool", "", ""},
		{"after-write", "A", "A"},
		{"next-model", "A", "A"},
		{"batch-results", "AB", "AB"},
		{"error-result", "A", "A"},
		{"reopen-results", "A", "A"},
		{"cold-results", "", "A"},
		{"hook-results", "HAP", "HAP"},
		{"later-pre-hook", "A", "A"},
		{"later-write", "AA", "AA"},
		{"later-results", "AA", "AA"},
		{"partial-batch", "A", "A"},
		{"second-crash", "", "A"},
		{"stale-reader", "", "A"},
		{"completed", "A", "A"},
	} {
		t.Run(tc.cut, func(t *testing.T) {
			dir := t.TempDir()
			stages := []string{tc.cut, "resume"}
			if tc.cut == "second-crash" {
				stages = []string{"accepted", "resume-then-crash", "resume"}
			}
			if tc.cut == "reopen-results" {
				stages = []string{tc.cut, "reopen", "resume"}
			}
			if tc.cut == "cold-results" {
				stages = []string{"claimed", "resume-to-model", "resume"}
			}
			for i, stage := range stages {
				checkGraphCrashStage(t, dir, tc.cut, stage)
				want := tc.before
				if i > 0 {
					want = tc.after
				}
				got, readErr := os.ReadFile(filepath.Join(dir, "effects"))
				if readErr != nil && !os.IsNotExist(readErr) || string(got) != want {
					t.Errorf("%s writes = %q, want %q (read error %v)", stage, got, want, readErr)
				}
			}
		})
	}
}

func checkGraphCrashStage(t *testing.T, dir, cut, stage string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := graphCrashCommand(ctx, dir, cut, stage)
	out, err := cmd.CombinedOutput()
	if stage == "resume" || stage == "completed" {
		if err != nil {
			t.Fatalf("%s: %v\n%s", stage, err, out)
		}
	} else if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != graphCrashExit {
		t.Fatalf("did not reach %s: %v\n%s", stage, err, out)
	}
}

func graphCrashCommand(ctx context.Context, dir, cut, stage string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGraphDecisionCrashRecovery$")
	cmd.Dir = dir
	cmd.Env = []string{
		"YHC_TEST_GRAPH_CRASH=" + stage, "YHC_TEST_GRAPH_CASE=" + cut,
		"YHC_TEST_GRAPH_SQLITE=" + os.Getenv("YHC_TEST_GRAPH_SQLITE"),
		"HOME=" + dir, "TMPDIR=" + dir, "USERPROFILE=" + dir, "TEMP=" + dir,
		"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "TERM=dumb",
	}
	return cmd
}

type graphCrashModel struct {
	*tuiRecoveryModel
	cut        string
	requests   [][]*schema.Message
	beforeExit func() error
}

func (m *graphCrashModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.requests = append(m.requests, in)
	if m.cut == "final-queued" && len(m.requests) == 2 {
		if err := m.beforeExit(); err != nil {
			return nil, err
		}
	}
	request := 2
	if m.cut == "later-results" {
		request = 3
	}
	if m.cut == "resume-to-model" {
		request = 1
	}
	if (graphResultsCut(m.cut) || m.cut == "resume-to-model") && len(m.requests) == request {
		if err := verifyGraphResults(in, m.cut); err != nil {
			return nil, err
		}
		if m.beforeExit != nil {
			if err := m.beforeExit(); err != nil {
				return nil, err
			}
		}
		os.Exit(graphCrashExit)
	}
	return m.tuiRecoveryModel.Stream(ctx, in, opts...)
}

func graphResultsCut(cut string) bool {
	switch cut {
	case "next-model", "batch-results", "error-result", "reopen-results", "hook-results", "later-results", "cold-results", "queued-results":
		return true
	}
	return false
}

// Check the actual input to the provider, including order and error state.
// An event, a synthetic repair message or a UI row is not a tool result.
func verifyGraphResults(in []*schema.Message, cut string) error {
	var results []string
	attachments := 0
	for _, msg := range in {
		if msg != nil && msg.Role == schema.User && msg.Content == "hook attachment" {
			attachments++
		}
		if msg == nil || msg.Role != schema.Tool {
			continue
		}
		if cut == "error-result" {
			if msg.Extra["is_error"] != true || !strings.Contains(msg.Content, "failure after write") {
				return errors.New("lost tool failure")
			}
		} else if cut == "hook-results" {
			if msg.Content != "post-hook result" || msg.Extra["is_error"] == true {
				return errors.New("lost post-hook result")
			}
		} else if msg.Content != "written" || msg.Extra["is_error"] == true {
			return errors.New("tool result changed")
		}
		results = append(results, msg.ToolCallID)
	}
	want := "write-A"
	if cut == "batch-results" || cut == "later-results" || cut == "final-batch" || cut == "final-later" {
		want += ",write-B"
	}
	if strings.Join(results, ",") != want {
		return errors.New("missing, reordered or duplicated result: " + strings.Join(results, ","))
	}
	if cut == "hook-results" && attachments != 1 {
		return errors.New("missing or duplicated hook attachment")
	}
	return nil
}

func runGraphCrashProcess(t *testing.T, cut string) {
	if os.Getenv("YHC_TEST_GRAPH_CASE") == "" || os.Getenv("HOME") == "" || os.Getenv("HOME") != os.Getenv("TMPDIR") {
		t.Fatal("crash helper requires an isolated test directory")
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if cut == "settlement-synced" {
		crashAfterGraphResultSettlement(t, dir)
		return
	}
	if cut == "concurrent-append" || cut == "concurrent-replace" || cut == "concurrent-checkpoint" || cut == "external-replace" || cut == "external-append" {
		rec := transcript.NewSyncRecorder(graphCrashSession, filepath.Join(dir, "transcripts"))
		incoming := []*schema.Message{schema.UserMessage("concurrent append")}
		switch cut {
		case "external-replace", "external-append":
			// Encode a real record with the normal codec, then simulate a
			// legacy process that does not participate in the session lease.
			external := transcript.NewSyncRecorder("external", rec.Dir)
			if err := external.RecordMessages(incoming); err != nil {
				t.Fatal(err)
			}
			if err := external.Close(); err != nil {
				t.Fatal(err)
			}
			if cut == "external-replace" {
				err = os.Rename(external.Path(), rec.Path())
				break
			}
			data, readErr := os.ReadFile(external.Path())
			if readErr != nil {
				t.Fatal(readErr)
			}
			f, openErr := os.OpenFile(rec.Path(), os.O_WRONLY|os.O_APPEND, 0)
			if openErr != nil {
				t.Fatal(openErr)
			}
			_, err = f.Write(data)
			err = errors.Join(err, f.Sync(), f.Close())
		case "concurrent-replace":
			err = rec.AtomicReplace(incoming)
		case "concurrent-checkpoint":
			err = rec.ReplaceWithReplacements(incoming, nil)
		default:
			err = rec.RecordMessages(incoming)
		}
		if strings.HasPrefix(cut, "concurrent-") {
			if err == nil || !strings.Contains(err.Error(), "file lease is already held") {
				t.Fatalf("expected the recovering session to exclude %s: %v", cut, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		if err := rec.Close(); err != nil {
			t.Fatal(err)
		}
		os.Exit(graphCrashExit)
	}
	registry := tools.NewRegistry()
	writeEffect := func(value string) error {
		f, err := os.OpenFile(filepath.Join(dir, "effects"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := f.WriteString(value); err != nil {
			return err
		}
		return f.Sync()
	}
	var calls []schema.ToolCall
	var names []string
	for _, suffix := range []string{"A", "B"} {
		name := "GraphWrite" + suffix
		registry.Register(tools.ToolImpl{
			Info: &schema.ToolInfo{Name: name},
			ExecuteCtx: func(_ context.Context, input string) (string, error) {
				if cut == "entered-tool" {
					os.Exit(graphCrashExit)
				}
				if cut == "hook-results" && !strings.Contains(input, "approved-edit") {
					return "", errors.New("permission edit not applied")
				}
				if err := writeEffect(suffix); err != nil {
					return "", err
				}
				if cut == "later-write" {
					if data, _ := os.ReadFile(filepath.Join(dir, "effects")); string(data) == "AA" {
						os.Exit(graphCrashExit)
					}
				}
				if cut == "after-write" || cut == "partial-batch" || cut == "resume-then-crash" {
					os.Exit(graphCrashExit)
				}
				if cut == "error-result" {
					return "", errors.New("failure after write")
				}
				return "written", nil
			},
		})
		names = append(names, name)
		calls = append(calls, schema.ToolCall{ID: "write-" + suffix, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: "{}"}})
		if c := os.Getenv("YHC_TEST_GRAPH_CASE"); c != "partial-batch" && c != "batch-results" && c != "final-batch" {
			break
		}
	}
	app := New(Config{ReducedMotion: true})
	defer app.CancelContextCapture()
	chat := &graphCrashModel{tuiRecoveryModel: &tuiRecoveryModel{}, cut: cut}
	id := graphCrashSession
	resuming := cut == "resume" || cut == "resume-then-crash" || cut == "reopen" || cut == "resume-to-model"
	if resuming {
		id = "8e696281-e233-4877-bcc1-ef1f95fc42e6"
	} else {
		chat.responses = []*schema.Message{{Role: schema.Assistant, ToolCalls: calls, ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"}}}
		if strings.HasPrefix(cut, "later-") || cut == "final-later" {
			another := calls[0]
			another.ID = "write-B"
			chat.responses = append(chat.responses, &schema.Message{
				Role: schema.Assistant, ToolCalls: []schema.ToolCall{another}, ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"},
			})
		}
	}
	cfg := engine.QueryEngineConfig{
		CWD: dir, SessionID: id, TranscriptDir: filepath.Join(dir, "transcripts"),
		ChatModel: chat, ToolRegistry: registry, ToolSelection: &tools.ToolSelection{Names: names},
		PermissionPrompt: app.MakePermissionPromptFn(), CommandEntrypoint: commands.EntrypointTUI,
		EnableLongSessionServices: true,
	}
	finalCase := os.Getenv("YHC_TEST_GRAPH_CASE")
	if strings.HasPrefix(finalCase, "final-") || os.Getenv("YHC_TEST_GRAPH_SQLITE") != "" {
		configureGraphFinalization(t, &cfg, finalCase, resuming)
	}
	if cut == "later-pre-hook" {
		cfg.HookExecutor = hooks.NewExecutor()
		cfg.HookExecutor.RegisterPreTool(func(_ context.Context, _, id string, _ map[string]any) *hooks.PreToolHookResult {
			if id == "write-B" {
				os.Exit(graphCrashExit)
			}
			return nil
		})
	}
	if cut == "pre-hook" || os.Getenv("YHC_TEST_GRAPH_CASE") == "hook-results" {
		cfg.HookExecutor = hooks.NewExecutor()
		cfg.HookExecutor.RegisterPreTool(func(context.Context, string, string, map[string]any) *hooks.PreToolHookResult {
			if err := writeEffect("H"); err != nil {
				t.Error(err)
				return nil
			}
			if cut == "pre-hook" {
				os.Exit(graphCrashExit)
			}
			return nil
		})
		cfg.HookExecutor.RegisterPostTool(func(context.Context, string, string, map[string]any, string) *hooks.PostToolHookResult {
			if err := writeEffect("P"); err != nil {
				t.Error(err)
				return nil
			}
			return &hooks.PostToolHookResult{
				ReplaceResult: true, UpdatedResult: "post-hook result",
				Attachments: []*schema.Message{{Role: schema.User, Content: "hook attachment", Extra: map[string]any{"is_meta": true, "attachment_kind": "hook"}}},
			}
		})
	}
	// Completion delivery runs after the terminal and before stream close.
	// Force those boundaries apart for one real idle recovery.
	var release graphCrashCompletion
	if cut == "resume" && finalCase == "denied" {
		release = make(graphCrashCompletion)
		cfg.NotifyManager = notify.NewNotificationManager()
		cfg.NotifyManager.AddHandler(release)
	}
	q, err := engine.OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if release != nil {
		defer close(release)
	}
	if cut == "queued-results" || cut == "final-queued" {
		chat.beforeExit = func() error {
			_, err := q.EnqueueUserInput(engine.UserTurnInput{Prompt: "queued before crash", Delivery: engine.PromptDeliveryNextTurn})
			return err
		}
	}
	if resuming {
		previous := os.Getenv("YHC_TEST_GRAPH_CASE")
		if cut == "resume-then-crash" || cut == "resume-to-model" {
			previous = "accepted"
		}
		info := session.SessionInfo{SessionID: graphCrashSession, CWD: dir, TranscriptDir: cfg.TranscriptDir}
		if strings.HasPrefix(finalCase, "final-") {
			verifyReopenedGraphTurn(t, q, chat, info, finalCase)
			return
		}
		if graphResultsCut(previous) {
			recoverGraphResults(t, q, app, chat, info, previous)
			return
		}
		resumeGraphCrash(t, q, app, previous, info)
		return
	}
	app.SetEngine(q)
	events, _ := q.SubmitMessage(t.Context(), "append once")
	for _, call := range calls {
		checkGraphTerminal(t, events, engine.TerminalWaitingInput)
		if cut == "awaiting" {
			os.Exit(graphCrashExit)
		}
		decision := engine.PermissionInteractionResult{Decision: engine.PermissionAllowOnce}
		if cut == "denied" {
			decision.Decision = engine.PermissionDeny
		}
		if strings.HasPrefix(cut, "later-") || cut == "final-later" {
			decision.Decision = engine.PermissionAllowSession
		}
		if cut == "hook-results" {
			decision.UpdatedInput = map[string]any{"value": "approved-edit"}
		}
		if !q.ResolvePermissionInteraction(call.ID, decision) {
			t.Fatalf("could not resolve %s", call.ID)
		}
		if cut == "accepted" || cut == "denied" || cut == "stale-reader" {
			os.Exit(graphCrashExit)
		}
		item, ok, err := q.ClaimNextRuntimeItem()
		if err != nil || !ok || item.Kind != engine.RuntimeItemPermissionDecision {
			t.Fatalf("claim %s: ok=%t, err=%v", call.ID, ok, err)
		}
		if cut == "claimed" || cut == "policy-change" || cut == "cancelled" {
			os.Exit(graphCrashExit)
		}
		events, _ = q.SubmitRuntimeItem(t.Context(), item)
	}
	if strings.HasPrefix(finalCase, "final-") {
		verifyGraphFinalTerminal(t, q, events, finalCase)
		return
	}
	checkGraphTerminal(t, events, engine.TerminalCompleted)
}

type graphCrashCompletion chan struct{}

func (graphCrashCompletion) IsSupported() bool { return true }

func (release graphCrashCompletion) Notify(_ context.Context, n *notify.Notification) error {
	if n.Type == notify.NotificationCompletion {
		<-release
	}
	return nil
}

func checkGraphTerminal(t *testing.T, events <-chan engine.QueryEvent, want engine.TerminalReason) {
	t.Helper()
	var terminal *engine.Terminal
	for ev := range events {
		if ev.Type == engine.EventTerminal {
			terminal = ev.TerminalInfo
		}
	}
	wantError := want == engine.TerminalPersistenceError
	if terminal == nil || terminal.Reason != want || (terminal.Err != nil) != wantError {
		t.Fatalf("terminal = %+v, want %s", terminal, want)
	}
}

func recoverGraphResults(t *testing.T, q *engine.QueryEngine, app *App, chat *graphCrashModel, info session.SessionInfo, previous string) {
	t.Helper()
	resumed, err := q.SessionService().ResumeInfo(t.Context(), info)
	if err != nil {
		t.Fatalf("resume recorded results in the original session: %v", err)
	}
	app.SetEngine(q)
	_, pending := q.PendingProjectGraphPermissionRequest()
	if q.SessionID() != info.SessionID || pending || len(resumed.ActionableRequestIDs) != 0 ||
		len(q.RuntimeItems()) != 0 || app.scheduleNextRuntimeWork() != nil || len(chat.requests) != 0 {
		t.Fatal("recovered result left live authorization, automatic work or a model request")
	}
	if err := verifyGraphResults(resumed.Messages, previous); err != nil {
		t.Fatal(err)
	}
	if chat.cut == "reopen" {
		os.Exit(graphCrashExit)
	}
	events, _ := q.SubmitMessage(t.Context(), "summarize the operation")
	checkGraphTerminal(t, events, engine.TerminalCompleted)
	if len(chat.requests) != 1 {
		t.Fatalf("model requests following a single prompt = %d", len(chat.requests))
	}
	if err := verifyGraphResults(chat.requests[0], previous); err != nil {
		t.Fatal(err)
	}
}

func resumeGraphCrash(t *testing.T, q *engine.QueryEngine, app *App, cut string, info session.SessionInfo) {
	service := q.SessionService()
	ledger := engine.RuntimeInputPersistencePath(filepath.Join(info.TranscriptDir, info.SessionID+".jsonl"))
	original, readErr := os.ReadFile(ledger)
	_, err := service.ResumeInfo(t.Context(), info)
	switch cut {
	case "stale-close":
		if err != nil {
			t.Fatal(err)
		}
		// An idle reader has not attempted a claim and therefore has not
		// observed a change to the ledger. Close must still check ownership.
		checkGraphCrashStage(t, os.Getenv("HOME"), "accepted", "resume")
		path := q.GetTranscript().Path()
		before := graphResultData(t, path)
		q.Close()
		if !bytes.Equal(graphResultData(t, path), before) {
			t.Fatal("stale Close overwrote the completed transcript")
		}
		return
	case "stale-reader":
		if err != nil {
			t.Fatal(err)
		}
		checkStaleGraphReader(t, q, ledger)
		return
	case "pre-hook", "entered-tool", "after-write", "partial-batch", "second-crash", "later-write", "later-pre-hook":
		if strings.HasPrefix(cut, "later-") && (readErr != nil || bytes.Contains(original, []byte("graph_results"))) {
			t.Fatal("later tool node retained the previous batch receipt")
		}
		if !errors.Is(err, engine.ErrToolExecutionUncertain) || !strings.Contains(err.Error(), "verify") ||
			!strings.Contains(err.Error(), "fork") || q.SessionID() == info.SessionID {
			t.Fatalf("expected explicit review before activating source, got %v", err)
		}
		fork, _, err := service.ForkInfo(t.Context(), info, "reviewed")
		if err != nil {
			t.Fatalf("fork for manual recovery: %v", err)
		}
		if len(fork.ActionableRequestIDs) != 0 || len(q.RuntimeItems()) != 0 || q.SessionID() == info.SessionID {
			t.Fatal("fork inherited the old permission or queue")
		}
		events, _ := q.SubmitMessage(t.Context(), "summarize the reviewed state")
		checkGraphTerminal(t, events, engine.TerminalCompleted)
		if err := q.RuntimeStateError(); err != nil {
			t.Fatalf("fork state error: %v", err)
		}
		if _, err := service.ResumeInfo(t.Context(), info); !errors.Is(err, engine.ErrToolExecutionUncertain) {
			t.Fatalf("second restore lost the dispatch boundary: %v", err)
		}
		if got, err := os.ReadFile(ledger); err != nil || readErr != nil || !bytes.Equal(original, got) {
			t.Fatalf("source ledger changed during review: %v, %v", readErr, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	app.SetEngine(q)
	if cut == "policy-change" || cut == "cancelled" {
		item, claimed, err := q.ClaimNextRuntimeItem()
		if err != nil || !claimed || item.Kind != engine.RuntimeItemPermissionDecision {
			t.Fatalf("reclaim: claimed=%t, err=%v", claimed, err)
		}
		if cut == "policy-change" {
			if err := q.SetPermissionMode(permission.ModeAcceptEdits); err != nil {
				t.Fatal(err)
			}
			events, _ := q.SubmitRuntimeItem(t.Context(), item)
			checkGraphTerminal(t, events, engine.TerminalWaitingInput)
			if req, pending := q.PendingProjectGraphPermissionRequest(); !pending || req.ToolUseID != "write-A" {
				t.Fatalf("prior policy bypassed reauthorization: %+v", req)
			}
		} else {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			events, _ := q.SubmitRuntimeItem(ctx, item)
			checkGraphTerminal(t, events, engine.TerminalAbortedStreaming)
			late, _ := q.SubmitRuntimeItem(t.Context(), item)
			checkGraphTerminal(t, late, engine.TerminalPersistenceError)
			if _, pending := q.PendingProjectGraphPermissionRequest(); pending {
				t.Fatal("cancelled request is still pending")
			}
		}
		if len(q.RuntimeItems()) != 0 {
			t.Fatal("stale decision remained queued")
		}
		return
	}
	if cut == "awaiting" || cut == "completed" {
		req, ok := q.PendingProjectGraphPermissionRequest()
		if ok != (cut == "awaiting") || ok && req.ToolUseID != "write-A" || app.scheduleNextRuntimeWork() != nil {
			t.Fatalf("unexpected pending request or work: %+v, pending=%t", req, ok)
		}
		return
	}
	// No keyboard input. A recovered, unstarted decision must wake and drain
	// the real Bubble Tea program. A timeout is always a test failure.
	idle := &graphCrashTUI{App: app}
	p := tea.NewProgram(idle, tea.WithoutRenderer(), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignals())
	if _, err := p.Run(); err != nil || idle.terminal == nil || idle.terminal.Reason != engine.TerminalCompleted ||
		app.running || app.eventChan != nil || len(q.RuntimeItems()) != 0 {
		t.Fatalf("idle TUI: %v, terminal=%+v, running=%t, subscribed=%t, queued=%d",
			err, idle.terminal, app.running, app.eventChan != nil, len(q.RuntimeItems()))
	}
}

type graphCrashTUI struct {
	*App
	terminal *engine.Terminal
}

// Let the real reducer consume the terminal. It unsubscribes immediately,
// so a separate stream-close message may never reach the program.
func (m *graphCrashTUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.App.Update(msg)
	switch ev := msg.(type) {
	case engineBatchMsg:
		for _, event := range ev.events {
			if event.Type == engine.EventTerminal {
				m.terminal = event.TerminalInfo
			}
		}
		if ev.done || m.terminal != nil {
			return m, tea.Quit
		}
	case engineEventMsg:
		if ev.event.Type == engine.EventTerminal {
			m.terminal = ev.event.TerminalInfo
			return m, tea.Quit
		}
	case eventsDoneMsg:
		return m, tea.Quit
	}
	return m, cmd
}

// A second reader already has the pending decision in memory when a different
// process recovers it, writes and crashes. Its next claim must not replace the
// dispatch marker with the old snapshot, even if it never reloads the session.
func checkStaleGraphReader(t *testing.T, q *engine.QueryEngine, ledger string) {
	t.Helper()
	if len(q.RuntimeItems()) != 1 {
		t.Fatal("expected an unclaimed approval in the stale reader")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGraphDecisionCrashRecovery$")
	cmd.Env = append(os.Environ(), "YHC_TEST_GRAPH_CRASH=resume-then-crash")
	out, err := cmd.CombinedOutput()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != graphCrashExit {
		t.Fatalf("other writer did not crash after dispatch: %v, %s", err, out)
	}
	path := strings.TrimSuffix(ledger, ".runtime-inputs.json")
	before := make(map[string][]byte)
	for _, file := range []string{path, ledger, path + ".project-graph-checkpoint.json"} {
		before[file], err = os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := q.ClaimNextRuntimeItem(); ok || !errors.Is(err, engine.ErrToolExecutionUncertain) {
		t.Fatalf("stale approval claimed: ok=%t, err=%v", ok, err)
	}
	if _, pending := q.PendingProjectGraphPermissionRequest(); pending ||
		q.ResolvePermissionInteraction("write-A", engine.PermissionInteractionResult{Decision: engine.PermissionAllowOnce}) {
		t.Fatal("stale reader still accepts a permission decision")
	}
	q.Close()
	for file, want := range before {
		if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want) {
			t.Errorf("stale reader changed %s: %v", filepath.Base(file), err)
		}
	}
}

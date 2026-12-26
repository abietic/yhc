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
	"github.com/abietic/yhc/engine/session"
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
		{"pre-hook", "H", "H"},
		{"entered-tool", "", ""},
		{"after-write", "A", "A"},
		{"next-model", "A", "A"},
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
			for i, stage := range stages {
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGraphDecisionCrashRecovery$")
				cmd.Dir = dir
				cmd.Env = []string{
					"YHC_TEST_GRAPH_CRASH=" + stage, "YHC_TEST_GRAPH_CASE=" + tc.cut,
					"HOME=" + dir, "TMPDIR=" + dir, "USERPROFILE=" + dir, "TEMP=" + dir,
					"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "TERM=dumb",
				}
				out, err := cmd.CombinedOutput()
				cancel()
				want := tc.before
				if i > 0 {
					want = tc.after
				}
				got, readErr := os.ReadFile(filepath.Join(dir, "effects"))
				if readErr != nil && !os.IsNotExist(readErr) || string(got) != want {
					t.Errorf("%s writes = %q, want %q (read error %v)", stage, got, want, readErr)
				}
				if stage == "resume" || stage == "completed" {
					if err != nil {
						t.Fatalf("%s: %v\n%s", stage, err, out)
					}
				} else if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != graphCrashExit {
					t.Fatalf("did not reach %s: %v\n%s", stage, err, out)
				}
			}
		})
	}
}

type graphCrashModel struct {
	*tuiRecoveryModel
	cut string
}

func (m *graphCrashModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	if m.cut == "next-model" {
		for _, msg := range in {
			if msg != nil && msg.Role == schema.Tool && msg.ToolCallID == "write-A" && msg.Content == "written" {
				os.Exit(graphCrashExit)
			}
		}
	}
	return m.tuiRecoveryModel.Stream(ctx, in, opts...)
}

func runGraphCrashProcess(t *testing.T, cut string) {
	if os.Getenv("YHC_TEST_GRAPH_CASE") == "" || os.Getenv("HOME") == "" || os.Getenv("HOME") != os.Getenv("TMPDIR") {
		t.Fatal("crash helper requires an isolated test directory")
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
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
			ExecuteCtx: func(context.Context, string) (string, error) {
				if cut == "entered-tool" {
					os.Exit(graphCrashExit)
				}
				if err := writeEffect(suffix); err != nil {
					return "", err
				}
				if cut == "after-write" || cut == "partial-batch" || cut == "resume-then-crash" {
					os.Exit(graphCrashExit)
				}
				return "written", nil
			},
		})
		names = append(names, name)
		calls = append(calls, schema.ToolCall{ID: "write-" + suffix, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: "{}"}})
		if os.Getenv("YHC_TEST_GRAPH_CASE") != "partial-batch" {
			break
		}
	}
	app := New(Config{ReducedMotion: true})
	defer app.CancelContextCapture()
	chat := &graphCrashModel{tuiRecoveryModel: &tuiRecoveryModel{}, cut: cut}
	id := graphCrashSession
	resuming := cut == "resume" || cut == "resume-then-crash"
	if resuming {
		id = "8e696281-e233-4877-bcc1-ef1f95fc42e6"
	} else {
		chat.responses = []*schema.Message{{Role: schema.Assistant, ToolCalls: calls, ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"}}}
	}
	cfg := engine.QueryEngineConfig{
		CWD: dir, SessionID: id, TranscriptDir: filepath.Join(dir, "transcripts"),
		ChatModel: chat, ToolRegistry: registry, ToolSelection: &tools.ToolSelection{Names: names},
		PermissionPrompt: app.MakePermissionPromptFn(), CommandEntrypoint: commands.EntrypointTUI,
		EnableLongSessionServices: true,
	}
	if cut == "pre-hook" {
		cfg.HookExecutor = hooks.NewExecutor()
		cfg.HookExecutor.RegisterPreTool(func(context.Context, string, string, map[string]any) *hooks.PreToolHookResult {
			if err := writeEffect("H"); err != nil {
				t.Error(err)
				return nil
			}
			os.Exit(graphCrashExit)
			return nil
		})
	}
	q, err := engine.OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if resuming {
		previous := os.Getenv("YHC_TEST_GRAPH_CASE")
		if cut == "resume-then-crash" {
			previous = "accepted"
		}
		resumeGraphCrash(t, q, app, previous, session.SessionInfo{SessionID: graphCrashSession, CWD: dir, TranscriptDir: cfg.TranscriptDir})
		return
	}
	app.SetEngine(q)
	events, _ := q.SubmitMessage(t.Context(), "append once")
	for _, call := range calls {
		checkGraphTerminal(t, events, engine.TerminalWaitingInput)
		if cut == "awaiting" {
			os.Exit(graphCrashExit)
		}
		decision := engine.PermissionAllowOnce
		if cut == "denied" {
			decision = engine.PermissionDeny
		}
		if !q.ResolvePermissionInteraction(call.ID, engine.PermissionInteractionResult{Decision: decision}) {
			t.Fatalf("could not resolve %s", call.ID)
		}
		if cut == "accepted" || cut == "denied" || cut == "stale-reader" {
			os.Exit(graphCrashExit)
		}
		item, ok, err := q.ClaimNextRuntimeItem()
		if err != nil || !ok || item.Kind != engine.RuntimeItemPermissionDecision {
			t.Fatalf("claim %s: ok=%t, err=%v", call.ID, ok, err)
		}
		if cut == "claimed" {
			os.Exit(graphCrashExit)
		}
		events, _ = q.SubmitRuntimeItem(t.Context(), item)
	}
	checkGraphTerminal(t, events, engine.TerminalCompleted)
}

func checkGraphTerminal(t *testing.T, events <-chan engine.QueryEvent, want engine.TerminalReason) {
	t.Helper()
	var terminal *engine.Terminal
	for ev := range events {
		if ev.Type == engine.EventTerminal {
			terminal = ev.TerminalInfo
		}
	}
	if terminal == nil || terminal.Reason != want || terminal.Err != nil {
		t.Fatalf("terminal = %+v, want %s", terminal, want)
	}
}

func resumeGraphCrash(t *testing.T, q *engine.QueryEngine, app *App, cut string, info session.SessionInfo) {
	service := q.SessionService()
	ledger := engine.RuntimeInputPersistencePath(filepath.Join(info.TranscriptDir, info.SessionID+".jsonl"))
	original, readErr := os.ReadFile(ledger)
	_, err := service.ResumeInfo(t.Context(), info)
	switch cut {
	case "stale-reader":
		if err != nil {
			t.Fatal(err)
		}
		checkStaleGraphReader(t, q, ledger)
		return
	case "pre-hook", "entered-tool", "after-write", "next-model", "partial-batch", "second-crash":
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
		if cut == "next-model" {
			var results int
			for _, msg := range fork.Messages {
				if msg != nil && msg.Role == schema.Tool && msg.ToolCallID == "write-A" && msg.Content == "written" {
					results++
				}
			}
			if results != 1 {
				t.Fatalf("fork lost or duplicated the recorded result: %d", results)
			}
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
	if cut == "awaiting" || cut == "completed" {
		req, ok := q.PendingProjectGraphPermissionRequest()
		if ok != (cut == "awaiting") || ok && req.ToolUseID != "write-A" || app.scheduleNextRuntimeWork() != nil {
			t.Fatalf("unexpected pending request or work: %+v, pending=%t", req, ok)
		}
		return
	}
	// No keyboard input. A recovered, unstarted decision must wake and drain
	// the real Bubble Tea program. A timeout is always a test failure.
	var terminal *engine.Terminal
	p := tea.NewProgram(app, tea.WithoutRenderer(), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignals(),
		tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
			switch ev := msg.(type) {
			case engineBatchMsg:
				for _, event := range ev.events {
					if event.Type == engine.EventTerminal {
						terminal = event.TerminalInfo
					}
				}
				if ev.done {
					return tea.Quit()
				}
			case engineEventMsg:
				if ev.event.Type == engine.EventTerminal {
					terminal = ev.event.TerminalInfo
				}
			case eventsDoneMsg:
				return tea.Quit()
			}
			return msg
		}))
	if _, err := p.Run(); err != nil || terminal == nil || terminal.Reason != engine.TerminalCompleted {
		t.Fatalf("idle TUI: %v, terminal=%+v", err, terminal)
	}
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

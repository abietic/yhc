package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

// The effect journal lives outside the transcript. A fresh reader must
// neither resubmit an action nor accept a synthetic result as a receipt.
func TestExternalReceiptRecovery(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		runExternalReceiptChild(t, dir, os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"), os.Getenv("YHC_TEST_GOAL_GRAPH_CUT"), os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE"))
		return
	}
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("SQLite example needs Python 3")
				}
			}
			for _, cut := range []string{"lost", "crash", "timeout", "automatic", "nonzero", "ok", "denied", "agent", "agent-cancel", "cancel", "automatic-cancel", "write-crash", "hook-crash", "background-crash"} {
				t.Run(cut, func(t *testing.T) {
					checkExternalReceiptHosts(t, backend, cut)
				})
			}
		})
	}
}

func checkExternalReceiptHosts(t *testing.T, backend, cut string) {
	if _, err := exec.LookPath("bash"); err != nil && !strings.HasPrefix(cut, "agent") && cut != "write-crash" && cut != "hook-crash" {
		t.Skip("Bash unavailable")
	}
	dir := t.TempDir()
	for _, stage := range []string{"writer", "reopen", "again"} {
		if backend == "sqlite" && stage != "writer" {
			if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		cmd := sessionWriterChild(ctx, "TestExternalReceiptRecovery", dir, backend, cut, stage)
		out, err := cmd.CombinedOutput()
		cancel()
		if stage == "writer" && strings.HasSuffix(cut, "crash") {
			if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.ExitCode() != goalGraphExit {
				t.Fatalf("missing crash after effect: %v\n%s", err, out)
			}
		} else if err != nil {
			t.Fatalf("%s: %v\n%s", stage, err, out)
		}
		got, err := os.ReadFile(filepath.Join(dir, "effects"))
		if cut == "denied" {
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatal("denied action executed")
			}
		} else if err != nil || string(got) != "x" {
			t.Fatalf("%s: effects=%q err=%v", stage, got, err)
		}
		if cut == "write-crash" || cut == "hook-crash" {
			content, err := os.ReadFile(filepath.Join(dir, "target"))
			if cut == "hook-crash" && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s: Write ran after pre-tool crash", stage)
			}
			if cut == "write-crash" && (err != nil || string(content) != "written") {
				t.Fatalf("%s: missing Write effect: %q %v", stage, content, err)
			}
		}
	}
}

const externalCallID = "effect-A"

// Count invocations independently of the target, even for idempotent writes.
func appendExternalEffect(dir string) error {
	f, err := os.OpenFile(filepath.Join(dir, "effects"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString("x")
	return errors.Join(err, f.Close())
}

func externalReceiptModel(dir, cut string, registry *tools.Registry, cancel context.CancelFunc) *canonicalScriptModel {
	bash := tools.BashTool()
	if strings.HasSuffix(cut, "cancel") {
		run := bash.ExecuteCtx
		bash.ExecuteCtx = func(action context.Context, input string) (string, error) {
			// Cancel only on progress emitted by the child after its write.
			return run(tools.WithProgressFn(action, func(ev tools.ToolProgressEvent) {
				if strings.Contains(ev.Content, " lines] ") {
					cancel()
				}
			}), input)
		}
	}
	registry.Register(bash)
	cmd := "printf x >> effects"
	args := map[string]any{}
	switch cut {
	case "lost", "automatic", "crash":
		cmd += "; kill -KILL $$"
	case "timeout":
		cmd += "; exec sleep 20"
		args["timeout"] = 1000
	case "cancel", "automatic-cancel":
		cmd += "; for i in {1..100}; do echo written; sleep 0.05; done"
	case "background-crash":
		args["run_in_background"] = true
	case "nonzero":
		cmd += "; (exit 7)"
	}
	args["command"] = cmd
	raw, _ := json.Marshal(args)
	call := canonicalNamedToolCall(externalCallID, "Bash", string(raw))
	if cut == "write-crash" || cut == "hook-crash" {
		write := tools.WriteTool()
		execute := write.ExecuteCtx
		write.ExecuteCtx = func(ctx context.Context, input string) (string, error) {
			if err := appendExternalEffect(dir); err != nil {
				return "", err
			}
			return execute(ctx, input)
		}
		registry.Register(write)
		call = canonicalNamedToolCall(externalCallID, "Write", `{"file_path":"target","content":"written"}`)
	}
	model := &canonicalScriptModel{}
	step := func(c schema.ToolCall) {
		model.responses = append(model.responses, canonicalModelResponse{chunks: []*schema.Message{{Role: schema.Assistant, ToolCalls: []schema.ToolCall{c}, ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"}}}})
	}
	if strings.HasPrefix(cut, "agent") {
		registry.Register(tools.AgentTool())
		registry.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "GraphWrite"}, ExecuteCtx: func(_ context.Context, _ string) (string, error) {
			if err := appendExternalEffect(dir); err != nil {
				return "", err
			}
			if cut == "agent-cancel" {
				cancel()
			}
			return "", fmt.Errorf("private-address: %w", mcp.ErrToolResultUnknown)
		}})
		step(canonicalNamedToolCall(externalCallID, "Agent", `{"description":"append","prompt":"write once"}`))
		step(canonicalNamedToolCall("nested", "GraphWrite", "{}"))
	} else {
		step(call)
	}
	return model
}

func externalReceiptHooks(dir, cut string, mgr *tools.ShellManager) *hooks.Executor {
	executor := hooks.NewExecutor()
	if cut == "crash" {
		executor.RegisterPostToolFailure(func(_ context.Context, name, callID string, _ map[string]any, err error) *hooks.PostToolFailureHookResult {
			if name == "Bash" && callID == externalCallID {
				os.Exit(goalGraphExit)
			}
			return nil
		})
	}
	if strings.HasSuffix(cut, "-crash") {
		if cut == "hook-crash" {
			executor.RegisterPreTool(func(_ context.Context, name, callID string, _ map[string]any) *hooks.PreToolHookResult {
				if name == "Write" && callID == externalCallID {
					if err := appendExternalEffect(dir); err != nil {
						os.Exit(2)
					}
					os.Exit(goalGraphExit)
				}
				return nil
			})
		} else {
			executor.RegisterPostTool(func(action context.Context, name, callID string, _ map[string]any, result string) *hooks.PostToolHookResult {
				if callID == externalCallID {
					if cut == "background-crash" {
						_, tail, found := strings.Cut(result, "Shell ID: ")
						shellID, _, _ := strings.Cut(tail, "\n")
						if !found {
							os.Exit(3)
						}
						input, _ := json.Marshal(map[string]any{"bash_id": shellID, "wait": true, "timeout_ms": 5000})
						feedback, err := tools.BashOutputTool().ExecuteCtx(tools.WithShellManager(action, mgr), string(input))
						if err != nil || !strings.Contains(feedback, "Status: completed") {
							fmt.Fprintln(os.Stderr, feedback, err)
							os.Exit(4)
						}
					}
					os.Exit(goalGraphExit)
				}
				return nil
			})
		}
	}
	return executor
}

func runExternalReceiptChild(t *testing.T, dir, backend, cut, stage string) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	registry := tools.NewRegistry()
	model := externalReceiptModel(dir, cut, registry, cancel)
	cfg := sessionWriterConfig(t, dir, backend, model, registry)
	cfg.ToolSelection = &tools.ToolSelection{Names: []string{"Bash", "Agent", "GraphWrite", "Write"}}
	automatic := strings.HasPrefix(cut, "automatic") || strings.HasPrefix(cut, "agent")
	if automatic {
		cfg.PermissionMode = permission.ModeBypassPermissions
	}
	if stage == "writer" {
		if cut == "background-crash" {
			cfg.ShellManager = tools.NewShellManager()
		}
	} else {
		cfg.SessionID = "8e696281-e233-4877-bcc1-ef1f95fc42e6"
	}
	cfg.HookExecutor = externalReceiptHooks(dir, cut, cfg.ShellManager)
	q, err := OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	uncertain := cut != "ok" && cut != "nonzero" && cut != "denied"
	if stage != "writer" {
		resumed, err := q.SessionService().ResumeInfo(t.Context(), session.SessionInfo{SessionID: goalGraphSession, CWD: dir, TranscriptDir: dir})
		if uncertain && !automatic {
			if !errors.Is(err, ErrToolExecutionUncertain) || q.SessionID() == goalGraphSession {
				t.Errorf("expected manual review, got %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		} else if len(resumed.ActionableRequestIDs) != 0 || (resumed.Metadata.Status == string(TerminalCompleted)) == uncertain {
			t.Fatalf("resume: %v status=%v", err, resumed.Metadata.Status)
		}
		if _, pending := q.PendingProjectGraphPermissionRequest(); pending || model.callCount != 0 || len(q.RuntimeItems()) != 0 {
			t.Fatal("unexpected work on reopen")
		}
		return
	}
	events, _ := q.SubmitMessage(ctx, "append once")
	end := collectGraphHITLEvents(events)
	if !automatic {
		if end.request == nil || end.terminal == nil || end.terminal.Reason != TerminalWaitingInput {
			t.Fatalf("expected approval: %+v result=%v", end.terminal, end.toolResult)
		}
		decision := PermissionAllowOnce
		if cut == "denied" {
			decision = PermissionDeny
		}
		if !q.ResolvePermissionInteraction(externalCallID, PermissionInteractionResult{Decision: decision}) {
			t.Fatal("missing decision")
		}
		events, _ = q.SubmitRuntimeItem(ctx, mustClaimGraphDecision(t, q))
		end = collectGraphHITLEvents(events)
	}
	if end.terminal == nil || slices.Index(end.types, EventTerminal) != len(end.types)-1 {
		t.Fatal("missing unique last terminal")
	}
	if !uncertain {
		if end.terminal.Reason != TerminalCompleted || model.callCount != 2 {
			t.Fatalf("terminal=%+v calls=%d", end.terminal, model.callCount)
		}
		return
	}
	wantCalls := 1
	if strings.HasPrefix(cut, "agent") {
		wantCalls = 2
	}
	if automatic && strings.HasSuffix(cut, "cancel") && end.terminal.Reason != TerminalAbortedTools {
		t.Errorf("cancellation lost: %+v", end.terminal)
	}
	if !errors.Is(end.terminal.Err, ErrToolExecutionUncertain) || end.terminal.Reason == TerminalCompleted || model.callCount != wantCalls || strings.Contains(end.terminal.Err.Error(), "private-address") {
		t.Errorf("unknown: terminal=%+v model=%d tool=%v", end.terminal, model.callCount, end.toolResult)
	}
	if !strings.HasSuffix(cut, "cancel") {
		msg := end.toolResult
		if msg == nil || msg.ToolCallID != externalCallID || msg.Extra["is_error"] != true || !strings.Contains(msg.Content, "Verify") || strings.Contains(msg.Content, "private-address") {
			t.Errorf("missing or unsafe tool result: %+v", msg)
		}
	}
	if !automatic {
		if _, ok, err := q.ClaimNextRuntimeItem(); ok || !errors.Is(err, ErrToolExecutionUncertain) || end.terminal.Reason != TerminalPersistenceError {
			t.Errorf("claim=%v err=%v terminal=%v", ok, err, end.terminal)
		}
	}
}

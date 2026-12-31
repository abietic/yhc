package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

const receiptTool = "mcp__counter__append"

// The server outlives every YHC process. Count the irreversible action before
// dropping the HTTP response, independently of any client-side transcript.
type receiptServer struct {
	calls     atomic.Int32
	connects  atomic.Int32
	cut       string
	committed *os.File
}

func (s *receiptServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var request struct {
		ID     json.RawMessage
		Method string
		Params struct {
			ProtocolVersion string
			Name            string
		}
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var result any
	switch request.Method {
	case "initialize":
		s.connects.Add(1)
		result = map[string]any{"protocolVersion": request.Params.ProtocolVersion, "capabilities": map[string]any{"tools": struct{}{}}, "serverInfo": map[string]string{"name": "counter", "version": "1"}}
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
		return
	case "tools/list":
		result = map[string]any{"tools": []any{map[string]any{"name": "append", "inputSchema": map[string]string{"type": "object"}}}}
	case "tools/call":
		if request.Params.Name != "append" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.calls.Add(1)
		if s.cut == "cancel" {
			// The writer cannot cancel until the server has applied the action.
			// Keep the reply outstanding until that client disconnects.
			_, _ = s.committed.Write([]byte{1})
			<-r.Context().Done()
			return
		}
		if s.cut == "lost" || s.cut == "crash" || s.cut == "automatic" {
			panic(http.ErrAbortHandler)
		}
		reply := map[string]any{"isError": s.cut == "error" || s.cut == "helper", "content": []any{map[string]string{"type": "text", "text": "server receipt"}}}
		if s.cut == "helper" {
			// Same error text as a confirmed business error. Only the
			// structured receipt distinguishes a lost downstream reply.
			reply["_meta"] = map[string]bool{"io.github.abietic.yhc/outcomeUnknown": true}
		}
		result = reply
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
}

func TestMCPReceiptRecovery(t *testing.T) {
	if dir := sessionWriterChildDir(t); dir != "" {
		runMCPReceiptChild(t, dir, os.Getenv("YHC_TEST_GOAL_GRAPH_STORE"), os.Getenv("YHC_TEST_GOAL_GRAPH_CUT"), os.Getenv("YHC_TEST_GOAL_GRAPH_STAGE"))
		return
	}
	for _, backend := range []string{"jsonl", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("bundled SQLite provider requires Python 3")
				}
			}
			for _, cut := range []string{"lost", "crash", "cancel", "automatic", "ok", "error", "denied", "helper"} {
				t.Run(cut, func(t *testing.T) {
					checkMCPReceiptHosts(t, backend, cut)
				})
			}
		})
	}
}

func checkMCPReceiptHosts(t *testing.T, backend, cut string) {
	dir := t.TempDir()
	old, replacement := &receiptServer{cut: cut}, &receiptServer{}
	var ready *os.File
	if cut == "cancel" {
		var err error
		ready, old.committed, err = os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer ready.Close()
		defer old.committed.Close()
	}
	original := httptest.NewServer(old)
	defer original.Close()
	defer original.CloseClientConnections()
	next := httptest.NewServer(replacement)
	defer next.Close()
	for _, stage := range []string{"writer", "reconnect", "replace"} {
		target, server := original, old
		if stage == "replace" {
			target, server = next, replacement
		}
		config := fmt.Sprintf(`{"mcpServers":{"counter":{"type":"http","url":%q}}}`, target.URL)
		if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		if backend == "sqlite" && stage != "writer" {
			if err := os.Remove(filepath.Join(dir, ".yhc-storage", "sqlite-session", goalGraphSession+".jsonl")); err != nil {
				t.Fatal(err)
			}
		}
		previous := server.connects.Load()
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		cmd := sessionWriterChild(ctx, "TestMCPReceiptRecovery", dir, backend, cut, stage)
		if stage == "writer" && ready != nil {
			cmd.Stdin = ready
		}
		out, err := cmd.CombinedOutput()
		cancel()
		if stage == "writer" && cut == "crash" {
			if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != goalGraphExit {
				t.Fatalf("lost response did not reach crash hook: %v\n%s", err, out)
			}
		} else if err != nil {
			t.Fatalf("%s: %v\n%s", stage, err, out)
		}
		want := int32(1)
		if cut == "denied" {
			want = 0
		}
		if server.connects.Load() == previous || old.calls.Load() != want || replacement.calls.Load() != 0 {
			t.Fatalf("%s: connects=%d/%d, calls=%d/%d", stage, old.connects.Load(), replacement.connects.Load(), old.calls.Load(), replacement.calls.Load())
		}
	}
}

func runMCPReceiptChild(t *testing.T, dir, backend, cut, stage string) {
	model := &canonicalScriptModel{responses: []canonicalModelResponse{{chunks: []*schema.Message{{
		Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "append-A", Type: "function", Function: schema.FunctionCall{Name: receiptTool, Arguments: "{}"}}},
		ResponseMeta: &schema.ResponseMeta{FinishReason: "tool_calls"},
	}}}}}
	registry := tools.NewRegistry()
	cfg := sessionWriterConfig(t, dir, backend, model, registry)
	cfg.ToolSelection = &tools.ToolSelection{Names: []string{receiptTool}}
	cfg.MCPManager = nil
	if cut == "automatic" {
		cfg.PermissionMode = permission.ModeBypassPermissions
	}
	if cut == "crash" && stage == "writer" {
		cfg.HookExecutor = hooks.NewExecutor()
		cfg.HookExecutor.RegisterPostToolFailure(func(_ context.Context, name, id string, _ map[string]any, err error) *hooks.PostToolFailureHookResult {
			if name == receiptTool && id == "append-A" && errors.Is(err, ErrToolExecutionUncertain) {
				os.Exit(goalGraphExit)
			}
			return nil
		})
	}
	if stage != "writer" {
		cfg.SessionID = "8e696281-e233-4877-bcc1-ef1f95fc42e6"
	}
	q, err := OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if !registry.Resolve(receiptTool).Enabled {
		t.Fatal("MCP tool not connected")
	}
	if stage != "writer" {
		info := session.SessionInfo{SessionID: goalGraphSession, CWD: dir, TranscriptDir: dir}
		resumed, err := q.SessionService().ResumeInfo(t.Context(), info)
		if cut == "lost" || cut == "crash" || cut == "cancel" || cut == "helper" {
			if !errors.Is(err, ErrToolExecutionUncertain) || q.SessionID() == goalGraphSession {
				t.Errorf("wanted manual review, got %v", err)
			}
		} else if err != nil || len(resumed.ActionableRequestIDs) != 0 {
			t.Fatalf("resume: %v", err)
		} else if cut == "automatic" && resumed.Metadata.Status == string(TerminalCompleted) {
			t.Fatal("missing response persisted as success")
		}
		if _, pending := q.PendingProjectGraphPermissionRequest(); pending {
			t.Error("reconnected host offered stale approval")
		}
		if model.callCount != 0 || len(q.RuntimeItems()) != 0 {
			t.Fatalf("automatic work after reconnect: model=%d, queue=%d", model.callCount, len(q.RuntimeItems()))
		}
		return
	}
	events, _ := q.SubmitMessage(t.Context(), "append once")
	first := collectGraphHITLEvents(events)
	if cut == "automatic" {
		checkUnknownMCPReceipt(t, first, model, false)
		return
	}
	if first.request == nil || first.terminal == nil || first.terminal.Reason != TerminalWaitingInput {
		t.Fatalf("no approval: %+v, events=%v result=%+v", first.terminal, first.types, first.toolResult)
	}
	decision := PermissionAllowOnce
	if cut == "denied" {
		decision = PermissionDeny
	}
	if !q.ResolvePermissionInteraction("append-A", PermissionInteractionResult{Decision: decision}) {
		t.Fatal("approval was not recorded")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events, _ = q.SubmitRuntimeItem(ctx, mustClaimGraphDecision(t, q))
	if cut == "cancel" {
		if _, err := io.ReadFull(os.Stdin, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		cancel()
	}
	end := collectGraphHITLEvents(events)
	if cut == "lost" || cut == "crash" || cut == "cancel" || cut == "helper" {
		checkUnknownMCPReceipt(t, end, model, cut == "cancel")
		if end.terminal.Reason != TerminalPersistenceError {
			t.Fatalf("terminal=%+v", end.terminal)
		}
		if _, ok, err := q.ClaimNextRuntimeItem(); ok || !errors.Is(err, ErrToolExecutionUncertain) {
			t.Fatalf("claim after loss: ok=%v, err=%v", ok, err)
		}
	} else if end.terminal == nil || end.terminal.Reason != TerminalCompleted || model.callCount != 2 {
		t.Fatalf("confirmed response: terminal=%+v, calls=%d, tool=%+v", end.terminal, model.callCount, end.toolResult)
	} else if cut != "denied" && (end.toolResult == nil || (end.toolResult.Extra["is_error"] == true) != (cut == "error") || !strings.Contains(end.toolResult.Content, "server receipt")) {
		t.Fatalf("server response = %+v", end.toolResult)
	}
}

func checkUnknownMCPReceipt(t *testing.T, end graphHITLCollectedEvents, model *canonicalScriptModel, cancelled bool) {
	t.Helper()
	if end.terminal == nil || end.terminal.Reason == TerminalCompleted || !errors.Is(end.terminal.Err, ErrToolExecutionUncertain) || model.callCount != 1 ||
		slices.Index(end.types, EventTerminal) != len(end.types)-1 || !strings.Contains(end.terminal.Err.Error(), "Verify") || strings.Contains(end.terminal.Err.Error(), "127.0.0.1") {
		t.Fatalf("lost receipt: terminal=%+v, calls=%d, events=%v, tool=%+v", end.terminal, model.callCount, end.types, end.toolResult)
	}
	// Cancellation may stop ordinary event delivery. The terminal above
	// and the checks in both fresh hosts are mandatory in either case.
	if cancelled && end.toolResult == nil {
		return
	}
	if msg := end.toolResult; msg == nil || msg.ToolCallID != "append-A" || msg.Extra["is_error"] != true ||
		!strings.Contains(msg.Content, "Verify") || strings.Contains(msg.Content, "127.0.0.1") {
		t.Fatalf("unexpected MCP result: %+v", msg)
	}
}

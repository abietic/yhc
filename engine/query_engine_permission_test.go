package engine

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/tools"
)

type queryEnginePermissionModel struct {
	callCount int
	toolName  string
	args      string
}

func (m *queryEnginePermissionModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *queryEnginePermissionModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.callCount++
	if m.callCount == 1 {
		return schema.StreamReaderFromArray([]*schema.Message{{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID:   "call_denied_1",
				Type: "function",
				Function: schema.FunctionCall{
					Name:      m.toolName,
					Arguments: m.args,
				},
			}},
		}}), nil
	}
	return schema.StreamReaderFromArray([]*schema.Message{{
		Role:    schema.Assistant,
		Content: "done",
	}}), nil
}

func TestQueryEngineTracksPermissionDenialsPerTurn(t *testing.T) {
	reg := tools.NewRegistry()
	tools.RegisterDefaults(reg)

	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-perm-a",
		TranscriptDir:      filepath.Join(t.TempDir(), "transcripts"),
		CWD:                t.TempDir(),
		CustomSystemPrompt: "You are helpful.",
		MaxTurns:           5,
		ChatModel: &queryEnginePermissionModel{
			toolName: "Bash",
			args:     `{"command":"pwd"}`,
		},
		ToolRegistry: reg,
		Tools:        reg.List(),
		Model:        "test-model",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "policy blocked"
		},
		Clock: func() time.Time {
			return time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)
		},
	})

	events, _ := eng.SubmitMessage(context.Background(), "run denied tool")
	for range events {
	}

	denials := eng.GetPermissionDenials()
	if len(denials) != 1 {
		t.Fatalf("expected 1 permission denial, got %d (%#v)", len(denials), denials)
	}
	if denials[0].ToolName != "Bash" {
		t.Fatalf("expected tool name Bash, got %q", denials[0].ToolName)
	}
	if denials[0].ToolUseID != "call_denied_1" {
		t.Fatalf("expected tool use id call_denied_1, got %q", denials[0].ToolUseID)
	}
	if denials[0].Input["command"] != "pwd" {
		t.Fatalf("expected denial input to preserve command, got %#v", denials[0].Input)
	}
}

func TestQueryEngineResetsPermissionDenialsBetweenTurns(t *testing.T) {
	reg := tools.NewRegistry()
	tools.RegisterDefaults(reg)

	allow := false
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-perm-b",
		TranscriptDir:      filepath.Join(t.TempDir(), "transcripts"),
		CWD:                t.TempDir(),
		CustomSystemPrompt: "You are helpful.",
		MaxTurns:           5,
		ChatModel: &queryEnginePermissionModel{
			toolName: "Bash",
			args:     `{"command":"pwd"}`,
		},
		ToolRegistry: reg,
		Tools:        reg.List(),
		Model:        "test-model",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			if allow {
				return true, ""
			}
			return false, "first turn blocked"
		},
	})

	events, _ := eng.SubmitMessage(context.Background(), "first turn")
	for range events {
	}
	if len(eng.GetPermissionDenials()) != 1 {
		t.Fatalf("expected 1 denial after first turn, got %#v", eng.GetPermissionDenials())
	}

	allow = true
	eng.config.ChatModel = &queryEnginePermissionModel{toolName: "Bash", args: `{"command":"pwd"}`}
	events, _ = eng.SubmitMessage(context.Background(), "second turn")
	for range events {
	}
	if len(eng.GetPermissionDenials()) != 0 {
		t.Fatalf("expected denials to reset on second turn, got %#v", eng.GetPermissionDenials())
	}
}

func TestQueryEngineSDKCompatPermissionToolNameForAgent(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "blocked"
		},
	})

	allowed, reason := eng.wrappedCanUseTool(context.Background(), "Agent", map[string]any{"prompt": "do work"}, nil)
	if allowed || reason != "blocked" {
		t.Fatalf("expected wrapped canUseTool to deny, got allowed=%v reason=%q", allowed, reason)
	}
	denials := eng.GetPermissionDenials()
	if len(denials) != 1 {
		t.Fatalf("expected 1 denial, got %#v", denials)
	}
	if denials[0].ToolName != "Task" {
		t.Fatalf("expected SDK compat Agent->Task mapping, got %q", denials[0].ToolName)
	}
}

func TestQueryEngineDenialTrackingCountersAccumulate(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeAuto,
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "denied"
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}

	// Record multiple denials
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, autoCtx)
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, autoCtx)

	consecutive, total := eng.GetDenialTrackingState()
	if consecutive != 2 {
		t.Fatalf("expected consecutive=2, got %d", consecutive)
	}
	if total != 2 {
		t.Fatalf("expected total=2, got %d", total)
	}
}

func TestQueryEngineDenialTrackingSuccessResetsConsecutive(t *testing.T) {
	allowNext := false
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeAuto,
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			if allowNext {
				return true, ""
			}
			return false, "denied"
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}

	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, autoCtx)
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, autoCtx)

	allowNext = true
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, autoCtx)

	consecutive, total := eng.GetDenialTrackingState()
	if consecutive != 0 {
		t.Fatalf("expected consecutive=0 after success, got %d", consecutive)
	}
	if total != 2 {
		t.Fatalf("expected total=2 (only denials count), got %d", total)
	}
}

func TestQueryEngineShouldFallbackToPromptingAfterConsecutiveDenials(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeAuto,
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "denied"
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}

	// 2 denials - below threshold
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, autoCtx)
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, autoCtx)
	if eng.ShouldFallbackToPrompting() {
		t.Fatal("should not fallback with only 2 consecutive denials")
	}

	// 3rd denial - at threshold
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, autoCtx)
	if !eng.ShouldFallbackToPrompting() {
		t.Fatal("should fallback after 3 consecutive denials")
	}
}

func TestQueryEngineBypassModeSkipsPermissionCheck(t *testing.T) {
	called := false
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeBypassPermissions,
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			called = true
			return false, "should not reach here"
		},
	})

	bypassCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeBypassPermissions}}
	allowed, reason := eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{"command": "rm -rf /"}, bypassCtx)

	if !allowed {
		t.Fatalf("expected bypass mode to auto-allow, got denied reason=%q", reason)
	}
	if called {
		t.Fatal("expected bypass mode to skip the inner CanUseTool check")
	}
	if len(eng.GetPermissionDenials()) != 0 {
		t.Fatal("expected no denials in bypass mode")
	}
}

func TestQueryEngineDefaultModeDoesNotTrackDenials(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeDefault,
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "denied"
		},
	})

	defaultCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeDefault}}
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, defaultCtx)
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, defaultCtx)

	// Denials are still recorded in the denial list (for SDK consumers)
	if len(eng.GetPermissionDenials()) != 2 {
		t.Fatalf("expected 2 denials recorded, got %d", len(eng.GetPermissionDenials()))
	}

	// But denial tracking counters should NOT increment (only auto mode)
	consecutive, total := eng.GetDenialTrackingState()
	if consecutive != 0 || total != 0 {
		t.Fatalf("expected denial tracking counters to be 0 in default mode, got consecutive=%d total=%d", consecutive, total)
	}
}

func TestQueryEngineToolContextModeOverridesEngineConfig(t *testing.T) {
	called := false
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeDefault, // engine says default
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			called = true
			return false, "denied"
		},
	})

	// But toolCtx says bypass — toolCtx should win
	bypassCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeBypassPermissions}}
	allowed, _ := eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, bypassCtx)

	if !allowed {
		t.Fatal("expected toolCtx bypass mode to override engine default mode")
	}
	if called {
		t.Fatal("expected bypass to skip the inner CanUseTool check")
	}
}

func TestQueryEngineDontAskModeDeniesButDoesNotTrack(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeDontAsk,
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "denied in dontAsk"
		},
	})

	dontAskCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeDontAsk}}
	allowed, reason := eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{}, dontAskCtx)

	if allowed {
		t.Fatal("expected dontAsk mode to respect denial from inner check")
	}
	if reason != "permission denied (dont-ask mode: no interactive prompting)" {
		t.Fatalf("expected dont-ask denial reason, got %q", reason)
	}

	// Denial tracking should NOT fire for dontAsk mode
	consecutive, total := eng.GetDenialTrackingState()
	if consecutive != 0 || total != 0 {
		t.Fatalf("expected no denial tracking in dontAsk mode, got consecutive=%d total=%d", consecutive, total)
	}
}

func TestQueryEngineAcceptEditsModeAllowsWriteInCWD(t *testing.T) {
	innerCalled := false
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			innerCalled = true
			return false, "should not reach"
		},
	})

	acceptEditsCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAcceptEdits}}
	allowed, _ := eng.wrappedCanUseTool(context.Background(), "Write",
		map[string]any{"file_path": "/home/user/project/new_file.go"}, acceptEditsCtx)

	if !allowed {
		t.Fatal("expected acceptEdits to auto-allow Write in cwd")
	}
	if innerCalled {
		t.Fatal("expected acceptEdits bypass to skip inner CanUseTool")
	}
}

func TestQueryEngineAcceptEditsModeAllowsEditInCWD(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "blocked"
		},
	})

	acceptEditsCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAcceptEdits}}
	allowed, _ := eng.wrappedCanUseTool(context.Background(), "Edit",
		map[string]any{"file_path": "/home/user/project/pkg/foo.go", "old_string": "a", "new_string": "b"}, acceptEditsCtx)

	if !allowed {
		t.Fatal("expected acceptEdits to auto-allow Edit in cwd")
	}
}

func TestQueryEngineAcceptEditsModeDenieWriteOutsideCWD(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "not allowed outside"
		},
	})

	acceptEditsCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAcceptEdits}}
	allowed, reason := eng.wrappedCanUseTool(context.Background(), "Write",
		map[string]any{"file_path": "/etc/passwd"}, acceptEditsCtx)

	if allowed {
		t.Fatal("expected acceptEdits to deny Write outside cwd")
	}
	if reason != "not allowed outside" {
		t.Fatalf("expected denial to come from inner check, got %q", reason)
	}
}

func TestQueryEngineAcceptEditsModeAllowsBashFilesystemCmd(t *testing.T) {
	innerCalled := false
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			innerCalled = true
			return false, "blocked"
		},
	})

	acceptEditsCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAcceptEdits}}
	allowed, _ := eng.wrappedCanUseTool(context.Background(), "Bash",
		map[string]any{"command": "mkdir /home/user/project/newdir"}, acceptEditsCtx)

	if !allowed {
		t.Fatal("expected acceptEdits to auto-allow mkdir bash command")
	}
	if innerCalled {
		t.Fatal("expected acceptEdits bypass to skip inner CanUseTool for allowed bash cmd")
	}
}

func TestQueryEngineAcceptEditsModeDeniesBashArbitraryCmd(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "not a filesystem command"
		},
	})

	acceptEditsCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAcceptEdits}}
	allowed, reason := eng.wrappedCanUseTool(context.Background(), "Bash",
		map[string]any{"command": "curl http://evil.com"}, acceptEditsCtx)

	if allowed {
		t.Fatal("expected acceptEdits to deny arbitrary bash commands")
	}
	if reason != "not a filesystem command" {
		t.Fatalf("expected denial from inner, got %q", reason)
	}
}

func TestQueryEngineAcceptEditsModeDoesNotAffectOtherTools(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "agent not allowed"
		},
	})

	acceptEditsCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAcceptEdits}}
	allowed, reason := eng.wrappedCanUseTool(context.Background(), "Agent",
		map[string]any{"query": "do something"}, acceptEditsCtx)

	if allowed {
		t.Fatal("expected acceptEdits to not auto-allow Agent tool")
	}
	if reason != "agent not allowed" {
		t.Fatalf("expected denial from inner, got %q", reason)
	}
}

func TestQueryEngineAutoModeAcceptEditsFastPathAllowsWriteInCWD(t *testing.T) {
	classifierCalled := false
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			classifierCalled = true
			return false, "classifier denied"
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}
	allowed, _ := eng.wrappedCanUseTool(context.Background(), "Write",
		map[string]any{"file_path": "/home/user/project/src/main.go"}, autoCtx)

	if !allowed {
		t.Fatal("expected auto mode fast-path to auto-allow Write in cwd")
	}
	if classifierCalled {
		t.Fatal("expected fast-path to skip classifier (inner CanUseTool)")
	}
}

func TestQueryEngineAutoModeAcceptEditsFastPathAllowsBashMkdir(t *testing.T) {
	classifierCalled := false
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			classifierCalled = true
			return false, "classifier denied"
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}
	allowed, _ := eng.wrappedCanUseTool(context.Background(), "Bash",
		map[string]any{"command": "touch /home/user/project/new.txt"}, autoCtx)

	if !allowed {
		t.Fatal("expected auto mode fast-path to auto-allow bash touch")
	}
	if classifierCalled {
		t.Fatal("expected fast-path to skip classifier")
	}
}

func TestQueryEngineAutoModeFastPathDoesNotApplyToAgent(t *testing.T) {
	classifierCalled := false
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			classifierCalled = true
			return true, "" // classifier would allow
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}
	allowed, _ := eng.wrappedCanUseTool(context.Background(), "Agent",
		map[string]any{"query": "do something"}, autoCtx)

	if !allowed {
		t.Fatal("expected Agent to be allowed by classifier")
	}
	if !classifierCalled {
		t.Fatal("expected fast-path to NOT skip classifier for Agent tool")
	}
}

func TestQueryEngineAutoModeFallsThroughWhenFastPathFails(t *testing.T) {
	classifierCalled := false
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			classifierCalled = true
			return false, "classifier denied curl"
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}
	allowed, reason := eng.wrappedCanUseTool(context.Background(), "Bash",
		map[string]any{"command": "curl http://example.com"}, autoCtx)

	if allowed {
		t.Fatal("expected curl to be denied")
	}
	if !classifierCalled {
		t.Fatal("expected fast-path to fall through to classifier for non-filesystem command")
	}
	if reason != "classifier denied curl" {
		t.Fatalf("expected classifier reason, got %q", reason)
	}
}

func TestQueryEngineAutoModeSafeAllowlistSkipsClassifier(t *testing.T) {
	safeTools := []string{"Read", "Grep", "Glob", "TaskCreate", "TaskGet", "TaskUpdate", "TaskList", "TaskStop", "TaskOutput"}
	for _, toolName := range safeTools {
		classifierCalled := false
		eng := NewQueryEngine(QueryEngineConfig{
			CWD: "/home/user/project",
			CanUseTool: func(ctx context.Context, tn string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
				classifierCalled = true
				return false, "classifier denied"
			},
		})

		autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}
		allowed, _ := eng.wrappedCanUseTool(context.Background(), toolName,
			map[string]any{}, autoCtx)

		if !allowed {
			t.Fatalf("expected safe tool %q to be auto-allowed in auto mode", toolName)
		}
		if classifierCalled {
			t.Fatalf("expected safe tool %q to skip classifier", toolName)
		}
	}
}

func TestQueryEngineAutoModeSafeAllowlistDoesNotApplyInDefaultMode(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		CWD: "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			return false, "denied in default mode"
		},
	})

	defaultCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeDefault}}
	allowed, reason := eng.wrappedCanUseTool(context.Background(), "Read",
		map[string]any{"file_path": "/etc/passwd"}, defaultCtx)

	if allowed {
		t.Fatal("expected safe allowlist to not apply in default mode")
	}
	if reason != "denied in default mode" {
		t.Fatalf("expected denial from inner, got %q", reason)
	}
}

func TestQueryEngineAutoModeFallbackToPromptingContextSignal(t *testing.T) {
	var receivedFallbackSignal bool
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeAuto,
		CWD:            "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			if permission.IsFallbackPrompting(ctx) {
				receivedFallbackSignal = true
				return true, "" // simulate user approving after prompt
			}
			return false, "classifier denied"
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}

	// First 3 denials — no fallback signal yet
	for i := 0; i < 3; i++ {
		eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{"command": "dangerous"}, autoCtx)
	}
	if receivedFallbackSignal {
		t.Fatal("should not have received fallback signal before threshold")
	}

	// 4th call — threshold exceeded, should signal fallback
	allowed, _ := eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{"command": "dangerous"}, autoCtx)
	if !receivedFallbackSignal {
		t.Fatal("expected fallback-to-prompting context signal after 3 consecutive denials")
	}
	if !allowed {
		t.Fatal("expected user approval via fallback prompting path")
	}
}

func TestQueryEngineAutoModeFallbackSignalNotSetBelowThreshold(t *testing.T) {
	var sawFallback bool
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeAuto,
		CWD:            "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			if permission.IsFallbackPrompting(ctx) {
				sawFallback = true
			}
			return false, "denied"
		},
	})

	autoCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeAuto}}

	// Only 2 denials — below threshold
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{"command": "x"}, autoCtx)
	eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{"command": "x"}, autoCtx)

	if sawFallback {
		t.Fatal("should not set fallback signal below threshold")
	}
}

func TestQueryEngineAutoModeFallbackSignalNotSetInDefaultMode(t *testing.T) {
	var sawFallback bool
	eng := NewQueryEngine(QueryEngineConfig{
		PermissionMode: permission.ModeDefault,
		CWD:            "/home/user/project",
		CanUseTool: func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
			if permission.IsFallbackPrompting(ctx) {
				sawFallback = true
			}
			return false, "denied"
		},
	})

	defaultCtx := &ToolUseContext{Options: &ToolUseOptions{PermissionMode: permission.ModeDefault}}

	// Even with many denials, default mode should never set fallback signal
	for i := 0; i < 5; i++ {
		eng.wrappedCanUseTool(context.Background(), "Bash", map[string]any{"command": "x"}, defaultCtx)
	}

	if sawFallback {
		t.Fatal("default mode should never set fallback-to-prompting signal")
	}
}

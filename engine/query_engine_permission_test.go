package engine

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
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

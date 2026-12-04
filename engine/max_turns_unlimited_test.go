package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type longTurnModel struct {
	mu        sync.Mutex
	toolTurns int
	calls     int
}

func (m *longTurnModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *longTurnModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.mu.Lock()
	m.calls++
	call := m.calls
	m.mu.Unlock()
	if call <= m.toolTurns {
		return schema.StreamReaderFromArray([]*schema.Message{{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID:   fmt.Sprintf("call-%d", call),
				Type: "function",
				Function: schema.FunctionCall{
					Name:      "Read",
					Arguments: `{}`,
				},
			}},
		}}), nil
	}
	return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "deterministic final response"}}), nil
}

func TestQueryZeroMaxTurnsCompletesAfterOneHundredTurns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	maxTurns := 0
	mdl := &longTurnModel{toolTurns: 101}
	var final string
	terminal := Query(ctx, QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "keep going"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "test"},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    mdl,
		ToolExecutor: func(context.Context, string, string) (string, error) { return "ok", nil },
	}, func(evt QueryEvent) {
		for _, msg := range []*schema.Message{evt.AssistantMessage, evt.Message, evt.StreamEvent} {
			if msg != nil && msg.Content != "" {
				final += msg.Content
			}
		}
	})
	if terminal.Reason != TerminalCompleted {
		t.Fatalf("terminal reason = %q, want completed", terminal.Reason)
	}
	if mdl.calls != 102 {
		t.Fatalf("model calls = %d, want 102", mdl.calls)
	}
	if final != "deterministic final response" {
		t.Fatalf("final response = %q", final)
	}
}

func TestQueryShowsFinalRoundLimitOnlyInLastBoundedModelRequest(t *testing.T) {
	for _, limit := range []int{0, 1, 2, 3} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			probe := &roundHistoryCaptureModel{responses: []*schema.Message{
				assistantToolCall("read", "Read", "{}"),
				{Role: schema.Assistant, Content: "verified"},
			}}
			prompt := &schema.Message{Role: schema.System, Content: "unchanged"}
			var executions int
			terminal := Query(t.Context(), QueryParams{
				Messages:     []*schema.Message{{Role: schema.User, Content: "inspect"}},
				SystemPrompt: prompt, QuerySource: QuerySourceSDK, MaxTurns: &limit, ChatModel: probe,
				ToolExecutor: func(context.Context, string, string) (string, error) { executions++; return "observation", nil },
			}, func(QueryEvent) {})
			inputs := probe.snapshot()
			wantCalls, wantReason := 2, TerminalCompleted
			if limit == 1 {
				wantCalls, wantReason = 1, TerminalMaxTurns
			}
			if len(inputs) != wantCalls || executions != 1 || terminal.Reason != wantReason || prompt.Content != "unchanged" {
				t.Fatalf("calls=%d executions=%d terminal=%v prompt=%q", len(inputs), executions, terminal.Reason, prompt.Content)
			}
			for i, messages := range inputs {
				var notices int
				for _, message := range messages {
					if message.Role == schema.System && strings.Contains(message.Content, "final model round") {
						notices++
					}
				}
				if (limit == i+1 && notices != 1) || (limit != i+1 && notices != 0) {
					t.Fatalf("round %d of %d: %d final-round notices", i+1, limit, notices)
				}
			}
		})
	}
}

func TestBuiltInSubagentsDefaultUnlimitedAndExceedOldCaps(t *testing.T) {
	for _, agentType := range []string{"Explore", "Plan", "general-purpose", "verification"} {
		t.Run(agentType, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			registry := tools.NewRegistry()
			registry.Register(tools.ToolImpl{
				Info: &schema.ToolInfo{Name: "Read"},
				ExecuteCtx: func(context.Context, string) (string, error) {
					return "ok", nil
				},
				IsReadOnly: true,
			})
			mdl := &longTurnModel{toolTurns: 101}
			exec := NewSubAgentExecutor(mdl, registry, t.TempDir())
			if got := exec.roleDefinition(agentType).MaxTurns; got != 0 {
				t.Fatalf("default max turns = %d, want unlimited (0)", got)
			}
			result, err := exec.ExecuteAgent(ctx, tools.AgentExecOptions{
				Task:         "keep going",
				SubagentType: agentType,
			})
			if err != nil {
				t.Fatalf("ExecuteAgent: %v", err)
				return
			}
			if result.TurnCount != 102 || result.Result != "deterministic final response" {
				t.Fatalf("result = %#v", result)
			}
		})
	}
}

func TestSubagentNegativeMaxTurnsRejected(t *testing.T) {
	exec := &SubAgentExecutor{}
	if _, err := exec.ExecuteAgent(context.Background(), tools.AgentExecOptions{Task: "x", MaxTurns: -1}); err == nil {
		t.Fatal("negative max turns was accepted")
		return
	}
}

func TestNewQueryEngineNegativeMaxTurnsRejected(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("negative MaxTurns did not panic")
			return
		}
	}()
	_ = NewQueryEngine(QueryEngineConfig{MaxTurns: -1})
}

func TestQueryNegativeMaxTurnsRejected(t *testing.T) {
	maxTurns := -1
	defer func() {
		if got := recover(); got != "engine: MaxTurns must be zero (unlimited) or positive" {
			t.Fatalf("panic = %v, want negative MaxTurns validation error", got)
		}
	}()
	Query(context.Background(), QueryParams{MaxTurns: &maxTurns}, func(QueryEvent) {})
}

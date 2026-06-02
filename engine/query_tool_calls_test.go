package engine

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type partialToolCallModel struct {
	callCount int
}

func (m *partialToolCallModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *partialToolCallModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.callCount++
	if m.callCount == 1 {
		return schema.StreamReaderFromArray([]*schema.Message{
			{
				Role: schema.Assistant,
				ToolCalls: []schema.ToolCall{{
					ID:   "call_1",
					Type: "function",
					Function: schema.FunctionCall{
						Name:      "Bash",
						Arguments: "{}",
					},
				}},
			},
			{
				Role: schema.Assistant,
				ToolCalls: []schema.ToolCall{{
					ID:   "call_1",
					Type: "function",
					Function: schema.FunctionCall{
						Name:      "Bash",
						Arguments: `{"command":"echo hi"}`,
					},
				}},
			},
		}), nil
	}
	return schema.StreamReaderFromArray([]*schema.Message{{
		Role:    schema.Assistant,
		Content: "done",
	}}), nil
}

func TestQueryExecutesMergedStreamToolCallOnce(t *testing.T) {
	ctx := context.Background()
	model := &partialToolCallModel{}
	var calls []string

	maxTurns := 5
	terminal := Query(ctx, QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "run a command"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
		ToolExecutor: func(ctx context.Context, toolName string, jsonInput string) (string, error) {
			calls = append(calls, toolName+":"+jsonInput)
			return "ok", nil
		},
	}, func(QueryEvent) {})

	if terminal.Reason != TerminalCompleted {
		t.Fatalf("expected terminal completed, got %q", terminal.Reason)
	}
	if len(calls) != 1 {
		t.Fatalf("expected 1 tool execution, got %d (%v)", len(calls), calls)
	}
	if calls[0] != `Bash:{"command":"echo hi"}` {
		t.Fatalf("expected finalized tool args, got %q", calls[0])
	}
}

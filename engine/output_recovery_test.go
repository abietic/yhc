package engine

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/execution"
)

func TestOutputRecoveryOmitsMalformedRejectedToolRound(t *testing.T) {
	t.Parallel()
	const fragment = `{"file_path":"draft","content":"partial`
	for _, tt := range []struct {
		name  string
		text  string
		args  string
		mixed bool
	}{
		{"partial arguments", "Starting the draft.", fragment, false},
		{"tool only", "", fragment, false},
		{"whole round rejected", "Starting the draft.", fragment, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var attempts, executions atomic.Int32
			prior := schema.AssistantMessage("", []schema.ToolCall{*makeQueryToolCall("earlier", "Read", `{"file_path":"source"}`)})
			var replay []*schema.Message
			m := &funcModel{fn: func(_ context.Context, input []*schema.Message, _ ...model.Option) (*schema.Message, error) {
				switch attempts.Add(1) {
				case 1, 2:
					calls := []schema.ToolCall{*makeQueryToolCall("cut", "Write", tt.args)}
					if tt.mixed {
						calls = append([]schema.ToolCall{*makeQueryToolCall("also-rejected", "Read", "{}")}, calls...)
					}
					return &schema.Message{Role: schema.Assistant, Content: tt.text, ToolCalls: calls, ResponseMeta: &schema.ResponseMeta{FinishReason: "length"}}, nil
				default:
					replay = input
					return schema.AssistantMessage("done", nil), nil
				}
			}}
			var rejected atomic.Int32
			history := newConversationHistory(nil)
			turns := 5
			terminal := Query(t.Context(), QueryParams{
				Messages:    []*schema.Message{schema.UserMessage("write a draft"), prior, {Role: schema.Tool, ToolCallID: "earlier", ToolName: "Read", Content: "earlier result"}},
				QuerySource: QuerySourceSDK, MaxTurns: &turns, ChatModel: m,
				ToolExecutor: func(context.Context, string, string) (string, error) { executions.Add(1); return "unexpected", nil },
			}, func(e QueryEvent) {
				history.Observe(e)
				if e.Type == EventToolResult && e.ToolResultMessage != nil && e.ToolResultMessage.ToolCallID == "cut" && strings.Contains(e.ToolResultMessage.Content, "truncated") {
					rejected.Add(1)
				}
			})
			if terminal.Reason != TerminalCompleted || attempts.Load() != 3 || executions.Load() != 0 || rejected.Load() != 2 {
				t.Fatalf("terminal=%v attempts=%d executions=%d rejected=%d", terminal, attempts.Load(), executions.Load(), rejected.Load())
			}
			stored := history.Messages()
			if len(stored) == 0 || stored[len(stored)-1].Content != "done" {
				t.Fatal("the subsequent completed answer was not retained")
			}
			for _, msg := range stored {
				if len(msg.ToolCalls) != 0 || msg.Role == schema.Tool {
					t.Errorf("rejected batch retained for next user turn: role=%s tool_calls=%d", msg.Role, len(msg.ToolCalls))
				}
			}
			var calls, results int
			var retained, notice bool
			for _, msg := range replay {
				for _, call := range msg.ToolCalls {
					if call.ID != "earlier" {
						t.Errorf("replayed rejected call %s (%q)", call.ID, call.Function.Arguments)
					}
					calls++
				}
				if msg.Role == schema.Tool {
					if msg.ToolCallID != "earlier" || msg.Content != "earlier result" {
						t.Errorf("unexpected result %s", msg.ToolCallID)
					}
					results++
				}
				if msg.Role == schema.Assistant && msg.Content == tt.text && tt.text != "" {
					retained = true
				}
				if msg.Role == schema.User && strings.Contains(msg.Content, "not executed") {
					notice = true
				}
			}
			if calls != 1 || results != 1 || !notice || retained != (tt.text != "") {
				t.Fatalf("calls=%d results=%d retained=%v notice=%v", calls, results, retained, notice)
			}
		})
	}
}

func TestOutputRecoveryPreservesValidRejectionsAndOriginalEvents(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		omit       bool
	}{
		{"valid object", "  {} ", false},
		{"incomplete object", `{"key":`, true},
		{"wrong argument type", `"value"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := makeQueryToolCall("one", "Write", tc.args)
			message := schema.AssistantMessage("partial", []schema.ToolCall{*call})
			result := &schema.Message{Role: schema.Tool, ToolCallID: call.ID, Content: "rejected"}
			notice := schema.UserMessage("continue")
			stream := &execution.StreamResult{WithheldReason: "max_output_tokens", ToolUseBlocks: []*schema.ToolCall{call}}
			out := outputRecoveryHistory(canonicalModelRoundResult{
				assistantMessages:   []*schema.Message{message},
				malformedTruncation: malformedTruncatedTools(stream),
				toolResults:         []*schema.Message{result},
			}, notice)
			if len(message.ToolCalls) != 1 || message.ToolCalls[0].Function.Arguments != tc.args {
				t.Fatal("recovery rewrote original tool proposal")
			}
			if tc.omit {
				if len(out) != 2 || out[0].Content != "partial" || len(out[0].ToolCalls) != 0 || out[1] != notice {
					t.Fatalf("malformed recovery shape: %v", out)
				}
			} else if len(out) != 3 || out[0] != message || out[1] != result || out[2] != notice || notice.Content != "continue" {
				t.Fatal("well-formed rejection changed")
			}
			stream.ToolCallsCommitted = true
			if malformedTruncatedTools(stream) {
				t.Fatal("committed call treated as truncated")
			}
		})
	}
}

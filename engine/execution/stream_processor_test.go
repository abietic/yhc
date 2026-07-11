package execution

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestProcessStreamAggregatesToolCallChunks(t *testing.T) {
	sr := schema.StreamReaderFromArray([]*schema.Message{
		{Role: schema.Assistant, Content: "Let me"},
		{Role: schema.Assistant, Content: " check"},
		{
			Role: schema.Assistant,
			ResponseMeta: &schema.ResponseMeta{
				FinishReason: "tool_calls",
				Usage:        &schema.TokenUsage{PromptTokens: 12, CompletionTokens: 4, TotalTokens: 16},
			},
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
					Arguments: `{"command":"pwd"}`,
				},
			}},
		},
	})

	var yielded int
	result, err := ProcessStream(context.Background(), sr, nil, func(QueryEvent) {
		yielded++
	})
	if err != nil {
		t.Fatalf("ProcessStream returned error: %v", err)
		return
	}
	if yielded != 4 {
		t.Fatalf("expected 4 yielded chunks, got %d", yielded)
	}
	if len(result.AssistantMessages) != 1 {
		t.Fatalf("expected 1 finalized assistant message, got %d", len(result.AssistantMessages))
	}
	final := result.AssistantMessages[0]
	if final.Content != "Let me check" {
		t.Fatalf("expected merged content, got %q", final.Content)
	}
	if len(final.ToolCalls) != 1 {
		t.Fatalf("expected 1 merged tool call, got %d", len(final.ToolCalls))
	}
	if final.ToolCalls[0].Function.Arguments != `{"command":"pwd"}` {
		t.Fatalf("expected finalized tool args, got %q", final.ToolCalls[0].Function.Arguments)
	}
	if final.ResponseMeta == nil || final.ResponseMeta.Usage == nil || final.ResponseMeta.Usage.TotalTokens != 16 || final.ResponseMeta.FinishReason != "tool_calls" {
		t.Fatalf("expected response metadata to survive stream aggregation, got %#v", final.ResponseMeta)
	}
	if len(result.ToolUseBlocks) != 1 {
		t.Fatalf("expected 1 tool use block, got %d", len(result.ToolUseBlocks))
	}
	if !result.NeedsFollowUp {
		t.Fatal("expected NeedsFollowUp=true")
	}
}

func TestProcessStreamAggregatesAssistantMultiContent(t *testing.T) {
	sr := schema.StreamReaderFromArray([]*schema.Message{
		{
			Role:             schema.Assistant,
			ReasoningContent: "rea",
			AssistantGenMultiContent: []schema.MessageOutputPart{{
				Type: schema.ChatMessagePartTypeReasoning,
				Reasoning: &schema.MessageOutputReasoning{
					Text:      "rea",
					Signature: "sig",
				},
				StreamingMeta: &schema.MessageStreamingMeta{Index: 0},
			}},
		},
		{
			Role:    schema.Assistant,
			Content: "answer",
			AssistantGenMultiContent: []schema.MessageOutputPart{{
				Type:          schema.ChatMessagePartTypeText,
				Text:          "answer",
				StreamingMeta: &schema.MessageStreamingMeta{Index: 1},
			}},
		},
	})

	result, err := ProcessStream(context.Background(), sr, nil, func(QueryEvent) {})
	if err != nil {
		t.Fatalf("ProcessStream returned error: %v", err)
		return
	}
	if len(result.AssistantMessages) != 1 {
		t.Fatalf("expected 1 finalized assistant message, got %d", len(result.AssistantMessages))
	}
	final := result.AssistantMessages[0]
	if final.ReasoningContent != "rea" {
		t.Fatalf("expected merged reasoning content, got %q", final.ReasoningContent)
	}
	if final.Content != "answer" {
		t.Fatalf("expected merged content, got %q", final.Content)
	}
	if len(final.AssistantGenMultiContent) != 2 {
		t.Fatalf("expected 2 assistant output parts, got %d", len(final.AssistantGenMultiContent))
	}
	if final.AssistantGenMultiContent[0].Reasoning == nil || final.AssistantGenMultiContent[0].Reasoning.Signature != "sig" {
		t.Fatalf("expected reasoning signature to survive stream aggregation, got %#v", final.AssistantGenMultiContent[0])
		return
	}
}

func TestProcessStreamTracksAndDrainsStreamingToolResultsInOrder(t *testing.T) {
	exec := NewStreamingToolExecutor()
	sr := schema.StreamReaderFromArray([]*schema.Message{
		{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID:   "call_1",
				Type: "function",
				Function: schema.FunctionCall{
					Name:      "Read",
					Arguments: `{"file_path":"/tmp/a"}`,
				},
			}},
		},
		{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID:   "call_2",
				Type: "function",
				Function: schema.FunctionCall{
					Name:      "Read",
					Arguments: `{"file_path":"/tmp/b"}`,
				},
			}},
		},
	})

	var yieldedToolResults []*schema.Message
	result, err := ProcessStream(context.Background(), sr, exec, func(evt QueryEvent) {
		if evt.Type == QueryEventType("assistant") && evt.Message != nil && len(evt.Message.ToolCalls) > 0 {
			switch evt.Message.ToolCalls[0].ID {
			case "call_1":
				exec.Complete("call_1", "first", false)
			case "call_2":
				exec.Complete("call_2", "second", false)
			}
		}
		if evt.Type == QueryEventType("tool_result") && evt.Message != nil {
			yieldedToolResults = append(yieldedToolResults, evt.Message)
		}
	})
	if err != nil {
		t.Fatalf("ProcessStream returned error: %v", err)
		return
	}
	if len(yieldedToolResults) != 2 {
		t.Fatalf("expected 2 streamed tool results, got %d", len(yieldedToolResults))
	}
	if yieldedToolResults[0].ToolCallID != "call_1" || yieldedToolResults[1].ToolCallID != "call_2" {
		t.Fatalf("expected ordered streamed tool results, got %q then %q", yieldedToolResults[0].ToolCallID, yieldedToolResults[1].ToolCallID)
	}
	if len(result.ToolResults) != 2 {
		t.Fatalf("expected 2 collected tool results, got %d", len(result.ToolResults))
	}
}

func TestProcessStreamAbortDrainsSyntheticToolResults(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	exec := NewStreamingToolExecutor()
	sr := schema.StreamReaderFromArray([]*schema.Message{{
		Role: schema.Assistant,
		ToolCalls: []schema.ToolCall{{
			ID:   "call_abort",
			Type: "function",
			Function: schema.FunctionCall{
				Name:      "Write",
				Arguments: `{"file_path":"/tmp/x","content":"y"}`,
			},
		}},
	}})

	var yieldedToolResults []*schema.Message
	result, err := ProcessStream(ctx, sr, exec, func(evt QueryEvent) {
		if evt.Type == QueryEventType("assistant") {
			cancel()
		}
		if evt.Type == QueryEventType("tool_result") && evt.Message != nil {
			yieldedToolResults = append(yieldedToolResults, evt.Message)
		}
	})
	if err != nil {
		t.Fatalf("ProcessStream returned error: %v", err)
		return
	}
	if len(yieldedToolResults) != 1 {
		t.Fatalf("expected 1 synthetic tool result, got %d", len(yieldedToolResults))
	}
	if yieldedToolResults[0].Content != "Interrupted by user" {
		t.Fatalf("expected interruption content, got %q", yieldedToolResults[0].Content)
	}
	if yieldedToolResults[0].Extra == nil || yieldedToolResults[0].Extra["is_error"] != true {
		t.Fatalf("expected interrupted tool result to be marked as error, got %#v", yieldedToolResults[0].Extra)
		return
	}
	if len(result.ToolResults) != 1 {
		t.Fatalf("expected 1 collected synthetic tool result, got %d", len(result.ToolResults))
	}
}

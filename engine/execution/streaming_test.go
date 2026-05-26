package execution

import (
	"testing"

	"github.com/cloudwego/eino/schema"
)

func makeToolCall(id, name, args string) *schema.ToolCall {
	return &schema.ToolCall{
		ID:   id,
		Type: "function",
		Function: schema.FunctionCall{
			Name:      name,
			Arguments: args,
		},
	}
}

func TestStreamingToolExecutorAddAndComplete(t *testing.T) {
	exec := NewStreamingToolExecutor()

	tc := makeToolCall("call_1", "read", `{"path":"/tmp"}`)
	exec.AddTool(tc, &schema.Message{Role: schema.Assistant})

	if len(exec.pending) != 1 {
		t.Fatalf("expected 1 pending, got %d", len(exec.pending))
	}

	exec.Complete("call_1", "file contents", false)
	results := exec.GetCompleted()
	if len(results) != 1 {
		t.Fatalf("expected 1 completed, got %d", len(results))
	}
	if results[0].ToolCallID != "call_1" {
		t.Errorf("expected tool_call_id 'call_1', got %q", results[0].ToolCallID)
	}
	if results[0].Message.Content != "file contents" {
		t.Errorf("expected 'file contents', got %q", results[0].Message.Content)
	}
}

func TestStreamingToolExecutorGetRemainingOnAbort(t *testing.T) {
	exec := NewStreamingToolExecutor()

	tc := makeToolCall("call_1", "read", `{"path":"/tmp"}`)
	exec.AddTool(tc, &schema.Message{Role: schema.Assistant})
	tc2 := makeToolCall("call_2", "write", `{"path":"/out"}`)
	exec.AddTool(tc2, &schema.Message{Role: schema.Assistant})

	exec.Complete("call_1", "ok", false)
	results := exec.GetRemainingResults(true)

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].ToolCallID != "call_1" {
		t.Errorf("expected 'call_1', got %q", results[0].ToolCallID)
	}
	if results[1].Result != "Interrupted by user" {
		t.Errorf("expected 'Interrupted by user', got %q", results[1].Result)
	}
}

func TestStreamingToolExecutorDiscard(t *testing.T) {
	exec := NewStreamingToolExecutor()

	tc := makeToolCall("call_1", "read", `{"path":"/tmp"}`)
	exec.AddTool(tc, &schema.Message{Role: schema.Assistant})
	exec.Complete("call_1", "ok", false)

	exec.Discard()

	results := exec.GetCompleted()
	if len(results) != 0 {
		t.Fatalf("expected 0 results after discard, got %d", len(results))
	}
	if len(exec.pending) != 0 {
		t.Fatalf("expected 0 pending after discard, got %d", len(exec.pending))
	}
}

func TestStreamingToolExecutorCompleteNonexistent(t *testing.T) {
	exec := NewStreamingToolExecutor()
	exec.Complete("nonexistent", "result", false)
	results := exec.GetCompleted()
	if len(results) != 0 {
		t.Fatalf("expected 0 results for nonexistent tool, got %d", len(results))
	}
}

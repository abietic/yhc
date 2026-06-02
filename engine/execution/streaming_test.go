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

	tc := makeToolCall("call_1", "Read", `{"file_path":"/tmp/a"}`)
	exec.AddTool(tc, &schema.Message{Role: schema.Assistant})

	if len(exec.tools) != 1 {
		t.Fatalf("expected 1 tracked tool, got %d", len(exec.tools))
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

func TestStreamingToolExecutorMaintainsOriginalOrder(t *testing.T) {
	exec := NewStreamingToolExecutor()
	exec.AddTool(makeToolCall("call_1", "Read", `{"file_path":"/tmp/a"}`), &schema.Message{Role: schema.Assistant})
	exec.AddTool(makeToolCall("call_2", "Read", `{"file_path":"/tmp/b"}`), &schema.Message{Role: schema.Assistant})

	exec.Complete("call_2", "second", false)
	if got := exec.GetCompleted(); len(got) != 0 {
		t.Fatalf("expected no results before earlier tool completes, got %d", len(got))
	}

	exec.Complete("call_1", "first", false)
	results := exec.GetCompleted()
	if len(results) != 2 {
		t.Fatalf("expected 2 completed results, got %d", len(results))
	}
	if results[0].ToolCallID != "call_1" || results[1].ToolCallID != "call_2" {
		t.Fatalf("expected ordered results call_1 then call_2, got %q then %q", results[0].ToolCallID, results[1].ToolCallID)
	}
}

func TestStreamingToolExecutorUpdatesExistingToolCall(t *testing.T) {
	exec := NewStreamingToolExecutor()
	exec.AddTool(makeToolCall("call_1", "Bash", "{}"), &schema.Message{Role: schema.Assistant})
	exec.AddTool(makeToolCall("call_1", "Bash", `{"command":"pwd"}`), &schema.Message{Role: schema.Assistant})

	if len(exec.tools) != 1 {
		t.Fatalf("expected 1 tracked tool after update, got %d", len(exec.tools))
	}
	if exec.tools[0].ToolCall == nil || exec.tools[0].ToolCall.Function.Arguments != `{"command":"pwd"}` {
		t.Fatalf("expected updated arguments to be preserved, got %#v", exec.tools[0].ToolCall)
	}
}

func TestStreamingToolExecutorGetRemainingOnAbort(t *testing.T) {
	exec := NewStreamingToolExecutor()

	tc := makeToolCall("call_1", "Read", `{"file_path":"/tmp/a"}`)
	exec.AddTool(tc, &schema.Message{Role: schema.Assistant})
	tc2 := makeToolCall("call_2", "Write", `{"file_path":"/tmp/b","content":"x"}`)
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
	if results[1].Message.Extra == nil || results[1].Message.Extra["is_error"] != true {
		t.Fatalf("expected abort result to be marked as error, got %#v", results[1].Message.Extra)
	}
}

func TestStreamingToolExecutorDiscard(t *testing.T) {
	exec := NewStreamingToolExecutor()

	tc := makeToolCall("call_1", "Read", `{"file_path":"/tmp/a"}`)
	exec.AddTool(tc, &schema.Message{Role: schema.Assistant})
	exec.Complete("call_1", "ok", false)

	exec.Discard()

	results := exec.GetCompleted()
	if len(results) != 0 {
		t.Fatalf("expected 0 results after discard, got %d", len(results))
	}
	if len(exec.tools) != 0 {
		t.Fatalf("expected 0 tracked tools after discard, got %d", len(exec.tools))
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

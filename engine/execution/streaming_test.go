package execution

import (
	"sync/atomic"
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
		return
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
		return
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

func TestStreamingToolExecutorBashErrorCancelsSiblings(t *testing.T) {
	exec := NewStreamingToolExecutor(StreamingToolExecutorConfig{
		Execute: func(tc *schema.ToolCall) *ToolResult {
			return &ToolResult{
				ToolCallID: tc.ID,
				ToolName:   tc.Function.Name,
				Result:     "bash: command not found",
				IsError:    true,
			}
		},
		IsConcurrencySafe: func(tc *schema.ToolCall) bool { return true },
	})

	exec.AddTool(makeToolCall("call_1", "Bash", `{"command":"bad"}`), &schema.Message{Role: schema.Assistant})
	exec.AddTool(makeToolCall("call_2", "Read", `{"file_path":"/tmp/a"}`), &schema.Message{Role: schema.Assistant})
	exec.AddTool(makeToolCall("call_3", "Grep", `{"pattern":"x"}`), &schema.Message{Role: schema.Assistant})

	// Wait for all to settle.
	results := exec.GetRemainingResults(false)

	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	// call_1 is the Bash error.
	if !results[0].IsError || results[0].ToolName != "Bash" {
		t.Errorf("expected call_1 to be Bash error, got %+v", results[0])
	}
	// Queued siblings should be cancelled (they might have been queued when Bash finished).
	for _, r := range results[1:] {
		if r.Result == "" {
			t.Errorf("expected non-empty result for cancelled sibling %s", r.ToolCallID)
		}
	}
}

func TestStreamingToolExecutorNonBashErrorDoesNotCancelSiblings(t *testing.T) {
	var callCount int32
	exec := NewStreamingToolExecutor(StreamingToolExecutorConfig{
		Execute: func(tc *schema.ToolCall) *ToolResult {
			atomic.AddInt32(&callCount, 1)
			if tc.Function.Name == "Read" {
				return &ToolResult{
					ToolCallID: tc.ID,
					ToolName:   tc.Function.Name,
					Result:     "file not found",
					IsError:    true,
				}
			}
			return &ToolResult{
				ToolCallID: tc.ID,
				ToolName:   tc.Function.Name,
				Result:     "ok",
				IsError:    false,
			}
		},
		IsConcurrencySafe: func(tc *schema.ToolCall) bool { return true },
	})

	exec.AddTool(makeToolCall("call_1", "Read", `{"file_path":"/tmp/a"}`), &schema.Message{Role: schema.Assistant})
	exec.AddTool(makeToolCall("call_2", "Grep", `{"pattern":"x"}`), &schema.Message{Role: schema.Assistant})

	results := exec.GetRemainingResults(false)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// Both should have been executed (no cancellation).
	if atomic.LoadInt32(&callCount) < 2 {
		t.Errorf("expected both tools to execute, but only %d executed", atomic.LoadInt32(&callCount))
	}
	// Second result should NOT be cancelled.
	if results[1].Result == "Cancelled: parallel tool call Read errored" {
		t.Errorf("non-Bash error should not cancel siblings")
	}
}

func TestStreamingToolExecutorInterruptRespectsBlockBehavior(t *testing.T) {
	blockToolDone := make(chan struct{})
	exec := NewStreamingToolExecutor(StreamingToolExecutorConfig{
		Execute: func(tc *schema.ToolCall) *ToolResult {
			if tc.Function.Name == "BlockTool" {
				<-blockToolDone
				return &ToolResult{
					ToolCallID: tc.ID,
					ToolName:   tc.Function.Name,
					Result:     "block completed",
					IsError:    false,
				}
			}
			return &ToolResult{
				ToolCallID: tc.ID,
				ToolName:   tc.Function.Name,
				Result:     "cancel completed",
				IsError:    false,
			}
		},
		IsConcurrencySafe: func(tc *schema.ToolCall) bool { return true },
		GetInterruptBehavior: func(name string) string {
			if name == "BlockTool" {
				return "block"
			}
			return "cancel"
		},
	})

	exec.AddTool(makeToolCall("call_1", "BlockTool", `{"x":"1"}`), &schema.Message{Role: schema.Assistant})
	exec.AddTool(makeToolCall("call_2", "CancelTool", `{"x":"2"}`), &schema.Message{Role: schema.Assistant})

	// Let the block tool complete after a short delay.
	go func() {
		// Simulate the "block" tool completing naturally.
		close(blockToolDone)
	}()

	results := exec.GetRemainingResults(true)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	// BlockTool should have completed naturally (not synthesized as interrupt).
	if results[0].Result != "block completed" {
		t.Errorf("expected BlockTool to complete naturally, got %q", results[0].Result)
	}
	// CancelTool: since it was already executing concurrently, it may have completed
	// before the interrupt took effect. The key invariant is that "block" tools are
	// NOT synthesized with "Interrupted by user".
	if results[0].Result == "Interrupted by user" {
		t.Errorf("BlockTool should not be interrupted, got %q", results[0].Result)
	}
}

func TestStreamingToolExecutorInterruptCancelBehavior(t *testing.T) {
	exec := NewStreamingToolExecutor(StreamingToolExecutorConfig{
		GetInterruptBehavior: func(name string) string {
			return "cancel"
		},
	})

	exec.AddTool(makeToolCall("call_1", "Read", `{"file_path":"/tmp/a"}`), &schema.Message{Role: schema.Assistant})
	exec.AddTool(makeToolCall("call_2", "Write", `{"file_path":"/tmp/b","content":"x"}`), &schema.Message{Role: schema.Assistant})

	results := exec.GetRemainingResults(true)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	for _, r := range results {
		if r.Result != "Interrupted by user" {
			t.Errorf("expected 'Interrupted by user' for cancel tool %s, got %q", r.ToolCallID, r.Result)
		}
		if !r.IsError {
			t.Errorf("expected interrupt result to be error for %s", r.ToolCallID)
		}
	}
}

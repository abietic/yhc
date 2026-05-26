package execution

import (
	"sync"

	"github.com/cloudwego/eino/schema"
)

// StreamingToolExecutor executes tools concurrently while the model is still streaming.
// Tools are added mid-stream via AddTool; completed results can be pulled via GetCompleted.
// On abort or discard, generates synthetic tool_result blocks for queued/in-progress tools.
// Mirrors query.ts:560-568, :842-862.
type StreamingToolExecutor struct {
	mu        sync.Mutex
	pending   map[string]*pendingTool
	completed []*ToolResult
	discard   bool
}

type pendingTool struct {
	ToolCall *schema.ToolCall
	Message  *schema.Message
}

// ToolResult holds a completed tool execution result.
type ToolResult struct {
	ToolCallID string
	ToolName   string
	Result     string
	Message    *schema.Message
	IsError    bool
}

// NewStreamingToolExecutor creates a new executor.
func NewStreamingToolExecutor() *StreamingToolExecutor {
	return &StreamingToolExecutor{
		pending: make(map[string]*pendingTool),
	}
}

// AddTool registers a tool call for streaming execution.
func (e *StreamingToolExecutor) AddTool(toolCall *schema.ToolCall, assistantMessage *schema.Message) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.discard {
		return
	}
	e.pending[toolCall.ID] = &pendingTool{
		ToolCall: toolCall,
		Message:  assistantMessage,
	}
}

// Complete marks a tool as completed with its result.
func (e *StreamingToolExecutor) Complete(toolCallID, result string, isError bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.pending[toolCallID]
	if !ok {
		return
	}
	delete(e.pending, toolCallID)

	msg := &schema.Message{
		Role:       schema.Tool,
		Content:    result,
		ToolCallID: toolCallID,
	}
	e.completed = append(e.completed, &ToolResult{
		ToolCallID: toolCallID,
		Result:     result,
		Message:    msg,
		IsError:    isError,
	})
}

// GetCompleted returns all completed tool results since the last call.
func (e *StreamingToolExecutor) GetCompleted() []*ToolResult {
	e.mu.Lock()
	defer e.mu.Unlock()
	results := e.completed
	e.completed = nil
	return results
}

// GetRemainingResults returns completed results and drains pending tools,
// generating synthetic tool_results for aborted tools.
func (e *StreamingToolExecutor) GetRemainingResults(ctxDone bool) []*ToolResult {
	e.mu.Lock()
	defer e.mu.Unlock()

	results := e.completed
	e.completed = nil

	if ctxDone {
		for id := range e.pending {
			msg := &schema.Message{
				Role:       schema.Tool,
				Content:    "Interrupted by user",
				ToolCallID: id,
				Extra:      map[string]any{"is_error": true},
			}
			results = append(results, &ToolResult{
				ToolCallID: id,
				Result:     "Interrupted by user",
				Message:    msg,
				IsError:    true,
			})
		}
		e.pending = make(map[string]*pendingTool)
	}

	return results
}

// Discard clears all pending and completed state.
func (e *StreamingToolExecutor) Discard() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.discard = true
	e.pending = make(map[string]*pendingTool)
	e.completed = nil
}

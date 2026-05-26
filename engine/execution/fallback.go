package execution

import (
	"github.com/cloudwego/eino/schema"
)

// FallbackTriggeredError signals that the model requested fallback.
type FallbackTriggeredError struct {
	OriginalModel string
	FallbackModel string
}

func (e *FallbackTriggeredError) Error() string {
	return "model fallback triggered: " + e.OriginalModel + " -> " + e.FallbackModel
}

// FallbackHandler handles model fallback transitions.
// Mirrors query.ts:893-953.
type FallbackHandler struct {
	CurrentModel  string
	FallbackModel string
}

// HandleFallback resets state for a fallback retry.
func (h *FallbackHandler) HandleFallback(
	assistantMessages []*schema.Message,
	executor *StreamingToolExecutor,
) {
	if executor != nil {
		executor.Discard()
	}
}

// YieldMissingToolResults yields synthetic tool_result blocks for orphaned tool_use blocks.
// Mirrors query.ts:123-149.
func YieldMissingToolResults(
	assistantMessages []*schema.Message,
	errMsg string,
	yield func(QueryEvent),
) {
	for _, msg := range assistantMessages {
		for _, tc := range msg.ToolCalls {
			yield(QueryEvent{
				Type: QueryEventType("tool_result"),
				Message: &schema.Message{
					Role:       schema.Tool,
					Content:    errMsg,
					ToolCallID: tc.ID,
					Extra:      map[string]any{"is_error": true},
				},
			})
		}
	}
}

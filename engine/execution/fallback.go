package execution

import (
	"strings"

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
			toolCallID := strings.TrimSpace(tc.ID)
			if toolCallID == "" {
				toolCallID = strings.TrimSpace(tc.Function.Name)
			}
			if toolCallID == "" {
				// A tool result without an ID is rejected by model providers and
				// cannot be paired safely. Ignore a completely unidentified call.
				continue
			}
			yield(QueryEvent{
				Type: QueryEventType("tool_result"),
				Message: &schema.Message{
					Role:       schema.Tool,
					Content:    errMsg,
					ToolCallID: toolCallID,
					ToolName:   tc.Function.Name,
					Extra:      map[string]any{"is_error": true},
				},
			})
		}
	}
}

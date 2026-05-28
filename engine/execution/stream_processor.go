package execution

import (
	"context"
	"io"

	"github.com/cloudwego/eino/schema"
)

// StreamResult holds the result of processing a model stream.
// Mirrors query.ts:551-557.
type StreamResult struct {
	AssistantMessages []*schema.Message
	ToolUseBlocks     []*schema.ToolCall
	ToolResults       []*schema.Message
	NeedsFollowUp     bool
	Withheld          *schema.Message
	WithheldReason    string // "413", "max_output_tokens", "media_size"
}

// ProcessStream reads the model's streaming output, yielding events and
// feeding tool calls to the StreamingToolExecutor mid-stream.
// Mirrors query.ts:826-863.
func ProcessStream(
	ctx context.Context,
	sr *schema.StreamReader[*schema.Message],
	executor *StreamingToolExecutor,
	yieldFn func(QueryEvent),
) (*StreamResult, error) {
	result := &StreamResult{}

	for {
		msg, err := sr.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}

		// Skip nil chunks (StreamReaderWithConvert drops empty chunks via nil)
		if msg == nil {
			continue
		}

		// Check for API error withholding (413, max_output_tokens, media_size)
		if isAPIError(msg) {
			result.Withheld = msg
			result.WithheldReason = classifyError(msg)
			continue
		}

		// Yield assistant message
		yieldFn(QueryEvent{Type: QueryEventType("assistant"), Message: msg})
		result.AssistantMessages = append(result.AssistantMessages, msg)

		// Collect tool calls
		for i := range msg.ToolCalls {
			result.ToolUseBlocks = append(result.ToolUseBlocks, &msg.ToolCalls[i])
			result.NeedsFollowUp = true

			if executor != nil && ctx.Err() == nil {
				executor.AddTool(&msg.ToolCalls[i], msg)
			}
		}

		// Yield completed streaming tool results
		if executor != nil {
			for _, completed := range executor.GetCompleted() {
				yieldFn(QueryEvent{Type: QueryEventType("tool_result"), Message: completed.Message})
				result.ToolResults = append(result.ToolResults, completed.Message)
			}
		}
	}

	return result, nil
}

// QueryEventType is the event type string.
type QueryEventType string

// QueryEvent is a generic event wrapper.
type QueryEvent struct {
	Type    QueryEventType
	Message *schema.Message
}

func isAPIError(msg *schema.Message) bool {
	if msg.Extra == nil {
		return false
	}
	_, ok := msg.Extra["api_error"]
	return ok
}

func classifyError(msg *schema.Message) string {
	if msg.Extra == nil {
		return ""
	}
	if t, ok := msg.Extra["error_type"].(string); ok {
		return t
	}
	return ""
}

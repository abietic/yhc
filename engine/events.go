package engine

import "github.com/cloudwego/eino/schema"

// QueryEvent is the union type for all events yielded by the query loop.
type QueryEvent struct {
	Type QueryEventType

	// Generic message field for assistant/tool_result/stream events
	Message *schema.Message

	// For assistant messages
	AssistantMessage *schema.Message

	// For tool results
	ToolResultMessage *schema.Message

	// For attachments
	AttachmentMessage *schema.Message

	// For compact boundaries
	CompactBoundaryMessage *schema.Message

	// For tombstones
	TombstoneUUID string

	// For user interruption
	InterruptionToolUse bool

	// For max turns
	MaxTurnsInfo *MaxTurnsInfo

	// For stream events
	StreamEvent *schema.Message
}

// QueryEventType enumerates all event types.
type QueryEventType string

const (
	EventStreamRequestStart QueryEventType = "stream_request_start"
	EventAssistant          QueryEventType = "assistant"
	EventToolResult         QueryEventType = "tool_result"
	EventAttachment         QueryEventType = "attachment"
	EventCompactBoundary    QueryEventType = "compact_boundary"
	EventTombstone          QueryEventType = "tombstone"
	EventUserInterruption   QueryEventType = "user_interruption"
	EventMaxTurnsReached    QueryEventType = "max_turns_reached"
	EventStream             QueryEventType = "stream_event"
)

// MaxTurnsInfo holds max turns event data.
type MaxTurnsInfo struct {
	MaxTurns  int
	TurnCount int
}

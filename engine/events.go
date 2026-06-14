package engine

import (
	"time"

	"github.com/cloudwego/eino/schema"
)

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

	// For tool use summaries
	ToolUseSummary *ToolUseSummaryEvent

	// For command lifecycle notifications
	CommandLifecycle *CommandLifecycleEvent

	// For tool progress updates (streaming progress during execution)
	ToolProgress *ToolProgressEvent

	// For local/background agent task progress snapshots
	TaskProgress *TaskProgressEvent

	// For local TaskCreate/TaskUpdate/TaskStop task-list lifecycle snapshots
	TaskLifecycle *TaskLifecycleEvent

	// For permission requests requiring interactive user input
	PermissionRequest *PermissionRequestEvent

	// For hook status updates (spinner text during hook execution)
	HookStatus *HookStatusEvent

	// For auto-mode classifier lifecycle/progress status.
	ClassifierStatus *ClassifierStatusEvent

	// For terminal (final event when the query loop ends)
	TerminalInfo *Terminal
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
	EventToolUseSummary     QueryEventType = "tool_use_summary"
	EventCommandLifecycle   QueryEventType = "command_lifecycle"
	EventToolProgress       QueryEventType = "tool_progress"
	EventTaskProgress       QueryEventType = "task_progress"
	EventTaskLifecycle      QueryEventType = "task_lifecycle"
	// EventPermissionRequest is reserved for async permission consumers (ACP).
	// Normal TUI/CLI use the synchronous CanUseTool callback bridge.
	// Only emitted when no CanUseTool callback is installed.
	EventPermissionRequest QueryEventType = "permission_request"
	EventTerminal           QueryEventType = "terminal"
	EventHookStatus         QueryEventType = "hook_status"
	EventClassifierStatus   QueryEventType = "classifier_status"
)

// ClassifierStatusPhase is the bounded lifecycle emitted while auto-mode
// classifier work is in progress. Fast paths that skip classifier work do not
// emit these phases.
type ClassifierStatusPhase string

const (
	ClassifierStatusChecking  ClassifierStatusPhase = "checking"
	ClassifierStatusCompleted ClassifierStatusPhase = "completed"
	ClassifierStatusCleared   ClassifierStatusPhase = "cleared"
)

// ClassifierStatusEvent carries structured status for TUI shimmer/progress.
// Completed events include the classifier decision derived from the permission
// result; cleared events bound the UI checking state and should stop shimmer.
type ClassifierStatusEvent struct {
	ToolName  string
	ToolUseID string
	Phase     ClassifierStatusPhase
	Decision  string
	Reason    string
	Message   string
	UpdatedAt time.Time
}

// MaxTurnsInfo holds max turns event data.
type MaxTurnsInfo struct {
	MaxTurns  int
	TurnCount int
}

// ToolUseSummaryEvent holds tool use summary data.
// Mirrors reference messages.ts:5105-5116.
type ToolUseSummaryEvent struct {
	Summary             string
	PrecedingToolUseIDs []string
	UUID                string
	Timestamp           string
}

// CommandLifecyclePhase represents started vs completed.
type CommandLifecyclePhase string

const (
	CommandLifecycleStarted   CommandLifecyclePhase = "started"
	CommandLifecycleCompleted CommandLifecyclePhase = "completed"
)

// CommandLifecycleEvent notifies that a queued command started/completed processing.
// Mirrors query.ts:1600-1643.
type CommandLifecycleEvent struct {
	CommandUUID string
	Phase       CommandLifecyclePhase
}

// ToolProgressEvent carries streaming progress from a running tool.
// Mirrors reference tool progress streaming for Bash and Agent tools.
type ToolProgressEvent struct {
	ToolName  string // which tool is reporting progress
	ToolUseID string // identifies the specific tool invocation
	Content   string // incremental progress text
	IsFinal   bool   // true when the tool has completed
}

// TaskProgressUsage carries reference-shaped local/background agent usage.
type TaskProgressUsage struct {
	TotalTokens int
	ToolUses    int
	DurationMS  int64
}

// TaskProgressEvent carries a reference-shaped SDK system task_progress event
// for a running local/background agent.
type TaskProgressEvent struct {
	Type         string
	Subtype      string
	TaskID       string
	ToolUseID    string
	Description  string
	Usage        TaskProgressUsage
	LastToolName string
	Summary      string
}

// TaskLifecycleEvent carries a bounded snapshot of local task-list mutations
// caused by TaskCreate, TaskUpdate, and TaskStop tool executions.
type TaskLifecycleEvent struct {
	Phase         string
	TaskID        string
	Subject       string
	Description   string
	ActiveForm    string
	Status        string
	Owner         string
	UpdatedFields []string
	UpdatedAt     time.Time
}

// PermissionRequestEvent is emitted when a tool requires interactive
// permission approval. The UI should display a prompt and call
// ResolvePermission on the QueryEngine to unblock the tool.
// Mirrors the Promise-based permission prompt from useCanUseTool.tsx.
type PermissionRequestEvent struct {
	ToolName  string         // the tool requesting permission
	ToolUseID string         // the specific tool invocation ID
	Input     map[string]any // the tool's input parameters
	Message   string         // human-readable description of what the tool wants to do
}

// HookStatusEvent is emitted when a shell hook with a StatusMessage is executing.
// The UI can display this as spinner text to inform the user what hook is running.
type HookStatusEvent struct {
	HookName      string // the hook identifier or command
	StatusMessage string // the human-readable status text
	Phase         string // "running" or "completed"
}

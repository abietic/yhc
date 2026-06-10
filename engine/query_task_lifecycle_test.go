package engine

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/tools"
)

type taskLifecycleModel struct {
	callCount int
}

func (m *taskLifecycleModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *taskLifecycleModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.callCount++
	if m.callCount == 1 {
		return schema.StreamReaderFromArray([]*schema.Message{{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID:   "task_create_1",
				Type: "function",
				Function: schema.FunctionCall{
					Name:      "TaskCreate",
					Arguments: `{"subject":"Add tests","activeForm":"Writing tests"}`,
				},
			}},
		}}), nil
	}
	return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done"}}), nil
}

func TestQueryEmitsTaskLifecycleEventsAfterTaskToolExecution(t *testing.T) {
	manager := tools.NewTaskManager()
	model := &taskLifecycleModel{}
	maxTurns := 3
	var lifecycleEvents []*TaskLifecycleEvent

	terminal := Query(context.Background(), QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "create a task"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
		ToolExecutor: func(ctx context.Context, toolName string, jsonInput string) (string, error) {
			if toolName != "TaskCreate" {
				t.Fatalf("unexpected tool: %s", toolName)
			}
			task := manager.Create("Add tests", "", "Writing tests", nil)
			return "Task #" + task.ID + " created successfully: " + task.Subject, nil
		},
		TaskLifecycleDrainer: manager.DrainLifecycleEvents,
	}, func(evt QueryEvent) {
		if evt.Type == EventTaskLifecycle && evt.TaskLifecycle != nil {
			lifecycleEvents = append(lifecycleEvents, evt.TaskLifecycle)
		}
	})

	if terminal.Reason != TerminalCompleted {
		t.Fatalf("expected terminal completed, got %q", terminal.Reason)
	}
	if len(lifecycleEvents) != 1 {
		t.Fatalf("expected one task lifecycle event, got %d: %#v", len(lifecycleEvents), lifecycleEvents)
	}
	got := lifecycleEvents[0]
	if got.Phase != "created" || got.TaskID != "1" || got.Subject != "Add tests" || got.Status != "pending" {
		t.Fatalf("unexpected lifecycle event: %#v", got)
	}
}

func TestQueryEngineAppStateTasksTrackLocalTaskLifecycle(t *testing.T) {
	manager := tools.NewTaskManager()
	model := &taskLifecycleModel{}
	maxTurns := 3
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:     "session-appstate-local-task",
		CWD:           t.TempDir(),
		TranscriptDir: t.TempDir(),
	})

	terminal := Query(context.Background(), QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "create a task"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
		ToolExecutor: func(ctx context.Context, toolName string, jsonInput string) (string, error) {
			task := manager.Create("Add tests", "", "Writing tests", nil)
			return "Task #" + task.ID + " created successfully: " + task.Subject, nil
		},
		TaskLifecycleDrainer: manager.DrainLifecycleEvents,
	}, func(evt QueryEvent) {
		eng.ObserveAppStateEvent(evt)
	})

	if terminal.Reason != TerminalCompleted {
		t.Fatalf("expected terminal completed, got %q", terminal.Reason)
	}
	snapshot := eng.AppStateSnapshot()
	state, ok := snapshot.Tasks["local:1"]
	if !ok {
		t.Fatalf("expected local task in AppState snapshot, got %#v", snapshot.Tasks)
	}
	if state.Kind != "local_task" || state.Status != "pending" || state.Subject != "Add tests" || state.ActiveForm != "Writing tests" {
		t.Fatalf("unexpected AppState task: %#v", state)
	}
}

func TestQueryEngineAppStateTasksTrackAgentProgressAndTerminalLifecycle(t *testing.T) {
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:     "session-appstate-agent-task",
		CWD:           t.TempDir(),
		TranscriptDir: t.TempDir(),
	})
	progress := QueryEvent{Type: EventTaskProgress, TaskProgress: &TaskProgressEvent{
		Type:         "system",
		Subtype:      "task_progress",
		TaskID:       "agent-123",
		ToolUseID:    "tool-use-123",
		Description:  "Read worker",
		Usage:        TaskProgressUsage{ToolUses: 2, TotalTokens: 99, DurationMS: 250},
		LastToolName: "Read",
		Summary:      "Reading files",
	}}
	eng.ObserveAppStateEvent(progress)
	eng.ObserveAppStateEvent(QueryEvent{Type: EventAttachment, AttachmentMessage: &schema.Message{
		Role:    schema.User,
		Content: "<task-notification></task-notification>",
		Extra: map[string]any{
			"attachment_kind":               "queued_command",
			"command_mode":                  "task-notification",
			"task_notification_status":      "completed",
			"task_notification_agent_id":    "agent-123",
			"task_notification_tool_use_id": "tool-use-123",
			"task_notification_description": "Read worker",
			"task_notification_output_file": "/tmp/agent-123.out",
		},
	}})

	snapshot := eng.AppStateSnapshot()
	state, ok := snapshot.Tasks["agent:agent-123"]
	if !ok {
		t.Fatalf("expected agent task in AppState snapshot, got %#v", snapshot.Tasks)
	}
	if state.Kind != "local_agent" || state.Status != "completed" || state.ToolUseID != "tool-use-123" {
		t.Fatalf("unexpected agent task identity/status: %#v", state)
	}
	if state.Progress.ToolUses != 2 || state.Progress.TotalTokens != 99 || state.Progress.LastToolName != "Read" || state.Progress.Summary != "Reading files" {
		t.Fatalf("unexpected agent progress snapshot: %#v", state.Progress)
	}
	if state.OutputFile != "/tmp/agent-123.out" {
		t.Fatalf("expected output file to be retained, got %q", state.OutputFile)
	}
}

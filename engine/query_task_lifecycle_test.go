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

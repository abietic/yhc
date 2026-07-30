package tui

import (
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine"
)

func TestP294AppRetractsExactAttemptBeforeProjectingNextAttempt(
	t *testing.T,
) {
	app := newTestApp(80, 24)
	first := &engine.ModelAttemptEvent{AttemptID: "attempt-1"}
	app.handleEngineEvent(engine.QueryEvent{
		Type:         engine.EventAssistant,
		ModelAttempt: first,
		Message: &schema.Message{
			Role:             schema.Assistant,
			ReasoningContent: "first reasoning",
			Content:          "first partial",
			ToolCalls: []schema.ToolCall{{
				ID: "failed-tool",
				Function: schema.FunctionCall{
					Name:      "Bash",
					Arguments: `{"command":"false"}`,
				},
			}},
		},
	})
	if _, exists := app.chat.toolsByID["failed-tool"]; !exists {
		t.Fatal("failed attempt tool was not projected before tombstone")
	}
	if _, exists := app.activeTools["failed-tool"]; !exists {
		t.Fatal("failed attempt tool was not tracked before tombstone")
	}
	app.handleEngineEvent(engine.QueryEvent{
		Type:          engine.EventTombstone,
		TombstoneUUID: "attempt-1",
		ModelAttempt:  first,
	})
	for _, item := range app.chat.items {
		switch typed := item.(type) {
		case *AssistantMessage:
			if typed.attemptID == "attempt-1" {
				t.Fatal("failed assistant attempt remained visible")
			}
		case *ThinkingMessage:
			if typed.attemptID == "attempt-1" {
				t.Fatal("failed reasoning attempt remained visible")
			}
		case *ToolMessage:
			if typed.attemptID == "attempt-1" {
				t.Fatal("failed tool attempt remained visible")
			}
		}
	}
	if _, exists := app.chat.toolsByID["failed-tool"]; exists {
		t.Fatal("failed tool remained indexed after tombstone")
	}
	if _, exists := app.activeTools["failed-tool"]; exists {
		t.Fatal("failed tool remained active after tombstone")
	}
	if app.toolProgress.Count() != 0 {
		t.Fatal("failed tool remained in progress display after tombstone")
	}

	second := &engine.ModelAttemptEvent{AttemptID: "attempt-2"}
	app.handleEngineEvent(engine.QueryEvent{
		Type:         engine.EventAssistant,
		ModelAttempt: second,
		Message: &schema.Message{
			Role:    schema.Assistant,
			Content: "second committed",
		},
	})
	if len(app.chat.items) != 1 {
		t.Fatalf("visible items = %d, want 1", len(app.chat.items))
	}
	assistant, ok := app.chat.items[0].(*AssistantMessage)
	if !ok ||
		assistant.attemptID != "attempt-2" ||
		assistant.content != "second committed" {
		t.Fatalf("next attempt projection = %#v", app.chat.items[0])
	}
}

func TestP294TombstoneKeepsSameToolIDOwnedByAnotherAttempt(
	t *testing.T,
) {
	app := newTestApp(80, 24)
	first := &engine.ModelAttemptEvent{AttemptID: "attempt-1"}
	second := &engine.ModelAttemptEvent{AttemptID: "attempt-2"}
	toolMessage := func(arguments string) *schema.Message {
		return &schema.Message{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID: "shared-tool",
				Function: schema.FunctionCall{
					Name:      "Bash",
					Arguments: arguments,
				},
			}},
		}
	}
	app.handleEngineEvent(engine.QueryEvent{
		Type:         engine.EventAssistant,
		ModelAttempt: first,
		Message:      toolMessage(`{"command":"first"}`),
	})
	app.handleEngineEvent(engine.QueryEvent{
		Type:         engine.EventAssistant,
		ModelAttempt: second,
		Message:      toolMessage(`{"command":"second"}`),
	})

	app.handleEngineEvent(engine.QueryEvent{
		Type:          engine.EventTombstone,
		TombstoneUUID: first.AttemptID,
		ModelAttempt:  first,
	})

	tool, exists := app.chat.toolsByID["shared-tool"]
	if !exists || tool.attemptID != second.AttemptID {
		t.Fatalf("new attempt tool index = %#v", tool)
	}
	active, exists := app.activeTools["shared-tool"]
	if !exists || active.attemptID != second.AttemptID {
		t.Fatalf("new attempt active tool = %#v", active)
	}
	progress, exists := app.toolProgress.entries["shared-tool"]
	if !exists || progress.AttemptID != second.AttemptID {
		t.Fatalf("new attempt progress = %#v", progress)
	}
	for _, item := range app.chat.items {
		if toolItem, ok := item.(*ToolMessage); ok &&
			toolItem.attemptID == first.AttemptID {
			t.Fatal("old attempt tool remained visible")
		}
	}
}

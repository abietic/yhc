package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
)

func TestQueryProjectionAssistantAndToolSources(t *testing.T) {
	app := newTestApp(80, 24)
	attempt := &engine.ModelAttemptEvent{AttemptID: "attempt"}
	call := func(id string) schema.ToolCall {
		return schema.ToolCall{ID: id, Function: schema.FunctionCall{Name: "Read", Arguments: "{}"}}
	}
	app.handleEngineEvent(engine.QueryEvent{
		Type: engine.EventStream, ModelAttempt: attempt,
		StreamEvent: &schema.Message{ReasoningContent: "check", Content: "one", ToolCalls: []schema.ToolCall{call("ignored")}},
	})
	app.handleEngineEvent(engine.QueryEvent{Type: engine.EventAssistant, ModelAttempt: attempt, Message: &schema.Message{Content: " two"}})
	answer := app.chat.currentAssistant
	if answer == nil || answer.content != "one two" || answer.attemptID != attempt.AttemptID || !app.streamingCtx.IsStreaming() || len(app.chat.toolsByID) != 0 {
		t.Fatal("stream and assistant deltas should share one answer without starting a stream-only tool")
	}

	app.handleEngineEvent(engine.QueryEvent{
		Type: engine.EventAssistant, ModelAttempt: attempt,
		AssistantMessage: &schema.Message{Content: "final", ToolCalls: []schema.ToolCall{call("a")}},
		Message:          &schema.Message{Content: "ignored", ToolCalls: []schema.ToolCall{call("ignored")}},
	})
	app.handleEngineEvent(engine.QueryEvent{Type: engine.EventAssistant, ModelAttempt: attempt, Message: &schema.Message{ToolCalls: []schema.ToolCall{call("b")}}})
	if answer.content != "final" || !answer.finished || app.thinkingInd.IsActive() || len(app.activeTools) != 2 || len(app.chat.toolsByID) != 2 {
		t.Fatalf("answer=%q finished=%t tools=%v", answer.content, answer.finished, app.activeToolsOrder)
	}
	for _, id := range []string{"a", "b"} {
		if tool := app.chat.toolsByID[id]; tool == nil || tool.attemptID != attempt.AttemptID || app.activeTools[id] == nil {
			t.Fatalf("tool %q lost attempt ownership", id)
		}
	}
	app.handleEngineEvent(engine.QueryEvent{
		Type:              engine.EventToolResult,
		ToolResultMessage: &schema.Message{ToolCallID: "a", Content: "failed", Extra: map[string]any{"is_error": false}},
		Message:           &schema.Message{ToolCallID: "b", Content: "ignored"},
	})
	app.handleEngineEvent(engine.QueryEvent{
		Type:    engine.EventToolResult,
		Message: &schema.Message{ToolCallID: "b", Content: "ok", Extra: map[string]any{"is_error": true}},
	})
	first, second := app.chat.toolsByID["a"], app.chat.toolsByID["b"]
	if first.status != ToolError || first.output != "failed" || second.status != ToolSuccess || second.output != "ok" || len(app.activeTools) != 0 {
		t.Fatalf("tool outcomes = %v %q, %v %q", first.status, first.output, second.status, second.output)
	}
}

func TestQueryProjectionFailedCommandCommit(t *testing.T) {
	events := []engine.QueryEvent{
		{Type: engine.EventCommandResult, CommandResult: &engine.CommandResultEvent{
			Status: engine.CommandResultSucceeded, Action: commands.ActionPlanMode, FollowUpPrompt: "draft a plan",
		}},
		{
			Type: engine.EventTerminal, Message: &schema.Message{Content: "stopped"},
			TerminalInfo: &engine.Terminal{Reason: engine.TerminalPersistenceError, Err: errors.New("checkpoint failed")},
		},
	}
	for _, mode := range []string{"single", "batch"} {
		t.Run(mode, func(t *testing.T) {
			app, _ := newQueueTestApp(t)
			app.running = true
			id := app.queryID
			if mode == "single" {
				for _, event := range events {
					app.Update(engineEventMsg{queryID: id, event: event})
				}
				app.Update(eventsDoneMsg{queryID: id})
			} else {
				app.Update(engineBatchMsg{queryID: id, events: events, done: true})
			}
			if app.queryID != id || app.running || app.pendingCommandPrompt != "" || app.cancelFn != nil {
				t.Fatal("failed command commit left a follow-up")
			}
			var messages []string
			for _, item := range app.chat.Items() {
				if msg, ok := item.(*SystemMessage); ok {
					messages = append(messages, msg.content)
				}
			}
			if len(messages) != 2 || messages[0] != "stopped" || !strings.Contains(messages[1], "checkpoint failed") {
				t.Fatalf("terminal messages = %q", messages)
			}
		})
	}
}

package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/queue"
	"github.com/abietic/yhc/tools"
)

// queueDrainModel returns tool calls on turn 1, then "done" on turn 2.
type queueDrainModel struct {
	callCount int
}

func (m *queueDrainModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *queueDrainModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.callCount++
	if m.callCount == 1 {
		// First turn: emit a tool call to force a second turn
		return schema.StreamReaderFromArray([]*schema.Message{
			{Role: schema.Assistant, Content: "", ToolCalls: []schema.ToolCall{{
				ID:       "tc1",
				Function: schema.FunctionCall{Name: "noop", Arguments: "{}"},
			}}},
		}), nil
	}
	// Second turn: end
	return schema.StreamReaderFromArray([]*schema.Message{
		{Role: schema.Assistant, Content: "done"},
	}), nil
}

func TestQueryDrainsQueueBetweenTurns(t *testing.T) {
	ctx := context.Background()
	mdl := &queueDrainModel{}

	qm := queue.NewManager()
	qm.Enqueue(&queue.Command{
		UUID:     "cmd-1",
		Mode:     "prompt",
		Priority: queue.PriorityNext,
		Prompt:   "queued user message",
		Origin:   "sdk",
	})

	maxTurns := 5
	params := QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "start"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "sys"},
		ChatModel:    mdl,
		QueueManager: qm,
		MaxTurns:     &maxTurns,
		ToolUseContext: &ToolUseContext{
			Options: &ToolUseOptions{
				Tools: []*schema.ToolInfo{{Name: "noop"}},
			},
		},
		Deps: &QueryDeps{
			UUID: func() string { return "uuid-1" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				sr, err := chatModel.Stream(callCtx, messages)
				return &execution.CallModelResult{StreamReader: sr}, err
			},
		},
	}

	var lifecycleEvents []*CommandLifecycleEvent
	var attachmentMessages []*schema.Message

	Query(ctx, params, func(evt QueryEvent) {
		if evt.Type == EventCommandLifecycle && evt.CommandLifecycle != nil {
			lifecycleEvents = append(lifecycleEvents, evt.CommandLifecycle)
		}
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil {
			if evt.AttachmentMessage.Extra != nil {
				if kind, ok := evt.AttachmentMessage.Extra["attachment_kind"].(string); ok && kind == "queued_command" {
					attachmentMessages = append(attachmentMessages, evt.AttachmentMessage)
				}
			}
		}
	})

	// Should have received a lifecycle started event
	if len(lifecycleEvents) < 1 {
		t.Fatal("expected at least 1 lifecycle event")
	}
	gotStarted := false
	gotCompleted := false
	for _, ev := range lifecycleEvents {
		if ev.CommandUUID == "cmd-1" && ev.Phase == CommandLifecycleStarted {
			gotStarted = true
		}
		if ev.CommandUUID == "cmd-1" && ev.Phase == CommandLifecycleCompleted {
			gotCompleted = true
		}
	}
	if !gotStarted {
		t.Fatal("expected lifecycle started for cmd-1")
	}
	if !gotCompleted {
		t.Fatal("expected lifecycle completed for cmd-1")
	}

	// Should have received the attachment message
	if len(attachmentMessages) != 1 {
		t.Fatalf("expected 1 queued command attachment, got %d", len(attachmentMessages))
	}
	att := attachmentMessages[0]
	if att.Content != "queued user message" {
		t.Fatalf("expected queued prompt content, got %q", att.Content)
	}
	if att.Extra["command_uuid"] != "cmd-1" {
		t.Fatalf("expected command_uuid=cmd-1, got %v", att.Extra["command_uuid"])
	}
	if att.Extra["attachment_kind"] != "queued_command" {
		t.Fatalf("expected attachment_kind=queued_command, got %v", att.Extra["attachment_kind"])
	}
	if att.Extra["command_mode"] != "prompt" {
		t.Fatalf("expected command_mode=prompt, got %v", att.Extra["command_mode"])
	}
	if att.Extra["command_origin"] != "sdk" {
		t.Fatalf("expected command_origin=sdk, got %v", att.Extra["command_origin"])
	}
	if att.Extra["is_meta"] != false {
		t.Fatalf("expected human queued command is_meta=false, got %#v", att.Extra)
	}
	if att.Extra["command_priority"] != string(queue.PriorityNext) {
		t.Fatalf("expected command_priority=next, got %#v", att.Extra)
	}
}

func TestQueryDrainsUserInputEnqueuedDuringToolRound(t *testing.T) {
	ctx := context.Background()
	mdl := &queueDrainModel{}
	manager := queue.NewManager()
	maxTurns := 5
	var lifecycle []*CommandLifecycleEvent
	terminal := Query(ctx, QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "start"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "sys"},
		ChatModel:    mdl,
		QueueManager: manager,
		MaxTurns:     &maxTurns,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{
			Tools: []*schema.ToolInfo{{Name: "noop"}},
		}},
		ToolExecutor: func(context.Context, string, string) (string, error) {
			manager.Enqueue(&queue.Command{
				UUID: "busy-user", Mode: "prompt", Source: queue.SourceUser,
				Priority: queue.PriorityNext, Prompt: "steer during tool",
			})
			return "ok", nil
		},
		Deps: &QueryDeps{
			UUID: func() string { return "uuid-1" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				sr, err := chatModel.Stream(callCtx, messages)
				return &execution.CallModelResult{StreamReader: sr}, err
			},
		},
	}, func(event QueryEvent) {
		if event.CommandLifecycle != nil {
			lifecycle = append(lifecycle, event.CommandLifecycle)
		}
	})

	if terminal.Reason != TerminalCompleted || manager.Len() != 0 || mdl.callCount != 2 {
		t.Fatalf("terminal=%#v queue=%d calls=%d", terminal, manager.Len(), mdl.callCount)
	}
	if len(lifecycle) != 2 || lifecycle[0].CommandUUID != "busy-user" ||
		lifecycle[0].Phase != CommandLifecycleStarted || lifecycle[1].Phase != CommandLifecycleCompleted {
		t.Fatalf("lifecycle = %#v", lifecycle)
	}
}

func TestQuerySkipsQueueDrainWhenNoCommands(t *testing.T) {
	ctx := context.Background()
	mdl := &queueDrainModel{}

	qm := queue.NewManager()
	// No commands enqueued

	maxTurns := 5
	params := QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "start"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "sys"},
		ChatModel:    mdl,
		QueueManager: qm,
		MaxTurns:     &maxTurns,
		ToolUseContext: &ToolUseContext{
			Options: &ToolUseOptions{
				Tools: []*schema.ToolInfo{{Name: "noop"}},
			},
		},
		Deps: &QueryDeps{
			UUID: func() string { return "uuid-1" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				sr, err := chatModel.Stream(callCtx, messages)
				return &execution.CallModelResult{StreamReader: sr}, err
			},
		},
	}

	lifecycleCount := 0
	Query(ctx, params, func(evt QueryEvent) {
		if evt.Type == EventCommandLifecycle {
			lifecycleCount++
		}
	})

	if lifecycleCount != 0 {
		t.Fatalf("expected no lifecycle events when queue is empty, got %d", lifecycleCount)
	}
}

func TestQueryDrainsOnlyMainThreadCommands(t *testing.T) {
	ctx := context.Background()
	mdl := &queueDrainModel{}

	qm := queue.NewManager()
	qm.Enqueue(&queue.Command{UUID: "main-cmd", Priority: queue.PriorityNext, AgentID: "", Prompt: "for main"})
	qm.Enqueue(&queue.Command{UUID: "sub-cmd", Priority: queue.PriorityNext, AgentID: "sub-agent", Prompt: "for sub"})

	maxTurns := 5
	// Main thread (no AgentID)
	params := QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "start"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "sys"},
		ChatModel:    mdl,
		QueueManager: qm,
		MaxTurns:     &maxTurns,
		ToolUseContext: &ToolUseContext{
			AgentID: "", // main thread
			Options: &ToolUseOptions{
				Tools: []*schema.ToolInfo{{Name: "noop"}},
			},
		},
		Deps: &QueryDeps{
			UUID: func() string { return "uuid-1" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				sr, err := chatModel.Stream(callCtx, messages)
				return &execution.CallModelResult{StreamReader: sr}, err
			},
		},
	}

	var drainedUUIDs []string
	Query(ctx, params, func(evt QueryEvent) {
		if evt.Type == EventCommandLifecycle && evt.CommandLifecycle != nil && evt.CommandLifecycle.Phase == CommandLifecycleStarted {
			drainedUUIDs = append(drainedUUIDs, evt.CommandLifecycle.CommandUUID)
		}
	})

	// Main thread should only drain main-cmd
	if len(drainedUUIDs) != 1 || drainedUUIDs[0] != "main-cmd" {
		t.Fatalf("expected only main-cmd drained on main thread, got %v", drainedUUIDs)
	}
}

func TestQueryDrainsAgentPendingMessagesAtToolRoundBoundary(t *testing.T) {
	ctx := context.Background()
	mdl := &queueDrainModel{}
	qm := queue.NewManager()
	maxTurns := 5

	drainCalls := 0
	var attachmentMessages []*schema.Message
	Query(ctx, QueryParams{
		Messages:     []*schema.Message{{Role: schema.User, Content: "start"}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "sys"},
		ChatModel:    mdl,
		QueueManager: qm,
		MaxTurns:     &maxTurns,
		ToolUseContext: &ToolUseContext{
			AgentID: "agent-123",
			Options: &ToolUseOptions{Tools: []*schema.ToolInfo{{Name: "noop"}}},
		},
		AgentPendingMessageDrainer: func(agentID string) []tools.MessagePayload {
			if agentID != "agent-123" {
				t.Fatalf("unexpected agent id for pending drain: %q", agentID)
			}
			drainCalls++
			if drainCalls == 1 {
				return []tools.MessagePayload{
					{From: "coordinator", To: "agent-123", Content: "first queued", Metadata: map[string]any{"command_uuid": "pending-uuid-1"}},
					{From: "coordinator", To: "agent-123", Content: "second queued"},
				}
			}
			return nil
		},
		Deps: &QueryDeps{
			UUID: func() string { return "uuid-agent-pending" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				sr, err := chatModel.Stream(callCtx, messages)
				return &execution.CallModelResult{StreamReader: sr}, err
			},
		},
	}, func(evt QueryEvent) {
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil {
			if evt.AttachmentMessage.Extra != nil {
				if kind, ok := evt.AttachmentMessage.Extra["attachment_kind"].(string); ok && kind == "queued_command" {
					attachmentMessages = append(attachmentMessages, evt.AttachmentMessage)
				}
			}
		}
	})

	if drainCalls == 0 {
		t.Fatal("expected agent pending message drainer to be called")
	}
	if len(attachmentMessages) != 2 {
		t.Fatalf("expected two pending messages to be reinjected, got %d", len(attachmentMessages))
	}
	if attachmentMessages[0].Content != "first queued" || attachmentMessages[1].Content != "second queued" {
		t.Fatalf("expected FIFO pending message reinjection, got %#v", attachmentMessages)
	}
	for _, msg := range attachmentMessages {
		if msg.Extra["is_meta"] != true || msg.Extra["command_mode"] != "prompt" {
			t.Fatalf("expected reference-shaped queued command metadata, got %#v", msg.Extra)
		}
		if msg.Extra["attachment_kind"] != "queued_command" {
			t.Fatalf("expected attachment_kind=queued_command, got %v", msg.Extra["attachment_kind"])
		}
		if msg.Extra["command_uuid"] == "" {
			t.Fatalf("expected non-empty command_uuid, got %#v", msg.Extra)
		}
		if msg.Extra["command_origin"] != "coordinator" {
			t.Fatalf("expected command_origin=coordinator, got %#v", msg.Extra)
		}
		if msg.Extra["command_agent_id"] != "agent-123" {
			t.Fatalf("expected command_agent_id=agent-123, got %#v", msg.Extra)
		}
		if msg.Extra["command_priority"] != string(queue.PriorityNext) {
			t.Fatalf("expected command_priority=next, got %#v", msg.Extra)
		}
		if msg.Extra["command_provenance"] != "send_message" {
			t.Fatalf("expected SendMessage provenance, got %#v", msg.Extra)
		}
		if msg.Extra["payload_from"] != "coordinator" || msg.Extra["payload_to"] != "agent-123" {
			t.Fatalf("expected pending payload routing metadata, got %#v", msg.Extra)
		}
	}
	if attachmentMessages[0].Extra["command_uuid"] != "pending-uuid-1" {
		t.Fatalf("expected pending payload command_uuid metadata to be preserved, got %#v", attachmentMessages[0].Extra)
	}
}

func TestQueryDrainsAgentNotificationsAsTaskNotificationCommands(t *testing.T) {
	ctx := context.Background()
	mdl := &queueDrainModel{}
	qm := queue.NewManager()
	maxTurns := 5

	var attachmentMessages []*schema.Message
	Query(ctx, QueryParams{
		Messages:       []*schema.Message{{Role: schema.User, Content: "start"}},
		SystemPrompt:   &schema.Message{Role: schema.System, Content: "sys"},
		ChatModel:      mdl,
		QueueManager:   qm,
		MaxTurns:       &maxTurns,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{Tools: []*schema.ToolInfo{{Name: "noop"}}}},
		AgentNotificationDrainer: func() []tools.AgentNotification {
			return []tools.AgentNotification{{
				AgentID:     "agent-123",
				ToolUseID:   "tool-use-123",
				Status:      "completed",
				Description: "metadata worker",
				OutputFile:  "/tmp/agent-123.out",
				Message:     "<task-notification>\n<task-id>agent-123</task-id>\n<status>completed</status>\n<summary>Agent completed</summary>\n</task-notification>",
			}}
		},
		Deps: &QueryDeps{
			UUID: func() string { return "task-notification-uuid" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				sr, err := chatModel.Stream(callCtx, messages)
				return &execution.CallModelResult{StreamReader: sr}, err
			},
		},
	}, func(evt QueryEvent) {
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil {
			if evt.AttachmentMessage.Extra != nil {
				if kind, ok := evt.AttachmentMessage.Extra["attachment_kind"].(string); ok && kind == "queued_command" {
					attachmentMessages = append(attachmentMessages, evt.AttachmentMessage)
				}
			}
		}
	})

	if len(attachmentMessages) != 1 {
		t.Fatalf("expected exactly one task notification attachment, got %d", len(attachmentMessages))
	}
	att := attachmentMessages[0]
	if !strings.HasPrefix(att.Content, "<task-notification>") {
		t.Fatalf("expected task-notification XML envelope, got %q", att.Content)
	}
	if att.Extra["attachment_kind"] != "queued_command" {
		t.Fatalf("expected attachment_kind=queued_command, got %#v", att.Extra)
	}
	if att.Extra["command_uuid"] == "" {
		t.Fatalf("expected non-empty command_uuid, got %#v", att.Extra)
	}
	if att.Extra["command_mode"] != "task-notification" {
		t.Fatalf("expected command_mode=task-notification, got %#v", att.Extra)
	}
	if att.Extra["is_meta"] != true || att.Extra["command_origin"] != "task-notification" {
		t.Fatalf("expected terminal task notification to remain meta/non-human, got %#v", att.Extra)
	}
	if att.Extra["command_priority"] != string(queue.PriorityNext) {
		t.Fatalf("expected command_priority=next, got %#v", att.Extra)
	}
	if att.Extra["command_provenance"] != "agent_notification" || att.Extra["task_notification_status"] != "completed" {
		t.Fatalf("expected task-notification classification metadata, got %#v", att.Extra)
	}
	if att.Extra["task_notification_agent_id"] != "agent-123" || att.Extra["task_notification_tool_use_id"] != "tool-use-123" {
		t.Fatalf("expected task notification agent/tool metadata, got %#v", att.Extra)
	}
	if att.Extra["task_notification_output_file"] != "/tmp/agent-123.out" || att.Extra["task_notification_description"] != "metadata worker" {
		t.Fatalf("expected task notification bounded detail metadata, got %#v", att.Extra)
	}
}

func TestQueryEmitsAgentProgressAndStillDeliversTerminalNotification(t *testing.T) {
	ctx := context.Background()
	mdl := &queueDrainModel{}
	qm := queue.NewManager()
	maxTurns := 5

	progressSnapshot := tools.AgentProgressEvent{
		Type:        "system",
		Subtype:     "task_progress",
		TaskID:      "agent-progress-123",
		ToolUseID:   "tool-use-progress-123",
		Description: "Progress worker",
		Usage: tools.AgentProgressUsage{
			TotalTokens: 42,
			ToolUses:    3,
			DurationMS:  100,
		},
		LastToolName: "Read",
		Summary:      "Reading files",
	}
	notification := tools.AgentNotification{
		AgentID:   "agent-progress-123",
		ToolUseID: "tool-use-progress-123",
		Status:    "completed",
		Message:   "<task-notification>\n<task-id>agent-progress-123</task-id>\n<status>completed</status>\n<summary>Agent completed</summary>\n</task-notification>",
	}

	var progressEvents []*TaskProgressEvent
	var notificationAttachments []*schema.Message
	Query(ctx, QueryParams{
		Messages:       []*schema.Message{{Role: schema.User, Content: "start"}},
		SystemPrompt:   &schema.Message{Role: schema.System, Content: "sys"},
		ChatModel:      mdl,
		QueueManager:   qm,
		MaxTurns:       &maxTurns,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{Tools: []*schema.ToolInfo{{Name: "noop"}}}},
		AgentProgressDrainer: func() []tools.AgentProgressEvent {
			return []tools.AgentProgressEvent{progressSnapshot}
		},
		AgentNotificationDrainer: func() []tools.AgentNotification {
			return []tools.AgentNotification{notification}
		},
		Deps: &QueryDeps{
			UUID: func() string { return "task-progress-uuid" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				sr, err := chatModel.Stream(callCtx, messages)
				return &execution.CallModelResult{StreamReader: sr}, err
			},
		},
	}, func(evt QueryEvent) {
		if evt.Type == EventTaskProgress && evt.TaskProgress != nil {
			progressEvents = append(progressEvents, evt.TaskProgress)
		}
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil && evt.AttachmentMessage.Extra != nil {
			if evt.AttachmentMessage.Extra["command_mode"] == "task-notification" {
				notificationAttachments = append(notificationAttachments, evt.AttachmentMessage)
			}
		}
	})

	if len(progressEvents) == 0 {
		t.Fatal("expected at least one task_progress event")
	}
	progress := progressEvents[0]
	if progress.Type != "system" || progress.Subtype != "task_progress" {
		t.Fatalf("expected reference-shaped task_progress system event, got %#v", progress)
	}
	if progress.TaskID != "agent-progress-123" || progress.ToolUseID != "tool-use-progress-123" || progress.Description != "Progress worker" {
		t.Fatalf("unexpected progress identity fields: %#v", progress)
	}
	if progress.Usage.TotalTokens != 42 || progress.Usage.ToolUses != 3 || progress.Usage.DurationMS != 100 {
		t.Fatalf("unexpected progress usage fields: %#v", progress.Usage)
	}
	if progress.LastToolName != "Read" || progress.Summary != "Reading files" {
		t.Fatalf("unexpected progress activity fields: %#v", progress)
	}
	if len(notificationAttachments) != 1 {
		t.Fatalf("expected terminal task-notification to remain delivered once, got %d", len(notificationAttachments))
	}
}

type repeatedQueueDrainModel struct {
	callCount int
}

func (m *repeatedQueueDrainModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *repeatedQueueDrainModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.callCount++
	if m.callCount <= 2 {
		return schema.StreamReaderFromArray([]*schema.Message{
			{Role: schema.Assistant, Content: "", ToolCalls: []schema.ToolCall{{
				ID:       "tc-repeated",
				Function: schema.FunctionCall{Name: "noop", Arguments: "{}"},
			}}},
		}), nil
	}
	return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done"}}), nil
}

func TestQueryDrainsAgentNotificationsOneShotWhenPolledRepeatedly(t *testing.T) {
	ctx := context.Background()
	mdl := &repeatedQueueDrainModel{}
	qm := queue.NewManager()
	maxTurns := 5
	drainCalls := 0
	notification := tools.AgentNotification{
		AgentID:   "agent-123",
		ToolUseID: "tool-use-123",
		Status:    "completed",
		Message:   "<task-notification>\n<task-id>agent-123</task-id>\n<status>completed</status>\n<summary>Agent completed</summary>\n</task-notification>",
	}

	var attachmentMessages []*schema.Message
	Query(ctx, QueryParams{
		Messages:       []*schema.Message{{Role: schema.User, Content: "start"}},
		SystemPrompt:   &schema.Message{Role: schema.System, Content: "sys"},
		ChatModel:      mdl,
		QueueManager:   qm,
		MaxTurns:       &maxTurns,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{Tools: []*schema.ToolInfo{{Name: "noop"}}}},
		AgentNotificationDrainer: func() []tools.AgentNotification {
			drainCalls++
			return []tools.AgentNotification{notification}
		},
		Deps: &QueryDeps{
			UUID: func() string { return "task-notification-uuid" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				sr, err := chatModel.Stream(callCtx, messages)
				return &execution.CallModelResult{StreamReader: sr}, err
			},
		},
	}, func(evt QueryEvent) {
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil && evt.AttachmentMessage.Extra != nil {
			if evt.AttachmentMessage.Extra["command_mode"] == "task-notification" {
				attachmentMessages = append(attachmentMessages, evt.AttachmentMessage)
			}
		}
	})

	if drainCalls < 2 {
		t.Fatalf("expected repeated notification polling, got %d call(s)", drainCalls)
	}
	if len(attachmentMessages) != 1 {
		t.Fatalf("expected one-shot task notification delivery, got %d attachment(s)", len(attachmentMessages))
	}
}

func TestDrainAgentNotificationsAsCommandsIncludesFailedAndKilledStatuses(t *testing.T) {
	commands := drainAgentNotificationsAsCommands(func() []tools.AgentNotification {
		return []tools.AgentNotification{
			{AgentID: "failed-agent", Status: "failed", Message: "<task-notification><status>failed</status></task-notification>"},
			{AgentID: "killed-agent", Status: "killed", Message: "<task-notification><status>killed</status></task-notification>"},
		}
	}, func() string { return "" }, make(map[string]bool))

	if len(commands) != 2 {
		t.Fatalf("expected failed and killed notifications to become commands, got %d", len(commands))
	}
	for _, cmd := range commands {
		if cmd.Mode != "task-notification" {
			t.Fatalf("expected task-notification command mode, got %#v", cmd)
		}
		if strings.TrimSpace(cmd.UUID) == "" {
			t.Fatalf("expected non-empty command UUID fallback, got %#v", cmd)
		}
	}
}

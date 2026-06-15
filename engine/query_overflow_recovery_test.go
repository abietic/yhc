package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/hooks"
)

type scriptedOverflowModel struct {
	streams   [][]*schema.Message
	inputs    [][]*schema.Message
	callCount int
}

func (m *scriptedOverflowModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *scriptedOverflowModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	copied := append([]*schema.Message(nil), input...)
	m.inputs = append(m.inputs, copied)
	idx := m.callCount
	m.callCount++
	if idx >= len(m.streams) {
		return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done"}}), nil
	}
	return schema.StreamReaderFromArray(m.streams[idx]), nil
}

func overflowAPIError(errorType, content string) *schema.Message {
	return &schema.Message{
		Role:    schema.Assistant,
		Content: content,
		Extra: map[string]any{
			"api_error":  true,
			"error_type": errorType,
		},
	}
}

func TestQueryPromptTooLongRetriesWithReactiveCompact(t *testing.T) {
	ctx := context.Background()
	model := &scriptedOverflowModel{streams: [][]*schema.Message{
		{overflowAPIError("413", "Prompt is too long")},
		{overflowAPIError("413", "Prompt still too long after drain")},
		{{Role: schema.Assistant, Content: "resumed after compact"}},
	}}
	maxTurns := 5

	var events []QueryEvent
	terminal := Query(ctx, QueryParams{
		Messages: []*schema.Message{
			{Role: schema.User, Content: strings.Repeat("old context ", 2000)},
			{Role: schema.Assistant, Content: "older answer"},
			{Role: schema.User, Content: "latest question"},
		},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{
			MainLoopModel: "claude-test",
		}},
	}, func(evt QueryEvent) {
		events = append(events, evt)
	})

	if terminal.Reason != TerminalCompleted {
		t.Fatalf("expected completed terminal, got %q", terminal.Reason)
	}
	if model.callCount != 3 {
		t.Fatalf("expected drain retry then reactive compact retry, got %d model calls", model.callCount)
	}
	if len(model.inputs) != 3 {
		t.Fatalf("expected 3 captured inputs, got %d", len(model.inputs))
	}
	drainInput := model.inputs[1]
	foundCollapseStaged := false
	for _, msg := range drainInput {
		if msg != nil && msg.Extra != nil && msg.Extra["subtype"] == "collapse_staged" {
			foundCollapseStaged = true
		}
	}
	if !foundCollapseStaged {
		t.Fatalf("expected collapse drain summary in first retry input, got %#v", drainInput)
	}
	secondInput := model.inputs[2]
	if len(secondInput) < 3 {
		t.Fatalf("expected reactively compacted retry input, got %#v", secondInput)
	}
	foundBoundary := false
	foundSummary := false
	for _, msg := range secondInput {
		if msg == nil || msg.Extra == nil {
			continue
		}
		if msg.Extra["subtype"] == "compact_boundary" {
			foundBoundary = true
		}
		if msg.Extra["subtype"] == "compact_summary" {
			foundSummary = true
		}
	}
	if !foundBoundary || !foundSummary {
		t.Fatalf("expected reactive compact boundary and summary in retry input, got %#v", secondInput)
	}
	var compactBoundaryEvent bool
	for _, evt := range events {
		if evt.Type == EventCompactBoundary && evt.CompactBoundaryMessage != nil && evt.CompactBoundaryMessage.Content == "Prompt is too long" {
			compactBoundaryEvent = true
		}
	}
	if !compactBoundaryEvent {
		t.Fatal("expected compact boundary event for withheld prompt-too-long")
	}
}

func TestQueryPromptTooLongSecondFailureSurfacesTerminalError(t *testing.T) {
	ctx := context.Background()
	model := &scriptedOverflowModel{streams: [][]*schema.Message{
		{overflowAPIError("413", "Prompt is too long")},
		{overflowAPIError("413", "Prompt still too long after drain")},
		{overflowAPIError("413", "Prompt is still too long")},
	}}
	maxTurns := 5
	hookExec := hooks.NewExecutor()
	stopFailureCalled := make(chan *schema.Message, 1)
	hookExec.RegisterStopFailure(func(lastMessage *schema.Message) {
		stopFailureCalled <- lastMessage
	})

	events, terminal := collectEvents(ctx, QueryParams{
		Messages: []*schema.Message{
			{Role: schema.User, Content: strings.Repeat("older prompt ", 600)},
			{Role: schema.Assistant, Content: "older answer"},
			{Role: schema.User, Content: strings.Repeat("big prompt ", 1500)},
		},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
		HookExecutor: hookExec,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{
			MainLoopModel: "claude-test",
		}},
	})

	if terminal.Reason != TerminalPromptTooLong {
		t.Fatalf("expected prompt_too_long terminal, got %q", terminal.Reason)
	}
	if model.callCount != 3 {
		t.Fatalf("expected drain retry and reactive compact retry before surfacing prompt-too-long, got %d calls", model.callCount)
	}
	var surfaced *schema.Message
	for _, evt := range events {
		if msg := assistantEventMessage(evt); msg != nil && strings.Contains(msg.Content, "still too long") {
			surfaced = msg
		}
	}
	if surfaced == nil {
		t.Fatal("expected final prompt-too-long error to surface")
		return
	}
	select {
	case got := <-stopFailureCalled:
		if got == nil || !strings.Contains(got.Content, "still too long") {
			t.Fatalf("unexpected stop-failure payload: %#v", got)
			return
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("expected stop-failure hook for surfaced prompt-too-long")
	}
}

func TestQueryMediaSizeRetriesWithStrippedContext(t *testing.T) {
	ctx := context.Background()
	model := &scriptedOverflowModel{streams: [][]*schema.Message{
		{overflowAPIError("media_size", "media too large")},
		{{Role: schema.Assistant, Content: "continued without media"}},
	}}
	maxTurns := 5

	userWithMedia := &schema.Message{
		Role:    schema.User,
		Content: "Please inspect these files",
		UserInputMultiContent: []schema.MessageInputPart{
			{Type: schema.ChatMessagePartTypeText, Text: "Please inspect these files"},
			{Type: schema.ChatMessagePartTypeFileURL, File: &schema.MessageInputFile{}},
		},
	}

	terminal := Query(ctx, QueryParams{
		Messages:     []*schema.Message{userWithMedia},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
	}, func(QueryEvent) {})

	if terminal.Reason != TerminalCompleted {
		t.Fatalf("expected completed terminal, got %q", terminal.Reason)
	}
	if model.callCount != 2 {
		t.Fatalf("expected retry after media stripping, got %d calls", model.callCount)
	}
	secondInput := model.inputs[1]
	foundStripped := false
	for _, msg := range secondInput {
		if msg != nil && msg.Extra != nil && msg.Extra["media_stripped"] == true {
			foundStripped = true
			if len(msg.UserInputMultiContent) != 0 {
				t.Fatalf("expected stripped retry input to omit multimodal payloads, got %#v", msg.UserInputMultiContent)
			}
		}
	}
	if !foundStripped {
		t.Fatalf("expected stripped media marker in retry input, got %#v", secondInput)
	}
}

func TestQueryMediaSizeSecondFailureReturnsImageError(t *testing.T) {
	ctx := context.Background()
	model := &scriptedOverflowModel{streams: [][]*schema.Message{
		{overflowAPIError("media_size", "media too large")},
		{overflowAPIError("media_size", "media still too large")},
	}}
	maxTurns := 5
	terminal := Query(ctx, QueryParams{
		Messages: []*schema.Message{{
			Role:                  schema.User,
			Content:               "See attached",
			UserInputMultiContent: []schema.MessageInputPart{{Type: schema.ChatMessagePartTypeImageURL}},
		}},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
	}, func(QueryEvent) {})

	if terminal.Reason != TerminalImageError {
		t.Fatalf("expected image_error terminal, got %q", terminal.Reason)
	}
	if model.callCount != 2 {
		t.Fatalf("expected one retry before surfacing image error, got %d calls", model.callCount)
	}
}

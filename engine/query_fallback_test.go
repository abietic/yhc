package engine

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/execution"
)

type fallbackRetryModel struct{}

func (m *fallbackRetryModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *fallbackRetryModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done"}}), nil
}

func TestQueryRetriesWithFallbackModelOnFallbackTriggeredError(t *testing.T) {
	ctx := context.Background()
	chatModel := &fallbackRetryModel{}
	toolCtx := &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: "main-model"}}

	var capturedModels []string
	events, terminal := collectEvents(ctx, QueryParams{
		Messages:       []*schema.Message{{Role: schema.User, Content: "hello"}},
		SystemPrompt:   &schema.Message{Role: schema.System, Content: "You are helpful."},
		FallbackModel:  "fallback-model",
		QuerySource:    QuerySourceSDK,
		ChatModel:      chatModel,
		ToolUseContext: toolCtx,
		Deps: &QueryDeps{
			UUID: func() string { return "chain-1" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				capturedModels = append(capturedModels, opts.Model)
				if len(capturedModels) == 1 {
					return nil, &execution.FallbackTriggeredError{OriginalModel: "main-model", FallbackModel: "fallback-model"}
				}
				return &execution.CallModelResult{
					StreamReader: schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done on fallback"}}),
					Model:        opts.Model,
				}, nil
			},
		},
	})

	if terminal.Reason != TerminalCompleted {
		t.Fatalf("expected completed terminal, got %q", terminal.Reason)
	}
	if len(capturedModels) != 2 {
		t.Fatalf("expected two model-call attempts, got %d", len(capturedModels))
	}
	if capturedModels[0] != "main-model" || capturedModels[1] != "fallback-model" {
		t.Fatalf("expected retry to switch to fallback model, got %#v", capturedModels)
	}
	if toolCtx.Options.MainLoopModel != "fallback-model" {
		t.Fatalf("expected tool-use context to switch models, got %q", toolCtx.Options.MainLoopModel)
	}

	var warning *schema.Message
	var finalAssistant *schema.Message
	for _, evt := range events {
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil && evt.AttachmentMessage.Extra != nil && evt.AttachmentMessage.Extra["attachment_kind"] == "model_fallback" {
			warning = evt.AttachmentMessage
		}
		if msg := assistantEventMessage(evt); msg != nil {
			finalAssistant = msg
		}
	}
	if warning == nil {
		t.Fatal("expected model-fallback warning attachment")
		return
	}
	if warning.Extra["level"] != "warning" {
		t.Fatalf("expected warning level metadata, got %#v", warning.Extra)
	}
	if warning.Extra["original_model"] != "main-model" || warning.Extra["fallback_model"] != "fallback-model" {
		t.Fatalf("unexpected fallback warning metadata: %#v", warning.Extra)
	}
	if warning.Content != "Switched to fallback-model due to high demand for main-model" {
		t.Fatalf("unexpected fallback warning content: %q", warning.Content)
	}
	if finalAssistant == nil || finalAssistant.Content != "done on fallback" {
		t.Fatalf("expected final fallback assistant response, got %#v", finalAssistant)
		return
	}
}

type fallbackStreamErrorModel struct {
	streamCalls int
}

func (m *fallbackStreamErrorModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *fallbackStreamErrorModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.streamCalls++
	if m.streamCalls == 1 {
		sr, sw := schema.Pipe[*schema.Message](2)
		go func() {
			defer sw.Close()
			sw.Send(&schema.Message{Role: schema.Assistant, Content: "partial fallback attempt"}, nil)
			sw.Send(nil, &execution.FallbackTriggeredError{OriginalModel: "main-model", FallbackModel: "fallback-model"})
		}()
		return sr, nil
	}
	return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done after retry"}}), nil
}

func TestQueryEngineFallbackRetryDropsPartialAssistantHistory(t *testing.T) {
	dir := t.TempDir()
	model := &fallbackStreamErrorModel{}
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-fallback-history",
		TranscriptDir:      filepath.Join(dir, "transcripts"),
		CWD:                dir,
		CustomSystemPrompt: "You are helpful.",
		Model:              "main-model",
		FallbackModel:      "fallback-model",
		MaxTurns:           4,
		ChatModel:          model,
	})

	events, _ := eng.SubmitMessage(context.Background(), "hello")
	collected := drainEngineEvents(t, events)
	if model.streamCalls != 2 {
		t.Fatalf("expected stream to retry with fallback, got %d calls", model.streamCalls)
	}

	var sawTombstone bool
	var sawWarning bool
	for _, evt := range collected {
		if evt.Type == EventTombstone {
			sawTombstone = true
		}
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil && evt.AttachmentMessage.Extra != nil && evt.AttachmentMessage.Extra["attachment_kind"] == "model_fallback" {
			sawWarning = true
		}
	}
	if !sawTombstone {
		t.Fatal("expected tombstone event when fallback retries after partial streaming")
	}
	if !sawWarning {
		t.Fatal("expected fallback warning attachment when retrying after partial streaming")
	}

	reloaded := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-fallback-history",
		TranscriptDir:      filepath.Join(dir, "transcripts"),
		CWD:                dir,
		CustomSystemPrompt: "You are helpful.",
	})
	msgs := reloaded.GetMessages()
	if len(msgs) < 3 {
		t.Fatalf("expected persisted user, fallback warning, and final assistant, got %#v", msgs)
	}
	for _, msg := range msgs {
		if msg.Role == schema.Assistant && msg.Content == "partial fallback attempt" {
			t.Fatalf("did not expect partial streamed assistant to persist across fallback retry: %#v", msgs)
		}
	}
	last := msgs[len(msgs)-1]
	if last.Role != schema.Assistant || last.Content != "done after retry" {
		t.Fatalf("expected final persisted assistant response after fallback retry, got %#v", last)
	}
}

func TestResolveFallbackRetryRejectsDuplicateOrMissingTarget(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		model  string
		config string
		ok     bool
	}{
		{name: "no error", err: nil, model: "main", config: "fallback", ok: false},
		{name: "wrong type", err: errors.New("boom"), model: "main", config: "fallback", ok: false},
		{name: "missing target", err: &execution.FallbackTriggeredError{OriginalModel: "main"}, model: "main", config: "", ok: false},
		{name: "same as current", err: &execution.FallbackTriggeredError{OriginalModel: "main", FallbackModel: "main"}, model: "main", config: "fallback", ok: false},
		{name: "uses configured fallback", err: &execution.FallbackTriggeredError{OriginalModel: "main"}, model: "main", config: "fallback", ok: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, retryModel, ok := resolveFallbackRetry(tc.err, tc.model, tc.config)
			if ok != tc.ok {
				t.Fatalf("expected ok=%v, got %v (retryModel=%q)", tc.ok, ok, retryModel)
			}
		})
	}
}

func TestConversationHistoryDropsPendingAssistantOnTombstone(t *testing.T) {
	h := newConversationHistory([]*schema.Message{{Role: schema.User, Content: "hello"}})
	h.Observe(QueryEvent{Type: EventAssistant, Message: &schema.Message{Role: schema.Assistant, Content: "partial"}})
	h.Observe(QueryEvent{Type: EventTombstone})

	msgs := h.Messages()
	if len(msgs) != 1 {
		t.Fatalf("expected only the original user message after tombstone, got %#v", msgs)
	}
	if msgs[0].Role != schema.User || msgs[0].Content != "hello" {
		t.Fatalf("unexpected stored message after tombstone: %#v", msgs[0])
	}
}

func TestQueryFallbackWarningMessageDefaultsOriginalModelLabel(t *testing.T) {
	msg := newFallbackWarningMessage(&execution.FallbackTriggeredError{FallbackModel: "fallback-model"}, "fallback-model")
	if msg.Extra == nil || msg.Extra["attachment_kind"] != "model_fallback" {
		t.Fatalf("expected model fallback attachment metadata, got %#v", msg.Extra)
		return
	}
	if msg.Content != "Switched to fallback-model due to high demand for the original model" {
		t.Fatalf("unexpected fallback warning content: %q", msg.Content)
	}
}

func TestQueryRetryOn429WithSystemAPIErrorAttachment(t *testing.T) {
	ctx := context.Background()
	chatModel := &fallbackRetryModel{}
	toolCtx := &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: "main-model"}}

	callCount := 0
	events, terminal := collectEvents(ctx, QueryParams{
		Messages:       []*schema.Message{{Role: schema.User, Content: "hello"}},
		SystemPrompt:   &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:    QuerySourceSDK,
		ChatModel:      chatModel,
		ToolUseContext: toolCtx,
		Deps: &QueryDeps{
			UUID: func() string { return "chain-retry" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				callCount++
				if callCount <= 2 {
					// Simulate 429 rate limit — will be retried by the wrapper
					return nil, errors.New("POST \"https://api.anthropic.com/v1/messages\": 429 Too Many Requests rate_limit_error")
				}
				return &execution.CallModelResult{
					StreamReader: schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "success after retry"}}),
					Model:        opts.Model,
				}, nil
			},
		},
	})

	if terminal.Reason != TerminalCompleted {
		t.Fatalf("expected completed terminal, got %q (err=%v)", terminal.Reason, terminal.Err)
	}
	if callCount != 3 {
		t.Fatalf("expected 3 calls (2 retries + 1 success), got %d", callCount)
	}

	// Should have emitted system_api_error attachments during retry waits
	var retryAttachments []*schema.Message
	for _, evt := range events {
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil &&
			evt.AttachmentMessage.Extra != nil &&
			evt.AttachmentMessage.Extra["attachment_kind"] == "system_api_error" {
			retryAttachments = append(retryAttachments, evt.AttachmentMessage)
		}
	}
	if len(retryAttachments) != 2 {
		t.Fatalf("expected 2 retry wait attachments, got %d", len(retryAttachments))
	}
	for i, att := range retryAttachments {
		if att.Extra["is_429"] != true {
			t.Fatalf("retryAttachment[%d] expected is_429=true, got %v", i, att.Extra["is_429"])
		}
	}
}

func TestQueryRetryConsecutive529TriggersFallbackInQueryLoop(t *testing.T) {
	ctx := context.Background()
	chatModel := &fallbackRetryModel{}
	toolCtx := &ToolUseContext{Options: &ToolUseOptions{MainLoopModel: "main-model"}}

	callCount := 0
	events, terminal := collectEvents(ctx, QueryParams{
		Messages:       []*schema.Message{{Role: schema.User, Content: "hello"}},
		SystemPrompt:   &schema.Message{Role: schema.System, Content: "You are helpful."},
		FallbackModel:  "fallback-model",
		QuerySource:    QuerySourceSDK,
		ChatModel:      chatModel,
		ToolUseContext: toolCtx,
		Deps: &QueryDeps{
			UUID: func() string { return "chain-529" },
			CallModel: func(callCtx context.Context, chatModel model.BaseChatModel, messages []*schema.Message, systemPrompt *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
				callCount++
				if opts.Model == "main-model" {
					// All calls with main model return 529 overloaded
					return nil, errors.New("POST \"url\": 529 Overloaded overloaded_error")
				}
				// Fallback model succeeds
				return &execution.CallModelResult{
					StreamReader: schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done on fallback"}}),
					Model:        opts.Model,
				}, nil
			},
		},
	})

	if terminal.Reason != TerminalCompleted {
		t.Fatalf("expected completed terminal, got %q (err=%v)", terminal.Reason, terminal.Err)
	}

	// The retry wrapper should have seen 3 consecutive 529s, triggered FallbackTriggeredError,
	// then the query loop's handleFallbackRetry switches to fallback-model and retries.
	// Expected calls: 3 (529 on main) + 1 (success on fallback) = 4
	if callCount != 4 {
		t.Fatalf("expected 4 calls (3 529s + 1 fallback success), got %d", callCount)
	}

	// Should have a model_fallback warning
	var sawFallbackWarning bool
	for _, evt := range events {
		if evt.Type == EventAttachment && evt.AttachmentMessage != nil &&
			evt.AttachmentMessage.Extra != nil &&
			evt.AttachmentMessage.Extra["attachment_kind"] == "model_fallback" {
			sawFallbackWarning = true
		}
	}
	if !sawFallbackWarning {
		t.Fatal("expected model_fallback warning when retry wrapper triggers fallback after consecutive 529s")
	}
	if toolCtx.Options.MainLoopModel != "fallback-model" {
		t.Fatalf("expected tool-use context model to switch to fallback, got %q", toolCtx.Options.MainLoopModel)
	}
}

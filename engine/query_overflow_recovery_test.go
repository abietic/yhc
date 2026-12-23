package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/provider"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	openaisdk "github.com/meguminnnnnnnnn/go-openai"
)

type scriptedOverflowModel struct {
	preStreamErrors    map[int]error
	partialStreamError error
	streams            [][]*schema.Message
	inputs             [][]*schema.Message
	callCount          int
}

func (m *scriptedOverflowModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *scriptedOverflowModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	copied := append([]*schema.Message(nil), input...)
	m.inputs = append(m.inputs, copied)
	idx := m.callCount
	m.callCount++
	if err := m.preStreamErrors[idx]; err != nil {
		return nil, err
	}
	if m.partialStreamError != nil {
		reader, writer := schema.Pipe[*schema.Message](2)
		writer.Send(schema.AssistantMessage("partial", nil), nil)
		writer.Send(nil, m.partialStreamError)
		writer.Close()
		return reader, nil
	}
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

func TestQueryRecoveryCascadeRunsPreparationAndOverflowStagesInOrder(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "20000")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	ctx := context.Background()
	model := &scriptedOverflowModel{streams: [][]*schema.Message{
		{overflowAPIError("413", "Prompt is too long")},
		{overflowAPIError("413", "Prompt still too long after drain")},
		{{Role: schema.Assistant, Content: "resumed after recovery"}},
	}}
	messages := make([]*schema.Message, 0, 41)
	for i := 0; i < 40; i++ {
		role := schema.User
		if i%2 == 1 {
			role = schema.Assistant
		}
		content := "history"
		if role == schema.Assistant {
			content = strings.Repeat("discardable investigation details ", 30)
		}
		messages = append(messages, &schema.Message{Role: role, Content: content})
	}
	messages[1].ReasoningContent = strings.Repeat("reasoning ", 1200)
	messages = append(messages, &schema.Message{Role: schema.User, Content: "latest question"})
	maxTurns := 6

	events, terminal := collectEvents(ctx, QueryParams{
		Messages:     messages,
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
		ToolUseContext: &ToolUseContext{Options: &ToolUseOptions{
			MainLoopModel: "claude-test",
		}},
	})

	if terminal.Reason != TerminalCompleted || model.callCount != 3 {
		t.Fatalf("terminal = %q, model calls = %d", terminal.Reason, model.callCount)
	}
	if !strings.Contains(model.inputs[0][2].ReasoningContent, "reasoning truncated") {
		t.Fatalf("initial API input was not snipped before the first call: %#v", model.inputs[0][2])
	}
	if !hasMessageSubtype(model.inputs[1], "collapse_staged") {
		t.Fatalf("second API input did not contain collapse drain: %#v", model.inputs[1])
	}
	if !hasMessageSubtype(model.inputs[2], "compact_boundary") || !hasMessageSubtype(model.inputs[2], "compact_summary") {
		t.Fatalf("third API input did not contain reactive compact output: %#v", model.inputs[2])
	}

	boundarySubtypes := make([]string, 0, 3)
	for _, evt := range events {
		if evt.Type != EventCompactBoundary || evt.CompactBoundaryMessage == nil || evt.CompactBoundaryMessage.Extra == nil {
			continue
		}
		if subtype, _ := evt.CompactBoundaryMessage.Extra["subtype"].(string); subtype != "" {
			boundarySubtypes = append(boundarySubtypes, subtype)
		}
	}
	if len(boundarySubtypes) == 0 || boundarySubtypes[0] != "snip_boundary" {
		t.Fatalf("expected snip boundary before overflow recovery events, got %#v", boundarySubtypes)
	}
	if messages[1].ReasoningContent != strings.Repeat("reasoning ", 1200) {
		t.Fatal("query preparation mutated the original history")
	}
}

func TestQueryPreparationMicrocompactsUnderPressureBelowSnipThreshold(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "15000")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	t.Setenv("TIME_BASED_MC_ENABLED", "false")
	model := &scriptedOverflowModel{}
	messages := []*schema.Message{
		{Role: schema.User, Content: "question"},
		{Role: schema.Assistant, Content: "answer", ReasoningContent: strings.Repeat("thought ", 1200)},
		{Role: schema.User, Content: "continue"},
	}

	events, terminal := collectEvents(context.Background(), QueryParams{
		Messages:     messages,
		SystemPrompt: &schema.Message{Role: schema.System, Content: "system"},
		QuerySource:  QuerySourceSDK,
		ChatModel:    model,
	})
	if terminal.Reason != TerminalCompleted || model.callCount != 1 {
		t.Fatalf("terminal = %q, model calls = %d", terminal.Reason, model.callCount)
	}
	if !strings.Contains(model.inputs[0][2].ReasoningContent, "reasoning truncated") {
		t.Fatalf("expected pre-request microcompact, got %#v", model.inputs[0])
	}
	for _, evt := range events {
		if evt.Type == EventCompactBoundary && evt.CompactBoundaryMessage != nil && evt.CompactBoundaryMessage.Extra["subtype"] == "snip_boundary" {
			t.Fatal("did not expect snip below the history threshold")
		}
	}
	if messages[1].ReasoningContent != strings.Repeat("thought ", 1200) {
		t.Fatal("microcompact mutated the original message")
	}
}

func hasMessageSubtype(messages []*schema.Message, want string) bool {
	for _, msg := range messages {
		if msg != nil && msg.Extra != nil && msg.Extra["subtype"] == want {
			return true
		}
	}
	return false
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
			{Role: schema.Assistant, Content: strings.Repeat("first investigation ", 100)},
			{Role: schema.Assistant, Content: strings.Repeat("second investigation ", 100)},
			{Role: schema.Assistant, Content: strings.Repeat("third investigation ", 100)},
			{Role: schema.Assistant, Content: strings.Repeat("fourth investigation ", 100)},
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
	assertExactCompactedRequests(t, secondInput, strings.Repeat("old context ", 2000), "latest question")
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
			{Role: schema.Assistant, Content: strings.Repeat("first investigation ", 100)},
			{Role: schema.Assistant, Content: strings.Repeat("second investigation ", 100)},
			{Role: schema.Assistant, Content: strings.Repeat("third investigation ", 100)},
			{Role: schema.Assistant, Content: strings.Repeat("fourth investigation ", 100)},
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

func TestQueryMediaSizeWithoutExactBindingReturnsRedactedImageError(
	t *testing.T,
) {
	ctx := context.Background()
	model := &scriptedOverflowModel{streams: [][]*schema.Message{
		{overflowAPIError("media_size", "media too large")},
		{{Role: schema.Assistant, Content: "continued without media"}},
	}}
	maxTurns := 5
	hookExec := hooks.NewExecutor()
	stopFailureCalled := make(chan *schema.Message, 2)
	hookExec.RegisterStopFailure(func(lastMessage *schema.Message) {
		stopFailureCalled <- lastMessage
	})

	userWithMedia := &schema.Message{
		Role:    schema.User,
		Content: "Please inspect these files",
		UserInputMultiContent: []schema.MessageInputPart{
			{Type: schema.ChatMessagePartTypeText, Text: "Please inspect these files"},
			{Type: schema.ChatMessagePartTypeFileURL, File: &schema.MessageInputFile{}},
		},
	}
	unrelated := &schema.Message{Role: schema.Assistant, Content: "keep me", Extra: map[string]any{"stable": true}}

	events, terminal := collectEvents(ctx, QueryParams{
		Messages:     []*schema.Message{unrelated, userWithMedia},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
		HookExecutor: hookExec,
	})

	if terminal.Reason != TerminalImageError {
		t.Fatalf("expected image_error terminal, got %q", terminal.Reason)
	}
	if model.callCount != 1 {
		t.Fatalf("expected one model call without media retry, got %d", model.callCount)
	}
	var redactedCount int
	for _, evt := range events {
		if evt.Type == EventCompactBoundary {
			t.Fatalf("media failure emitted compact boundary: %#v", evt)
		}
		if msg := assistantEventMessage(evt); msg != nil {
			if msg.Content == "continued without media" {
				t.Fatal("media failure emitted a successful answer after terminalization")
			}
			if msg.Content == "media too large" {
				t.Fatal("raw media-size provider body reached an event")
			}
			if msg.Content ==
				"Image input could not be accepted after bounded media recovery." {
				redactedCount++
			}
		}
	}
	if redactedCount != 1 {
		t.Fatalf("expected one redacted media error, got %d events: %#v", redactedCount, events)
	}
	if len(userWithMedia.UserInputMultiContent) != 2 || userWithMedia.UserInputMultiContent[1].File == nil {
		t.Fatalf("media recovery mutated the original media message: %#v", userWithMedia)
	}
	if unrelated.Content != "keep me" || unrelated.Extra["stable"] != true {
		t.Fatalf("media recovery mutated unrelated context: %#v", unrelated)
	}
	select {
	case got := <-stopFailureCalled:
		if got == nil ||
			got.Content !=
				"Image input could not be accepted after bounded media recovery." {
			t.Fatalf("unexpected stop-failure payload: %#v", got)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("expected stop-failure hook for media error")
	}
	select {
	case got := <-stopFailureCalled:
		t.Fatalf("stop-failure hook ran more than once: %#v", got)
	default:
	}
}

func TestP300MediaRecoveryStripsHistoricalAndCurrentTurnWithoutMutatingSource(t *testing.T) {
	// Retain the P30.0 characterization until P30.3 replaces this helper with
	// historical-only recovery. P30.1a no longer wires it into media_size
	// production recovery because it cannot distinguish the current turn.
	historical := &schema.Message{
		Role:    schema.User,
		Content: "historical media",
		UserInputMultiContent: []schema.MessageInputPart{
			{Type: schema.ChatMessagePartTypeText, Text: "historical media"},
			{Type: schema.ChatMessagePartTypeImageURL},
		},
	}
	current := &schema.Message{
		Role:    schema.User,
		Content: "current turn media",
		UserInputMultiContent: []schema.MessageInputPart{
			{Type: schema.ChatMessagePartTypeText, Text: "current turn media"},
			{Type: schema.ChatMessagePartTypeImageURL},
		},
	}

	result := compact.TryReactiveCompact(
		[]*schema.Message{historical, current},
		string(QuerySourceSDK),
		"media_size",
	)
	if result == nil {
		t.Fatal("media recovery returned nil")
	}

	stripped := map[string]bool{}
	for _, msg := range result.Messages {
		if msg == nil || msg.Extra == nil || msg.Extra["media_stripped"] != true {
			continue
		}
		if len(msg.UserInputMultiContent) != 0 {
			t.Fatalf("stripped message retained media: %#v", msg)
		}
		stripped[msg.Content] = true
	}
	if !stripped["historical media"] || !stripped["current turn media"] {
		t.Fatalf("recovery did not strip both historical and current media: %#v", result.Messages)
	}
	if len(historical.UserInputMultiContent) != 2 ||
		len(current.UserInputMultiContent) != 2 {
		t.Fatalf("source messages mutated: historical=%#v current=%#v", historical, current)
	}
}

func TestP301aMediaSizeHistoricalOnlyFailsClosed(t *testing.T) {
	ctx := context.Background()
	model := &scriptedOverflowModel{streams: [][]*schema.Message{
		{overflowAPIError("media_size", "media too large")},
		{{Role: schema.Assistant, Content: "continued after historical omission"}},
	}}
	maxTurns := 5
	terminal := Query(ctx, QueryParams{
		Messages: []*schema.Message{
			{
				Role:                  schema.User,
				Content:               "historical attachment",
				UserInputMultiContent: []schema.MessageInputPart{{Type: schema.ChatMessagePartTypeImageURL}},
			},
			{Role: schema.Assistant, Content: "historical answer"},
			{Role: schema.User, Content: "current text-only question"},
		},
		SystemPrompt: &schema.Message{Role: schema.System, Content: "You are helpful."},
		QuerySource:  QuerySourceSDK,
		MaxTurns:     &maxTurns,
		ChatModel:    model,
	}, func(QueryEvent) {})

	if terminal.Reason != TerminalImageError {
		t.Fatalf("expected image_error terminal, got %q", terminal.Reason)
	}
	if model.callCount != 1 {
		t.Fatalf("expected historical-only media failure to terminalize without retry, got %d calls", model.callCount)
	}
}

func TestPreStreamContextRejectionRecoversWithCompletedToolResult(t *testing.T) {
	const receipt = "req-d2c9623eccd5ac81"
	call := schema.ToolCall{ID: "verify-1", Type: "function", Function: schema.FunctionCall{Name: "verify", Arguments: "{}"}}
	rejected := fmt.Errorf("model stream: %w", &openaisdk.APIError{HTTPStatusCode: 400, Code: 400, Type: "exceed_context_size_error", Message: "request exceeds the available context size"})
	m := &scriptedOverflowModel{
		streams: [][]*schema.Message{
			{{Role: schema.Assistant, ToolCalls: []schema.ToolCall{call}}},
			nil, nil,
			{{Role: schema.Assistant, Content: receipt}},
		},
		preStreamErrors: map[int]error{
			1: rejected,
			2: &openaisdk.APIError{HTTPStatusCode: 400, Code: "context_length_exceeded", Message: "rate_limit_error is unrelated"},
		},
	}
	var history []*schema.Message
	for range 10 {
		history = append(history, schema.UserMessage("Investigation"), schema.AssistantMessage(strings.Repeat("older detail ", 100), nil))
	}
	history = append(history, schema.UserMessage("Verify the repair and report the receipt."))
	usage, err := execution.NewRunUsage(execution.RunUsageLimits{MaxProviderCalls: 4})
	if err != nil {
		t.Fatal(err)
	}
	executions := 0
	events, terminal := collectEvents(context.Background(), QueryParams{
		Messages: history, ChatModel: m, QuerySource: QuerySourceSDK, Deps: &QueryDeps{ProviderUsage: usage},
		ToolExecutor: func(context.Context, string, string) (string, error) {
			executions++
			return receipt, nil
		},
	})
	if terminal.Reason != TerminalCompleted || m.callCount != 4 || executions != 1 {
		t.Fatalf("terminal %s, model calls %d, tool executions %d", terminal.Reason, m.callCount, executions)
	}
	if got := usage.Snapshot().ProviderCalls; got != 4 {
		t.Fatalf("accounted for %d provider calls, want 4 including both rejections", got)
	}
	for i, input := range m.inputs[2:] {
		if compact.EstimateTokenCount(input) >= compact.EstimateTokenCount(m.inputs[i+1]) {
			t.Fatalf("retry %d did not shrink the rejected input", i+1)
		}
		found := false
		for j, msg := range input {
			if j > 0 && msg.Role == schema.Tool && msg.ToolCallID == call.ID && msg.Content == receipt {
				prev := input[j-1]
				found = prev.Role == schema.Assistant && len(prev.ToolCalls) == 1 && prev.ToolCalls[0].ID == call.ID
			}
		}
		if !found {
			t.Fatalf("retry %d lost the completed tool call or receipt", i+1)
		}
	}
	for _, event := range events {
		if msg := assistantEventMessage(event); msg != nil && msg.Content == receipt {
			return
		}
	}
	t.Fatal("recovered answer was not delivered")
}

func TestPreStreamContextRejectionRequiresStructuredEvidence(t *testing.T) {
	rejection := &openaisdk.APIError{HTTPStatusCode: 400, Code: "context_length_exceeded"}
	for _, err := range []error{
		&execution.ProviderUsageTerminalError{Err: rejection},
		errors.Join(context.Canceled, rejection),
		errors.Join(context.DeadlineExceeded, rejection),
		fmt.Errorf("context too long"),
		&openaisdk.APIError{HTTPStatusCode: 400, Type: "invalid_request_error", Message: "context too long"},
		&openaisdk.APIError{HTTPStatusCode: 401, Type: "exceed_context_size_error"},
	} {
		m := &scriptedOverflowModel{preStreamErrors: map[int]error{0: err}}
		_, terminal := collectEvents(context.Background(), QueryParams{
			Messages:  []*schema.Message{schema.UserMessage(strings.Repeat("old ", 400)), schema.AssistantMessage("ready", nil), schema.UserMessage("continue")},
			ChatModel: m, QuerySource: QuerySourceSDK,
		})
		if terminal.Reason != TerminalModelError || m.callCount != 1 {
			t.Fatalf("error %v: terminal %s, calls %d", err, terminal.Reason, m.callCount)
		}
	}
}

func TestPreStreamContextRejectionHonorsLimits(t *testing.T) {
	rejected := &openaisdk.APIError{HTTPStatusCode: 400, Code: "context_length_exceeded"}
	t.Run("no removable history", func(t *testing.T) {
		m := &scriptedOverflowModel{preStreamErrors: map[int]error{0: rejected}}
		_, terminal := collectEvents(t.Context(), QueryParams{
			Messages: []*schema.Message{schema.UserMessage("continue")}, ChatModel: m, QuerySource: QuerySourceSDK,
		})
		if terminal.Reason != TerminalPromptTooLong || m.callCount != 1 {
			t.Fatalf("terminal %s, calls %d", terminal.Reason, m.callCount)
		}
	})
	var history []*schema.Message
	for range 10 {
		history = append(history, schema.UserMessage("Investigate"), schema.AssistantMessage(strings.Repeat("old ", 400), nil))
	}
	history = append(history, schema.UserMessage("continue"))
	t.Run("output already started", func(t *testing.T) {
		m := &scriptedOverflowModel{partialStreamError: rejected}
		_, terminal := collectEvents(t.Context(), QueryParams{
			Messages: history, ChatModel: m, QuerySource: QuerySourceSDK,
		})
		if terminal.Reason != TerminalModelError || m.callCount != 1 {
			t.Fatalf("terminal %s, calls %d", terminal.Reason, m.callCount)
		}
	})
	t.Run("unknown usage with a token limit", func(t *testing.T) {
		usage, err := execution.NewRunUsage(execution.RunUsageLimits{MaxTotalTokens: 50000})
		if err != nil {
			t.Fatal(err)
		}
		m := &scriptedOverflowModel{preStreamErrors: map[int]error{0: rejected}}
		_, terminal := collectEvents(t.Context(), QueryParams{
			Messages: history, ChatModel: m, QuerySource: QuerySourceSDK,
			Deps: &QueryDeps{ProviderUsage: usage},
		})
		if !errors.Is(terminal.Err, execution.ErrRunUsageUnknown) || m.callCount != 1 || usage.Snapshot().UnknownCalls != 1 {
			t.Fatalf("terminal %+v, calls %d, usage %+v", terminal, m.callCount, usage.Snapshot())
		}
	})
	t.Run("no calls left", func(t *testing.T) {
		usage, err := execution.NewRunUsage(execution.RunUsageLimits{MaxProviderCalls: 1})
		if err != nil {
			t.Fatal(err)
		}
		m := &scriptedOverflowModel{preStreamErrors: map[int]error{0: rejected}}
		_, terminal := collectEvents(t.Context(), QueryParams{
			Messages: history, ChatModel: m, QuerySource: QuerySourceSDK,
			Deps: &QueryDeps{ProviderUsage: usage},
		})
		if !errors.Is(terminal.Err, execution.ErrRunBudgetExceeded) || m.callCount != 1 || usage.Snapshot().ProviderCalls != 1 {
			t.Fatalf("terminal %+v, calls %d, usage %+v", terminal, m.callCount, usage.Snapshot())
		}
	})
}

func TestPreStreamContextRejectionThroughQwenAdapter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":400,"type":"exceed_context_size_error","message":"request too large"}}`))
	}))
	defer server.Close()
	m, err := provider.NewChatModel(t.Context(), provider.Config{
		Provider: provider.ProviderAgenticQwen, BaseURL: server.URL, APIKey: "fixture", Model: "qwen-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := m.Stream(t.Context(), []*schema.Message{schema.UserMessage("hello")})
	if stream != nil {
		stream.Close()
		t.Fatal("expected a rejection before the stream opened")
	}
	if !execution.IsContextWindowRejection(err) {
		t.Fatalf("unrecognized provider rejection: %T %v", err, err)
	}
}

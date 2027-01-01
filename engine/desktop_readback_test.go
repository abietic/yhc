package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/internal/providerdiag"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestConfirmedDesktopReadbackRequiresPairedResults(t *testing.T) {
	const prefix = "mcp__yhc-computer-use__"
	history := []*schema.Message{schema.UserMessage("confirm the edit")}
	for _, pair := range []struct{ name, result string }{
		{"type_text", `{"performed":true,"writeReceipt":"receipt"}`},
		{"observe", `{"readbackReceipt":"receipt"}`},
	} {
		name := prefix + pair.name
		history = append(history, &schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{
			ID: pair.name, Function: schema.FunctionCall{Name: name},
		}}}, &schema.Message{Role: schema.Tool, ToolName: name, ToolCallID: pair.name, Content: pair.result})
	}
	if !confirmedDesktopReadback(history) || confirmedDesktopReadback(append(history, schema.UserMessage("new task"))) {
		t.Fatal("readback must be the latest committed operation in this turn")
	}
	read := history[len(history)-1]
	read.ToolCallID = "other"
	if confirmedDesktopReadback(history) {
		t.Fatal("unpaired readback")
	}
	read.ToolCallID = "observe"
	read.Content = `{"readbackReceipt":"another-write"}`
	if confirmedDesktopReadback(history) {
		t.Fatal("different write")
	}
}

func TestDesktopReadbackAnswerOnlyRecovery(t *testing.T) {
	t.Setenv("CLAUDE_CODE_UNATTENDED_RETRY", "")
	write := schema.ToolCall{ID: "rewrite", Function: schema.FunctionCall{Name: "mcp__yhc-computer-use__type_text", Arguments: "{}"}}
	for _, tt := range []struct {
		name       string
		verified   bool
		failure    error
		answer     *schema.Message
		wantCalls  int
		wantAnswer bool
	}{
		{"answer", true, errors.New("fixture transport failure"), schema.AssistantMessage("已确认 123", nil), 2, true},
		{"rate limited", true, errors.New("provider: 429 rate limit"), schema.AssistantMessage("已确认 123", nil), 2, true},
		{"rate limit beyond retry window", true, providerdiag.RetryAfter(time.Hour).Wrap(errors.New("provider: 429 rate limit")), nil, 1, false},
		{"overloaded again", true, errors.New("provider: 529 overloaded"), nil, 2, false},
		{"initial stream failure", true, errors.New("fixture stream failure"), schema.AssistantMessage("已确认 123", nil), 2, true},
		{"attempts second write", true, errors.New("fixture transport failure"), schema.AssistantMessage("", []schema.ToolCall{write}), 2, false},
		{"repeated failure", true, errors.New("fixture transport failure"), nil, 2, false},
		{"unconfirmed", false, errors.New("fixture transport failure"), nil, 1, false},
		{"cancelled", true, context.Canceled, nil, 1, false},
		{"auth", true, errors.New("invalid api key"), nil, 1, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls, recoveredAnswers, retryWaits := 0, 0, 0
			visible := []*schema.ToolInfo{{Name: write.Function.Name}}
			result := runCanonicalModelRound(t.Context(), canonicalModelRoundInput{
				params: QueryParams{ChatModel: &canonicalScriptModel{}, retryBaseDelay: time.Millisecond}, confirmedReadback: tt.verified,
				toolUseContext:   &ToolUseContext{Options: &ToolUseOptions{Tools: visible}},
				messagesForQuery: []*schema.Message{schema.UserMessage("confirm")},
				yield: func(e QueryEvent) {
					if e.Type == EventAttachment && e.AttachmentMessage != nil && e.AttachmentMessage.Extra["attachment_kind"] == "system_api_error" {
						retryWaits++
					}
					if e.Type == EventAssistant && e.Message != nil && e.Message.Content == "已确认 123" {
						recoveredAnswers++
					}
					if e.Message != nil && len(e.Message.ToolCalls) != 0 || e.AssistantMessage != nil && len(e.AssistantMessage.ToolCalls) != 0 {
						t.Fatal("published a recovery tool call")
					}
				},
				deps: &QueryDeps{UUID: func() string { return "fixture" }, CallModel: func(_ context.Context, _ model.BaseChatModel, _ []*schema.Message, _ *schema.Message, tools []*schema.ToolInfo, opts execution.CallModelOptions) (*execution.CallModelResult, error) {
					calls++
					if calls == 1 {
						if tt.name == "initial stream failure" {
							r, w := schema.Pipe[*schema.Message](1)
							w.Send(nil, tt.failure)
							w.Close()
							return &execution.CallModelResult{StreamReader: r}, nil
						}
						return nil, tt.failure
					}
					if calls > 2 || len(tools) != 0 || len(opts.Tools) != 0 || !opts.BindEmptyTools {
						t.Fatal("recovery request allowed tools or exceeded one attempt")
					}
					if tt.answer == nil {
						return nil, tt.failure
					}
					return &execution.CallModelResult{StreamReader: schema.StreamReaderFromArray([]*schema.Message{tt.answer})}, nil
				}},
			})
			if (tt.name == "rate limited" || tt.name == "overloaded again") && retryWaits != 1 {
				t.Fatalf("retry wait events=%d, want 1", retryWaits)
			}
			if (recoveredAnswers == 1) != tt.wantAnswer || calls != tt.wantCalls || (result.terminal == nil) != tt.wantAnswer || result.needsFollowUp || len(result.toolUseBlocks) != 0 {
				t.Fatalf("calls=%d recoveredAnswers=%d terminal=%v followup=%t", calls, recoveredAnswers, result.terminal, result.needsFollowUp)
			}
		})
	}
}

package execution

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type sideQueryCaptureModel struct {
	streamMessages []*schema.Message
	streamOptions  []model.Option
	boundTools     []*schema.ToolInfo
	response       []*schema.Message
}

func (m *sideQueryCaptureModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *sideQueryCaptureModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.streamMessages = append([]*schema.Message(nil), input...)
	m.streamOptions = append([]model.Option(nil), opts...)
	return schema.StreamReaderFromArray(m.response), nil
}

func (m *sideQueryCaptureModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	m.boundTools = append([]*schema.ToolInfo(nil), tools...)
	return m, nil
}

func TestSideQueryReturnsMergedAssistantMessageAndNamedToolChoice(t *testing.T) {
	chatModel := &sideQueryCaptureModel{response: []*schema.Message{
		{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID:   "call_explain_1",
				Type: "function",
				Function: schema.FunctionCall{
					Name: "explain_command",
				},
			}},
		},
		{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{{
				ID:   "call_explain_1",
				Type: "function",
				Function: schema.FunctionCall{
					Name:      "explain_command",
					Arguments: `{"riskLevel":"LOW","explanation":"Lists the working directory","reasoning":"I need to inspect the repo layout","risk":"May expose filenames"}`,
				},
			}},
		},
	}}

	maxTokens := 321
	msg, err := SideQuery(context.Background(), chatModel, SideQueryOptions{
		SystemPrompt:    "Classify the command.",
		Messages:        []*schema.Message{{Role: schema.User, Content: "Explain pwd"}},
		Tools:           []*schema.ToolInfo{{Name: "explain_command"}},
		Model:           "mini-model",
		ForcedToolName:  " explain_command ",
		MaxOutputTokens: &maxTokens,
		QuerySource:     "permission_explainer",
	})
	if err != nil {
		t.Fatalf("SideQuery returned error: %v", err)
	}
	if msg == nil {
		t.Fatal("expected assistant message")
	}
	if len(msg.ToolCalls) != 1 {
		t.Fatalf("expected one merged tool call, got %#v", msg.ToolCalls)
	}
	if msg.ToolCalls[0].Function.Name != "explain_command" {
		t.Fatalf("expected explain_command tool call, got %#v", msg.ToolCalls[0])
	}
	if !strings.Contains(msg.ToolCalls[0].Function.Arguments, `"riskLevel":"LOW"`) {
		t.Fatalf("expected merged tool args, got %q", msg.ToolCalls[0].Function.Arguments)
	}
	if len(chatModel.boundTools) != 1 || chatModel.boundTools[0].Name != "explain_command" {
		t.Fatalf("expected tool binding before streaming, got %#v", chatModel.boundTools)
	}
	if len(chatModel.streamMessages) != 2 {
		t.Fatalf("expected system prompt plus user message, got %#v", chatModel.streamMessages)
	}
	if chatModel.streamMessages[0].Role != schema.System || chatModel.streamMessages[0].Content != "Classify the command." {
		t.Fatalf("unexpected system prompt message: %#v", chatModel.streamMessages[0])
	}

	common := model.GetCommonOptions(nil, chatModel.streamOptions...)
	if common.Model == nil || *common.Model != "mini-model" {
		t.Fatalf("expected side query model override, got %#v", common.Model)
	}
	if common.MaxTokens == nil || *common.MaxTokens != 321 {
		t.Fatalf("expected side query max tokens, got %#v", common.MaxTokens)
	}
	if common.ToolChoice == nil || *common.ToolChoice != schema.ToolChoiceForced {
		t.Fatalf("expected forced tool choice, got %#v", common.ToolChoice)
	}
	if len(common.AllowedToolNames) != 1 || common.AllowedToolNames[0] != "explain_command" {
		t.Fatalf("expected named tool constraint, got %#v", common.AllowedToolNames)
	}
}

func TestSideQueryReturnsErrorForWithheldAPIMessage(t *testing.T) {
	chatModel := &sideQueryCaptureModel{response: []*schema.Message{{
		Role:    schema.Assistant,
		Content: "Prompt is too long",
		Extra: map[string]any{
			"api_error":  true,
			"error_type": "invalid_request",
		},
	}}}

	_, err := SideQuery(context.Background(), chatModel, SideQueryOptions{
		Messages: []*schema.Message{{Role: schema.User, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected withheld api error")
	}
	if !strings.Contains(err.Error(), "invalid_request") || !strings.Contains(err.Error(), "Prompt is too long") {
		t.Fatalf("unexpected side query error: %v", err)
	}
}

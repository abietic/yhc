package execution

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type captureCallOptionsModel struct {
	streamMessages []*schema.Message
	streamOptions  []model.Option
	boundTools     []*schema.ToolInfo
}

func (m *captureCallOptionsModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *captureCallOptionsModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.streamMessages = append([]*schema.Message(nil), input...)
	m.streamOptions = append([]model.Option(nil), opts...)
	return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done"}}), nil
}

func (m *captureCallOptionsModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	m.boundTools = append([]*schema.ToolInfo(nil), tools...)
	return m, nil
}

func TestCallModelForwardsModelAndMaxTokensIntoStreamOptions(t *testing.T) {
	chatModel := &captureCallOptionsModel{}
	maxTokens := 2048
	messages := []*schema.Message{{Role: schema.User, Content: "hello"}}
	systemPrompt := &schema.Message{Role: schema.System, Content: "You are helpful."}
	tools := []*schema.ToolInfo{{Name: "Bash"}}

	result, err := CallModel(context.Background(), chatModel, messages, nil, tools, CallModelOptions{
		SystemPrompt:    systemPrompt,
		Model:           "fallback-model",
		MaxOutputTokens: &maxTokens,
	})
	if err != nil {
		t.Fatalf("CallModel returned error: %v", err)
	}
	if result == nil || result.StreamReader == nil {
		t.Fatal("expected stream reader result")
	}
	if result.Model != "fallback-model" {
		t.Fatalf("expected result model to mirror call options, got %q", result.Model)
	}
	if len(chatModel.boundTools) != 1 || chatModel.boundTools[0].Name != "Bash" {
		t.Fatalf("expected tools to be bound before streaming, got %#v", chatModel.boundTools)
	}
	if len(chatModel.streamMessages) != 2 {
		t.Fatalf("expected system prompt plus user message, got %d messages", len(chatModel.streamMessages))
	}
	if chatModel.streamMessages[0].Role != schema.System || chatModel.streamMessages[0].Content != "You are helpful." {
		t.Fatalf("expected first streamed message to be the effective system prompt, got %#v", chatModel.streamMessages[0])
	}

	common := model.GetCommonOptions(nil, chatModel.streamOptions...)
	if common.Model == nil || *common.Model != "fallback-model" {
		t.Fatalf("expected model option to be forwarded, got %#v", common.Model)
	}
	if common.MaxTokens == nil || *common.MaxTokens != 2048 {
		t.Fatalf("expected max-tokens option to be forwarded, got %#v", common.MaxTokens)
	}
}

func TestCallModelOmitsEmptyModelAndUnsetMaxTokens(t *testing.T) {
	chatModel := &captureCallOptionsModel{}
	_, err := CallModel(context.Background(), chatModel, []*schema.Message{{Role: schema.User, Content: "hello"}}, nil, nil, CallModelOptions{
		SystemPrompt: &schema.Message{Role: schema.System, Content: "system"},
		Model:        "   ",
	})
	if err != nil {
		t.Fatalf("CallModel returned error: %v", err)
	}

	common := model.GetCommonOptions(nil, chatModel.streamOptions...)
	if common.Model != nil {
		t.Fatalf("expected empty model name to be omitted, got %#v", common.Model)
	}
	if common.MaxTokens != nil {
		t.Fatalf("expected unset max tokens to be omitted, got %#v", common.MaxTokens)
	}
}

func TestCallModelForwardsGenericToolChoiceIntoStreamOptions(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    schema.ToolChoice
		present bool
	}{
		{name: "forced", raw: "forced", want: schema.ToolChoiceForced, present: true},
		{name: "required alias", raw: "required", want: schema.ToolChoiceForced, present: true},
		{name: "allowed alias", raw: "auto", want: schema.ToolChoiceAllowed, present: true},
		{name: "forbidden alias", raw: "none", want: schema.ToolChoiceForbidden, present: true},
		{name: "unknown omitted", raw: "explain_command", present: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			chatModel := &captureCallOptionsModel{}
			_, err := CallModel(context.Background(), chatModel, []*schema.Message{{Role: schema.User, Content: "hello"}}, nil, []*schema.ToolInfo{{Name: "Bash"}}, CallModelOptions{
				SystemPrompt: &schema.Message{Role: schema.System, Content: "system"},
				ToolChoice:   tc.raw,
			})
			if err != nil {
				t.Fatalf("CallModel returned error: %v", err)
			}

			common := model.GetCommonOptions(nil, chatModel.streamOptions...)
			if !tc.present {
				if common.ToolChoice != nil {
					t.Fatalf("expected tool choice to be omitted, got %#v", *common.ToolChoice)
				}
				return
			}
			if common.ToolChoice == nil || *common.ToolChoice != tc.want {
				t.Fatalf("expected tool choice %q, got %#v", tc.want, common.ToolChoice)
			}
		})
	}
}

func TestCallModelForwardsForcedToolNameIntoStreamOptions(t *testing.T) {
	chatModel := &captureCallOptionsModel{}
	_, err := CallModel(context.Background(), chatModel, []*schema.Message{{Role: schema.User, Content: "hello"}}, nil, []*schema.ToolInfo{{Name: "Bash"}, {Name: "Read"}}, CallModelOptions{
		SystemPrompt:   &schema.Message{Role: schema.System, Content: "system"},
		ToolChoice:     "allowed",
		ForcedToolName: " Read ",
	})
	if err != nil {
		t.Fatalf("CallModel returned error: %v", err)
	}

	common := model.GetCommonOptions(nil, chatModel.streamOptions...)
	if common.ToolChoice == nil || *common.ToolChoice != schema.ToolChoiceForced {
		t.Fatalf("expected forced tool choice when a named tool is provided, got %#v", common.ToolChoice)
	}
	if len(common.AllowedToolNames) != 1 || common.AllowedToolNames[0] != "Read" {
		t.Fatalf("expected named tool forcing to constrain allowed tools, got %#v", common.AllowedToolNames)
	}
}

func TestCallModelDoesNotSetAllowedToolNamesForGenericToolChoice(t *testing.T) {
	chatModel := &captureCallOptionsModel{}
	_, err := CallModel(context.Background(), chatModel, []*schema.Message{{Role: schema.User, Content: "hello"}}, nil, []*schema.ToolInfo{{Name: "Bash"}}, CallModelOptions{
		SystemPrompt: &schema.Message{Role: schema.System, Content: "system"},
		ToolChoice:   "forced",
	})
	if err != nil {
		t.Fatalf("CallModel returned error: %v", err)
	}

	common := model.GetCommonOptions(nil, chatModel.streamOptions...)
	if len(common.AllowedToolNames) != 0 {
		t.Fatalf("expected generic tool choice to omit allowed-tool-name constraints, got %#v", common.AllowedToolNames)
	}
}

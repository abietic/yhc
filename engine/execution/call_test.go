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

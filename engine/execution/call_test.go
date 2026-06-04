package execution

import (
	"context"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unsafe"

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

func TestCallModelForwardsTaskBudgetIntoClaudeSpecificOptions(t *testing.T) {
	chatModel := &captureCallOptionsModel{}
	remaining := 1536

	_, err := CallModel(context.Background(), chatModel, []*schema.Message{{Role: schema.User, Content: "hello"}}, nil, nil, CallModelOptions{
		SystemPrompt: &schema.Message{Role: schema.System, Content: "system"},
		TaskBudget: &TaskBudget{
			Total:     4096,
			Remaining: &remaining,
		},
	})
	if err != nil {
		t.Fatalf("CallModel returned error: %v", err)
	}

	common := model.GetCommonOptions(nil, chatModel.streamOptions...)
	if common.Model != nil || common.MaxTokens != nil || common.ToolChoice != nil || common.AgenticToolChoice != nil {
		t.Fatalf("expected task-budget forwarding to use impl-specific provider options only, got common=%#v", common)
	}

	var headers map[string]string
	var extraFields map[string]any
	for _, opt := range chatModel.streamOptions {
		name, gotHeaders, gotExtraFields, ok := extractClaudeImplSpecificPayload(opt)
		if !ok {
			continue
		}
		if strings.Contains(name, "WithCustomHeaders") {
			headers = gotHeaders
		}
		if strings.Contains(name, "WithExtraFields") {
			extraFields = gotExtraFields
		}
	}

	if headers == nil {
		t.Fatal("expected Claude custom-header option to be forwarded")
	}
	if headers[claudeAnthropicBetaHeader] != claudeTaskBudgetsBetaHeader {
		t.Fatalf("expected task-budget beta header %q, got %#v", claudeTaskBudgetsBetaHeader, headers)
	}

	if extraFields == nil {
		t.Fatal("expected Claude extra-fields option to be forwarded")
	}
	want := buildClaudeTaskBudgetExtraFields(&TaskBudget{Total: 4096, Remaining: &remaining})
	if !reflect.DeepEqual(extraFields, want) {
		t.Fatalf("expected task-budget extra fields %#v, got %#v", want, extraFields)
	}
	if got := extraFields["output_config"]; !reflect.DeepEqual(got, want["output_config"]) {
		t.Fatalf("expected output_config %#v, got %#v", want["output_config"], got)
	}
}

func TestBuildClaudeTaskBudgetExtraFieldsOmitsRemainingWhenUnset(t *testing.T) {
	got := buildClaudeTaskBudgetExtraFields(&TaskBudget{Total: 2048})
	want := map[string]any{
		"output_config": map[string]any{
			"task_budget": map[string]any{
				"type":  "tokens",
				"total": 2048,
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected %#v, got %#v", want, got)
	}
}

func extractClaudeImplSpecificPayload(opt model.Option) (string, map[string]string, map[string]any, bool) {
	field := reflect.ValueOf(&opt).Elem().FieldByName("implSpecificOptFn")
	if !field.IsValid() {
		return "", nil, nil, false
	}
	field = reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
	if field.IsNil() {
		return "", nil, nil, false
	}

	fn := field.Interface()
	fnValue := reflect.ValueOf(fn)
	fnType := fnValue.Type()
	if fnType.Kind() != reflect.Func || fnType.NumIn() != 1 || !strings.Contains(fnType.In(0).String(), "agenticclaude.claudeOptions") {
		return "", nil, nil, false
	}

	arg := reflect.New(fnType.In(0).Elem())
	fnValue.Call([]reflect.Value{arg})
	payload := arg.Elem()

	var headers map[string]string
	if headerField := payload.FieldByName("customHeaders"); headerField.IsValid() {
		headerField = reflect.NewAt(headerField.Type(), unsafe.Pointer(headerField.UnsafeAddr())).Elem()
		if !headerField.IsNil() {
			headers = headerField.Interface().(map[string]string)
		}
	}

	var extraFields map[string]any
	if extraField := payload.FieldByName("extraFields"); extraField.IsValid() {
		extraField = reflect.NewAt(extraField.Type(), unsafe.Pointer(extraField.UnsafeAddr())).Elem()
		if !extraField.IsNil() {
			extraFields = extraField.Interface().(map[string]any)
		}
	}

	name := ""
	if runtimeFn := runtime.FuncForPC(fnValue.Pointer()); runtimeFn != nil {
		name = runtimeFn.Name()
	}

	return name, headers, extraFields, true
}

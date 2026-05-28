package provider

import (
	"context"
	"fmt"
	"os"

	"github.com/cloudwego/eino-ext/components/model/agenticark"
	"github.com/cloudwego/eino-ext/components/model/agenticclaude"
	"github.com/cloudwego/eino-ext/components/model/agenticdeepseek"
	"github.com/cloudwego/eino-ext/components/model/agenticgemini"
	"github.com/cloudwego/eino-ext/components/model/agenticopenai"
	"github.com/cloudwego/eino-ext/components/model/agenticqwen"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"google.golang.org/genai"
)

// Provider enumerates supported model providers.
type Provider string

const (
	ProviderAgenticDeepSeek Provider = "agenticdeepseek"
	ProviderAgenticClaude   Provider = "agenticclaude"
	ProviderAgenticGemini   Provider = "agenticgemini"
	ProviderAgenticOpenAI   Provider = "agenticopenai"
	ProviderAgenticArk      Provider = "agenticark"
	ProviderAgenticQwen     Provider = "agenticqwen"
)

// Config holds model provider configuration.
type Config struct {
	Provider Provider
	Model    string
	APIKey   string
	BaseURL  string

	// Claude-specific
	MaxTokens int
}

// NewChatModel creates a BaseChatModel from the given config. All providers
// are agentic-based and wrapped to expose the standard Message interface.
// Provider is resolved from config, then env vars PROV and PROV_API_KEY.
func NewChatModel(ctx context.Context, cfg Config) (model.BaseChatModel, error) {
	if cfg.Provider == "" {
		cfg.Provider = Provider(os.Getenv("PROV"))
		if cfg.Provider == "" {
			cfg.Provider = ProviderAgenticDeepSeek
		}
	}
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("PROV_API_KEY")
	}
	if cfg.Model == "" {
		cfg.Model = os.Getenv("PROV_MODEL")
	}

	am, err := newAgenticModel(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return wrapAgenticModel(am), nil
}

func newAgenticModel(ctx context.Context, cfg Config) (model.AgenticModel, error) {
	switch cfg.Provider {
	case ProviderAgenticDeepSeek:
		return newAgenticDeepSeek(ctx, cfg)
	case ProviderAgenticClaude:
		return newAgenticClaude(ctx, cfg)
	case ProviderAgenticGemini:
		return newAgenticGemini(ctx, cfg)
	case ProviderAgenticOpenAI:
		return newAgenticOpenAI(ctx, cfg)
	case ProviderAgenticArk:
		return newAgenticArk(ctx, cfg)
	case ProviderAgenticQwen:
		return newAgenticQwen(ctx, cfg)
	default:
		return nil, fmt.Errorf("unknown provider: %q (supported: agenticdeepseek, agenticclaude, agenticgemini, agenticopenai, agenticark, agenticqwen)", cfg.Provider)
	}
}

func newAgenticDeepSeek(ctx context.Context, cfg Config) (model.AgenticModel, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for Agentic DeepSeek. Set PROV_API_KEY env var")
	}
	if cfg.Model == "" {
		cfg.Model = "deepseek-chat"
	}
	return agenticdeepseek.New(ctx, &agenticdeepseek.Config{
		APIKey: cfg.APIKey,
		Model:  cfg.Model,
	})
}

func newAgenticClaude(ctx context.Context, cfg Config) (model.AgenticModel, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for Agentic Claude. Set PROV_API_KEY env var")
	}
	if cfg.Model == "" {
		cfg.Model = "claude-sonnet-4-6"
	}
	maxTokens := cfg.MaxTokens
	if maxTokens == 0 {
		maxTokens = 8192
	}
	return agenticclaude.New(ctx, &agenticclaude.Config{
		APIKey:    cfg.APIKey,
		Model:     cfg.Model,
		MaxTokens: maxTokens,
	})
}

func newAgenticGemini(ctx context.Context, cfg Config) (model.AgenticModel, error) {
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("GOOGLE_API_KEY")
		if cfg.APIKey == "" {
			cfg.APIKey = os.Getenv("GEMINI_API_KEY")
		}
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("API key required for Agentic Gemini. Set PROV_API_KEY, GOOGLE_API_KEY, or GEMINI_API_KEY env var")
		}
	}
	if cfg.Model == "" {
		cfg.Model = "gemini-2.5-flash"
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: cfg.APIKey})
	if err != nil {
		return nil, fmt.Errorf("agenticgemini: create client: %w", err)
	}
	return agenticgemini.NewAgenticModel(ctx, &agenticgemini.Config{
		Client: client,
		Model:  cfg.Model,
	})
}

func newAgenticOpenAI(ctx context.Context, cfg Config) (model.AgenticModel, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for Agentic OpenAI. Set PROV_API_KEY env var")
	}
	if cfg.Model == "" {
		cfg.Model = "gpt-4o"
	}
	return agenticopenai.New(ctx, &agenticopenai.Config{
		APIKey: cfg.APIKey,
		Model:  cfg.Model,
	})
}

func newAgenticArk(ctx context.Context, cfg Config) (model.AgenticModel, error) {
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("ARK_API_KEY")
	}
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for Agentic Ark. Set PROV_API_KEY or ARK_API_KEY env var")
	}
	if cfg.Model == "" {
		cfg.Model = "doubao-1.5-pro-32k"
	}
	return agenticark.New(ctx, &agenticark.Config{
		APIKey: cfg.APIKey,
		Model:  cfg.Model,
	})
}

func newAgenticQwen(ctx context.Context, cfg Config) (model.AgenticModel, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for Agentic Qwen. Set PROV_API_KEY env var")
	}
	if cfg.Model == "" {
		cfg.Model = "qwen-max"
	}
	return agenticqwen.New(ctx, &agenticqwen.Config{
		APIKey: cfg.APIKey,
		Model:  cfg.Model,
	})
}

// agenticChatModel wraps model.AgenticModel as model.BaseChatModel
// by converting between *schema.Message and *schema.AgenticMessage.
type agenticChatModel struct {
	inner model.AgenticModel
	tools []*schema.ToolInfo
}

func wrapAgenticModel(inner model.AgenticModel) *agenticChatModel {
	return &agenticChatModel{inner: inner}
}

func (a *agenticChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	// Agentic models pass tools at request time via model.WithTools option,
	// not via model-level binding. Store here for use in Generate/Stream.
	a.tools = tools
	return a, nil
}

func (a *agenticChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	agenticInput := messagesToAgentic(input)
	if len(a.tools) > 0 {
		opts = append(opts, model.WithTools(a.tools))
	}
	out, err := a.inner.Generate(ctx, agenticInput, opts...)
	if err != nil {
		return nil, err
	}
	return agenticToMessage(out), nil
}

func (a *agenticChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	agenticInput := messagesToAgentic(input)
	if len(a.tools) > 0 {
		opts = append(opts, model.WithTools(a.tools))
	}
	sr, err := a.inner.Stream(ctx, agenticInput, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderWithConvert(sr, func(am *schema.AgenticMessage) (*schema.Message, error) {
		// Skip empty stream chunks.
		if am == nil || len(am.ContentBlocks) == 0 {
			return nil, nil
		}
		return agenticToMessage(am), nil
	}), nil
}

func messagesToAgentic(msgs []*schema.Message) []*schema.AgenticMessage {
	out := make([]*schema.AgenticMessage, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case schema.System:
			out = append(out, schema.SystemAgenticMessage(m.Content))
		case schema.Assistant:
			// Skip empty assistant messages (no text, no tool calls).
			if m.Content == "" && len(m.ToolCalls) == 0 {
				continue
			}
			var blocks []*schema.ContentBlock
			if m.ReasoningContent != "" {
					blocks = append(blocks, &schema.ContentBlock{
						Type:      schema.ContentBlockTypeReasoning,
						Reasoning: &schema.Reasoning{Text: m.ReasoningContent},
					})
				}
				if m.Content != "" {
				blocks = append(blocks, &schema.ContentBlock{
					Type:             schema.ContentBlockTypeAssistantGenText,
					AssistantGenText: &schema.AssistantGenText{Text: m.Content},
				})
			}
			for _, tc := range m.ToolCalls {
				if tc.ID == "" || tc.Function.Name == "" {
					continue
				}
				blocks = append(blocks, &schema.ContentBlock{
					Type: schema.ContentBlockTypeFunctionToolCall,
					FunctionToolCall: &schema.FunctionToolCall{
						CallID:    tc.ID,
						Name:      tc.Function.Name,
						Arguments: defaultArgs(tc.Function.Arguments),
					},
				})
			}
			out = append(out, &schema.AgenticMessage{
				Role:          schema.AgenticRoleTypeAssistant,
				ContentBlocks: blocks,
			})
		case schema.Tool:
			resultContent := m.Content
			if resultContent == "" {
				resultContent = "ok"
			}
			out = append(out, &schema.AgenticMessage{
				Role: schema.AgenticRoleTypeUser,
				ContentBlocks: []*schema.ContentBlock{
					{
						Type: schema.ContentBlockTypeFunctionToolResult,
						FunctionToolResult: &schema.FunctionToolResult{
							CallID: m.ToolCallID,
							Name:   m.ToolName,
							Content: []*schema.FunctionToolResultContentBlock{
								{
									Type: schema.FunctionToolResultContentBlockTypeText,
									Text: &schema.UserInputText{Text: resultContent},
								},
							},
						},
					},
				},
			})
		default:
			out = append(out, schema.UserAgenticMessage(m.Content))
		}
	}
	return out
}

func agenticToMessage(am *schema.AgenticMessage) *schema.Message {
	var content string
	var reasoning string
	var toolCalls []schema.ToolCall
	for _, b := range am.ContentBlocks {
		switch b.Type {
		case schema.ContentBlockTypeAssistantGenText:
			if b.AssistantGenText != nil {
				content += b.AssistantGenText.Text
			}
		case schema.ContentBlockTypeReasoning:
			if b.Reasoning != nil {
				reasoning += b.Reasoning.Text
			}
		case schema.ContentBlockTypeFunctionToolCall:
			if b.FunctionToolCall != nil && b.FunctionToolCall.Name != "" {
				id := b.FunctionToolCall.CallID
				if id == "" {
					id = b.FunctionToolCall.Name
				}
				toolCalls = append(toolCalls, schema.ToolCall{
					ID:   id,
					Type: "function",
					Function: schema.FunctionCall{
						Name:      b.FunctionToolCall.Name,
						Arguments: defaultArgs(b.FunctionToolCall.Arguments),
					},
				})
			}
		case schema.ContentBlockTypeServerToolCall:
			if b.ServerToolCall != nil && b.ServerToolCall.Name != "" {
				toolCalls = append(toolCalls, schema.ToolCall{
					ID:   b.ServerToolCall.CallID,
					Type: "function",
					Function: schema.FunctionCall{
						Name:      b.ServerToolCall.Name,
						Arguments: defaultArgs("{}"),
					},
				})
			}
		}
	}
	role := schema.Assistant
	if am.Role == schema.AgenticRoleTypeUser {
		role = schema.User
	}
	return &schema.Message{
		Role:             role,
		Content:          content,
		ReasoningContent: reasoning,
		ToolCalls:        toolCalls,
	}
}

// defaultArgs ensures the arguments field is never empty (API rejects
// missing "arguments" — FunctionToolCall uses omitempty on the JSON tag).
func defaultArgs(s string) string {
	if s == "" {
		return "{}"
	}
	return s
}

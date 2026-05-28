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
	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino-ext/components/model/claude"
	"github.com/cloudwego/eino-ext/components/model/deepseek"
	"github.com/cloudwego/eino-ext/components/model/gemini"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino-ext/components/model/openrouter"
	"github.com/cloudwego/eino/components/model"
	"google.golang.org/genai"
)

// Provider enumerates supported model providers.
type Provider string

const (
	ProviderOpenAI          Provider = "openai"
	ProviderClaude          Provider = "claude"
	ProviderGemini          Provider = "gemini"
	ProviderArk             Provider = "ark"
	ProviderOpenRouter      Provider = "openrouter"
	ProviderDeepSeek        Provider = "deepseek"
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
	// OpenAI-specific
	MaxCompletionTokens *int
}

// NewChatModel creates a BaseChatModel from the given config.
// Provider is resolved from config, then env vars PROV and PROV_API_KEY.
// Note: agentic providers (agenticdeepseek, agenticclaude, agenticgemini)
// are not supported here; use NewAgenticModel() for those.
func NewChatModel(ctx context.Context, cfg Config) (model.BaseChatModel, error) {
	if cfg.Provider == "" {
		cfg.Provider = Provider(os.Getenv("PROV"))
		if cfg.Provider == "" {
			cfg.Provider = ProviderOpenAI
		}
	}
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("PROV_API_KEY")
	}
	if cfg.Model == "" {
		cfg.Model = os.Getenv("PROV_MODEL")
	}

	switch cfg.Provider {
	case ProviderOpenAI:
		return newOpenAI(ctx, cfg)
	case ProviderClaude:
		return newClaude(ctx, cfg)
	case ProviderGemini:
		return newGemini(ctx, cfg)
	case ProviderArk:
		return newArk(ctx, cfg)
	case ProviderOpenRouter:
		return newOpenRouter(ctx, cfg)
	case ProviderDeepSeek:
		return newDeepSeek(ctx, cfg)
	case ProviderAgenticDeepSeek, ProviderAgenticClaude, ProviderAgenticGemini:
		return nil, fmt.Errorf("agentic provider %q requires NewAgenticModel() instead of NewChatModel()", cfg.Provider)
	default:
		return nil, fmt.Errorf("unknown provider: %q (supported: openai, claude, gemini, ark, openrouter, deepseek, agenticdeepseek, agenticclaude, agenticgemini)", cfg.Provider)
	}
}

func newOpenAI(ctx context.Context, cfg Config) (model.BaseChatModel, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for OpenAI. Set PROV_API_KEY env var or pass APIKey in config")
	}
	if cfg.Model == "" {
		cfg.Model = "gpt-4o"
	}
	openaiCfg := &openai.ChatModelConfig{
		APIKey: cfg.APIKey,
		Model:  cfg.Model,
	}
	if cfg.BaseURL != "" {
		openaiCfg.BaseURL = cfg.BaseURL
	}
	if cfg.MaxCompletionTokens != nil {
		openaiCfg.MaxCompletionTokens = cfg.MaxCompletionTokens
	}
	return openai.NewChatModel(ctx, openaiCfg)
}

func newClaude(ctx context.Context, cfg Config) (model.BaseChatModel, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for Claude. Set PROV_API_KEY env var or pass APIKey in config")
	}
	if cfg.Model == "" {
		cfg.Model = "claude-sonnet-4-6"
	}
	maxTokens := cfg.MaxTokens
	if maxTokens == 0 {
		maxTokens = 8192
	}
	return claude.NewChatModel(ctx, &claude.Config{
		APIKey:    cfg.APIKey,
		Model:     cfg.Model,
		MaxTokens: maxTokens,
	})
}

func newGemini(ctx context.Context, cfg Config) (model.BaseChatModel, error) {
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("GOOGLE_API_KEY")
		if cfg.APIKey == "" {
			cfg.APIKey = os.Getenv("GEMINI_API_KEY")
		}
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("API key required for Gemini. Set PROV_API_KEY, GOOGLE_API_KEY, or GEMINI_API_KEY env var")
		}
	}
	if cfg.Model == "" {
		cfg.Model = "gemini-2.5-flash"
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: cfg.APIKey})
	if err != nil {
		return nil, fmt.Errorf("gemini: create client: %w", err)
	}
	return gemini.NewChatModel(ctx, &gemini.Config{
		Client: client,
		Model:  cfg.Model,
	})
}

func newArk(ctx context.Context, cfg Config) (model.BaseChatModel, error) {
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("ARK_API_KEY")
	}
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for Ark. Set PROV_API_KEY or ARK_API_KEY env var")
	}
	if cfg.Model == "" {
		cfg.Model = "doubao-1.5-pro-32k"
	}
	return ark.NewChatModel(ctx, &ark.ChatModelConfig{
		Model:  cfg.Model,
		APIKey: cfg.APIKey,
	})
}

func newOpenRouter(ctx context.Context, cfg Config) (model.BaseChatModel, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for OpenRouter. Set PROV_API_KEY env var")
	}
	if cfg.Model == "" {
		cfg.Model = "google/gemini-2.5-flash"
	}
	return openrouter.NewChatModel(ctx, &openrouter.Config{
		APIKey: cfg.APIKey,
		Model:  cfg.Model,
	})
}

func newDeepSeek(ctx context.Context, cfg Config) (model.BaseChatModel, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key required for DeepSeek. Set PROV_API_KEY env var")
	}
	if cfg.Model == "" {
		cfg.Model = "deepseek-chat"
	}
	return deepseek.NewChatModel(ctx, &deepseek.ChatModelConfig{
		APIKey: cfg.APIKey,
		Model:  cfg.Model,
	})
}

// NewAgenticModel creates an AgenticModel (operates on *schema.AgenticMessage) from config.
// Supported providers: agenticdeepseek, agenticclaude, agenticgemini, agenticopenai, agenticark, agenticqwen.
func NewAgenticModel(ctx context.Context, cfg Config) (model.AgenticModel, error) {
	if cfg.Provider == "" {
		return nil, fmt.Errorf("provider is required for NewAgenticModel (agenticdeepseek, agenticclaude, agenticgemini, agenticopenai, agenticark, or agenticqwen)")
	}
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("PROV_API_KEY")
	}
	if cfg.Model == "" {
		cfg.Model = os.Getenv("PROV_MODEL")
	}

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
		return nil, fmt.Errorf("unsupported agentic provider: %q (supported: agenticdeepseek, agenticclaude, agenticgemini, agenticopenai, agenticark, agenticqwen)", cfg.Provider)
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

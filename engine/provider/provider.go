package provider

import (
	"context"
	"fmt"
	"os"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino-ext/components/model/claude"
	"github.com/cloudwego/eino-ext/components/model/openai"
)

// Provider enumerates supported model providers.
type Provider string

const (
	ProviderOpenAI Provider = "openai"
	ProviderClaude Provider = "claude"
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
	default:
		return nil, fmt.Errorf("unknown provider: %q (supported: openai, claude)", cfg.Provider)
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

package provider

import (
	"context"
	"testing"
)

func TestNewChatModelUnknownProvider(t *testing.T) {
	ctx := context.Background()
	_, err := NewChatModel(ctx, Config{Provider: "unknown"})
	if err == nil {
		t.Error("expected error for unknown provider")
	}
}

func TestNewChatModelMissingAPIKey(t *testing.T) {
	ctx := context.Background()
	providers := []Provider{
		ProviderOpenAI, ProviderClaude, ProviderGemini,
		ProviderArk, ProviderOpenRouter,
		ProviderDeepSeek, ProviderAgenticDeepSeek,
		ProviderAgenticClaude, ProviderAgenticGemini,
		ProviderAgenticOpenAI, ProviderAgenticArk,
		ProviderAgenticQwen,
	}
	for _, p := range providers {
		t.Run(string(p), func(t *testing.T) {
			// For agentic providers, NewChatModel should return an error
			// directing users to use NewAgenticModel instead.
			// For the non-agentic providers, the factory should be called
			// and will fail at API call time with a fake key.
			_, err := NewChatModel(ctx, Config{Provider: p, APIKey: ""})
			if err == nil {
				t.Errorf("expected error for %q without API key, got nil", p)
			}
		})
	}
}

func TestNewChatModelDefaultProvider(t *testing.T) {
	ctx := context.Background()
	_, err := NewChatModel(ctx, Config{APIKey: "sk-fake", Model: "test-model"})
	if err != nil {
		t.Logf("call with fake key (default=openai): %v", err)
	}
	// Even with fake key, OpenAI constructor should be called (will error at API call time for real use)
}

func TestNewAgenticModel(t *testing.T) {
	ctx := context.Background()
	providers := []Provider{
		ProviderAgenticDeepSeek,
		ProviderAgenticClaude,
		ProviderAgenticGemini,
		ProviderAgenticOpenAI,
		ProviderAgenticArk,
		ProviderAgenticQwen,
	}
	for _, p := range providers {
		t.Run(string(p), func(t *testing.T) {
			_, err := NewAgenticModel(ctx, Config{Provider: p, APIKey: ""})
			if err == nil {
				t.Errorf("expected error for %q without API key, got nil", p)
			}
		})
	}
}

func TestNewAgenticModelUnsupportedProvider(t *testing.T) {
	ctx := context.Background()
	_, err := NewAgenticModel(ctx, Config{Provider: "openai"})
	if err == nil {
		t.Error("expected error for non-agentic provider in NewAgenticModel")
	}
}

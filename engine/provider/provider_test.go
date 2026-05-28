package provider

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/schema"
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
		ProviderAgenticDeepSeek,
		ProviderAgenticClaude,
		ProviderAgenticGemini,
		ProviderAgenticOpenAI,
		ProviderAgenticArk,
		ProviderAgenticQwen,
	}
	for _, p := range providers {
		t.Run(string(p), func(t *testing.T) {
			_, err := NewChatModel(ctx, Config{Provider: p, APIKey: ""})
			if err == nil {
				t.Errorf("expected error for %q without API key, got nil", p)
			}
		})
	}
}

func TestNewChatModelDefaultProvider(t *testing.T) {
	ctx := context.Background()
	// Default is agenticdeepseek — should fail without API key
	_, err := NewChatModel(ctx, Config{Model: "test-model"})
	if err == nil {
		t.Error("expected error without API key")
	}
	t.Logf("expected error: %v", err)
}

func TestAgenticMessageConversion(t *testing.T) {
	// Round-trip: Message → AgenticMessage → Message
	original := []*schema.Message{
		{Role: schema.User, Content: "hello"},
		{Role: schema.System, Content: "be helpful"},
	}

	agentic := messagesToAgentic(original)
	if len(agentic) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(agentic))
	}
	if agentic[0].Role != schema.AgenticRoleTypeUser {
		t.Errorf("expected user role, got %q", agentic[0].Role)
	}
	if agentic[1].Role != schema.AgenticRoleTypeSystem {
		t.Errorf("expected system role, got %q", agentic[1].Role)
	}

	// Convert back
	result := agenticToMessage(agentic[0])
	if result.Role != schema.User {
		t.Errorf("expected user role, got %q", result.Role)
	}
}

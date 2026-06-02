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

func TestAssistantReasoningRoundTripPreservesMultiContent(t *testing.T) {
	original := []*schema.Message{{
		Role:    schema.Assistant,
		Content: "Final answer",
		AssistantGenMultiContent: []schema.MessageOutputPart{
			{
				Type: schema.ChatMessagePartTypeReasoning,
				Reasoning: &schema.MessageOutputReasoning{
					Text:      "think",
					Signature: "sig_123",
				},
				StreamingMeta: &schema.MessageStreamingMeta{Index: 0},
			},
			{
				Type:          schema.ChatMessagePartTypeText,
				Text:          "Final answer",
				StreamingMeta: &schema.MessageStreamingMeta{Index: 1},
			},
		},
		ToolCalls: []schema.ToolCall{{
			ID:   "call_1",
			Type: "function",
			Function: schema.FunctionCall{
				Name:      "Bash",
				Arguments: `{"command":"pwd"}`,
			},
		}},
	}}

	agentic := messagesToAgentic(original)
	if len(agentic) != 1 {
		t.Fatalf("expected 1 agentic message, got %d", len(agentic))
	}

	roundTrip := agenticToMessage(agentic[0])
	if roundTrip.ReasoningContent != "think" {
		t.Fatalf("expected reasoning content to survive round trip, got %q", roundTrip.ReasoningContent)
	}
	if len(roundTrip.AssistantGenMultiContent) != 2 {
		t.Fatalf("expected 2 assistant output parts, got %d", len(roundTrip.AssistantGenMultiContent))
	}
	if roundTrip.AssistantGenMultiContent[0].Type != schema.ChatMessagePartTypeReasoning {
		t.Fatalf("expected first output part to be reasoning, got %q", roundTrip.AssistantGenMultiContent[0].Type)
	}
	if roundTrip.AssistantGenMultiContent[0].Reasoning == nil || roundTrip.AssistantGenMultiContent[0].Reasoning.Signature != "sig_123" {
		t.Fatalf("expected reasoning signature to survive round trip, got %#v", roundTrip.AssistantGenMultiContent[0].Reasoning)
	}
	if roundTrip.AssistantGenMultiContent[1].Type != schema.ChatMessagePartTypeText || roundTrip.AssistantGenMultiContent[1].Text != "Final answer" {
		t.Fatalf("expected text output part to survive round trip, got %#v", roundTrip.AssistantGenMultiContent[1])
	}
	if len(roundTrip.ToolCalls) != 1 || roundTrip.ToolCalls[0].Function.Arguments != `{"command":"pwd"}` {
		t.Fatalf("expected tool call to survive round trip, got %#v", roundTrip.ToolCalls)
	}
}

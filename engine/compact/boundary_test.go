package compact

import (
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestGetMessagesAfterCompactBoundary(t *testing.T) {
	messages := []*schema.Message{
		{Role: schema.User, Content: "old message 1"},
		{Role: schema.Assistant, Content: "old response 1"},
		{Role: schema.System, Content: "", Extra: map[string]any{"subtype": "compact_boundary"}},
		{Role: schema.User, Content: "new message"},
		{Role: schema.Assistant, Content: "new response"},
	}

	result := GetMessagesAfterCompactBoundary(messages)
	if len(result) != 2 {
		t.Fatalf("expected 2 messages after boundary, got %d", len(result))
	}
	if result[0].Content != "new message" {
		t.Errorf("expected 'new message', got %q", result[0].Content)
	}
}

func TestGetMessagesAfterCompactBoundaryNoBoundary(t *testing.T) {
	messages := []*schema.Message{
		{Role: schema.User, Content: "message 1"},
		{Role: schema.Assistant, Content: "response 1"},
	}

	result := GetMessagesAfterCompactBoundary(messages)
	if len(result) != 2 {
		t.Fatalf("expected all messages when no boundary, got %d", len(result))
	}
}

func TestGetMessagesAfterCompactBoundaryBoundaryAtEnd(t *testing.T) {
	messages := []*schema.Message{
		{Role: schema.User, Content: "message 1"},
		{Role: schema.System, Content: "", Extra: map[string]any{"subtype": "compact_boundary"}},
	}

	result := GetMessagesAfterCompactBoundary(messages)
	if len(result) != 0 {
		t.Fatalf("expected 0 messages when boundary is last, got %d", len(result))
	}
}

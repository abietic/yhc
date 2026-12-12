package compact

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestCollapseDefersLatestRoundUntilConsumed(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	window := 16384
	call := func(id string) *schema.Message {
		return schema.AssistantMessage("", []schema.ToolCall{{ID: id, Function: schema.FunctionCall{Name: "Read"}}})
	}
	history := []*schema.Message{
		call("old"), schema.ToolMessage(strings.Repeat("a", 12000), "old"),
		call("fresh"), schema.ToolMessage(strings.Repeat("b", 12000), "fresh"),
	}
	first := ApplyCollapsesForContextWindow(history, "sdk", "", nil, &window)
	if len(first.State.Committed) != 1 || len(first.State.Staged) != 0 ||
		len(first.Messages) != 3 || first.Messages[2].ToolCallID != "fresh" {
		t.Fatal("only the consumed round should be eligible for collapse")
	}
	history = append(history, schema.AssistantMessage("Measurements compared.", nil))
	next := ApplyCollapsesForContextWindow(history, "sdk", "", first.State, &window)
	if len(next.State.Committed) != 2 || len(next.Messages) != 3 || next.Messages[2].Role != schema.Assistant {
		t.Fatal("the next response should make the previous round eligible")
	}
}

func TestRecoverFromOverflowStagesCollapsedSummary(t *testing.T) {
	messages := []*schema.Message{
		{Role: schema.User, Content: "old question"},
		{Role: schema.Assistant, Content: strings.Repeat("old answer ", 200)},
		{Role: schema.User, Content: "latest question"},
		{Role: schema.Assistant, Content: "latest answer"},
	}

	got := RecoverFromOverflow(messages, "sdk")
	if got.Committed != 1 {
		t.Fatalf("expected only the old assistant message to be committed, got %d", got.Committed)
	}
	if len(got.Messages) != 4 {
		t.Fatalf("expected summary, original request, and preserved tail, got %d messages", len(got.Messages))
	}
	if got.Messages[0].Extra == nil || got.Messages[0].Extra["subtype"] != "collapse_staged" {
		t.Fatalf("expected first message to be staged collapse summary, got %#v", got.Messages[0])
		return
	}
	if got.Messages[1].Content != "old question" || got.Messages[2].Content != "latest question" || got.Messages[3].Content != "latest answer" {
		t.Fatalf("expected preserved tail after summary, got %#v", got.Messages)
	}
}

func TestRecoverFromOverflowSkipsAlreadyCollapsedState(t *testing.T) {
	messages := []*schema.Message{
		{Role: schema.System, Content: "", Extra: map[string]any{"subtype": "compact_boundary"}},
		{Role: schema.System, Content: "summary", Extra: map[string]any{"subtype": "compact_summary"}},
		{Role: schema.User, Content: "latest question"},
		{Role: schema.Assistant, Content: "latest answer"},
	}

	got := RecoverFromOverflow(messages, "sdk")
	if got.Committed != 0 {
		t.Fatalf("expected no drain when already compacted, got %d", got.Committed)
	}
	if len(got.Messages) != len(messages) {
		t.Fatalf("expected original messages to be preserved, got %#v", got.Messages)
	}
}

func TestRecoverFromOverflowSkipsCompactQuerySource(t *testing.T) {
	messages := []*schema.Message{
		{Role: schema.User, Content: "old question"},
		{Role: schema.Assistant, Content: "old answer"},
		{Role: schema.User, Content: "latest question"},
	}

	got := RecoverFromOverflow(messages, "compact")
	if got.Committed != 0 {
		t.Fatalf("expected no drain during compact query source, got %d", got.Committed)
	}
}

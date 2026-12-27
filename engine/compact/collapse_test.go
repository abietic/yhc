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

func TestCollapseAccountsForSummaryBeforeChoosingPrefix(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	window := 32768
	threshold := getCollapseThresholdForContextWindow("", &window)
	call := func(id string) *schema.Message {
		return schema.AssistantMessage("", []schema.ToolCall{{ID: id, Function: schema.FunctionCall{Name: "Read"}}})
	}
	history := []*schema.Message{
		schema.UserMessage(""),
		call("one"), schema.ToolMessage(strings.Repeat("a", 200), "one"),
		call("two"), schema.ToolMessage(strings.Repeat("b", 800), "two"),
		call("three"), schema.ToolMessage(strings.Repeat("c", 800), "three"),
		call("latest"), schema.ToolMessage("new evidence", "latest"),
	}
	// Replacing only the first group would fit if its summary cost nothing.
	gross := EstimateTokenCount(history[1:3])
	history[0].Content = strings.Repeat("p", 4*(threshold+gross-1-EstimateTokenCount(history)))
	before := EstimateTokenCount(history)
	got := ApplyCollapsesForContextWindow(history, "sdk", "", nil, &window)
	after := EstimateTokenCount(got.Messages)
	if after >= threshold || got.State.TotalTokensFreed != before-after || len(got.State.Committed) != 2 {
		t.Fatalf("threshold=%d before=%d after=%d claimed savings=%d committed=%d", threshold, before, after, got.State.TotalTokensFreed, len(got.State.Committed))
	}
	if len(got.Messages) != 7 || got.Messages[0] != history[0] || got.Messages[3] != history[5] || got.Messages[6] != history[8] {
		t.Fatal("changed a retained turn")
	}
	next := append(history, schema.AssistantMessage("done", nil))
	for _, state := range []*CollapseState{nil, got.State} {
		second := ApplyCollapsesForContextWindow(next, "sdk", "", state, &window)
		if len(second.State.Committed) != 2 || second.Messages[3] != history[5] {
			t.Fatal("a small follow-up needlessly invalidated the retained prefix")
		}
	}
}

func TestCollapseDoesNotReapplyStaleIndexes(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	window := 32768
	history := []*schema.Message{schema.UserMessage("task")}
	for _, id := range []string{"large", "small", "latest"} {
		body := id
		if id == "large" {
			body = strings.Repeat("a", 64000)
		}
		call := schema.ToolCall{ID: id, Function: schema.FunctionCall{Name: "Read"}}
		history = append(history, schema.AssistantMessage("", []schema.ToolCall{call}), schema.ToolMessage(body, id))
	}
	for _, mode := range []string{"prepare", "commit", "recovery"} {
		t.Run(mode, func(t *testing.T) {
			first := ApplyCollapsesForContextWindow(history, "sdk", "", nil, &window)
			if len(first.State.Committed) != 1 || len(first.State.Staged) != 1 {
				t.Fatal("expected one summary, one pending round and the protected latest round")
			}
			var got []*schema.Message
			switch mode {
			case "prepare":
				got = ApplyCollapsesForContextWindow(first.Messages, "sdk", "", first.State, &window).Messages
			case "commit":
				got = CommitStagedCollapses(first.Messages, first.State).Messages
			case "recovery":
				got = RecoverFromOverflowWithState(first.Messages, "sdk", first.State).Messages
			}
			if len(got) != 6 || got[2] != history[3] || got[3] != history[4] || got[4] != history[5] || got[5] != history[6] {
				t.Fatal("stale tool indexes replaced retained messages")
			}
		})
	}
}

func TestCollapseReplacedResultAtSameIndex(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
	t.Setenv("CLAUDE_AUTOCOMPACT_PCT_OVERRIDE", "")
	window := 32768
	history := []*schema.Message{
		schema.AssistantMessage("", []schema.ToolCall{{ID: "read", Function: schema.FunctionCall{Name: "Read"}}}),
		schema.ToolMessage(strings.Repeat("a", 64000), "read"),
		schema.AssistantMessage("observed", nil),
	}
	first := ApplyCollapsesForContextWindow(history, "sdk", "", nil, &window)
	if len(first.State.Committed) != 1 {
		t.Fatal("expected the large result to be collapsed")
	}
	// The call ID and indexes are unchanged but the returned evidence is new.
	replaced := append([]*schema.Message(nil), history...)
	replaced[1] = schema.ToolMessage("updated evidence", "read")
	second := ApplyCollapsesForContextWindow(replaced, "sdk", "", first.State, &window)
	if second.State.TotalTokensFreed != 0 || len(second.Messages) != len(replaced) || second.Messages[1] != replaced[1] {
		t.Fatal("an obsolete summary hid a replacement result")
	}
}

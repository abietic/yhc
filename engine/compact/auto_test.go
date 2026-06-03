package compact

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestBuildPostCompactMessagesOrdersBoundarySummaryKeepTail(t *testing.T) {
	boundary := &schema.Message{Role: schema.System, Extra: map[string]any{"subtype": "compact_boundary"}}
	summary := &schema.Message{Role: schema.System, Content: "summary", Extra: map[string]any{"subtype": "compact_summary"}}
	kept := &schema.Message{Role: schema.User, Content: "latest user"}
	attachment := &schema.Message{Role: schema.Tool, Content: "attachment"}
	hook := &schema.Message{Role: schema.User, Content: "hook result"}

	got := BuildPostCompactMessages(&AutoCompactResult{
		BoundaryMarker:  boundary,
		SummaryMessages: []*schema.Message{summary},
		MessagesToKeep:  []*schema.Message{kept},
		Attachments:     []*schema.Message{attachment},
		HookResults:     []*schema.Message{hook},
	})

	if len(got) != 5 {
		t.Fatalf("expected 5 post-compact messages, got %d", len(got))
	}
	if got[0] != boundary || got[1] != summary || got[2] != kept || got[3] != attachment || got[4] != hook {
		t.Fatalf("unexpected post-compact ordering: %#v", got)
	}
}

func TestAutoCompactCompactsWhenAboveThreshold(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "2000")

	messages := []*schema.Message{
		{Role: schema.User, Content: strings.Repeat("old context ", 200)},
		{Role: schema.Assistant, Content: strings.Repeat("assistant reply ", 180)},
		{Role: schema.User, Content: "latest question"},
		{Role: schema.Assistant, Content: "latest answer"},
	}
	tracking := &CompactTracking{}

	result, failures, updated := AutoCompact(messages, "sdk", tracking, 0)
	if result == nil {
		t.Fatal("expected auto-compact result when above threshold")
	}
	if failures != 0 {
		t.Fatalf("expected zero failures after successful compaction, got %d", failures)
	}
	if updated == nil || !updated.Compacted {
		t.Fatalf("expected tracking to mark compaction, got %#v", updated)
	}
	post := BuildPostCompactMessages(result)
	if len(post) < 3 {
		t.Fatalf("expected boundary, summary, and preserved tail, got %#v", post)
	}
	if post[0].Extra == nil || post[0].Extra["subtype"] != "compact_boundary" {
		t.Fatalf("expected boundary marker first, got %#v", post[0])
	}
	if post[1].Extra == nil || post[1].Extra["subtype"] != "compact_summary" {
		t.Fatalf("expected compact summary second, got %#v", post[1])
	}
	if post[2].Content != "latest question" {
		t.Fatalf("expected preserved tail after summary, got %#v", post)
	}
	if result.PostCompactTokenCount >= result.PreCompactTokenCount {
		t.Fatalf("expected compaction to reduce estimated tokens, pre=%d post=%d", result.PreCompactTokenCount, result.PostCompactTokenCount)
	}
}

func TestAutoCompactSkipsCompactQuerySource(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "2000")

	messages := []*schema.Message{{Role: schema.User, Content: strings.Repeat("context ", 400)}}
	result, _, updated := AutoCompact(messages, "compact", &CompactTracking{}, 0)
	if result != nil {
		t.Fatalf("expected no compaction for compact query source, got %#v", result)
	}
	if updated == nil || updated.Compacted {
		t.Fatalf("expected tracking to remain uncompacted, got %#v", updated)
	}
}

func TestAutoCompactCircuitBreakerSkipsAfterFailures(t *testing.T) {
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "2000")

	messages := []*schema.Message{{Role: schema.User, Content: strings.Repeat("context ", 400)}}
	tracking := &CompactTracking{ConsecutiveFailures: 3}
	result, failures, updated := AutoCompact(messages, "sdk", tracking, 0)
	if result != nil {
		t.Fatalf("expected circuit breaker to skip compaction, got %#v", result)
	}
	if failures != 3 {
		t.Fatalf("expected failure count to be preserved, got %d", failures)
	}
	if updated == nil || updated.Compacted {
		t.Fatalf("expected tracking to remain uncompacted, got %#v", updated)
	}
}

package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type transcriptModel struct{}

func (m *transcriptModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *transcriptModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "done"}}), nil
}

func TestQueryEnginePersistsAndReloadsTranscript(t *testing.T) {
	dir := t.TempDir()
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-a",
		TranscriptDir:      filepath.Join(dir, "transcripts"),
		CWD:                dir,
		CustomSystemPrompt: "You are helpful.",
		MaxTurns:           3,
		ChatModel:          &transcriptModel{},
		Clock: func() time.Time {
			return time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)
		},
	})

	events, _ := eng.SubmitMessage(context.Background(), "hello")
	for range events {
	}

	reloaded := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-a",
		TranscriptDir:      filepath.Join(dir, "transcripts"),
		CWD:                dir,
		CustomSystemPrompt: "You are helpful.",
	})
	msgs := reloaded.GetMessages()
	if len(msgs) != 2 {
		t.Fatalf("expected 2 persisted messages, got %d", len(msgs))
	}
	if msgs[0].Role != schema.User || msgs[0].Content != "hello" {
		t.Fatalf("unexpected first message: %#v", msgs[0])
	}
	if msgs[1].Role != schema.Assistant || msgs[1].Content != "done" {
		t.Fatalf("unexpected second message: %#v", msgs[1])
	}
}

func TestQueryEngineReloadsCompactedTranscriptShape(t *testing.T) {
	dir := t.TempDir()
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-compact",
		TranscriptDir:      filepath.Join(dir, "transcripts"),
		CWD:                dir,
		CustomSystemPrompt: "You are helpful.",
		MaxTurns:           4,
		ChatModel:          &captureInputModel{},
		Clock: func() time.Time {
			return time.Date(2026, 6, 3, 0, 0, 0, 0, time.UTC)
		},
	})

	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "2000")
	events, _ := eng.SubmitMessage(context.Background(), strings.Repeat("hello world ", 260))
	for range events {
	}

	reloaded := NewQueryEngine(QueryEngineConfig{
		SessionID:          "session-compact",
		TranscriptDir:      filepath.Join(dir, "transcripts"),
		CWD:                dir,
		CustomSystemPrompt: "You are helpful.",
	})
	msgs := reloaded.GetMessages()
	if len(msgs) < 3 {
		t.Fatalf("expected compacted transcript shape, got %#v", msgs)
	}
	if msgs[0].Extra == nil || msgs[0].Extra["subtype"] != "compact_boundary" {
		t.Fatalf("expected compact boundary first after reload, got %#v", msgs[0])
		return
	}
	if msgs[1].Extra == nil || msgs[1].Extra["subtype"] != "compact_summary" {
		t.Fatalf("expected compact summary second after reload, got %#v", msgs[1])
		return
	}
}

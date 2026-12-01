package transcript_test

import (
	"context"
	"os"
	"testing"

	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

type memoryJournal struct {
	transcript.Journal
	messages []*schema.Message
}

func (m *memoryJournal) RecordMessages(messages []*schema.Message) error {
	m.messages = append(m.messages, messages...)
	return nil
}

func (m *memoryJournal) LoadFullContext(ctx context.Context) (*transcript.LoadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &transcript.LoadResult{Messages: m.messages}, nil
}

func TestSessionJournalOwnsWritesAndReadsWithoutJSONL(t *testing.T) {
	dir := t.TempDir()
	journal := &memoryJournal{}
	handle, err := transcript.NewRecorderWithJournal("session", dir, journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := handle.RecordMessages([]*schema.Message{schema.UserMessage("in memory")}); err != nil {
		t.Fatal(err)
	}
	got, err := handle.Load()
	if err != nil || len(got) != 1 || got[0].Content != "in memory" {
		t.Fatalf("journal read %v, %v", got, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("unexpected files: %v, %v", files, err)
	}
}

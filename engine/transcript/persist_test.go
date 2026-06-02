package transcript

import (
	"path/filepath"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestRecorderRoundTrip(t *testing.T) {
	dir := t.TempDir()
	rec := NewRecorder("session-1", filepath.Join(dir, "sessions"))
	messages := []*schema.Message{
		{Role: schema.User, Content: "hello"},
		{Role: schema.Assistant, Content: "world"},
	}
	if err := rec.Record(messages[:1], false); err != nil {
		t.Fatalf("record user: %v", err)
	}
	if err := rec.Record(messages[1:], true); err != nil {
		t.Fatalf("record assistant: %v", err)
	}
	if err := rec.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	loaded, err := rec.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(loaded))
	}
	if loaded[0].Content != "hello" || loaded[1].Content != "world" {
		t.Fatalf("unexpected transcript contents: %#v", loaded)
	}
}

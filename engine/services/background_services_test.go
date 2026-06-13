package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionMemoryServiceThresholdsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int32
	service := NewSessionMemoryService(func(ctx context.Context, systemPrompt string, messages []string) (string, error) {
		call := calls.Add(1)
		if call == 1 {
			if !strings.Contains(systemPrompt, "Extract key information") {
				t.Fatalf("unexpected initial prompt: %s", systemPrompt)
			}
			return "initial notes", nil
		}
		if !strings.Contains(systemPrompt, "Previous notes:\ninitial notes") {
			t.Fatalf("update prompt missing previous notes: %s", systemPrompt)
		}
		return "updated notes", nil
	}, dir, "session-1")

	for i := 0; i < 4; i++ {
		service.RecordToolCall(context.Background(), []string{"msg"})
	}
	waitForCondition(t, 200*time.Millisecond, func() bool { return calls.Load() == 0 })

	service.RecordToolCall(context.Background(), []string{"msg"})
	waitForCondition(t, time.Second, func() bool { return service.GetContent() == "initial notes" })

	for i := 0; i < 10; i++ {
		service.RecordToolCall(context.Background(), []string{"msg"})
	}
	waitForCondition(t, time.Second, func() bool { return service.GetContent() == "updated notes" })

	data, err := os.ReadFile(filepath.Join(dir, "session-memory-session-1.md"))
	if err != nil {
		t.Fatalf("expected session memory file: %v", err)
	}
	if string(data) != "updated notes" {
		t.Fatalf("unexpected persisted memory: %q", string(data))
	}
}

func TestExtractMemoriesServiceWritesDailyAutoMemory(t *testing.T) {
	dir := t.TempDir()
	service := NewExtractMemoriesService(func(ctx context.Context, prompt string, messages []string) (string, error) {
		if !strings.Contains(prompt, "Extract any durable learnings") {
			t.Fatalf("unexpected prompt: %s", prompt)
		}
		if len(messages) != 3 {
			t.Fatalf("expected 3 messages, got %d", len(messages))
		}
		return "project pattern: use gomock", nil
	}, dir)

	if err := service.Extract(context.Background(), []string{"one", "two"}); err != nil {
		t.Fatalf("short extract should not error: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("short extract should not write files: %#v", entries)
	}

	if err := service.Extract(context.Background(), []string{"one", "two", "three"}); err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "auto-"+time.Now().Format("2006-01-02")+".md"))
	if err != nil {
		t.Fatalf("expected auto memory file: %v", err)
	}
	if !strings.Contains(string(data), "project pattern: use gomock") {
		t.Fatalf("unexpected auto memory content: %q", string(data))
	}
}

func TestAutoDreamServiceGatesAndPersists(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int32
	service := NewAutoDreamService(func(ctx context.Context, systemPrompt string, messages []string) (string, error) {
		calls.Add(1)
		if !strings.Contains(systemPrompt, "Consolidate memories") {
			t.Fatalf("unexpected dream prompt: %s", systemPrompt)
		}
		return "consolidated memory", nil
	}, dir)

	for i := 0; i < 4; i++ {
		service.RecordSession()
	}
	if service.ShouldDream() {
		t.Fatal("should not dream before minimum sessions")
	}
	if err := service.RunDream(context.Background(), []string{"too early"}); err != nil {
		t.Fatalf("too-early dream should not error: %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("model called before gates met")
	}

	service.RecordSession()
	if !service.ShouldDream() {
		t.Fatal("should dream after five sessions")
	}
	if err := service.RunDream(context.Background(), []string{"s1", "s2"}); err != nil {
		t.Fatalf("dream failed: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one dream model call, got %d", calls.Load())
	}
	if service.ShouldDream() {
		t.Fatal("should not dream immediately after successful dream")
	}
	data, err := os.ReadFile(filepath.Join(dir, "consolidated-"+time.Now().Format("2006-01-02")+".md"))
	if err != nil {
		t.Fatalf("expected consolidated memory file: %v", err)
	}
	if string(data) != "consolidated memory" {
		t.Fatalf("unexpected consolidated memory: %q", string(data))
	}
}

func waitForCondition(t *testing.T, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !fn() {
		t.Fatalf("condition not met within %v", timeout)
	}
}

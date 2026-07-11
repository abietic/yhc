package transcript

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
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
		return
	}
	if err := rec.Record(messages[1:], true); err != nil {
		t.Fatalf("record assistant: %v", err)
		return
	}
	if err := rec.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
		return
	}

	loaded, err := rec.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
		return
	}
	if len(loaded) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(loaded))
	}
	if loaded[0].Content != "hello" || loaded[1].Content != "world" {
		t.Fatalf("unexpected transcript contents: %#v", loaded)
	}
}

func TestRecorderReplaceRewritesTranscript(t *testing.T) {
	dir := t.TempDir()
	rec := NewRecorder("session-2", filepath.Join(dir, "sessions"))
	if err := rec.Record([]*schema.Message{{Role: schema.User, Content: "old user"}}, false); err != nil {
		t.Fatalf("record old user: %v", err)
		return
	}
	if err := rec.Record([]*schema.Message{{Role: schema.Assistant, Content: "old assistant"}}, true); err != nil {
		t.Fatalf("record old assistant: %v", err)
		return
	}
	replacement := []*schema.Message{
		{Role: schema.System, Extra: map[string]any{"subtype": "compact_boundary"}},
		{Role: schema.System, Content: "summary", Extra: map[string]any{"subtype": "compact_summary"}},
		{Role: schema.User, Content: "latest question"},
	}
	if err := rec.Replace(replacement); err != nil {
		t.Fatalf("replace: %v", err)
		return
	}
	if err := rec.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
		return
	}
	loaded, err := rec.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
		return
	}
	if len(loaded) != 3 {
		t.Fatalf("expected 3 messages after replace, got %d", len(loaded))
	}
	if loaded[0].Extra == nil || loaded[0].Extra["subtype"] != "compact_boundary" {
		t.Fatalf("expected compact boundary first after replace, got %#v", loaded[0])
		return
	}
	if loaded[1].Extra == nil || loaded[1].Extra["subtype"] != "compact_summary" {
		t.Fatalf("expected compact summary second after replace, got %#v", loaded[1])
		return
	}
	if loaded[2].Content != "latest question" {
		t.Fatalf("expected preserved tail after replace, got %#v", loaded[2])
	}
}

func TestRecorderReplaceIsAtomicForConcurrentReaders(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	rec := NewRecorder("atomic-replace", dir)
	const messageCount = 256
	buildMessages := func(version string) []*schema.Message {
		messages := make([]*schema.Message, 0, messageCount)
		for i := 0; i < messageCount; i++ {
			messages = append(messages, &schema.Message{
				Role: schema.User, Content: fmt.Sprintf("%s-%03d-%s", version, i, strings.Repeat("x", 1024)),
			})
		}
		return messages
	}
	versions := [][]*schema.Message{buildMessages("alpha"), buildMessages("bravo")}
	if err := rec.Replace(versions[0]); err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	errorsCh := make(chan error, 1)
	var readers sync.WaitGroup
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			reader := NewRecorder("atomic-replace", dir)
			for {
				select {
				case <-stop:
					return
				default:
				}
				loaded, err := reader.Load()
				if err != nil {
					select {
					case errorsCh <- err:
					default:
					}
					return
				}
				if len(loaded) != messageCount {
					select {
					case errorsCh <- fmt.Errorf("observed partial transcript with %d messages", len(loaded)):
					default:
					}
					return
				}
				prefix := strings.SplitN(loaded[0].Content, "-", 2)[0]
				for _, message := range loaded[1:] {
					if !strings.HasPrefix(message.Content, prefix+"-") {
						select {
						case errorsCh <- fmt.Errorf("observed mixed transcript versions"):
						default:
						}
						return
					}
				}
			}
		}()
	}
	for i := 0; i < 20; i++ {
		if err := rec.Replace(versions[i%len(versions)]); err != nil {
			close(stop)
			readers.Wait()
			t.Fatal(err)
		}
	}
	close(stop)
	readers.Wait()
	select {
	case err := <-errorsCh:
		t.Fatal(err)
	default:
	}
}

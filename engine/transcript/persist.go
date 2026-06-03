package transcript

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"
)

// Recorder persists messages to session storage for --resume support.
type Recorder struct {
	SessionID string
	Dir       string

	mu   sync.Mutex
	file *os.File
}

type recordEntry struct {
	Timestamp time.Time       `json:"timestamp"`
	Kind      string          `json:"kind,omitempty"`
	Message   *schema.Message `json:"message"`
}

// NewRecorder creates a new transcript recorder.
func NewRecorder(sessionID, dir string) *Recorder {
	return &Recorder{SessionID: sessionID, Dir: dir}
}

// Path returns the on-disk transcript path for the current session.
func (r *Recorder) Path() string {
	if r == nil || r.SessionID == "" || r.Dir == "" {
		return ""
	}
	return filepath.Join(r.Dir, r.SessionID+".jsonl")
}

// Load reads the full stored transcript for the session.
func (r *Recorder) Load() ([]*schema.Message, error) {
	path := r.Path()
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	messages := make([]*schema.Message, 0)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var entry recordEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			return nil, err
		}
		if entry.Message != nil {
			messages = append(messages, entry.Message)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return messages, nil
}

// Replace rewrites the transcript with the provided messages.
func (r *Recorder) Replace(messages []*schema.Message) error {
	if r == nil {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	path := r.Path()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	r.file = f

	enc := json.NewEncoder(r.file)
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		kind := messageKind(msg)
		if err := enc.Encode(recordEntry{
			Timestamp: time.Now().UTC(),
			Kind:      kind,
			Message:   msg,
		}); err != nil {
			return err
		}
	}
	return nil
}

// Record appends messages to the transcript.
func (r *Recorder) Record(messages []*schema.Message, isAssistant bool) error {
	if r == nil || len(messages) == 0 {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	path := r.Path()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if r.file == nil {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		r.file = f
	}

	kind := "user"
	if isAssistant {
		kind = "assistant"
	}
	enc := json.NewEncoder(r.file)
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		if err := enc.Encode(recordEntry{
			Timestamp: time.Now().UTC(),
			Kind:      kind,
			Message:   msg,
		}); err != nil {
			return err
		}
	}
	return nil
}

func messageKind(msg *schema.Message) string {
	if msg == nil {
		return ""
	}
	switch msg.Role {
	case schema.Assistant:
		return "assistant"
	case schema.Tool:
		return "tool"
	case schema.System:
		return "system"
	default:
		return "user"
	}
}

// Flush ensures all buffered writes are persisted.
func (r *Recorder) Flush() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return nil
	}
	return r.file.Sync()
}

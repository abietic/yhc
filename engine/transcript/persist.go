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
	Timestamp    time.Time       `json:"timestamp"`
	Kind         string          `json:"kind,omitempty"`
	Message      *schema.Message `json:"message,omitempty"`
	Replacements []Replacement   `json:"replacements,omitempty"`
}

// Replacement records a single tool result replacement decision.
// Mirrors ContentReplacementRecord from the reference (toolResultStorage.ts:475-479).
type Replacement struct {
	ToolUseID   string `json:"tool_use_id"`
	Replacement string `json:"replacement"`
}

// LoadResult holds all data loaded from a transcript file.
type LoadResult struct {
	Messages     []*schema.Message
	Replacements []Replacement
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
	result, err := r.LoadFull()
	if err != nil {
		return nil, err
	}
	return result.Messages, nil
}

// LoadFull reads the transcript and returns messages plus metadata entries.
func (r *Recorder) LoadFull() (*LoadResult, error) {
	path := r.Path()
	if path == "" {
		return &LoadResult{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &LoadResult{}, nil
		}
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	result := &LoadResult{
		Messages:     make([]*schema.Message, 0),
		Replacements: make([]Replacement, 0),
	}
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
			result.Messages = append(result.Messages, entry.Message)
		}
		if entry.Kind == "content-replacement" && len(entry.Replacements) > 0 {
			result.Replacements = append(result.Replacements, entry.Replacements...)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return result, nil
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

// RecordContentReplacements appends a content-replacement entry to the transcript.
// Mirrors reference sessionStorage.ts:insertContentReplacement.
func (r *Recorder) RecordContentReplacements(replacements []Replacement) error {
	if r == nil || len(replacements) == 0 {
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

	enc := json.NewEncoder(r.file)
	return enc.Encode(recordEntry{
		Timestamp:    time.Now().UTC(),
		Kind:         "content-replacement",
		Replacements: replacements,
	})
}

// ReplaceWithReplacements rewrites the transcript with messages plus content-replacement records.
// Used during checkpoint to preserve both conversation state and replacement decisions.
func (r *Recorder) ReplaceWithReplacements(messages []*schema.Message, replacements []Replacement) error {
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

	// Append content-replacement record if any exist
	if len(replacements) > 0 {
		if err := enc.Encode(recordEntry{
			Timestamp:    time.Now().UTC(),
			Kind:         "content-replacement",
			Replacements: replacements,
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

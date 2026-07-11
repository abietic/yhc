package transcript

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
	// Metadata fields (used when Kind == "metadata")
	MetaKey   string `json:"meta_key,omitempty"`
	MetaValue string `json:"meta_value,omitempty"`
	// File history snapshot fields (used when Kind == "file-history-snapshot")
	FileStates map[string]FileState `json:"file_states,omitempty"`
}

// Replacement records a single tool result replacement decision.
// Mirrors ContentReplacementRecord from the reference (toolResultStorage.ts:475-479).
type Replacement struct {
	ToolUseID   string `json:"tool_use_id"`
	Replacement string `json:"replacement"`
}

// FileState records the state of a file at a point in time (for resume reconstruction).
type FileState struct {
	Path     string `json:"path"`
	WasRead  bool   `json:"was_read,omitempty"`
	WasEdit  bool   `json:"was_edit,omitempty"`
	WasWrite bool   `json:"was_write,omitempty"`
}

// MetadataEntry holds a key-value metadata pair recorded in the transcript.
type MetadataEntry struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	Timestamp time.Time `json:"timestamp"`
}

// CorruptionInfo describes a single corruption event found during transcript loading.
type CorruptionInfo struct {
	// Line is the 1-based line number where corruption was found.
	Line int
	// Err is the error that occurred while parsing the line.
	Err error
	// RawLine is the (possibly truncated) content of the corrupt line.
	RawLine string
}

// LoadResult holds all data loaded from a transcript file.
type LoadResult struct {
	Messages      []*schema.Message
	Replacements  []Replacement
	Metadata      []MetadataEntry
	FileSnapshots []map[string]FileState
	// Corruptions lists any corrupt/malformed entries skipped during loading.
	// When non-empty, the load succeeded partially — valid entries were recovered.
	Corruptions []CorruptionInfo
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
// It is corruption-tolerant: malformed/truncated JSONL lines are skipped and
// recorded in LoadResult.Corruptions rather than causing a hard failure.
// This mirrors the reference's graceful handling of partial writes from crashes.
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
	defer f.Close() //nolint:errcheck

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	result := &LoadResult{
		Messages:      make([]*schema.Message, 0),
		Replacements:  make([]Replacement, 0),
		Metadata:      make([]MetadataEntry, 0),
		FileSnapshots: make([]map[string]FileState, 0),
	}
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		// Skip lines that are clearly not JSON (null bytes, binary garbage).
		if !isLikelyJSON(line) {
			result.Corruptions = append(result.Corruptions, CorruptionInfo{
				Line:    lineNum,
				Err:     errors.New("line does not appear to be valid JSON"),
				RawLine: truncateRawLine(string(line)),
			})
			continue
		}

		var entry recordEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			// Record corruption but continue loading remaining lines.
			result.Corruptions = append(result.Corruptions, CorruptionInfo{
				Line:    lineNum,
				Err:     fmt.Errorf("json unmarshal: %w", err),
				RawLine: truncateRawLine(string(line)),
			})
			continue
		}
		if entry.Message != nil {
			result.Messages = append(result.Messages, entry.Message)
		}
		if entry.Kind == "content-replacement" && len(entry.Replacements) > 0 {
			result.Replacements = append(result.Replacements, entry.Replacements...)
		}
		if entry.Kind == "metadata" && entry.MetaKey != "" {
			result.Metadata = append(result.Metadata, MetadataEntry{
				Key:       entry.MetaKey,
				Value:     entry.MetaValue,
				Timestamp: entry.Timestamp,
			})
		}
		if entry.Kind == "file-history-snapshot" && len(entry.FileStates) > 0 {
			result.FileSnapshots = append(result.FileSnapshots, entry.FileStates)
		}
	}
	if err := scanner.Err(); err != nil {
		// Scanner errors (e.g., line too long) are recorded as corruption at the
		// end but we still return what we recovered so far.
		result.Corruptions = append(result.Corruptions, CorruptionInfo{
			Line: lineNum + 1,
			Err:  fmt.Errorf("scanner: %w", err),
		})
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
	return r.replaceLocked(messages, nil)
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
	return r.replaceLocked(messages, replacements)
}

func (r *Recorder) replaceLocked(messages []*schema.Message, replacements []Replacement) error {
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
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath) //nolint:errcheck
	if err := temp.Chmod(0o644); err != nil {
		_ = temp.Close()
		return err
	}

	enc := json.NewEncoder(temp)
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
			_ = temp.Close()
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
			_ = temp.Close()
			return err
		}
	}

	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := replaceTranscriptFile(tempPath, path); err != nil {
		return err
	}
	r.file, err = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	return err
}

func replaceTranscriptFile(source, destination string) error {
	if err := os.Rename(source, destination); err == nil {
		return nil
	} else if runtime.GOOS != "windows" {
		return err
	}
	if err := os.Remove(destination); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(source, destination)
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

// Close flushes and releases the transcript file descriptor. Long-lived query
// engines may keep a Recorder open; short-lived launch persistence should close
// it explicitly.
func (r *Recorder) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return nil
	}
	if err := r.file.Sync(); err != nil {
		_ = r.file.Close()
		r.file = nil
		return err
	}
	err := r.file.Close()
	r.file = nil
	return err
}

// RecordMetadata appends a metadata key-value entry to the transcript.
// Used for recording session-level state (model, CWD, git-branch, custom-title, etc.).
// Mirrors the reference's metadata recording in session storage.
func (r *Recorder) RecordMetadata(key, value string) error {
	if r == nil || key == "" {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.ensureFileOpen(); err != nil {
		return err
	}

	enc := json.NewEncoder(r.file)
	return enc.Encode(recordEntry{
		Timestamp: time.Now().UTC(),
		Kind:      "metadata",
		MetaKey:   key,
		MetaValue: value,
	})
}

// RecordFileHistorySnapshot appends a file-history-snapshot entry to the transcript.
// Records which files have been read/edited/written at this point, enabling
// reconstruction of FileStateCache on resume.
func (r *Recorder) RecordFileHistorySnapshot(files map[string]FileState) error {
	if r == nil || len(files) == 0 {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.ensureFileOpen(); err != nil {
		return err
	}

	enc := json.NewEncoder(r.file)
	return enc.Encode(recordEntry{
		Timestamp:  time.Now().UTC(),
		Kind:       "file-history-snapshot",
		FileStates: files,
	})
}

// ensureFileOpen opens the transcript file for writing if not already open.
// Must be called with r.mu held.
func (r *Recorder) ensureFileOpen() error {
	if r.file != nil {
		return nil
	}
	path := r.Path()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	r.file = f
	return nil
}

// AtomicReplace rewrites the transcript atomically using a temp file + rename.
// This prevents corruption if the process crashes during write.
func (r *Recorder) AtomicReplace(messages []*schema.Message) error {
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

	// Close existing handle so rename works.
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}

	// Write to temp file.
	tmpPath := path + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}

	enc := json.NewEncoder(f)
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
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return err
		}
	}

	// Fsync before rename ensures data is durable.
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	// Atomic rename.
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	return nil
}

// --- Corruption recovery helpers ---

// isLikelyJSON performs a cheap pre-filter to skip obviously non-JSON lines.
// Returns true if the line starts with '{' or '[' (possibly after whitespace).
// This avoids feeding binary garbage to the JSON parser.
func isLikelyJSON(line []byte) bool {
	for _, b := range line {
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		case '{', '[':
			return true
		default:
			return false
		}
	}
	return false
}

// truncateRawLine returns the first N characters of a line for diagnostic
// purposes. Avoids storing large corrupt lines in memory.
func truncateRawLine(line string) string {
	const maxLen = 200
	if len(line) <= maxLen {
		return line
	}
	return line[:maxLen] + "..."
}

// Branch creates a new session transcript by copying the first `messageCount`
// messages from this session into a new session file. This implements session
// forking/branching: the new session starts with a prefix of the parent's
// conversation history.
//
// Returns a new Recorder for the branched session, or an error if the branch
// cannot be created. The parent session's parentID is recorded as metadata in
// the new transcript.
//
// This operation is atomic: it writes to a temp file and renames, so a crash
// during branching cannot leave the new session in a partial state.
func (r *Recorder) Branch(newSessionID string, messageCount int) (*Recorder, error) {
	if r == nil {
		return nil, errors.New("cannot branch from nil recorder")
	}
	if newSessionID == "" {
		return nil, errors.New("new session ID must not be empty")
	}
	if messageCount < 0 {
		return nil, errors.New("messageCount must be non-negative")
	}

	// Load the source transcript (tolerant of corruption).
	result, err := r.LoadFull()
	if err != nil {
		return nil, fmt.Errorf("load source transcript: %w", err)
	}

	// Determine how many messages to copy.
	copyCount := messageCount
	if copyCount > len(result.Messages) {
		copyCount = len(result.Messages)
	}
	if copyCount == 0 {
		return nil, errors.New("no messages to branch from")
	}

	messagesToCopy := result.Messages[:copyCount]

	// Create the new recorder.
	newRec := NewRecorder(newSessionID, r.Dir)
	newPath := newRec.Path()
	if newPath == "" {
		return nil, errors.New("cannot determine path for new session")
	}
	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		return nil, fmt.Errorf("create directory: %w", err)
	}

	// Write atomically to prevent partial branch state.
	tmpPath := newPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("create temp file: %w", err)
	}

	enc := json.NewEncoder(f)

	// Write messages.
	for _, msg := range messagesToCopy {
		if msg == nil {
			continue
		}
		kind := messageKind(msg)
		if err := enc.Encode(recordEntry{
			Timestamp: time.Now().UTC(),
			Kind:      kind,
			Message:   msg,
		}); err != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			return nil, fmt.Errorf("encode message: %w", err)
		}
	}

	// Write parent session metadata to record lineage.
	if err := enc.Encode(recordEntry{
		Timestamp: time.Now().UTC(),
		Kind:      "metadata",
		MetaKey:   "parent_session_id",
		MetaValue: r.SessionID,
	}); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("encode parent metadata: %w", err)
	}

	// Write branch point metadata.
	if err := enc.Encode(recordEntry{
		Timestamp: time.Now().UTC(),
		Kind:      "metadata",
		MetaKey:   "branch_point",
		MetaValue: fmt.Sprintf("%d", copyCount),
	}); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("encode branch point metadata: %w", err)
	}

	// Fsync + rename for atomicity.
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("sync: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("close: %w", err)
	}
	if err := os.Rename(tmpPath, newPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("rename: %w", err)
	}

	return newRec, nil
}

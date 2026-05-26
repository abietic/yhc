package transcript

import "github.com/cloudwego/eino/schema"

// Recorder persists messages to session storage for --resume support.
type Recorder struct {
	SessionID string
}

// NewRecorder creates a new transcript recorder.
func NewRecorder(sessionID string) *Recorder {
	return &Recorder{SessionID: sessionID}
}

// Record appends messages to the transcript. v1: no-op.
func (r *Recorder) Record(messages []*schema.Message, isAssistant bool) error {
	return nil
}

// Flush ensures all buffered writes are persisted.
func (r *Recorder) Flush() error { return nil }

package tools

import (
	"testing"

	"github.com/abietic/yhc/engine/transcript"
)

func TestAgentRunnerUsesConfiguredTranscriptOpener(t *testing.T) {
	dir := t.TempDir()
	want := transcript.NewRecorder("selected", dir)
	runner := NewAgentRunner(1)
	called := 0
	runner.SetTranscriptOpener(func(sessionID, dir string) (*transcript.Recorder, error) {
		called++
		if sessionID != "selected" || dir != want.Dir {
			t.Fatalf("open arguments = %q, %q", sessionID, dir)
		}
		return want, nil
	})

	runner.mu.Lock()
	got, err := runner.openTranscriptLocked("selected", dir)
	runner.mu.Unlock()
	if err != nil {
		t.Fatalf("open transcript: %v", err)
	}
	if got != want || called != 1 {
		t.Fatalf("configured opener got = %p, calls = %d", got, called)
	}
}

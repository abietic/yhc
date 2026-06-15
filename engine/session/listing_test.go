package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListSessionsIncludesRuntimeGeneratedSessionIDs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session-12345.jsonl")
	line := `{"timestamp":"2026-06-09T00:00:00Z","kind":"user","message":{"role":"user","content":"debug the TUI"}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatal(err)
		return
	}

	sessions, err := ListSessions(ListOptions{TranscriptDir: dir})
	if err != nil {
		t.Fatal(err)
		return
	}
	if len(sessions) != 1 || sessions[0].SessionID != "session-12345" {
		t.Fatalf("runtime session ID was not listed: %#v", sessions)
	}
	if sessions[0].Summary != "debug the TUI" {
		t.Fatalf("summary = %q", sessions[0].Summary)
	}
}

package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/transcript"
)

// --- Deletion Tests ---

func TestDeleteSession_Success(t *testing.T) {
	dir := t.TempDir()

	// Create a session.
	rec := transcript.NewRecorder("delete-me", dir)
	if err := rec.Record([]*schema.Message{{Role: schema.User, Content: "hello"}}, false); err != nil {
		t.Fatal(err)
		return
	}
	if err := rec.Flush(); err != nil {
		t.Fatal(err)
		return
	}

	// Verify it exists.
	if _, err := os.Stat(filepath.Join(dir, "delete-me.jsonl")); err != nil {
		t.Fatalf("session file should exist: %v", err)
		return
	}

	// Delete it.
	result, err := DeleteSession(DeleteOptions{SessionID: "delete-me", Dir: dir})
	if err != nil {
		t.Fatalf("delete failed: %v", err)
		return
	}
	if !result.TranscriptRemoved {
		t.Fatal("expected transcript to be removed")
	}
	if result.BytesFreed <= 0 {
		t.Fatalf("expected positive bytes freed, got %d", result.BytesFreed)
	}

	// Verify it's gone.
	if _, err := os.Stat(filepath.Join(dir, "delete-me.jsonl")); !os.IsNotExist(err) {
		t.Fatal("session file should not exist after deletion")
	}
}

func TestDeleteSession_NonExistent(t *testing.T) {
	dir := t.TempDir()
	_, err := DeleteSession(DeleteOptions{SessionID: "ghost", Dir: dir})
	if err == nil {
		t.Fatal("expected error for non-existent session")
		return
	}
}

func TestDeleteSession_EmptyID(t *testing.T) {
	dir := t.TempDir()
	_, err := DeleteSession(DeleteOptions{Dir: dir})
	if err == nil {
		t.Fatal("expected error for empty session ID")
		return
	}
}

func TestDeleteSession_UpdatesParentLineage(t *testing.T) {
	dir := t.TempDir()

	// Create parent session.
	parentRec := transcript.NewRecorder("parent-session", dir)
	if err := parentRec.Record([]*schema.Message{
		{Role: schema.User, Content: "parent msg"},
	}, false); err != nil {
		t.Fatal(err)
		return
	}
	if err := parentRec.Flush(); err != nil {
		t.Fatal(err)
		return
	}

	// Create a branch from parent.
	_, err := parentRec.Branch("child-session", 1)
	if err != nil {
		t.Fatal(err)
		return
	}

	// Verify parent has a child.
	branches, err := ListBranches("parent-session", dir)
	if err != nil {
		t.Fatal(err)
		return
	}
	if len(branches) != 1 {
		t.Fatalf("expected 1 branch, got %d", len(branches))
	}

	// Delete the child.
	result, err := DeleteSession(DeleteOptions{SessionID: "child-session", Dir: dir})
	if err != nil {
		t.Fatalf("delete child: %v", err)
		return
	}
	if !result.ParentUpdated {
		t.Fatal("expected parent to be updated (became leaf)")
	}

	// Verify parent now has no children.
	branches, err = ListBranches("parent-session", dir)
	if err != nil {
		t.Fatal(err)
		return
	}
	if len(branches) != 0 {
		t.Fatalf("expected 0 branches after delete, got %d", len(branches))
	}
}

func TestDeleteSession_RemovesTmpFile(t *testing.T) {
	dir := t.TempDir()

	// Create session with a leftover .tmp file.
	rec := transcript.NewRecorder("with-tmp", dir)
	if err := rec.Record([]*schema.Message{{Role: schema.User, Content: "msg"}}, false); err != nil {
		t.Fatal(err)
		return
	}
	if err := rec.Flush(); err != nil {
		t.Fatal(err)
		return
	}
	// Create a fake .tmp file.
	tmpPath := filepath.Join(dir, "with-tmp.jsonl.tmp")
	if err := os.WriteFile(tmpPath, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
		return
	}

	// Delete session.
	_, err := DeleteSession(DeleteOptions{SessionID: "with-tmp", Dir: dir})
	if err != nil {
		t.Fatal(err)
		return
	}

	// Verify .tmp is also gone.
	if _, err := os.Stat(tmpPath); !os.IsNotExist(err) {
		t.Fatal(".tmp file should be removed")
	}
}

func TestDeleteSession_RemovesRuntimeAndProjectGraphSidecars(t *testing.T) {
	dir := t.TempDir()
	sessionID := "with-sidecars"
	rec := transcript.NewRecorder(sessionID, dir)
	if err := rec.Record(
		[]*schema.Message{{Role: schema.User, Content: "hello"}},
		false,
	); err != nil {
		t.Fatal(err)
	}
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{
		runtimeInputSidecarSuffix,
		projectGraphSidecarSuffix,
	} {
		if err := os.WriteFile(
			rec.Path()+suffix,
			[]byte(`{"version":1}`),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := DeleteSession(DeleteOptions{
		SessionID: sessionID,
		Dir:       dir,
	}); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{
		runtimeInputSidecarSuffix,
		projectGraphSidecarSuffix,
	} {
		if _, err := os.Stat(rec.Path() + suffix); !os.IsNotExist(err) {
			t.Fatalf("sidecar %q still exists: %v", suffix, err)
		}
	}
}

// --- Bulk Deletion Tests ---

func TestBulkDeleteSessions_ByAge(t *testing.T) {
	dir := t.TempDir()

	// Create sessions with different mtimes.
	for _, id := range []string{"old-session", "new-session"} {
		rec := transcript.NewRecorder(id, dir)
		if err := rec.Record([]*schema.Message{{Role: schema.User, Content: "msg from " + id}}, false); err != nil {
			t.Fatal(err)
			return
		}
		if err := rec.Flush(); err != nil {
			t.Fatal(err)
			return
		}
	}

	// Make "old-session" have an old mtime.
	oldPath := filepath.Join(dir, "old-session.jsonl")
	oldTime := time.Now().Add(-30 * 24 * time.Hour) // 30 days ago
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
		return
	}

	// Bulk delete sessions older than 7 days.
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	result, err := BulkDeleteSessions(BulkDeleteOptions{
		Dir:       dir,
		OlderThan: cutoff,
	})
	if err != nil {
		t.Fatalf("bulk delete: %v", err)
		return
	}

	if len(result.Deleted) != 1 || result.Deleted[0] != "old-session" {
		t.Fatalf("expected only old-session deleted, got %v", result.Deleted)
	}

	// Verify old session is gone.
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatal("old-session should be deleted")
	}

	// Verify new session still exists.
	if _, err := os.Stat(filepath.Join(dir, "new-session.jsonl")); err != nil {
		t.Fatal("new-session should still exist")
		return
	}
}

func TestBulkDeleteSessions_ByGitBranch(t *testing.T) {
	dir := t.TempDir()

	// Create sessions with different git branches.
	createSessionWithGitBranch(t, dir, "feature-session", "feature/foo")
	createSessionWithGitBranch(t, dir, "main-session", "main")

	result, err := BulkDeleteSessions(BulkDeleteOptions{
		Dir:       dir,
		GitBranch: "feature/foo",
	})
	if err != nil {
		t.Fatalf("bulk delete: %v", err)
		return
	}

	if len(result.Deleted) != 1 || result.Deleted[0] != "feature-session" {
		t.Fatalf("expected feature-session deleted, got %v", result.Deleted)
	}
}

func TestBulkDeleteSessions_RequiresFilter(t *testing.T) {
	dir := t.TempDir()
	_, err := BulkDeleteSessions(BulkDeleteOptions{Dir: dir})
	if err == nil {
		t.Fatal("expected error when no filter criteria specified")
		return
	}
}

// Helper to create a session with a specific git branch in metadata.
func createSessionWithGitBranch(t *testing.T, dir, sessionID, gitBranch string) {
	t.Helper()
	rec := transcript.NewRecorder(sessionID, dir)
	if err := rec.Record([]*schema.Message{{Role: schema.User, Content: "msg"}}, false); err != nil {
		t.Fatal(err)
		return
	}
	if err := rec.RecordMetadata("git_branch", gitBranch); err != nil {
		t.Fatal(err)
		return
	}

	// Also write the git branch in a format ReadSessionLite can find via the
	// extractLastJSONStringField heuristic.
	entry := map[string]interface{}{
		"type":      "metadata",
		"gitBranch": gitBranch,
	}
	data, _ := json.Marshal(entry)
	// Append it manually to the file.
	f, err := os.OpenFile(filepath.Join(dir, sessionID+".jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
		return
	}
	_, _ = f.Write(append(data, '\n'))
	_ = f.Close()
}

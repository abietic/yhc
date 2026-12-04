package session

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/transcript"
)

func TestJSONLStorageUsesOneFactoryForSessionActions(t *testing.T) {
	dir := t.TempDir()
	const sourceID = "storage-source"
	seed := transcript.NewRecorder(sourceID, dir)
	if err := seed.Record([]*schema.Message{
		{Role: schema.User, Content: "hello"},
		{Role: schema.Assistant, Content: "world"},
	}, false); err != nil {
		t.Fatal(err)
	}
	if err := seed.Flush(); err != nil {
		t.Fatal(err)
	}

	var opens, released atomic.Int32
	storage := NewJSONLStorage(func(sessionID, path string) *transcript.Recorder {
		opens.Add(1)
		j := &countedStorageJournal{Recorder: transcript.NewSyncRecorder(sessionID, path), released: &released}
		rec, err := transcript.NewRecorderWithJournal(sessionID, path, j)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	})
	info := SessionInfo{SessionID: sourceID, TranscriptDir: dir, TranscriptPath: seed.Path()}
	rec, err := storage.OpenRecorder(sourceID, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.InspectRecent(info, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.InspectFull(info); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Export(ExportOptions{SessionID: sourceID, Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Resume(context.Background(), ResumeOptions{SessionID: sourceID, SessionDir: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Replay(context.Background(), ResumeOptions{SessionID: sourceID, SessionDir: dir}); err != nil {
		t.Fatal(err)
	}
	child, err := storage.Fork(BranchOptions{
		SourceSessionID: sourceID,
		NewSessionID:    "storage-child",
		MessageIndex:    2,
		Dir:             dir,
		OperationID:     "storage-test-fork",
	})
	if err != nil {
		t.Fatal(err)
	}
	branches, err := storage.ListBranches(sourceID, dir)
	if err != nil || len(branches) != 1 || branches[0] != child.NewSessionID {
		t.Fatalf("branches = %v, %v", branches, err)
	}
	if removed, err := storage.DiscardFork(*child, sourceID, "different-operation"); err == nil || removed {
		t.Fatalf("foreign rollback = %v, %v", removed, err)
	}
	if removed, err := storage.DiscardFork(*child, sourceID, child.OperationID); err != nil || !removed {
		t.Fatal(err)
	}
	if got, want := opens.Load(), int32(10); got < want {
		t.Fatalf("factory opens = %d, want at least %d for every recorder-backed action", got, want)
	}
	if released.Load() != opens.Load() {
		t.Fatalf("factory opened %d, released %d", opens.Load(), released.Load())
	}
}

func TestJSONLStorageRecoveryCandidatesAreBoundedAndOrdered(t *testing.T) {
	dir := t.TempDir()
	write := func(sessionID string, modified time.Time) {
		t.Helper()
		recorder := transcript.NewRecorder(sessionID, dir)
		if err := recorder.Record([]*schema.Message{{Role: schema.User, Content: sessionID}}, false); err != nil {
			t.Fatal(err)
		}
		if err := recorder.Flush(); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(recorder.Path(), modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Now().Add(-time.Hour)
	write("older", base)
	write("newer", base.Add(time.Minute))
	if err := os.Mkdir(filepath.Join(dir, "directory.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}

	candidates, warnings, err := NewJSONLStorage(nil).RecoveryCandidates(dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].SessionID != "newer" {
		t.Fatalf("candidates = %#v", candidates)
	}
	if len(warnings) != 2 {
		t.Fatalf("warnings = %#v", warnings)
	}
}

type countedStorageJournal struct {
	*transcript.Recorder
	released *atomic.Int32
}

func (j *countedStorageJournal) CloseWithoutCommit() error {
	j.released.Add(1)
	return j.Recorder.Release()
}

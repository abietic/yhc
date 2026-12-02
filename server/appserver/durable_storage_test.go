package appserver

import (
	"testing"

	enginesession "github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

type selectedDurableStorage struct {
	enginesession.Storage
	recorder *transcript.Recorder
	opened   int
	loaded   int
}

func (s *selectedDurableStorage) OpenRecorder(
	_ string,
	_ string,
) (*transcript.Recorder, error) {
	s.opened++
	return s.recorder, nil
}

func (s *selectedDurableStorage) LoadMessagePage(
	request transcript.MessagePageRequest,
) (*transcript.MessagePageResult, error) {
	s.loaded++
	return transcript.LoadMessagePage(request)
}

func TestDurableTranscriptPagerUsesConfiguredStorage(t *testing.T) {
	recorder := transcript.NewRecorder("selected", t.TempDir())
	storage := &selectedDurableStorage{recorder: recorder}
	server := &Server{
		storage:            storage,
		durableTranscripts: make(map[string]*transcriptPager),
	}

	pager, err := server.durableTranscriptPager(enginesession.SessionInfo{
		SessionID:     "selected",
		TranscriptDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("durableTranscriptPager: %v", err)
	}
	if storage.opened != 1 {
		t.Fatalf("configured storage opens = %d, want 1", storage.opened)
	}
	if _, err := pager.page("", 1); err != nil {
		t.Fatalf("pager page: %v", err)
	}
	if storage.loaded != 1 {
		t.Fatalf("configured storage page loads = %d, want 1", storage.loaded)
	}
}

func TestDurablePagerContinuesWithStorageRevisionAndNoFile(t *testing.T) {
	calls := 0
	pager := newStorageTranscriptPager("opaque-session", func(req transcript.MessagePageRequest) (*transcript.MessagePageResult, error) {
		calls++
		if req.Path != "opaque-session" || req.ExpectedFile != nil {
			t.Fatalf("unexpected file identity %#v", req)
		}
		if calls == 1 {
			return &transcript.MessagePageResult{HasMore: true, Revision: "version-1", SnapshotSize: 7}, nil
		}
		if req.ExpectedRevision != "version-1" || req.SnapshotSize != 7 {
			t.Fatalf("lost snapshot: %#v", req)
		}
		return &transcript.MessagePageResult{}, nil
	})
	first, err := pager.page("", 1)
	if err != nil || first.NextCursor == "" {
		t.Fatalf("first: %#v %v", first, err)
	}
	if _, err = pager.page(first.NextCursor, 1); err != nil || calls != 2 {
		t.Fatalf("continuation: %v (%d reads)", err, calls)
	}
}

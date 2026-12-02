package engine

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

type routedSessionStorage struct {
	session.Storage
	calls map[string]int
	fail  string
}

func newRoutedSessionStorage() *routedSessionStorage {
	return &routedSessionStorage{
		Storage: session.NewJSONLStorage(nil),
		calls:   make(map[string]int),
	}
}

func (s *routedSessionStorage) call(name string) error {
	s.calls[name]++
	if s.fail == name {
		return errors.New("selected storage rejected " + name)
	}
	return nil
}

func (s *routedSessionStorage) OpenRecorder(id, dir string) (*transcript.Recorder, error) {
	if err := s.call("write"); err != nil {
		return nil, err
	}
	return s.Storage.OpenRecorder(id, dir)
}

func (s *routedSessionStorage) InspectRecent(info session.SessionInfo, limit int) (*transcript.RecentResult, error) {
	if err := s.call("inspect-recent"); err != nil {
		return nil, err
	}
	return s.Storage.InspectRecent(info, limit)
}

func (s *routedSessionStorage) InspectFull(info session.SessionInfo) (*transcript.LoadResult, error) {
	if err := s.call("inspect-full"); err != nil {
		return nil, err
	}
	return s.Storage.InspectFull(info)
}

func (s *routedSessionStorage) Export(opts session.ExportOptions) (*session.ExportResult, error) {
	if err := s.call("export"); err != nil {
		return nil, err
	}
	return s.Storage.Export(opts)
}

func (s *routedSessionStorage) Replay(ctx context.Context, opts session.ResumeOptions) (*session.SessionReplaySnapshot, error) {
	if err := s.call("replay"); err != nil {
		return nil, err
	}
	return s.Storage.Replay(ctx, opts)
}

func (s *routedSessionStorage) Resume(ctx context.Context, opts session.ResumeOptions) (*session.ResumedSession, error) {
	if err := s.call("resume"); err != nil {
		return nil, err
	}
	return s.Storage.Resume(ctx, opts)
}

func (s *routedSessionStorage) Fork(opts session.BranchOptions) (*session.BranchResult, error) {
	if err := s.call("fork"); err != nil {
		return nil, err
	}
	return s.Storage.Fork(opts)
}

func storageProfile(t *testing.T, name string, store session.Storage) *plugins.RuntimeProfile {
	t.Helper()
	profile, err := plugins.NewRuntimeProfile(plugins.NewSessionStorageModule(name, store))
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Persistence: name})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestSelectedSessionStorageRoutesEverySessionAction(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "transcripts")
	const sourceID = "routed-source"
	writeServiceSession(t, dir, sourceID, "source prompt")
	store := newRoutedSessionStorage()
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: storageProfile(t, "test.routed-storage", store),
		SessionID:      "routed-current",
		ThreadID:       "routed-current",
		CWD:            root,
		TranscriptDir:  dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	service := engine.SessionService()
	source, err := service.Resolve(t.Context(), sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.InspectRecent(source, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := service.InspectFull(source); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReplaySnapshot(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Export(t.Context(), sourceID, filepath.Join(root, "export.md")); err != nil {
		t.Fatal(err)
	}
	created, err := service.CreateFork(t.Context(), SessionForkRequest{
		Source:      &source,
		BranchName:  "routed",
		OperationID: "routed-fork",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ResumeInfo(t.Context(), created.Info); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"write", "inspect-recent", "inspect-full", "export", "replay", "fork", "resume"} {
		if store.calls[route] == 0 {
			t.Fatalf("selected storage did not receive %s, calls=%#v", route, store.calls)
		}
	}
}

func TestSelectedSessionStorageReadFailureDoesNotFallback(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "transcripts")
	writeServiceSession(t, dir, "failing-source", "source prompt")
	store := newRoutedSessionStorage()
	store.fail = "inspect-full"
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: storageProfile(t, "test.failing-storage", store),
		SessionID:      "failing-current", ThreadID: "failing-current", CWD: root, TranscriptDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	info := session.SessionInfo{SessionID: "failing-source", CWD: root, TranscriptDir: dir, TranscriptPath: transcript.NewRecorder("failing-source", dir).Path()}
	if _, err := engine.SessionService().InspectFull(info); err == nil || store.calls["inspect-full"] != 1 {
		t.Fatalf("inspect fallback=%v calls=%#v", err, store.calls)
	}
}

func TestSessionStorageProfilesDoNotLeakAcrossHosts(t *testing.T) {
	root := t.TempDir()
	left, right := newRoutedSessionStorage(), newRoutedSessionStorage()
	leftEngine, err := OpenQueryEngine(QueryEngineConfig{RuntimeProfile: storageProfile(t, "test.left-storage", left), SessionID: "left", CWD: root, TranscriptDir: filepath.Join(root, "left")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(leftEngine.Close)
	rightEngine, err := OpenQueryEngine(QueryEngineConfig{RuntimeProfile: storageProfile(t, "test.right-storage", right), SessionID: "right", CWD: root, TranscriptDir: filepath.Join(root, "right")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rightEngine.Close)
	if left.calls["write"] != 1 || right.calls["write"] != 1 {
		t.Fatalf("profile storage leaked left=%#v right=%#v", left.calls, right.calls)
	}
}

type misdirectedSessionStorage struct{ session.Storage }

func (misdirectedSessionStorage) OpenRecorder(_ string, dir string) (*transcript.Recorder, error) {
	return transcript.NewRecorder("other", dir), nil
}

func TestStorageRejectsWrongSessionBeforeWriting(t *testing.T) {
	root := t.TempDir()
	profile := storageProfile(t, "test.misdirected", misdirectedSessionStorage{session.NewJSONLStorage(nil)})
	eng, err := OpenQueryEngine(QueryEngineConfig{RuntimeProfile: profile, CWD: root, TranscriptDir: root, SessionID: "expected"})
	if eng != nil || err == nil {
		t.Fatalf("accepted another session's recorder: %v", err)
	}
}

type uncertainForkRemoval struct{ session.Storage }

func (s uncertainForkRemoval) DiscardFork(branch session.BranchResult, parent, operation string) (bool, error) {
	removed, err := s.Storage.DiscardFork(branch, parent, operation)
	if err != nil {
		return removed, err
	}
	return removed, &transcript.DurabilityUncertainError{Operation: "sync rollback", Err: errors.New("injected sync failure")}
}

func TestForkDiscardAfterRemovalClearsCachedChildOnSyncFailure(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "transcripts")
	writeServiceSession(t, dir, "parent", "recover me")
	profile := storageProfile(t, "test.rollback", uncertainForkRemoval{session.NewJSONLStorage(nil)})
	eng, err := OpenQueryEngine(QueryEngineConfig{RuntimeProfile: profile, CWD: root, SessionID: "parent", TranscriptDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	svc := eng.SessionService()
	child, err := svc.CreateFork(t.Context(), SessionForkRequest{OperationID: "retryable"})
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.DiscardFork(child); !transcript.IsDurabilityUncertain(err) {
		t.Fatalf("lost discard outcome: %v", err)
	}
	if svc.forkResults["retryable"] != nil {
		t.Fatal("removed child still cached")
	}
	retry, err := svc.CreateFork(t.Context(), SessionForkRequest{OperationID: "retryable"})
	if err != nil || retry == child || retry.Branch.NewSessionID != child.Branch.NewSessionID {
		t.Fatalf("retry did not republish the same child: %#v %v", retry, err)
	}
}

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

type countedSessionJournal struct {
	*transcript.Recorder
	loadErr, statErr error
	closes           int
	exists           bool
}

func (j *countedSessionJournal) LoadFullContext(ctx context.Context) (*transcript.LoadResult, error) {
	if j.loadErr != nil {
		return nil, j.loadErr
	}
	return j.Recorder.LoadFullContext(ctx)
}

func (j *countedSessionJournal) Stat() (os.FileInfo, error) {
	if j.exists {
		return nil, nil
	}
	if j.statErr != nil {
		return nil, j.statErr
	}
	return j.Recorder.Stat()
}

func (j *countedSessionJournal) Close() error {
	j.closes++
	return j.Recorder.Close()
}

type countedSessionStorage struct {
	session.Storage
	opened    map[string][]*countedSessionJournal
	configure func(string, *countedSessionJournal)
	passive   bool
	releases  map[string]int
}

func (s *countedSessionStorage) OpenRecorder(id, dir string) (*transcript.Recorder, error) {
	rec, err := s.Storage.OpenRecorder(id, dir)
	if err != nil {
		return nil, err
	}
	j := &countedSessionJournal{Recorder: rec}
	if s.configure != nil {
		s.configure(id, j)
	}
	s.opened[id] = append(s.opened[id], j)
	if s.passive {
		return transcript.NewRecorderWithJournal(id, dir, passiveCountedJournal{j, func() { s.releases[id]++ }})
	}
	return transcript.NewRecorderWithJournal(id, dir, j)
}

type passiveCountedJournal struct {
	*countedSessionJournal
	released func()
}

func (j passiveCountedJournal) CloseWithoutCommit() error {
	j.released()
	return j.Recorder.Release()
}

func newCountedRecorderConfig(t *testing.T) (QueryEngineConfig, *countedSessionStorage) {
	t.Helper()
	cfg := p234aEngineConfig(t, t.TempDir(), "source")
	store := &countedSessionStorage{Storage: session.NewJSONLStorage(nil), opened: make(map[string][]*countedSessionJournal)}
	cfg.RuntimeProfile = storageProfile(t, "test.recorder-lifetime", store)
	return cfg, store
}

func TestSessionRecorderFailedResumeReleasesOnlyTarget(t *testing.T) {
	cfg, store := newCountedRecorderConfig(t)
	writeP234aRestoreSource(t, cfg.TranscriptDir, "target", t.TempDir())
	failure := errors.New("injected target read failure")
	store.configure = func(id string, j *countedSessionJournal) {
		if id == "target" {
			j.loadErr = failure
		}
	}
	e, err := OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	if _, err := e.ResumeSession(t.Context(), "target"); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if len(store.opened["target"]) != 1 {
		t.Fatalf("target opens = %d", len(store.opened["target"]))
	}
	if e.SessionID() != "source" || store.opened["target"][0].closes != 1 || store.opened["source"][0].closes != 0 {
		t.Fatalf("after failed resume: active=%s, source closes=%d, target closes=%d", e.SessionID(), store.opened["source"][0].closes, store.opened["target"][0].closes)
	}
	if _, err := e.SessionService().Rename(t.Context(), "", "still active"); err != nil {
		t.Fatal(err)
	}
	if store.opened["source"][0].closes != 0 {
		t.Fatal("rename closed borrowed active recorder")
	}
	e.Close()
	if store.opened["source"][0].closes != 1 || store.opened["target"][0].closes != 1 {
		t.Fatal("incorrect final recorder ownership")
	}
}

func TestSessionRecorderRejectedTargetLocator(t *testing.T) {
	cfg, store := newCountedRecorderConfig(t)
	e, err := OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	info := session.SessionInfo{SessionID: "target", TranscriptDir: cfg.TranscriptDir, TranscriptPath: filepath.Join(cfg.TranscriptDir, "other.jsonl")}
	_, err = e.SessionService().recorderForTarget(info, false)
	if err == nil || store.opened["target"][0].closes != 1 {
		t.Fatalf("locator rejected: err=%v closes=%d", err, store.opened["target"][0].closes)
	}
}

func TestSessionRecorderNewSessionRejectsStat(t *testing.T) {
	cfg, store := newCountedRecorderConfig(t)
	e, err := OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	failure := errors.New("injected stat failure")
	var candidates []*countedSessionJournal
	store.configure = func(_ string, j *countedSessionJournal) {
		candidates = append(candidates, j)
		if len(candidates) == 1 {
			j.exists = true
		} else {
			j.statErr = failure
		}
	}
	e.planActiveTurnID = "new-turn"
	_, err = e.startNewSessionForCommandTurn(t.Context(), "new-turn")
	if !errors.Is(err, failure) || len(candidates) != 2 || candidates[0].closes != 1 || candidates[1].closes != 1 || e.SessionID() != "source" {
		t.Fatalf("failed /new: err=%v candidates=%v", err, candidates)
	}
}

func TestSessionRecorderStagedHandoff(t *testing.T) {
	for _, commit := range []bool{false, true} {
		name := "abort"
		if commit {
			name = "commit"
		}
		t.Run(name, func(t *testing.T) {
			cfg, store := newCountedRecorderConfig(t)
			store.passive = true
			store.releases = make(map[string]int)
			writeP234aRestoreSource(t, cfg.TranscriptDir, "target", t.TempDir())
			e := NewRestoreStagingQueryEngine(cfg)
			t.Cleanup(e.Close)
			if _, err := e.ResumeSession(t.Context(), "target"); err != nil {
				t.Fatal(err)
			}
			if store.releases["source"] != 1 || store.opened["source"][0].closes != 0 || store.releases["target"] != 0 {
				t.Fatal("staged handoff did not passively release only the source")
			}
			if commit {
				if err := e.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
				if err := e.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
			} else if err := e.AbortRestoreStaging(); err != nil {
				t.Fatal(err)
			}
			e.Close()
			j := store.opened["target"][0]
			if commit && j.closes != 1 || !commit && (j.closes != 0 || store.releases["target"] != 1) {
				t.Fatalf("target close=%d release=%d", j.closes, store.releases["target"])
			}
		})
	}
}

func TestSessionRecorderBorrowCompletesBeforeOwnerRelease(t *testing.T) {
	dir := t.TempDir()
	j := &countedSessionJournal{Recorder: transcript.NewRecorder("active", dir)}
	rec, err := transcript.NewRecorderWithJournal("active", dir, j)
	if err != nil {
		t.Fatal(err)
	}
	e := &QueryEngine{config: QueryEngineConfig{SessionID: "active", TranscriptDir: dir}, transcript: rec.RetainHandle()}
	s := SessionService{engine: e}
	entered, finish := make(chan struct{}), make(chan struct{})
	used := make(chan error, 1)
	go func() {
		used <- s.withTargetRecorder(session.SessionInfo{SessionID: "active", TranscriptDir: dir}, true, func(lease *sessionRecorderLease) error {
			close(entered)
			<-finish
			return lease.finish()
		})
	}()
	<-entered
	if e.recorderMu.TryLock() {
		e.recorderMu.Unlock()
		t.Error("an owner can retire the handle during the borrow")
	}
	closed := make(chan struct{})
	go func() { e.closeActiveRecorder(false); close(closed) }()
	close(finish)
	if err := <-used; err != nil {
		t.Error(err)
	}
	<-closed
	if j.closes != 1 {
		t.Errorf("owner close calls = %d, want 1", j.closes)
	}
}

// Some linked factories cache a recorder per identity. JSONL action readers
// and repeated resume must leave the live owner's handle usable.
func TestSessionRecorderCachedFactoryKeepsActiveClaim(t *testing.T) {
	cfg := p234aEngineConfig(t, canonicalSessionDirectory(t.TempDir()), "shared")
	writeP234aRestoreSource(t, cfg.TranscriptDir, "shared", cfg.CWD)
	j := &countedSessionJournal{Recorder: transcript.NewRecorder("shared", cfg.TranscriptDir)}
	rec, err := transcript.NewRecorderWithJournal("shared", cfg.TranscriptDir, j)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeProfile = persistenceTestProfile(t, func(id, dir string) *transcript.Recorder {
		if id == rec.SessionID && filepath.Clean(dir) == rec.Dir {
			return rec
		}
		return transcript.NewRecorder(id, dir)
	})
	e, err := OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	info := session.SessionInfo{SessionID: "shared", TranscriptDir: cfg.TranscriptDir, TranscriptPath: rec.Path()}
	if _, err := e.SessionService().InspectFull(info); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ResumeSession(t.Context(), "shared"); err != nil {
		t.Fatal(err)
	}
	if j.closes != 0 {
		t.Fatalf("action readers closed a live recorder %d times", j.closes)
	}
	e.Close()
	if j.closes != 1 {
		t.Fatalf("final closes=%d", j.closes)
	}
}

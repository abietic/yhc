package engine

import (
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/transcript"
)

func persistenceTestProfile(t *testing.T, provider plugins.PersistenceProvider) *plugins.RuntimeProfile {
	t.Helper()
	profile, err := plugins.NewRuntimeProfile(plugins.NewPersistenceModule("test.persistence", provider))
	if err != nil {
		t.Fatalf("create persistence profile: %v", err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Persistence: "test.persistence"})
	if err != nil {
		t.Fatalf("select persistence profile: %v", err)
	}
	return profile
}

func TestSessionServiceForkUsesSelectedPersistenceProviderForFinalChild(t *testing.T) {
	root := t.TempDir()
	transcriptDir := root + "/transcripts"
	writeServiceSession(t, transcriptDir, "provider-fork-source", "fork prompt")
	var calls []string
	confirmed := 0
	profile := persistenceTestProfile(t, func(sessionID, dir string) *transcript.Recorder {
		calls = append(calls, sessionID)
		if sessionID != "provider-fork-current" && sessionID != "provider-fork-source" {
			return transcript.NewRecorderWithOptions(sessionID, dir, transcript.RecorderOptions{
				AfterSync: func(string) error { confirmed++; return nil },
			})
		}
		return transcript.NewRecorder(sessionID, dir)
	})
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "provider-fork-current",
		ThreadID:       "provider-fork-current",
		CWD:            root,
		TranscriptDir:  transcriptDir,
	})
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	defer engine.Close()
	service := engine.SessionService()
	source, err := service.Resolve(t.Context(), "provider-fork-source")
	if err != nil {
		t.Fatalf("resolve source: %v", err)
	}
	created, err := service.CreateFork(t.Context(), SessionForkRequest{
		Source:      &source,
		BranchName:  "provider",
		OperationID: "provider-fork-operation",
	})
	if err != nil {
		t.Fatalf("create fork: %v", err)
	}
	if created.Branch.NewSessionID == "" {
		t.Fatal("fork did not publish a child")
	}
	if !strings.Contains(strings.Join(calls, ","), "provider-fork-source") || !strings.Contains(strings.Join(calls, ","), created.Branch.NewSessionID) {
		t.Fatalf("persistence provider calls = %#v, want source and child", calls)
	}
	if confirmed != 1 {
		t.Fatalf("child final confirmation calls = %d, want 1", confirmed)
	}
}

func TestSessionServiceResumeUsesSelectedPersistenceProvider(t *testing.T) {
	root := t.TempDir()
	transcriptDir := root + "/transcripts"
	writeServiceSession(t, transcriptDir, "provider-resume-source", "resume prompt")
	var calls []string
	profile := persistenceTestProfile(t, func(sessionID, dir string) *transcript.Recorder {
		calls = append(calls, sessionID)
		return transcript.NewRecorder(sessionID, dir)
	})
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "provider-resume-current",
		ThreadID:       "provider-resume-current",
		CWD:            root,
		TranscriptDir:  transcriptDir,
	})
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	defer engine.Close()
	service := engine.SessionService()
	source, err := service.Resolve(t.Context(), "provider-resume-source")
	if err != nil {
		t.Fatalf("resolve source: %v", err)
	}
	if _, err := service.ResumeInfo(t.Context(), source); err != nil {
		t.Fatalf("resume source: %v", err)
	}
	if !strings.Contains(strings.Join(calls, ","), "provider-resume-source") {
		t.Fatalf("persistence provider calls = %#v, want resumed source", calls)
	}
}

func TestOpenQueryEngineUsesSelectedPersistenceProvider(t *testing.T) {
	dir := t.TempDir()
	var calls []string
	profile := persistenceTestProfile(t, func(sessionID, transcriptDir string) *transcript.Recorder {
		calls = append(calls, sessionID+"@"+transcriptDir)
		return transcript.NewSyncRecorder(sessionID, transcriptDir)
	})
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "provider-root",
		ThreadID:       "provider-root",
		CWD:            dir,
		TranscriptDir:  dir,
	})
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	defer engine.Close()
	if len(calls) != 1 || calls[0] != "provider-root@"+dir {
		t.Fatalf("persistence provider calls = %#v", calls)
	}
}

func TestOpenQueryEngineRejectsInvalidSelectedPersistenceProvider(t *testing.T) {
	profile := persistenceTestProfile(t, func(string, string) *transcript.Recorder { return nil })
	_, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "provider-invalid",
		CWD:            t.TempDir(),
		TranscriptDir:  t.TempDir(),
	})
	if err == nil {
		t.Fatal("open engine accepted nil persistence provider result")
	}
}

func TestSessionAdministrationDoesNotConstructSyntheticPersistenceProvider(t *testing.T) {
	profile := persistenceTestProfile(t, func(string, string) *transcript.Recorder {
		t.Fatal("administration constructed a recorder for a synthetic session")
		return nil
	})
	engine := NewSessionAdministrationEngine(SessionAdministrationConfig{CWD: t.TempDir(), RuntimeProfile: profile})
	engine.Close()
}

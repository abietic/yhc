package engine

import (
	"errors"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
)

func TestSessionDenialsSeparatesTurnResetFromSessionRebind(t *testing.T) {
	denials := newSessionDenials()
	input := map[string]any{"command": "go test ./..."}
	denials.append("Bash", "turn-one", input)
	denials.tracking.RecordDenial()

	denials.resetTurn()
	if got := denials.snapshot(); len(got) != 0 {
		t.Fatalf("turn reset retained denials: %#v", got)
	}
	if consecutive, total := denials.tracking.ConsecutiveDenials, denials.tracking.TotalDenials; consecutive != 1 || total != 1 {
		t.Fatalf("turn reset cleared tracking: consecutive=%d total=%d", consecutive, total)
	}

	denials.append("Bash", "turn-two", input)
	denials.rebind()
	if got := denials.snapshot(); len(got) != 0 {
		t.Fatalf("session rebind retained denials: %#v", got)
	}
	if consecutive, total := denials.tracking.ConsecutiveDenials, denials.tracking.TotalDenials; consecutive != 0 || total != 0 {
		t.Fatalf("session rebind retained tracking: consecutive=%d total=%d", consecutive, total)
	}
}

func TestSessionDenialsSnapshotCopiesInputs(t *testing.T) {
	denials := newSessionDenials()
	denials.append("Bash", "call", map[string]any{"command": "pwd"})
	snapshot := denials.snapshot()
	snapshot[0].Input["command"] = "changed"
	if got := denials.snapshot()[0].Input["command"]; got != "pwd" {
		t.Fatalf("snapshot changed live denial input: %q", got)
	}
}

func seedSessionDenial(engine *QueryEngine, toolUseID string) {
	engine.sessionDenials.append("Bash", toolUseID, map[string]any{"command": "go test ./..."})
	engine.sessionDenials.tracking.RecordDenial()
}

func assertSessionDenialState(t *testing.T, engine *QueryEngine, wantEntries, wantConsecutive, wantTotal int) {
	t.Helper()
	if got := len(engine.GetPermissionDenials()); got != wantEntries {
		t.Fatalf("denial entries = %d, want %d", got, wantEntries)
	}
	consecutive, total := engine.GetDenialTrackingState()
	if consecutive != wantConsecutive || total != wantTotal {
		t.Fatalf("denial tracking = %d/%d, want %d/%d", consecutive, total, wantConsecutive, wantTotal)
	}
}

func TestSessionDenialsKeepActiveSessionIndependentOfStagingRestore(t *testing.T) {
	transcripts := t.TempDir()
	writeP234aRestoreSource(t, transcripts, "target", t.TempDir())

	active := NewQueryEngine(p234aEngineConfig(t, transcripts, "active"))
	t.Cleanup(active.Close)
	seedSessionDenial(active, "active-call")

	t.Run("abort", func(t *testing.T) {
		staging := NewRestoreStagingQueryEngine(p234aEngineConfig(t, transcripts, "staged-abort"))
		if _, err := staging.ResumeSession(t.Context(), "target"); err != nil {
			staging.Close()
			t.Fatal(err)
		}
		if err := staging.AbortRestoreStaging(); err != nil {
			staging.Close()
			t.Fatal(err)
		}
		staging.Close()
		assertSessionDenialState(t, active, 1, 1, 1)
	})

	t.Run("failed commit then retry", func(t *testing.T) {
		first := true
		profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
			Name: "test.session-denials-retry",
			Session: func(*plugins.ModuleScope) error {
				if first {
					first = false
					return errors.New("reject first activation")
				}
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		config := p234aEngineConfig(t, transcripts, "staged-commit")
		config.RuntimeProfile = profile
		staging := NewRestoreStagingQueryEngine(config)
		t.Cleanup(staging.Close)
		if _, err := staging.ResumeSession(t.Context(), "target"); err != nil {
			t.Fatal(err)
		}
		if err := staging.CommitRestoreStaging(); err == nil {
			t.Fatal("first commit accepted a rejected session module")
		}
		assertSessionDenialState(t, active, 1, 1, 1)
		if err := staging.CommitRestoreStaging(); err != nil {
			t.Fatal(err)
		}
		assertSessionDenialState(t, staging, 0, 0, 0)
		assertSessionDenialState(t, active, 1, 1, 1)
	})
}

func TestSessionDenialsKeepForegroundChildIndependent(t *testing.T) {
	parent := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
	t.Cleanup(parent.Close)
	seedSessionDenial(parent, "parent-call")

	child, err := openQueryEngineWithOptions(
		QueryEngineConfig{
			SessionID:     "child",
			RootSessionID: parent.SessionID(),
			CWD:           t.TempDir(),
			TranscriptDir: t.TempDir(),
		},
		queryEngineConstructionOptions{foregroundChild: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	seedSessionDenial(child, "child-call")
	assertSessionDenialState(t, parent, 1, 1, 1)
	assertSessionDenialState(t, child, 1, 1, 1)
	child.Close()
	assertSessionDenialState(t, parent, 1, 1, 1)
}

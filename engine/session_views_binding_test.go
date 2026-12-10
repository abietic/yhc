package engine

import (
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

func writeSessionUsageFixture(t *testing.T, dir, id, cwd string, prompt, completion int) *transcript.Recorder {
	t.Helper()
	writeP234aRestoreSource(t, dir, id, cwd)
	recorder := transcript.NewRecorder(id, dir)
	if err := recorder.RecordMessages([]*schema.Message{{
		Role: schema.Assistant,
		ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{
			PromptTokens: prompt, CompletionTokens: completion, TotalTokens: prompt + completion,
		}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Close(); err != nil {
		t.Fatal(err)
	}
	return recorder
}

func assertSessionUsage(t *testing.T, engine *QueryEngine, prompt, completion int) {
	t.Helper()
	if gotPrompt, gotCompletion := engine.GetTotalUsage(); gotPrompt != prompt || gotCompletion != completion {
		t.Fatalf("total usage = %d/%d, want %d/%d", gotPrompt, gotCompletion, prompt, completion)
	}
	if snapshot := engine.GetContextUsageSnapshot(); !snapshot.InputKnown || snapshot.InputTokens != prompt {
		t.Fatalf("context usage = %#v, want known input %d", snapshot, prompt)
	}
}

func sessionViewConfig(t *testing.T, dir, id string) QueryEngineConfig {
	t.Helper()
	config := p234aEngineConfig(t, dir, id)
	config.Model = "gpt-4o"
	return config
}

func TestSessionUsageViewBindsColdStartAndOrdinaryRestore(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	recorder := writeSessionUsageFixture(t, dir, "target", project, 11, 3)

	cold := NewQueryEngine(sessionViewConfig(t, dir, "target"))
	t.Cleanup(cold.Close)
	assertSessionUsage(t, cold, 11, 3)

	writeSessionUsageFixture(t, dir, "source", t.TempDir(), 5, 2)
	ordinary := NewQueryEngine(sessionViewConfig(t, dir, "source"))
	t.Cleanup(ordinary.Close)
	source := ordinary.sessionRunState
	if _, err := ordinary.ResumeSession(t.Context(), "absent"); err == nil {
		t.Fatal("missing target admitted")
	}
	assertSessionUsage(t, ordinary, 5, 2)
	if source != ordinary.sessionRunState {
		t.Fatal("failed restore switched session activity")
	}
	if _, err := ordinary.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID: "target", CWD: project, TranscriptDir: dir, TranscriptPath: recorder.Path(),
	}); err != nil {
		t.Fatal(err)
	}
	assertSessionUsage(t, ordinary, 11, 3)
}

func TestStagedSessionViewsArePrivateUntilCommit(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	// The active source and staging host have different owners. The latter
	// exposes target usage during passive replay, before it can submit turns.
	writeSessionUsageFixture(t, dir, "live", t.TempDir(), 2, 1)
	live := NewQueryEngine(sessionViewConfig(t, dir, "live"))
	t.Cleanup(live.Close)
	recorder := writeSessionUsageFixture(t, dir, "target", project, 0, 3)
	target := session.SessionInfo{SessionID: "target", CWD: project, TranscriptDir: dir, TranscriptPath: recorder.Path()}

	for _, action := range []string{"abort", "commit"} {
		t.Run(action, func(t *testing.T) {
			staged := NewRestoreStagingQueryEngine(sessionViewConfig(t, dir, "staged"))
			t.Cleanup(staged.Close)
			if staged.GetContextUsageSnapshot().InputKnown {
				t.Fatal("empty staging host reported measured input")
			}
			if _, err := staged.ResumeSessionInfo(t.Context(), target); err != nil {
				t.Fatal(err)
			}
			assertSessionUsage(t, staged, 0, 3)
			if action == "abort" {
				if err := staged.AbortRestoreStaging(); err != nil {
					t.Fatal(err)
				}
			} else {
				run := staged.sessionRunState
				if err := staged.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
				if run != staged.sessionRunState {
					t.Fatal("commit replaced the prepared run state")
				}
				assertSessionUsage(t, staged, 0, 3)
			}
			assertSessionUsage(t, live, 2, 1)
		})
	}
}

func TestSessionStateAndActivityViewsReleaseAcrossRestoreAndChildClose(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	recorder := writeSessionUsageFixture(t, dir, "target", project, 11, 3)
	target := session.SessionInfo{SessionID: "target", CWD: project, TranscriptDir: dir, TranscriptPath: recorder.Path()}

	t.Run("ordinary restore releases source tracker", func(t *testing.T) {
		engine := NewQueryEngine(sessionViewConfig(t, dir, "source"))
		t.Cleanup(engine.Close)
		source := engine.activityTracker
		var sourceSignals atomic.Int32
		source.RegisterCallback(func() { sourceSignals.Add(1) })
		source.Start(session.ActivityAPICall)
		if _, err := engine.ResumeSessionInfo(t.Context(), target); err != nil {
			t.Fatal(err)
		}
		source.Signal()
		if sourceSignals.Load() != 0 {
			t.Fatal("restored session retained the source activity callback")
		}
		if engine.sessionState.GetState() != session.StateIdle || engine.activityTracker.Refcount() != 0 {
			t.Fatalf("restored session views = state %q, activity %d", engine.sessionState.GetState(), engine.activityTracker.Refcount())
		}
	})

	t.Run("staged abort releases unpublished views", func(t *testing.T) {
		engine := NewRestoreStagingQueryEngine(sessionViewConfig(t, dir, "staged-source"))
		t.Cleanup(engine.Close)
		source := engine.activityTracker
		var sourceSignals atomic.Int32
		source.RegisterCallback(func() { sourceSignals.Add(1) })
		source.Start(session.ActivityToolExec)
		if _, err := engine.ResumeSessionInfo(t.Context(), target); err != nil {
			t.Fatal(err)
		}
		targetTracker := engine.activityTracker
		var targetSignals atomic.Int32
		targetTracker.RegisterCallback(func() { targetSignals.Add(1) })
		targetTracker.Start(session.ActivityAPICall)
		if source == targetTracker {
			t.Fatal("staged restore did not prepare an isolated target activity view")
		}
		if err := engine.AbortRestoreStaging(); err != nil {
			t.Fatal(err)
		}
		source.Signal()
		targetTracker.Signal()
		if sourceSignals.Load() != 0 || source.Refcount() != 0 {
			t.Fatalf("staged abort retained source activity: signals=%d refcount=%d", sourceSignals.Load(), source.Refcount())
		}
		if targetSignals.Load() != 0 || targetTracker.Refcount() != 0 {
			t.Fatalf("staged abort retained target activity: signals=%d refcount=%d", targetSignals.Load(), targetTracker.Refcount())
		}
		if engine.sessionState != nil || engine.activityTracker != nil {
			t.Fatal("staged abort retained session views")
		}
	})

	t.Run("child close releases only child tracker", func(t *testing.T) {
		root := NewQueryEngine(sessionViewConfig(t, dir, "root"))
		t.Cleanup(root.Close)
		childConfig := sessionViewConfig(t, dir, "child")
		childConfig.AgentID = "worker"
		childConfig.ParentSessionID = root.SessionID()
		childConfig.AgentRunner = root.agentRunner
		child := newForegroundChildQueryEngine(childConfig)
		t.Cleanup(child.Close)
		rootTracker, childTracker := root.activityTracker, child.activityTracker
		var rootSignals, childSignals atomic.Int32
		rootTracker.RegisterCallback(func() { rootSignals.Add(1) })
		childTracker.RegisterCallback(func() { childSignals.Add(1) })
		rootTracker.Start(session.ActivityAPICall)
		childTracker.Start(session.ActivityToolExec)
		child.Close()
		rootTracker.Signal()
		childTracker.Signal()
		if rootSignals.Load() != 1 || rootTracker.Refcount() != 1 {
			t.Fatalf("child close changed root activity: signals=%d refcount=%d", rootSignals.Load(), rootTracker.Refcount())
		}
		if childSignals.Load() != 0 || childTracker.Refcount() != 0 {
			t.Fatalf("child close retained child activity: signals=%d refcount=%d", childSignals.Load(), childTracker.Refcount())
		}
	})
}

package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/internal/workboard"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

// Simulate a dead process which claimed an input but never delivered it.
func claimedSessionInput(t *testing.T, dir, sessionID string) (string, []byte) {
	t.Helper()
	ledger := RuntimeInputPersistencePath(filepath.Join(dir, sessionID+".jsonl"))
	c, err := NewRuntimeInputCoordinator(RuntimeInputCoordinatorConfig{SessionID: sessionID, ThreadID: sessionID, Path: ledger}, nil)
	if err != nil {
		t.Fatal(err)
	}
	item := runtimePromptTestItem("interrupted-input", RuntimePriorityNext, false)
	item.Scope = RuntimeInputScope{SessionID: sessionID, ThreadID: sessionID}
	if _, err := c.Enqueue(item); err != nil {
		t.Fatal(err)
	}
	if _, found, err := c.claimByID(item.ID); err != nil || !found {
		t.Fatalf("claim: found=%t, err=%v", found, err)
	}
	return ledger, readP234aTranscript(t, ledger)
}

func TestSessionRebindInvalidHooksPreserveInputLedger(t *testing.T) {
	cfg := p234aEngineConfig(t, t.TempDir(), "host")
	project := t.TempDir()
	writeP234aRestoreSource(t, cfg.TranscriptDir, "target", project)
	path, before := claimedSessionInput(t, cfg.TranscriptDir, "target")
	mustWriteRuntimePluginFile(t, filepath.Join(project, ".claude", "hooks.json"), "{")
	e := NewQueryEngine(cfg)
	t.Cleanup(e.Close)
	previous := e.inputCoordinator
	if _, err := e.ResumeSession(t.Context(), "target"); err == nil {
		t.Fatal("invalid target admitted")
	}
	if e.SessionID() != "host" || e.inputCoordinator != previous {
		t.Fatal("rejected target replaced the live session")
	}
	if !bytes.Equal(readP234aTranscript(t, path), before) {
		t.Fatal("rejected target persisted its input recovery")
	}
}

func TestSessionRebindRetryPublishesAfterDurableRecovery(t *testing.T) {
	cfg := p234aEngineConfig(t, t.TempDir(), "host")
	project := t.TempDir()
	writeP234aRestoreSource(t, cfg.TranscriptDir, "target", project)
	path, before := claimedSessionInput(t, cfg.TranscriptDir, "target")
	mustWriteRuntimePluginFile(t, filepath.Join(project, ".claude", "hooks.json"), "{}")
	cfg.HookExecutor = hooks.NewExecutor()
	cfg.HookExecutor.RegisterShellHooks(&hooks.ShellHookConfig{Source: "previous"})
	first := true
	failure := errors.New("first activation failed")
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "test.retry", Session: func(*plugins.ModuleScope) error {
		if first {
			first = false
			return failure
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeProfile = profile
	e := NewRestoreStagingQueryEngine(cfg)
	t.Cleanup(e.Close)
	if _, err := e.ResumeSession(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	if err := e.CommitRestoreStaging(); !errors.Is(err, failure) {
		t.Fatalf("first commit = %v", err)
	}
	after := readP234aTranscript(t, path)
	if bytes.Equal(before, after) || e.inputCoordinator != nil || cfg.HookExecutor.ShellHookSnapshot().Source != "previous" {
		t.Fatal("expected recovered ledger and unpublished runtime after failed commit")
	}
	if err := e.AbortRestoreStaging(); !errors.Is(err, ErrRestoreStagingTransition) {
		t.Fatalf("abort after durable commit = %v", err)
	}
	for range 2 {
		if err := e.CommitRestoreStaging(); err != nil {
			t.Fatal(err)
		}
	}
	items := e.RuntimeItems()
	if !bytes.Equal(after, readP234aTranscript(t, path)) || len(items) != 1 || items[0].State != RuntimeItemPending || items[0].ID != "interrupted-input" || cfg.HookExecutor.ShellHookSnapshot().Source != filepath.Join(project, ".claude", "hooks.json") {
		t.Fatal("retry lost the prepared generation or repeated a durable write")
	}
}

func TestSessionRebindAdmitsBoardAndInputsBeforeSwitch(t *testing.T) {
	for _, fail := range []string{"workboard", "inputs"} {
		t.Run(fail, func(t *testing.T) {
			cfg := p234aEngineConfig(t, t.TempDir(), "host")
			project := t.TempDir()
			writeP234aRestoreSource(t, cfg.TranscriptDir, "target", project)
			path, before := claimedSessionInput(t, cfg.TranscriptDir, "target")
			profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
				Name: "test.break-prepared-target", Requires: []string{"yhc.hooks"},
				Configure: func(f *plugins.RuntimeFactories) error {
					load := f.LoadShellHooks
					f.LoadShellHooks = func(cwd string) (*hooks.ShellHookConfig, error) {
						if cwd == project {
							switch fail {
							case "workboard":
								marker := filepath.Join(cfg.TranscriptDir, "target"+workboard.AuthorityMarkerSuffix)
								if err := os.WriteFile(marker, []byte("invalid"), 0o600); err != nil {
									return nil, err
								}
							case "inputs":
								if err := os.Rename(path, path+".saved"); err != nil {
									return nil, err
								}
								if err := os.Mkdir(path, 0o700); err != nil {
									return nil, err
								}
							}
						}
						return load(cwd)
					}
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cfg.RuntimeProfile = profile
			e := NewQueryEngine(cfg)
			t.Cleanup(e.Close)
			if _, err := e.GetTaskManager().CreateWithError("host task", "", "", nil); err != nil {
				t.Fatal(err)
			}
			previous := e.inputCoordinator
			if _, err := e.ResumeSession(t.Context(), "target"); err == nil {
				t.Fatal("rejected target was activated")
			}
			task, ok := e.GetTaskManager().Get("1")
			if !ok || task.Subject != "host task" || e.SessionID() != "host" || e.inputCoordinator != previous {
				t.Fatalf("failed admission replaced host resources: task=%v", task)
			}
			if fail == "workboard" && !bytes.Equal(before, readP234aTranscript(t, path)) {
				t.Fatal("rejected WorkBoard advanced the target input ledger")
			}
		})
	}
}

func TestSessionRebindRetriesPluginsWithCommittedGoalAndMemory(t *testing.T) {
	const id = "target"
	goal := validP241PersistedGoal(time.Now().UTC())
	goal.Status = string(goalStatusActive)
	recorder, project, targetDir := writeP241GoalSession(t, id, goal)
	if err := recorder.Close(); err != nil {
		t.Fatal(err)
	}
	cfg := p234aEngineConfig(t, t.TempDir(), "source")
	var eng *QueryEngine
	var attempts []*compact.MemoryStore
	reject := errors.New("reject first session activation")
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name: "test.memory-retry",
		Session: func(*plugins.ModuleScope) error {
			attempts = append(attempts, eng.memoryStore)
			if len(attempts) == 1 {
				return reject
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeProfile = profile
	cfg.ChatModel = &fixedResponseModel{response: "unused"}
	cfg.ToolRegistry = tools.NewBuiltinRegistry()
	eng = NewRestoreStagingQueryEngine(cfg)
	t.Cleanup(eng.Close)
	source := eng.memoryStore
	sourceWorktree := eng.WorktreeLifecycleService()
	if _, err := eng.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID: id, CWD: project, TranscriptDir: targetDir, TranscriptPath: recorder.Path(),
	}); err != nil {
		t.Fatal(err)
	}
	if eng.memoryStore != source || len(attempts) != 0 {
		t.Fatal("staging exposed target memory before commit")
	}
	if err := eng.CommitRestoreStaging(); !errors.Is(err, reject) {
		t.Fatalf("first commit = %v", err)
	}
	committed := readP234aTranscript(t, recorder.Path())
	if eng.WorktreeLifecycleService() != sourceWorktree || eng.currentSubagentExecutor() != nil {
		t.Fatal("failed plugin admission published the target worktree or executor")
	}
	if err := eng.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(committed, readP234aTranscript(t, recorder.Path())) {
		t.Fatal("plugin retry rewrote the committed Goal checkpoint")
	}
	targetWorktree := eng.WorktreeLifecycleService()
	child := eng.currentSubagentExecutor()
	if targetWorktree == sourceWorktree || child == nil || child.WorktreeService != targetWorktree || child.OwnerSessionID != id {
		t.Fatal("successful retry did not publish the target worktree to the child")
	}
	if err := eng.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if eng.WorktreeLifecycleService() != targetWorktree || eng.currentSubagentExecutor() != child {
		t.Fatal("repeated commit replaced the admitted executor or worktree")
	}
	if len(attempts) != 2 || attempts[0] == source || attempts[0] != attempts[1] || eng.memoryStore != attempts[0] {
		t.Fatal("plugin retry must reuse the target memory store")
	}
	addMemoryEntries(t, eng.memoryStore, 1)
	if _, err := os.Stat(filepath.Join(targetDir, id, "memory.json")); err != nil {
		t.Fatal(err)
	}
}

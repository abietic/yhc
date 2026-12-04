package engine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/internal/workboard"
	"github.com/abietic/yhc/engine/plugins"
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

package engine

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

func TestProjectHooksRestoreAndChild(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, empty, bad, transcripts := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	for id, root := range map[string]string{"target": b, "empty": empty, "bad": bad} {
		writeP234aRestoreSource(t, transcripts, id, root)
	}
	for _, root := range []string{a, b} {
		mustWriteRuntimePluginFile(t, filepath.Join(root, ".claude", "hooks.json"),
			`{"PreToolUse":[{"matcher":"Read","hooks":[{"command":"printf checked"}]}]}`)
	}
	mustWriteRuntimePluginFile(t, filepath.Join(bad, ".claude", "hooks.json"), "{")
	var childHook *hooks.Executor
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name: "test.child-hooks", Requires: []string{"yhc.hooks"},
		Configure: func(f *plugins.RuntimeFactories) error {
			f.NewHooks = func() *hooks.Executor {
				childHook = hooks.NewExecutor()
				return childHook
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := p234aEngineConfig(t, transcripts, "host")
	cfg.CWD, cfg.RuntimeProfile, cfg.HookExecutor = a, profile, hooks.NewExecutor()
	cfg.ChatModel, cfg.ToolRegistry = &fixedResponseModel{response: "ok"}, tools.NewBuiltinRegistry()
	e := NewQueryEngine(cfg)
	t.Cleanup(e.Close)
	check := func(executor *hooks.Executor, root string, count int) {
		t.Helper()
		s := executor.ShellHookSnapshot()
		if s == nil || s.Source != filepath.Join(root, ".claude", "hooks.json") || len(s.PreToolHooks) != count {
			t.Fatalf("hooks for %q = %+v", root, s)
		}
	}
	check(cfg.HookExecutor, a, 1)
	if _, err := e.ResumeSession(t.Context(), "bad"); err == nil || !strings.Contains(err.Error(), "restore project shell hooks") || e.SessionID() != "host" {
		t.Fatalf("malformed target: session=%q, err=%v", e.SessionID(), err)
	}
	check(cfg.HookExecutor, a, 1)
	if _, err := e.ResumeSession(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	check(cfg.HookExecutor, b, 1)
	if _, err := e.currentSubagentExecutor().ExecuteAgent(t.Context(), tools.AgentExecOptions{
		SubagentType: "general-purpose", Task: "answer", CWD: a, TranscriptDir: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	if childHook == nil || childHook == cfg.HookExecutor {
		t.Fatal("child did not receive a separate executor")
	}
	check(childHook, a, 1)
	check(cfg.HookExecutor, b, 1)
	if _, err := e.ResumeSession(t.Context(), "empty"); err != nil {
		t.Fatal(err)
	}
	check(cfg.HookExecutor, empty, 0)
}

func TestProjectHooksStagedGeneration(t *testing.T) {
	for _, action := range []string{"abort", "commit"} {
		t.Run(action, func(t *testing.T) {
			cfg := p234aEngineConfig(t, t.TempDir(), "host")
			b := t.TempDir()
			writeP234aRestoreSource(t, cfg.TranscriptDir, "target", b)
			executor := hooks.NewExecutor()
			executor.RegisterShellHooks(&hooks.ShellHookConfig{Source: "injected"})
			target := &hooks.ShellHookConfig{Source: b, PreToolHooks: []hooks.ShellHook{{Command: "printf prepared"}}}
			calls := 0
			profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
				Name: "test.project-hooks", Requires: []string{"yhc.hooks"},
				Configure: func(f *plugins.RuntimeFactories) error {
					f.LoadShellHooks = func(cwd string) (*hooks.ShellHookConfig, error) {
						calls++
						if cwd != b {
							return nil, errors.New("unexpected hooks project")
						}
						return target, nil
					}
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cfg.RuntimeProfile, cfg.HookExecutor = profile, executor
			e := NewRestoreStagingQueryEngine(cfg)
			t.Cleanup(e.Close)
			if calls != 0 {
				t.Fatal("staging loaded host hooks")
			}
			if _, err := e.ResumeSession(t.Context(), "target"); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || executor.ShellHookSnapshot().Source != "injected" {
				t.Fatal("prepare must only read the target")
			}
			// A linked loader is free to reuse its buffer after preparation.
			target.PreToolHooks[0].Command = "printf changed"
			if action == "abort" {
				if err := e.AbortRestoreStaging(); err != nil || executor.ShellHookSnapshot().Source != "injected" {
					t.Fatalf("abort changed executor: %v", err)
				}
				return
			}
			for i := 0; i < 2; i++ {
				if err := e.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
				s := executor.ShellHookSnapshot()
				if calls != 1 || s.Source != b || len(s.PreToolHooks) != 1 || s.PreToolHooks[0].Command != "printf prepared" {
					t.Fatalf("commit %d, loads=%d, hooks=%+v", i, calls, s)
				}
			}
		})
	}
}

func TestProjectHooksEmptyStartupPreservesInjectedExecutor(t *testing.T) {
	cfg := p234aEngineConfig(t, t.TempDir(), "host")
	cfg.HookExecutor = hooks.NewExecutor()
	cfg.HookExecutor.RegisterShellHooks(&hooks.ShellHookConfig{Source: "embedder"})
	e := NewQueryEngine(cfg)
	t.Cleanup(e.Close)
	if got := cfg.HookExecutor.ShellHookSnapshot(); got == nil || got.Source != "embedder" {
		t.Fatalf("startup replaced injected hooks with %+v", got)
	}
}

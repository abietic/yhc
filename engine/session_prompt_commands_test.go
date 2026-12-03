package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

func writeProjectGreeting(t *testing.T, root, body string) {
	t.Helper()
	pkg := filepath.Join(root, ".claude", "plugins", "review")
	mustWriteRuntimePluginFile(t, filepath.Join(pkg, "commands", "greet.md"), body)
	mustWriteRuntimePluginFile(t, filepath.Join(pkg, "plugin.json"), `{"name":"review","version":"1.0.0","commands":[{"name":"greet","filePath":"commands/greet.md"}]}`)
}

func assertProjectGreeting(t *testing.T, registry *commands.Registry, want string) {
	t.Helper()
	result, err := registry.Dispatch(t.Context(), commands.EntrypointPlain, &commands.CommandContext{}, "/review:greet")
	if err != nil || result.Output != want {
		t.Fatalf("project greeting = %#v, %v; want %q", result, err, want)
	}
}

func TestSessionPromptCommandsFollowRestore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, transcripts := t.TempDir(), t.TempDir(), t.TempDir()
	writeProjectGreeting(t, a, "from A")
	writeProjectGreeting(t, b, "from B")
	writeP234aRestoreSource(t, transcripts, "target", b)
	for _, mode := range []string{"ordinary", "staged"} {
		t.Run(mode, func(t *testing.T) {
			cfg := p234aEngineConfig(t, transcripts, "host")
			cfg.CWD = a
			eng, err := openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{restoreStaging: mode == "staged"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(eng.Close)
			registry := eng.GetCommandRegistry()
			if mode == "ordinary" {
				assertProjectGreeting(t, registry, "from A")
			} else if registry.Get("review:greet") != nil {
				t.Fatal("staging host published its own project before loading the target")
			}
			if _, err := eng.ResumeSession(t.Context(), "target"); err != nil {
				t.Fatal(err)
			}
			assertProjectGreeting(t, registry, "from B")
			if _, err := eng.ReloadPromptCommands(); err != nil {
				t.Fatal(err)
			}
			assertProjectGreeting(t, registry, "from B")
			if mode == "staged" {
				if err := eng.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
				assertProjectGreeting(t, registry, "from B")
			}
		})
	}
}

func TestSessionPromptCommandsRejectedTargetRetiresSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, transcripts := t.TempDir(), t.TempDir(), t.TempDir()
	writeProjectGreeting(t, a, "from A")
	writeProjectGreeting(t, b, "from B")
	mustWriteRuntimePluginFile(t, filepath.Join(b, ".claude", "plugins", "review", "plugin.json"), "{")
	writeP234aRestoreSource(t, transcripts, "target", b)
	cfg := p234aEngineConfig(t, transcripts, "host")
	cfg.CWD = a
	eng := NewQueryEngine(cfg)
	t.Cleanup(eng.Close)
	registry := eng.GetCommandRegistry()
	assertProjectGreeting(t, registry, "from A")
	resumed, err := eng.ResumeSession(t.Context(), "target")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(resumed.Warnings, "\n"), "could not load project prompt commands") ||
		registry.Get("review:greet") != nil || registry.Get("help") == nil {
		t.Fatal("target should retain core commands and report the rejected project")
	}
	writeProjectGreeting(t, b, "repaired B")
	if _, err := eng.ReloadPromptCommands(); err != nil {
		t.Fatal(err)
	}
	assertProjectGreeting(t, registry, "repaired B")
}

func TestSessionPromptCommandPolicyReachesRealChild(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		name := "module"
		if explicit {
			name = "explicit"
		}
		t.Run(name, func(t *testing.T) {
			root, child, fixed := t.TempDir(), t.TempDir(), t.TempDir()
			writeProjectGreeting(t, root, "parent")
			writeProjectGreeting(t, child, "child")
			writeProjectGreeting(t, fixed, "fixed")
			var views []*commands.Registry
			profile, err := plugins.NewRuntimeProfile(
				plugins.NewPromptCommandDirsModule("team.commands", func(_ string, cwd string) []string {
					return []string{filepath.Join(cwd, ".claude", "plugins")}
				}),
				plugins.RuntimeModule{
					Name: "test.command-view", SessionRequires: []string{"engine.commands"},
					Session: func(s *plugins.ModuleScope) error {
						r, err := plugins.SessionCommandsService.Get(s)
						if err == nil {
							views = append(views, r)
						}
						return err
					},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			cfg := p234aEngineConfig(t, t.TempDir(), "parent")
			cfg.CWD, cfg.ChatModel, cfg.RuntimeProfile = root, &fixedResponseModel{response: "done"}, profile
			cfg.ToolRegistry, cfg.DisableBundledWorkflows = tools.NewBuiltinRegistry(), true
			if explicit {
				cfg.PluginDirs = []string{filepath.Join(fixed, ".claude", "plugins")}
			}
			eng := NewQueryEngine(cfg)
			t.Cleanup(eng.Close)
			result, err := eng.subagentExecutor.ExecuteAgent(t.Context(), tools.AgentExecOptions{CWD: child, Task: "finish", SubagentType: "general-purpose", TranscriptDir: t.TempDir()})
			if err != nil || result == nil || result.Result != "done" || len(views) != 2 || views[0] == views[1] {
				t.Fatalf("child command views=%d result=%v err=%v", len(views), result, err)
			}
			if views[1].PromptCommandGeneration().Commands != 1 {
				t.Fatal("child did not inherit disabled bundled workflows")
			}
			if explicit {
				assertProjectGreeting(t, views[0], "fixed")
				assertProjectGreeting(t, views[1], "fixed")
			} else {
				assertProjectGreeting(t, views[0], "parent")
				assertProjectGreeting(t, views[1], "child")
			}
		})
	}
}

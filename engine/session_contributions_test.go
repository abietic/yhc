package engine

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func TestSessionContributionsShareToolsAndReleaseOnlyOwnedResources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, fail := range []bool{true, false} {
		reg := tools.NewBuiltinRegistry()
		var events []string
		var registries []*commands.Registry
		refused := errors.New("activation refused")
		profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
			Name: "test.owned", SessionRequires: []string{"engine.commands", "engine.tools"},
			Session: func(scope *plugins.ModuleScope) error {
				r, err := plugins.SessionCommandsService.Get(scope)
				if err != nil {
					return err
				}
				registries = append(registries, r)
				if err := scope.RegisterCommand(&commands.Command{
					Name: "catalog-check", Aliases: []string{"ccheck"},
					Execute: func(context.Context, *commands.CommandContext) (*commands.CommandResult, error) {
						return &commands.CommandResult{Output: "active"}, nil
					},
				}); err != nil {
					return err
				}
				if err := scope.OnToolRegistered(func(name string, _ tools.ToolImpl) {
					if name == "CheckCatalog" {
						events = append(events, "added")
					}
				}); err != nil {
					return err
				}
				if err := scope.OnToolUnregistered(func(name string, _ tools.ToolImpl) {
					if name == "CheckCatalog" {
						events = append(events, "removed")
					}
				}); err != nil {
					return err
				}
				if err := scope.RegisterTools(tools.ToolImpl{
					Info: &schema.ToolInfo{Name: "CheckCatalog"}, Aliases: []string{"InspectCatalog"},
					Execute: func(string) (string, error) { return "ready", nil },
				}); err != nil {
					return err
				}
				if fail {
					return refused
				}
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		root, err := OpenQueryEngine(QueryEngineConfig{
			RuntimeProfile: profile, SessionID: "root", CWD: dir, TranscriptDir: dir, ToolRegistry: reg,
			ChatModel: &fixedResponseModel{response: "done"}, PermissionMode: permission.ModeBypassPermissions,
		})
		if fail {
			if !errors.Is(err, refused) || root != nil {
				t.Fatalf("startup: %v", err)
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(root.Close)
			if _, err := root.ReloadPromptCommands(); err != nil {
				t.Fatal(err)
			}
			result, err := root.GetCommandRegistry().Dispatch(t.Context(), commands.EntrypointPlain, nil, "/ccheck")
			if err != nil || result.Output != "active" {
				t.Fatalf("live command: %+v %v", result, err)
			}
			row := reg.Resolve("InspectCatalog")
			if !row.Enabled || row.Implementation.Capabilities.Origin != tools.ToolOriginApp {
				t.Fatal("missing owned tool")
			}
			if !slices.ContainsFunc(root.modelVisibleTools(), func(info *schema.ToolInfo) bool { return info.Name == "CheckCatalog" }) {
				t.Fatal("session contribution missing from the model tool pool")
			}
			_, err = root.subagentExecutor.ExecuteAgent(t.Context(), tools.AgentExecOptions{
				Task: "check", SubagentType: "general-purpose", TranscriptDir: dir,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(registries) != 2 || registries[1].Get("ccheck") != nil || registries[0].Get("ccheck") == nil ||
				!reg.Resolve("InspectCatalog").Enabled || !slices.Equal(events, []string{"added"}) {
				t.Fatalf("child affected parent: registries=%d events=%v", len(registries), events)
			}
			root.Close()
			root.Close()
		}
		if reg.Resolve("InspectCatalog").Enabled || reg.Resolve("CheckCatalog").Enabled || !reg.Resolve("Read").Enabled {
			t.Fatal("scope did not release just the owned tools")
		}
		if registries[0].Get("ccheck") != nil || registries[0].Get("catalog-check") != nil {
			t.Fatal("command or alias survived disposal")
		}
		reg.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "CheckCatalog"}})
		reg.Unregister("CheckCatalog")
		if !slices.Equal(events, []string{"added", "removed"}) {
			t.Fatalf("orphaned listener: %v", events)
		}
	}
}

func TestSessionContributionsFollowStagedActivation(t *testing.T) {
	dir, cwd := t.TempDir(), t.TempDir()
	writeP234aRestoreSource(t, dir, "staged-tools", cwd)
	reg := tools.NewRegistry()
	var events []string
	refused := errors.New("try later")
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name: "test.staged-tools", SessionRequires: []string{"engine.tools"},
		Session: func(s *plugins.ModuleScope) error {
			if err := s.OnToolRegistered(func(name string, _ tools.ToolImpl) {
				if name == "Status" {
					events = append(events, name)
				}
			}); err != nil {
				return err
			}
			if err := s.RegisterTools(tools.ToolImpl{
				Info: &schema.ToolInfo{Name: "Status"}, Execute: func(string) (string, error) { return "ok", nil },
			}); err != nil {
				return err
			}
			if len(events) == 1 {
				return refused
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, abort := range []bool{true, false} {
		cfg := p234aEngineConfig(t, dir, "staging")
		cfg.RuntimeProfile, cfg.ToolRegistry = profile, reg
		staged := NewRestoreStagingQueryEngine(cfg)
		t.Cleanup(staged.Close)
		if _, err := staged.ResumeSessionInfo(t.Context(), session.SessionInfo{SessionID: "staged-tools", TranscriptDir: dir, CWD: cwd}); err != nil {
			t.Fatal(err)
		}
		if len(events) != 0 || reg.Resolve("Status").Registered {
			t.Fatal("passive restore modified the registry")
		}
		if abort {
			if err := staged.AbortRestoreStaging(); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := staged.CommitRestoreStaging(); !errors.Is(err, refused) || reg.Resolve("Status").Registered {
			t.Fatalf("first attempt leaked a tool: %v", err)
		}
		for range 2 {
			if err := staged.CommitRestoreStaging(); err != nil {
				t.Fatal(err)
			}
		}
		if len(events) != 2 || !reg.Resolve("Status").Enabled {
			t.Fatalf("retry leaked a listener: %v", events)
		}
		staged.Close()
		if reg.Resolve("Status").Registered {
			t.Fatal("close left tool attached")
		}
	}
}

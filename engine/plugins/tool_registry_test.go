package plugins

import (
	"errors"
	"slices"
	"testing"

	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func catalogTool(name string, aliases ...string) tools.ToolImpl {
	return tools.ToolImpl{
		Info: &schema.ToolInfo{Name: name}, Aliases: aliases,
		Capabilities: tools.ToolCapabilities{Declared: true, ActionKind: tools.ToolActionRead},
		Execute:      func(input string) (string, error) { return input, nil },
	}
}

func TestToolModulesAssemblePerHostInDependencyOrder(t *testing.T) {
	var calls []string
	lookup := catalogTool("CatalogLookup", "Lookup")
	profile, err := NewRuntimeProfile(
		RuntimeModule{Name: "report", Requires: []string{"catalog"}, Tools: func() []tools.ToolImpl {
			calls = append(calls, "report")
			return []tools.ToolImpl{catalogTool("Report")}
		}},
		RuntimeModule{Name: "catalog", Tools: func() []tools.ToolImpl {
			calls = append(calls, "catalog")
			return []tools.ToolImpl{lookup}
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	first, err := profile.NewToolRegistry()
	if err != nil {
		t.Fatal(err)
	}
	second, err := profile.NewToolRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls, []string{"catalog", "report", "catalog", "report"}) {
		t.Fatalf("unexpected factory calls: %v", calls)
	}
	lookup.Aliases[0], lookup.Info.Name = "Mutated", "Different"
	r := first.Resolve("Lookup")
	if !r.Enabled || r.CanonicalName != "CatalogLookup" || r.Implementation.RegistrationOwner != "module:catalog" ||
		r.Implementation.Capabilities.Origin != tools.ToolOriginApp || r.Implementation.Capabilities.ActionKind != tools.ToolActionRead {
		t.Fatalf("unstable tool resolution: %#v", r)
	}
	gen := first.Generation()
	first.Unregister("Lookup")
	first.Update("CatalogLookup", catalogTool("CatalogLookup"))
	first.Register(catalogTool("Steal", "Lookup"))
	if first.Generation() != gen || first.Resolve("Steal").Registered {
		t.Fatal("unowned mutation replaced a module row")
	}
	first.RemoveOwnedTools("module:catalog")
	if first.Resolve("Lookup").Registered || first.Resolve("CatalogLookup").Registered ||
		!first.Resolve("Report").Enabled || !second.Resolve("Lookup").Enabled || first.Resolve("Read").Implementation.RegistrationOwner != "builtin" {
		t.Fatal("removal crossed a host or owner boundary")
	}
	off, err := profile.ConfigureInstalled("", Selection{Modules: map[string]bool{"report": false, "catalog": false}})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := off.NewToolRegistry()
	if err != nil || reg.Resolve("CatalogLookup").Registered || len(calls) != 4 {
		t.Fatalf("disabled contribution was constructed: %v %v", calls, err)
	}
}

func TestToolModuleConflictRejectsWholeAssembly(t *testing.T) {
	for _, tc := range []struct {
		name string
		tool tools.ToolImpl
	}{
		{"alias", catalogTool("Later", "Shared")},
		{"canonical", catalogTool("Shared")},
		{"builtin-alias", catalogTool("Later", "read")},
		{"mcp", catalogTool("MCP__server__tool")},
		{"reserved", catalogTool("SyntheticOutput")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseline := tools.NewBuiltinRegistry()
			gen := baseline.Generation()
			profile, err := NewRuntimeProfile(
				RuntimeModule{Name: "baseline", Configure: func(f *RuntimeFactories) error {
					f.NewTools = func() *tools.Registry { return baseline }
					return nil
				}},
				RuntimeModule{Name: "first", Tools: func() []tools.ToolImpl { return []tools.ToolImpl{catalogTool("First", "Shared")} }},
				RuntimeModule{Name: "second", Tools: func() []tools.ToolImpl { return []tools.ToolImpl{tc.tool} }},
			)
			if err != nil {
				t.Fatal(err)
			}
			reg, err := profile.NewToolRegistry()
			if !errors.Is(err, tools.ErrRegistryNameCollision) || reg != nil || baseline.Generation() != gen ||
				baseline.Resolve("First").Registered || !baseline.Resolve("Read").Enabled {
				t.Fatalf("conflict partially published: registry=%p err=%v", reg, err)
			}
		})
	}
}

func TestToolModuleCannotClaimHostAuthority(t *testing.T) {
	for _, change := range []func(*tools.ToolImpl){
		func(row *tools.ToolImpl) { row.RegistrationOwner = "builtin" },
		func(row *tools.ToolImpl) { row.Capabilities.Origin = tools.ToolOriginBuiltin },
		func(row *tools.ToolImpl) { row.DefaultPermissionAllowed = true },
		func(row *tools.ToolImpl) { row.IsPlanModeTransition = true },
		func(row *tools.ToolImpl) { row.RequiresQueryEngine = true },
		func(row *tools.ToolImpl) { row.Execute = nil },
	} {
		row := catalogTool("Catalog")
		change(&row)
		if _, err := tools.BindModuleTool("catalog", row); err == nil {
			t.Fatal("admitted invalid tool or reserved host metadata")
		}
	}
}

func TestBuiltinToolGroupsFollowModuleSelectionAndKeepCustomTools(t *testing.T) {
	profile, err := NewRuntimeProfile(RuntimeModule{Name: "extra", Tools: func() []tools.ToolImpl {
		return []tools.ToolImpl{catalogTool("CustomLookup")}
	}})
	if err != nil {
		t.Fatal(err)
	}
	selected, err := profile.WithModules(map[string]bool{
		builtinToolModuleName(tools.BuiltinToolGroupWorkspace): false,
		builtinToolModuleName(tools.BuiltinToolGroupWeb):       false,
	})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := selected.NewToolRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if registry.Resolve("Read").Registered || registry.Resolve("WebSearch").Registered || !registry.Resolve("Bash").Registered || !registry.Resolve("CustomLookup").Registered {
		t.Fatalf("group selection changed wrong registrations: Read=%t WebSearch=%t Bash=%t Custom=%t", registry.Resolve("Read").Registered, registry.Resolve("WebSearch").Registered, registry.Resolve("Bash").Registered, registry.Resolve("CustomLookup").Registered)
	}
	if selected.Factories().SkillTool != nil {
		t.Fatal("workspace selection left a session-reinsertion factory")
	}
	masterOff, err := selected.WithModules(map[string]bool{"yhc.tools": false})
	if err != nil {
		t.Fatal(err)
	}
	registry, err = masterOff.NewToolRegistry()
	if err != nil || registry.Resolve("Bash").Registered || !registry.Resolve("CustomLookup").Registered {
		t.Fatalf("master selection = registry:%p err:%v Bash:%t Custom:%t", registry, err, registry.Resolve("Bash").Registered, registry.Resolve("CustomLookup").Registered)
	}
}

func TestBuiltinToolMasterTogglePreservesGroupSelectionAndSuppressesSkill(t *testing.T) {
	profile, err := NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithModules(map[string]bool{builtinToolModuleName(tools.BuiltinToolGroupWorkspace): false})
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithModules(map[string]bool{"yhc.tools": false})
	if err != nil {
		t.Fatal(err)
	}
	if profile.Factories().SkillTool != nil {
		t.Fatal("disabled master left a Skill reinsertion factory")
	}
	off, err := profile.NewToolRegistry()
	if err != nil || off.Resolve("Bash").Registered || off.Resolve("Skill").Registered {
		t.Fatalf("disabled master registry = Bash:%t Skill:%t err:%v", off.Resolve("Bash").Registered, off.Resolve("Skill").Registered, err)
	}
	profile, err = profile.WithModules(map[string]bool{"yhc.tools": true})
	if err != nil {
		t.Fatal(err)
	}
	on, err := profile.NewToolRegistry()
	if err != nil || !on.Resolve("Bash").Registered || on.Resolve("Read").Registered || on.Resolve("Skill").Registered {
		t.Fatalf("reenabled master registry = Bash:%t Read:%t Skill:%t err:%v", on.Resolve("Bash").Registered, on.Resolve("Read").Registered, on.Resolve("Skill").Registered, err)
	}
}

func TestBuiltinToolGroupSelectionReachesToolFactoryDecorators(t *testing.T) {
	profile, err := NewRuntimeProfile(RuntimeModule{Name: "tool-wrapper", Configure: func(f *RuntimeFactories) error {
		previous := f.NewTools
		f.NewTools = func() *tools.Registry { return previous() }
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithModules(map[string]bool{builtinToolModuleName(tools.BuiltinToolGroupWeb): false})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := profile.NewToolRegistry()
	if err != nil || registry.Resolve("WebSearch").Registered || !registry.Resolve("Read").Registered {
		t.Fatalf("decorated registry = WebSearch:%t Read:%t err:%v", registry.Resolve("WebSearch").Registered, registry.Resolve("Read").Registered, err)
	}
}

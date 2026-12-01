package tools

import (
	"slices"
	"testing"
)

func TestBuiltinRegistryGroupsPreserveDefaultCatalogAndFilterOnlyBuiltinRows(t *testing.T) {
	baseline := NewBuiltinRegistry()
	all := NewBuiltinRegistryForGroups(map[string]bool{
		BuiltinToolGroupAgents: true, BuiltinToolGroupWorkspace: true, BuiltinToolGroupShell: true,
		BuiltinToolGroupWeb: true, BuiltinToolGroupTasks: true, BuiltinToolGroupInteraction: true,
		BuiltinToolGroupPlan: true, BuiltinToolGroupRuntime: true, BuiltinToolGroupScheduling: true,
		BuiltinToolGroupMCP: true, BuiltinToolGroupSession: true,
	})
	for _, name := range []string{"Agent", "Read", "Bash", "WebSearch", "TaskCreate", "AskUserQuestion", "EnterPlanMode", "ToolSearch", "ScheduleCron", "mcp_tool", "Brief"} {
		if !baseline.Resolve(name).Registered || !all.Resolve(name).Registered {
			t.Fatalf("default catalog omitted %q", name)
		}
	}
	baselineNames := builtinToolNames(baseline)
	if allNames := builtinToolNames(all); !slices.Equal(allNames, baselineNames) {
		t.Fatalf("all-group catalog order = %v, want %v", allNames, baselineNames)
	}
	workspaceOnly := NewBuiltinRegistryForGroups(map[string]bool{BuiltinToolGroupWorkspace: true})
	if !workspaceOnly.Resolve("Read").Registered || !workspaceOnly.Resolve("Skill").Registered || workspaceOnly.Resolve("Bash").Registered || workspaceOnly.Resolve("Agent").Registered {
		t.Fatalf("workspace filter = Read:%t Skill:%t Bash:%t Agent:%t", workspaceOnly.Resolve("Read").Registered, workspaceOnly.Resolve("Skill").Registered, workspaceOnly.Resolve("Bash").Registered, workspaceOnly.Resolve("Agent").Registered)
	}
}

func builtinToolNames(registry *Registry) []string {
	infos := registry.List()
	names := make([]string, 0, len(infos))
	for _, info := range infos {
		names = append(names, info.Name)
	}
	return names
}

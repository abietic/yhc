package tui

import (
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/tools"
)

func TestSetEngineBindsScopedMCPManager(t *testing.T) {
	scoped := tools.NewMCPToolManager()
	other := tools.NewMCPToolManager()
	previous := tools.DefaultMCPManager
	tools.DefaultMCPManager = other
	t.Cleanup(func() { tools.DefaultMCPManager = previous })

	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		CWD: t.TempDir(), TranscriptDir: t.TempDir(), MCPManager: scoped,
	})
	t.Cleanup(eng.Close)
	app := New(Config{Engine: eng})

	if app.mcpSettings.manager != scoped {
		t.Fatalf("MCP panel manager = %p, want scoped %p", app.mcpSettings.manager, scoped)
	}
	if app.mentionIndex.listMCP == nil || app.mentionIndex.readMCP == nil {
		t.Fatal("composer MCP providers were not bound from the engine")
	}
}

func TestTaskPanelsStopAgentsThroughEngineProvider(t *testing.T) {
	aborted := make([]string, 0, 2)
	abort := func(agentID string) error {
		aborted = append(aborted, agentID)
		return nil
	}

	background := NewBackgroundTasksPanel(defaultStyles())
	background.SetControlProviders(nil, abort)
	background.items = []bgTaskItem{{id: "background-agent", kind: "agent", status: "running"}}
	background.stopSelectedTask()

	teams := NewTeamsPanel(defaultStyles())
	teams.SetControlProviders(nil, abort)
	teams.items = []teamMemberItem{{id: "team-agent", status: "active"}}
	teams.stopSelectedMember()

	if len(aborted) != 2 || aborted[0] != "background-agent" || aborted[1] != "team-agent" {
		t.Fatalf("engine-scoped abort calls = %#v", aborted)
	}
}

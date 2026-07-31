package tui

import (
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/tools"
)

func TestSetEngineBindsScopedRuntimeManagers(t *testing.T) {
	scoped := tools.NewMCPToolManager()
	scopedTasks := tools.NewTaskManager()
	other := tools.NewMCPToolManager()
	previous := tools.DefaultMCPManager
	tools.DefaultMCPManager = other
	t.Cleanup(func() { tools.DefaultMCPManager = previous })

	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		CWD: t.TempDir(), TranscriptDir: t.TempDir(),
		MCPManager: scoped, TaskManager: scopedTasks,
	})
	t.Cleanup(eng.Close)
	app := New(Config{Engine: eng})

	if app.mcpSettings.manager != scoped {
		t.Fatalf("MCP panel manager = %p, want scoped %p", app.mcpSettings.manager, scoped)
	}
	if app.backgroundTasks.taskManager != scopedTasks {
		t.Fatalf(
			"task panel manager = %p, want scoped %p",
			app.backgroundTasks.taskManager,
			scopedTasks,
		)
	}
	if app.mentionIndex.listMCP == nil || app.mentionIndex.readMCP == nil {
		t.Fatal("composer MCP providers were not bound from the engine")
	}
}

func TestBackgroundTaskPanelStopsAgentsThroughEngineProvider(t *testing.T) {
	aborted := make([]string, 0, 1)
	abort := func(agentID string) error {
		aborted = append(aborted, agentID)
		return nil
	}

	background := NewBackgroundTasksPanel(defaultStyles())
	background.SetControlProviders(nil, abort)
	key := engine.RuntimeExecutionKey{
		AgentID: "background-agent", Generation: 1,
	}
	background.SetSnapshotProvider(func() engine.AppStateSnapshot {
		return engine.AppStateSnapshot{
			Tasks: map[string]engine.AppStateTask{
				"background-agent": {
					Kind:     engine.AppStateTaskLocalAgent,
					SourceID: "background-agent", Generation: 1,
				},
			},
		}
	})
	background.SetExplorerSnapshotProvider(func() engine.TaskExplorerSnapshot {
		return engine.TaskExplorerSnapshot{
			Available:  true,
			Executions: []engine.TaskExplorerExecution{{Key: key}},
		}
	})
	background.items = []bgTaskItem{{
		id: "background-agent", kind: "agent", status: "running",
		execution: engine.TaskExplorerExecution{Key: key}, compatible: true,
	}}
	background.stopSelectedTask()

	if len(aborted) != 1 || aborted[0] != "background-agent" {
		t.Fatalf("engine-scoped abort calls = %#v", aborted)
	}
}

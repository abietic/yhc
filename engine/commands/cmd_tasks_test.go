package commands

import (
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
)

type fakeRuntimeSnapshotEngine struct {
	snapshot tools.RuntimeTaskSnapshot
}

func (f fakeRuntimeSnapshotEngine) RuntimeInspectionSnapshot() RuntimeInspectionSnapshot {
	return RuntimeInspectionSnapshot{Tasks: f.snapshot}
}

func TestExecuteTasksReportsEmptyRuntimeSnapshot(t *testing.T) {
	result, err := executeTasks(&CommandContext{Engine: fakeRuntimeSnapshotEngine{}}, "")
	if err != nil {
		t.Fatalf("executeTasks returned error: %v", err)
		return
	}
	if result == nil {
		t.Fatal("expected command result")
		return
	}
	if !strings.Contains(result.Output, "No runtime-visible tasks.") {
		t.Fatalf("expected empty runtime snapshot output, got %q", result.Output)
	}
}

func TestExecuteTasksRejectsMutationWithoutRuntimeSideEffect(t *testing.T) {
	result, err := executeTasks(
		&CommandContext{Engine: fakeRuntimeSnapshotEngine{}},
		"kill task-1",
	)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil ||
		!strings.Contains(result.Output, "Task inspection is read-only") {
		t.Fatalf("read-only result = %#v", result)
	}
}

func TestExecuteTasksReportsRuntimeAgentAndLocalTaskRecords(t *testing.T) {
	started := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	updated := started.Add(2 * time.Minute)
	result, err := executeTasks(&CommandContext{Engine: fakeRuntimeSnapshotEngine{snapshot: tools.RuntimeTaskSnapshot{
		Agents: []tools.RuntimeAgentSnapshot{{
			ID:                  "agent-1",
			Type:                "local_agent",
			Description:         "Inspect runtime",
			Name:                "runtime-agent",
			ToolUseID:           "toolu_agent",
			Status:              "running",
			StartedAt:           started,
			ToolUseCount:        3,
			TokenCount:          42,
			LastToolName:        "Read",
			Summary:             "checking files",
			PendingMessageCount: 2,
			OutputFile:          "/tmp/agent-1.out",
		}},
		LocalTasks: []tools.LocalTaskSnapshot{{
			ID:          "1",
			Subject:     "Write tests",
			Description: "Add snapshot coverage",
			ActiveForm:  "Writing tests",
			Status:      tools.TaskStatusInProgress,
			Owner:       "executor",
			UpdatedAt:   updated,
		}},
	}}}, "")
	if err != nil {
		t.Fatalf("executeTasks returned error: %v", err)
		return
	}

	output := result.Output
	for _, want := range []string{
		"Runtime Tasks Snapshot",
		"Background agents (1)",
		"● [agent-1] local_agent running Inspect runtime (@runtime-agent)",
		"tool=Read tools=3 tokens=42 pending=2 summary=checking files",
		"Local task records (1)",
		"◐ [1] in_progress Write tests — Writing tests (owner: executor)",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("expected output to contain %q, got:\n%s", want, output)
		}
	}
}

package tools

import (
	"strings"
	"testing"
)

func TestTaskToolsLifecycle(t *testing.T) {
	defaultTaskManager = NewTaskManager()

	create, err := TaskCreateTool().Execute(`{"subject":"Add tests","description":"Write focused regression tests"}`)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if !strings.Contains(create, "Task #1 created successfully") {
		t.Fatalf("unexpected create output: %q", create)
	}

	list, err := TaskListTool().Execute(`{}`)
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if !strings.Contains(list, "#1 [pending] Add tests") {
		t.Fatalf("unexpected list output: %q", list)
	}

	updated, err := TaskUpdateTool().Execute(`{"task_id":"1","status":"in_progress","output":"running go test"}`)
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if !strings.Contains(updated, "Task #1 updated") {
		t.Fatalf("unexpected update output: %q", updated)
	}

	output, err := TaskOutputTool().Execute(`{"task_id":"1"}`)
	if err != nil {
		t.Fatalf("output failed: %v", err)
	}
	if !strings.Contains(output, "running go test") {
		t.Fatalf("unexpected output text: %q", output)
	}

	stopped, err := TaskStopTool().Execute(`{"task_id":"1"}`)
	if err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	if !strings.Contains(stopped, "Successfully stopped task: 1") {
		t.Fatalf("unexpected stop output: %q", stopped)
	}
}

func TestCombinedTaskToolDispatches(t *testing.T) {
	defaultTaskManager = NewTaskManager()
	result, err := TaskTool().Execute(`{"action":"create","subject":"Investigate bug","description":"Reproduce issue"}`)
	if err != nil {
		t.Fatalf("combined task tool failed: %v", err)
	}
	if !strings.Contains(result, "Task #1 created successfully") {
		t.Fatalf("unexpected result: %q", result)
	}
}

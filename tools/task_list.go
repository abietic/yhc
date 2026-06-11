package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// TaskListTool lists all tasks with their status information.
// Mirrors the /tasks listing behavior from the reference implementation.
//
// Key behavioral contracts:
//   - lists all tasks from the TaskManager
//   - optionally filters by status
//   - shows task ID, status, subject, owner, and blocked-by info
//   - returns human-readable formatted output
func TaskListTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "TaskList",
			Desc: "List all tasks with their current status",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"status": {
					Type: schema.String,
					Desc: "Filter by status: pending, in_progress, completed, failed, killed (optional)",
				},
			}),
		},
		Execute: executeTaskList,
	}
}

func executeTaskList(input string) (string, error) {
	var params struct {
		Status string `json:"status"`
	}
	// Allow empty input — list is valid with no parameters.
	if strings.TrimSpace(input) != "" && strings.TrimSpace(input) != "{}" {
		if err := json.Unmarshal([]byte(input), &params); err != nil {
			return "", fmt.Errorf("task list: invalid params: %w", err)
		}
	}

	tasks := DefaultTaskManager().List()

	// Apply status filter if specified.
	statusFilter := strings.TrimSpace(strings.ToLower(params.Status))
	if statusFilter != "" {
		normalizedFilter := normalizeTaskStatus(TaskStatus(statusFilter))
		filtered := make([]*TaskRecord, 0)
		for _, task := range tasks {
			if task.Status == normalizedFilter {
				filtered = append(filtered, task)
			}
		}
		tasks = filtered
	}

	if len(tasks) == 0 {
		if statusFilter != "" {
			return fmt.Sprintf("No tasks found with status: %s", statusFilter), nil
		}
		return "No tasks found", nil
	}

	lines := make([]string, 0, len(tasks))
	for _, task := range tasks {
		line := formatTaskListEntry(task)
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

// formatTaskListEntry formats a single task entry for the list output.
func formatTaskListEntry(task *TaskRecord) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("#%s [%s] %s", task.ID, task.Status, task.Subject))

	if task.Owner != "" {
		sb.WriteString(fmt.Sprintf(" (%s)", task.Owner))
	}
	if len(task.BlockedBy) > 0 {
		sb.WriteString(fmt.Sprintf(" [blocked by %s]", withTaskHashes(task.BlockedBy)))
	}
	if task.ActiveForm != "" && task.Status == TaskStatusInProgress {
		sb.WriteString(fmt.Sprintf(" — %s", task.ActiveForm))
	}

	return sb.String()
}

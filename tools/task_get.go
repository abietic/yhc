package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func TaskGetTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "TaskGet",
			Desc: "Retrieve a task by ID.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"task_id": {Type: schema.String, Desc: "The ID of the task to retrieve", Required: true},
			}),
		},
		Execute: func(input string) (string, error) {
			var params struct {
				TaskID string `json:"task_id"`
				TaskId string `json:"taskId"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("task get: invalid params: %w", err)
			}
			id := firstNonEmpty(params.TaskID, params.TaskId)
			if strings.TrimSpace(id) == "" {
				return "", fmt.Errorf("task get: task_id is required")
			}
			task, ok := DefaultTaskManager().Get(id)
			if !ok {
				return "Task not found", nil
			}
			lines := []string{
				fmt.Sprintf("Task #%s: %s", task.ID, task.Subject),
				fmt.Sprintf("Status: %s", task.Status),
				fmt.Sprintf("Description: %s", task.Description),
			}
			if len(task.BlockedBy) > 0 {
				lines = append(lines, fmt.Sprintf("Blocked by: %s", withTaskHashes(task.BlockedBy)))
			}
			if len(task.Blocks) > 0 {
				lines = append(lines, fmt.Sprintf("Blocks: %s", withTaskHashes(task.Blocks)))
			}
			if task.Owner != "" {
				lines = append(lines, fmt.Sprintf("Owner: %s", task.Owner))
			}
			return strings.Join(lines, "\n"), nil
		},
	}
}

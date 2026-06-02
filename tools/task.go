package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

var defaultTaskManager = NewTaskManager()

func DefaultTaskManager() *TaskManager { return defaultTaskManager }

func TaskTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Task",
			Desc: "Manage background tasks and task-list records. Supports create, get, list, update, stop, and output actions.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"action":      {Type: schema.String, Desc: "Action: create, get, list, update, stop, output", Required: true},
				"task_id":     {Type: schema.String, Desc: "Task ID for get/update/stop/output"},
				"subject":     {Type: schema.String, Desc: "Short task title for create/update"},
				"description": {Type: schema.String, Desc: "Task description for create/update"},
				"active_form": {Type: schema.String, Desc: "Present-continuous status label"},
				"status":      {Type: schema.String, Desc: "Task status for update: pending, in_progress, completed, failed, killed"},
				"owner":       {Type: schema.String, Desc: "Task owner for update"},
				"output":      {Type: schema.String, Desc: "Append task output during update"},
			}),
		},
		Execute: executeCombinedTaskTool,
	}
}

func executeCombinedTaskTool(input string) (string, error) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(input), &raw); err != nil {
		return "", fmt.Errorf("task: invalid params: %w", err)
	}
	action, _ := raw["action"].(string)
	action = strings.TrimSpace(strings.ToLower(action))
	if action == "" {
		return "", fmt.Errorf("task: action is required")
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return "", fmt.Errorf("task: marshal params: %w", err)
	}

	switch action {
	case "create":
		return TaskCreateTool().Execute(string(encoded))
	case "get":
		return TaskGetTool().Execute(string(encoded))
	case "list":
		return TaskListTool().Execute(string(encoded))
	case "update":
		return TaskUpdateTool().Execute(string(encoded))
	case "stop", "cancel":
		return TaskStopTool().Execute(string(encoded))
	case "output", "monitor":
		return TaskOutputTool().Execute(string(encoded))
	default:
		return "", fmt.Errorf("task: unsupported action %q", action)
	}
}

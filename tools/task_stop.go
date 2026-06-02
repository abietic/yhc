package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func TaskStopTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "TaskStop",
			Desc: "Stop a running background task by ID.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"task_id":  {Type: schema.String, Desc: "The ID of the task to stop", Required: true},
				"shell_id": {Type: schema.String, Desc: "Deprecated alias for task_id"},
			}),
		},
		Execute: func(input string) (string, error) {
			var params struct {
				TaskID  string `json:"task_id"`
				TaskId  string `json:"taskId"`
				ShellID string `json:"shell_id"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("task stop: invalid params: %w", err)
			}
			id := firstNonEmpty(params.TaskID, params.TaskId, params.ShellID)
			if strings.TrimSpace(id) == "" {
				return "", fmt.Errorf("task stop: task_id is required")
			}
			task, err := DefaultTaskManager().Stop(id)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Successfully stopped task: %s (%s)", task.ID, task.Subject), nil
		},
	}
}

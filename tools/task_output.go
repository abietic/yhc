package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func TaskOutputTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "TaskOutput",
			Desc: "Read accumulated output for a task.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"task_id": {Type: schema.String, Desc: "The ID of the task to inspect", Required: true},
			}),
		},
		Execute: func(input string) (string, error) {
			var params struct {
				TaskID string `json:"task_id"`
				TaskId string `json:"taskId"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("task output: invalid params: %w", err)
			}
			id := firstNonEmpty(params.TaskID, params.TaskId)
			if strings.TrimSpace(id) == "" {
				return "", fmt.Errorf("task output: task_id is required")
			}
			return DefaultTaskManager().Output(id)
		},
	}
}

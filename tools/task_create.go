package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func TaskCreateTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "TaskCreate",
			Desc: "Create a task in the task list.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"subject":     {Type: schema.String, Desc: "Brief task title", Required: true},
				"description": {Type: schema.String, Desc: "What needs to be done", Required: true},
				"active_form": {Type: schema.String, Desc: "Present-continuous label shown while in progress"},
			}),
		},
		Execute: func(input string) (string, error) {
			var params struct {
				Subject     string         `json:"subject"`
				Description string         `json:"description"`
				ActiveForm  string         `json:"active_form"`
				Metadata    map[string]any `json:"metadata"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("task create: invalid params: %w", err)
			}
			if strings.TrimSpace(params.Subject) == "" {
				return "", fmt.Errorf("task create: subject is required")
			}
			if strings.TrimSpace(params.Description) == "" {
				return "", fmt.Errorf("task create: description is required")
			}
			task := DefaultTaskManager().Create(params.Subject, params.Description, params.ActiveForm, params.Metadata)
			return fmt.Sprintf("Task #%s created successfully: %s", task.ID, task.Subject), nil
		},
	}
}

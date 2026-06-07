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
				"subject":     {Type: schema.String, Desc: "A brief title for the task", Required: true},
				"description": {Type: schema.String, Desc: "A detailed description of what needs to be done"},
				"activeForm":  {Type: schema.String, Desc: "Present continuous form shown in spinner when in_progress (e.g., \"Running tests\")"},
				"metadata":    {Type: schema.Object, Desc: "Arbitrary metadata to attach to the task"},
			}),
		},
		Execute: func(input string) (string, error) {
			var params struct {
				Subject     string         `json:"subject"`
				Description string         `json:"description"`
				ActiveForm  string         `json:"activeForm"`
				Metadata    map[string]any `json:"metadata"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("task create: invalid params: %w", err)
			}
			if strings.TrimSpace(params.Subject) == "" {
				return "", fmt.Errorf("task create: subject is required")
			}
			task := DefaultTaskManager().Create(params.Subject, params.Description, params.ActiveForm, params.Metadata)
			return fmt.Sprintf("Task #%s created successfully: %s", task.ID, task.Subject), nil
		},
	}
}

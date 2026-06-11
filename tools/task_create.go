package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// TaskCreateTool creates a new task in the task list.
// Mirrors src/tools/TaskCreateTool/TaskCreateTool.ts from the reference.
//
// Key behavioral contracts:
//   - subject is required, description is required
//   - tasks are created with status "pending"
//   - returns structured output with task ID and subject
//   - lifecycle event is emitted via TaskManager
func TaskCreateTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "TaskCreate",
			Desc: "Create a new task in the task list",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"subject": {
					Type:     schema.String,
					Desc:     "A brief title for the task",
					Required: true,
				},
				"description": {
					Type:     schema.String,
					Desc:     "What needs to be done",
					Required: true,
				},
				"activeForm": {
					Type: schema.String,
					Desc: "Present continuous form shown in spinner when in_progress (e.g., \"Running tests\")",
				},
				"metadata": {
					Type: schema.Object,
					Desc: "Arbitrary metadata to attach to the task",
				},
			}),
		},
		Execute: executeTaskCreate,
	}
}

func executeTaskCreate(input string) (string, error) {
	var params struct {
		Subject     string         `json:"subject"`
		Description string         `json:"description"`
		ActiveForm  string         `json:"activeForm"`
		Metadata    map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("task create: invalid params: %w", err)
	}

	// Validate required parameters — mirrors reference validation.
	if strings.TrimSpace(params.Subject) == "" {
		return "", fmt.Errorf("task create: subject is required")
	}
	if strings.TrimSpace(params.Description) == "" {
		return "", fmt.Errorf("task create: description is required")
	}

	// Create the task with initial "pending" status via TaskManager.
	task := DefaultTaskManager().Create(
		strings.TrimSpace(params.Subject),
		strings.TrimSpace(params.Description),
		strings.TrimSpace(params.ActiveForm),
		params.Metadata,
	)

	// Format output matching reference's mapToolResultToToolResultBlockParam:
	// "Task #${task.id} created successfully: ${task.subject}"
	return fmt.Sprintf("Task #%s created successfully: %s", task.ID, task.Subject), nil
}

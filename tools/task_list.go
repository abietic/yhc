package tools

import (
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func TaskListTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name:        "TaskList",
			Desc:        "List all tasks.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{}),
		},
		Execute: func(input string) (string, error) {
			tasks := DefaultTaskManager().List()
			if len(tasks) == 0 {
				return "No tasks found", nil
			}
			lines := make([]string, 0, len(tasks))
			for _, task := range tasks {
				owner := ""
				if task.Owner != "" {
					owner = fmt.Sprintf(" (%s)", task.Owner)
				}
				blocked := ""
				if len(task.BlockedBy) > 0 {
					blocked = fmt.Sprintf(" [blocked by %s]", withTaskHashes(task.BlockedBy))
				}
				lines = append(lines, fmt.Sprintf("#%s [%s] %s%s%s", task.ID, task.Status, task.Subject, owner, blocked))
			}
			return strings.Join(lines, "\n"), nil
		},
	}
}

package tools

import "github.com/cloudwego/eino/schema"

func TaskTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Task",
			Desc: "Manages long-running background tasks.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"action":  {Type: schema.String, Desc: "Action: create, monitor, cancel", Required: true},
				"task_id": {Type: schema.String, Desc: "Task ID for monitor/cancel"},
			}),
		},
	}
}

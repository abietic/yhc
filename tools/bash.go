package tools

import "github.com/cloudwego/eino/schema"

func BashTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Bash",
			Desc: "Executes a shell command.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"command": {Type: schema.String, Desc: "Command to execute", Required: true},
				"timeout": {Type: schema.Integer, Desc: "Max execution time (ms)"},
			}),
		},
	}
}

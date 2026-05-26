package tools

import "github.com/cloudwego/eino/schema"

func EditTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Edit",
			Desc: "Performs exact string replacements in a file.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"file_path":  {Type: schema.String, Desc: "Path to the file", Required: true},
				"old_string": {Type: schema.String, Desc: "Text to find", Required: true},
				"new_string": {Type: schema.String, Desc: "Text to replace with", Required: true},
			}),
		},
	}
}

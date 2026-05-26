package tools

import "github.com/cloudwego/eino/schema"

func WriteTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Write",
			Desc: "Writes a file to the local filesystem.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"file_path": {Type: schema.String, Desc: "Path to the file", Required: true},
				"content":   {Type: schema.String, Desc: "Content to write", Required: true},
			}),
		},
	}
}

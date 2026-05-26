package tools

import "github.com/cloudwego/eino/schema"

func ReadTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Read",
			Desc: "Reads a file from the local filesystem.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"file_path": {Type: schema.String, Desc: "Path to the file to read", Required: true},
				"limit":     {Type: schema.Integer, Desc: "Max lines to read"},
				"offset":    {Type: schema.Integer, Desc: "Start line number"},
			}),
		},
	}
}

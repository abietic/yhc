package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/cloudwego/eino/schema"
)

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
		Execute: func(input string) (string, error) {
			var params struct {
				FilePath  string `json:"file_path"`
				OldString string `json:"old_string"`
				NewString string `json:"new_string"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("edit: invalid params: %w", err)
			}
			if params.FilePath == "" {
				return "", fmt.Errorf("edit: file_path is required")
			}
			if params.OldString == "" {
				return "", fmt.Errorf("edit: old_string is required")
			}

			data, err := os.ReadFile(params.FilePath)
			if err != nil {
				return "", fmt.Errorf("edit: %w", err)
			}

			content := string(data)
			count := strings.Count(content, params.OldString)
			if count == 0 {
				return "", fmt.Errorf("edit: old_string not found in %s", params.FilePath)
			}
			if count > 1 {
				return "", fmt.Errorf("edit: old_string found %d times in %s — provide a larger string with more surrounding context to make it unique", count, params.FilePath)
			}

			newContent := strings.Replace(content, params.OldString, params.NewString, 1)
			if err := os.WriteFile(params.FilePath, []byte(newContent), 0o644); err != nil {
				return "", fmt.Errorf("edit: write: %w", err)
			}
			return fmt.Sprintf("Replaced 1 occurrence in %s", params.FilePath), nil
		},
	}
}

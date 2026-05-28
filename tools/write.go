package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cloudwego/eino/schema"
)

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
		Execute: func(input string) (string, error) {
			var params struct {
				FilePath string `json:"file_path"`
				Content  string `json:"content"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("write: invalid params: %w", err)
			}
			if params.FilePath == "" {
				return "", fmt.Errorf("write: file_path is required")
			}

			dir := filepath.Dir(params.FilePath)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return "", fmt.Errorf("write: create directory: %w", err)
			}
			if err := os.WriteFile(params.FilePath, []byte(params.Content), 0o644); err != nil {
				return "", fmt.Errorf("write: %w", err)
			}
			return fmt.Sprintf("Wrote %d bytes to %s", len(params.Content), params.FilePath), nil
		},
	}
}

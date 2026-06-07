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
				"file_path": {Type: schema.String, Desc: "The absolute path to the file to write (must be absolute, not relative)", Required: true},
				"content":   {Type: schema.String, Desc: "The content to write to the file", Required: true},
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

			// Resolve absolute path.
			fullPath := params.FilePath
			if !filepath.IsAbs(fullPath) {
				if wd, err := os.Getwd(); err == nil {
					fullPath = filepath.Join(wd, fullPath)
				}
			}
			fullPath = filepath.Clean(fullPath)

			// File-read guard: if the file already exists, it must have been read first.
			if _, err := os.Stat(fullPath); err == nil {
				// File exists — check read state.
				if !HasFileBeenRead(fullPath) {
					return "File has not been read yet. Read it first before writing to it.", nil
				}
			}
			// If file doesn't exist (os.IsNotExist), allow creation without prior read.

			dir := filepath.Dir(fullPath)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return "", fmt.Errorf("write: create directory: %w", err)
			}
			if err := os.WriteFile(fullPath, []byte(params.Content), 0o644); err != nil {
				return "", fmt.Errorf("write: %w", err)
			}

			// Update read state after write so subsequent edits don't fail the file-read guard.
			// Mirrors TS: readFileState updated with new content + mtime after write.
			RecordFileRead(fullPath, false)

			return fmt.Sprintf("Wrote %d bytes to %s", len(params.Content), params.FilePath), nil
		},
	}
}

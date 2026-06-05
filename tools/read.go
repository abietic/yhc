package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
)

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
		SkipResultBudget: true,
		IsConcurrencySafe: func(input map[string]any) bool {
			return true
		},
		Execute: func(input string) (string, error) {
			var params struct {
				FilePath string `json:"file_path"`
				Limit    *int   `json:"limit"`
				Offset   *int   `json:"offset"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("read: invalid params: %w", err)
			}
			if params.FilePath == "" {
				return "", fmt.Errorf("read: file_path is required")
			}

			data, err := os.ReadFile(params.FilePath)
			if err != nil {
				return "", fmt.Errorf("read: %w", err)
			}

			lines := strings.Split(string(data), "\n")
			offset := 0
			if params.Offset != nil {
				offset = *params.Offset
			}

			if offset >= len(lines) {
				return "", nil
			}
			lines = lines[offset:]

			if params.Limit != nil && *params.Limit > 0 && *params.Limit < len(lines) {
				lines = lines[:*params.Limit]
			}

			result := strings.Join(lines, "\n")
			return formatReadResult(params.FilePath, offset, result), nil
		},
	}
}

func formatReadResult(path string, offset int, content string) string {
	lines := strings.Split(content, "\n")
	var b strings.Builder
	for i, line := range lines {
		b.WriteString(strconv.Itoa(offset + i + 1))
		b.WriteString("\t")
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

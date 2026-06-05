package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"
)

func BashTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Bash",
			Desc: "Executes a shell command.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"command": {Type: schema.String, Desc: "Command to execute", Required: true},
				"timeout": {Type: schema.Integer, Desc: "Max execution time in milliseconds"},
			}),
		},
		SkipResultBudget: true,
		Execute: func(input string) (string, error) {
			var params struct {
				Command string `json:"command"`
				Timeout *int   `json:"timeout"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("bash: invalid params: %w", err)
			}
			if params.Command == "" {
				return "", fmt.Errorf("bash: command is required")
			}

			timeoutMs := 120000
			if params.Timeout != nil && *params.Timeout > 0 {
				timeoutMs = *params.Timeout
			}

			ctx, cancel := context.WithTimeout(context.Background(),
				time.Duration(timeoutMs)*time.Millisecond)
			defer cancel()

			cmd := exec.CommandContext(ctx, "bash", "-c", params.Command)
			output, err := cmd.CombinedOutput()

			var result strings.Builder
			result.WriteString("$ ")
			result.WriteString(params.Command)
			result.WriteString("\n")
			if len(output) > 0 {
				result.Write(output)
			}
			if err != nil {
				if ctx.Err() == context.DeadlineExceeded {
					fmt.Fprintf(&result, "\n[timeout after %dms]", timeoutMs)
				} else {
					if exitErr, ok := err.(*exec.ExitError); ok {
						fmt.Fprintf(&result, "\n[exit code: %d]", exitErr.ExitCode())
					} else {
						fmt.Fprintf(&result, "\n[error: %s]", err.Error())
					}
				}
			}
			return result.String(), nil
		},
	}
}

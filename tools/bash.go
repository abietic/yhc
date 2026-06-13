package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"
)

// defaultShellManager is the package-level persistent shell manager.
// It is lazily initialized on first Bash tool invocation.
var (
	defaultShellManager     *ShellManager
	defaultShellManagerOnce sync.Once
)

func getDefaultShellManager() *ShellManager {
	defaultShellManagerOnce.Do(func() {
		defaultShellManager = NewShellManager()
	})
	return defaultShellManager
}

// backgroundShells tracks shells running in background mode.
var backgroundShells sync.Map // shellID -> *backgroundShellEntry

type backgroundShellEntry struct {
	ShellID   string
	Command   string
	StartedAt time.Time
}

func BashTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Bash",
			Desc: "Executes a shell command in a persistent shell session.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"command":           {Type: schema.String, Desc: "Command to execute", Required: true},
				"timeout":           {Type: schema.Integer, Desc: "Max execution time in milliseconds (default 120000, max 600000)"},
				"description":       {Type: schema.String, Desc: "Short description of what the command does"},
				"run_in_background": {Type: schema.Boolean, Desc: "Run in background, returns shell ID for later monitoring"},
			}),
		},
		SkipResultBudget: true,
		ExecuteCtx: func(ctx context.Context, input string) (string, error) {
			var params struct {
				Command         string `json:"command"`
				Timeout         *int   `json:"timeout"`
				Description     string `json:"description"`
				RunInBackground *bool  `json:"run_in_background"`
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
				if timeoutMs > 600000 {
					timeoutMs = 600000
				}
			}

			mgr := getDefaultShellManager()

			// Background execution mode.
			if params.RunInBackground != nil && *params.RunInBackground {
				return runBackgroundCommand(mgr, params.Command, params.Description)
			}

			// Foreground execution in the default persistent shell.
			timeout := time.Duration(timeoutMs) * time.Millisecond

			// Emit progress event when execution starts.
			EmitProgress(ctx, ToolProgressEvent{
				ToolName: "Bash",
				Content:  fmt.Sprintf("$ %s", params.Command),
			})

			result, err := mgr.Execute(ctx, "", params.Command, timeout)
			if err != nil {
				return "", fmt.Errorf("bash: shell execution failed: %w", err)
			}

			// Emit final progress event with completion.
			EmitProgress(ctx, ToolProgressEvent{
				ToolName: "Bash",
				IsFinal:  true,
				Content:  fmt.Sprintf("exit code: %d", result.ExitCode),
			})

			// Track git operations for session metadata
			if result.ExitCode == 0 && DefaultGitTracker != nil {
				trackGitOperation(params.Command, result.Stdout, DefaultGitTracker)
			}

			return formatShellResult(params.Command, result), nil
		},
	}
}

// trackGitOperation detects git commands and records them.
func trackGitOperation(command, stdout string, tracker *GitOperationTracker) {
	cmd := strings.TrimSpace(command)
	if !strings.HasPrefix(cmd, "git ") {
		return
	}
	parts := strings.Fields(cmd)
	if len(parts) < 2 {
		return
	}
	subCmd := parts[1]
	switch subCmd {
	case "commit":
		commitID := extractCommitID(stdout)
		tracker.Record(GitOperation{Type: GitOpCommit, CommitID: commitID})
	case "push":
		tracker.Record(GitOperation{Type: GitOpPush})
	case "checkout":
		branch := ""
		if len(parts) >= 3 {
			branch = parts[2]
		}
		tracker.Record(GitOperation{Type: GitOpCheckout, Branch: branch})
	case "rebase":
		tracker.Record(GitOperation{Type: GitOpRebase})
	case "merge":
		tracker.Record(GitOperation{Type: GitOpMerge})
	case "stash":
		tracker.Record(GitOperation{Type: GitOpStash})
	case "reset":
		tracker.Record(GitOperation{Type: GitOpReset})
	}
}

func extractCommitID(stdout string) string {
	// git commit output: "[branch abc1234] commit message"
	re := regexp.MustCompile(`\[[\w/.-]+ ([0-9a-f]{7,40})\]`)
	m := re.FindStringSubmatch(stdout)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

// DefaultGitTracker is the global git operation tracker.
var DefaultGitTracker *GitOperationTracker

// BashOutputTool returns a tool that reads output from a background shell.
func BashOutputTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "BashOutput",
			Desc: "Retrieves output from a running or completed background bash shell.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"bash_id": {Type: schema.String, Desc: "The ID of the background shell", Required: true},
				"filter":  {Type: schema.String, Desc: "Optional regex to filter output lines"},
			}),
		},
		Execute: func(input string) (string, error) {
			var params struct {
				BashID string `json:"bash_id"`
				Filter string `json:"filter"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("bash_output: invalid params: %w", err)
			}
			if params.BashID == "" {
				return "", fmt.Errorf("bash_output: bash_id is required")
			}

			// Check if it's a tracked background shell.
			entry, ok := backgroundShells.Load(params.BashID)
			if !ok {
				return fmt.Sprintf("No background shell found with ID %q", params.BashID), nil
			}

			bgEntry := entry.(*backgroundShellEntry)
			_ = bgEntry // Used for metadata if needed

			// Get stderr output accumulated for this shell.
			stderr := ""
			mgr := getDefaultShellManager()
			mgr.mu.RLock()
			shell := mgr.shells[params.BashID]
			mgr.mu.RUnlock()
			if shell != nil {
				stderr = shell.getStderrBuffer()
			}

			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("Background shell: %s\n", params.BashID))
			if stderr != "" {
				sb.WriteString(fmt.Sprintf("Output:\n%s\n", stderr))
			} else {
				sb.WriteString("(no new output captured)\n")
			}
			return sb.String(), nil
		},
	}
}

// KillShellTool returns a tool that terminates a background shell.
func KillShellTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "KillShell",
			Desc: "Kills a running background bash shell by its ID.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"shell_id": {Type: schema.String, Desc: "The ID of the background shell to kill", Required: true},
			}),
		},
		Execute: func(input string) (string, error) {
			var params struct {
				ShellID string `json:"shell_id"`
			}
			if err := json.Unmarshal([]byte(input), &params); err != nil {
				return "", fmt.Errorf("kill_shell: invalid params: %w", err)
			}
			if params.ShellID == "" {
				return "", fmt.Errorf("kill_shell: shell_id is required")
			}

			mgr := getDefaultShellManager()
			err := mgr.Kill(params.ShellID)
			if err != nil {
				return fmt.Sprintf("Failed to kill shell %q: %s", params.ShellID, err.Error()), nil
			}

			backgroundShells.Delete(params.ShellID)
			return fmt.Sprintf("Shell %q terminated successfully.", params.ShellID), nil
		},
	}
}

// runBackgroundCommand starts a command in a dedicated background shell.
func runBackgroundCommand(mgr *ShellManager, command, description string) (string, error) {
	// Create a unique shell ID for the background task.
	shellID := fmt.Sprintf("bg-%d", time.Now().UnixNano())

	// Start a new dedicated shell for this background command.
	_, err := mgr.GetOrCreate(shellID)
	if err != nil {
		return "", fmt.Errorf("bash: failed to create background shell: %w", err)
	}

	// Track it.
	backgroundShells.Store(shellID, &backgroundShellEntry{
		ShellID:   shellID,
		Command:   command,
		StartedAt: time.Now(),
	})

	// Fire and forget — execute in background goroutine.
	go func() {
		ctx := context.Background()
		_, _ = mgr.Execute(ctx, shellID, command, 10*time.Minute)
	}()

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Command started in background.\n"))
	sb.WriteString(fmt.Sprintf("Shell ID: %s\n", shellID))
	if description != "" {
		sb.WriteString(fmt.Sprintf("Description: %s\n", description))
	}
	sb.WriteString("Use BashOutput with this ID to check output later.")
	return sb.String(), nil
}

const (
	bashMaxOutputPerStream  = 10000  // max chars per stdout/stderr stream; mirrors TS BashTool
	bashMaxOutputDefault    = 30000  // combined fallback (used for overall truncation)
	bashMaxOutputUpperLimit = 150000 // absolute ceiling
)

// formatShellResult formats the output of a shell execution.
func formatShellResult(command string, result *ShellResult) string {
	var sb strings.Builder
	sb.WriteString("$ ")
	sb.WriteString(command)
	sb.WriteByte('\n')

	// Truncate stdout and stderr separately (10K each, mirrors TS BashTool).
	stdout := result.Stdout
	if len(stdout) > bashMaxOutputPerStream {
		stdout = stdout[:bashMaxOutputPerStream] + "\n[stdout truncated]"
	}

	stderr := result.Stderr
	if len(stderr) > bashMaxOutputPerStream {
		stderr = stderr[:bashMaxOutputPerStream] + "\n[stderr truncated]"
	}

	if stdout != "" {
		sb.WriteString(stdout)
		if !strings.HasSuffix(stdout, "\n") {
			sb.WriteByte('\n')
		}
	}

	if stderr != "" {
		sb.WriteString(stderr)
		if !strings.HasSuffix(stderr, "\n") {
			sb.WriteByte('\n')
		}
	}

	if result.TimedOut {
		sb.WriteString("[timeout]\n")
	} else if result.Canceled {
		sb.WriteString("[canceled]\n")
	} else if result.ExitCode != 0 {
		sb.WriteString(fmt.Sprintf("[exit code: %d]\n", result.ExitCode))
	}

	// Sed-edit detection: warn when `sed -i` detected, suggest Edit tool.
	// Mirrors TS parseSedEditCommand() warning.
	if isSedInPlace(command) {
		sb.WriteString("\n[Warning: sed -i detected. Consider using the Edit tool for file modifications instead.]\n")
	}

	output := sb.String()

	// Final combined truncation (safety net).
	if len(output) > bashMaxOutputDefault {
		output = output[:bashMaxOutputDefault] + "\n\n[output truncated]"
	}

	return output
}

// isSedInPlace detects `sed -i` commands that modify files in-place.
// Mirrors TS parseSedEditCommand() detection logic.
func isSedInPlace(command string) bool {
	parts := strings.Fields(command)
	for i, part := range parts {
		if part == "sed" {
			// Look for -i flag after sed
			for j := i + 1; j < len(parts); j++ {
				if parts[j] == "-i" || strings.HasPrefix(parts[j], "-i") {
					return true
				}
				// Stop at the sed expression (first non-flag argument)
				if !strings.HasPrefix(parts[j], "-") {
					break
				}
			}
		}
	}
	return false
}

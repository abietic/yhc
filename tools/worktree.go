package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// EnterWorktreeTool returns a tool that creates a git worktree for isolated work.
// Mirrors the reference EnterWorktreeTool — enables parallel/isolated git workflows.
func EnterWorktreeTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "EnterWorktree",
			Desc: "Create and enter a git worktree for isolated development work. " +
				"This creates a new worktree from the specified base branch (defaults to HEAD), " +
				"checks out the given branch name, and switches the working directory to it. " +
				"Use this when you need to work on a separate branch without affecting the main workspace.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"branch": {Type: schema.String, Desc: "The branch name to create/checkout in the worktree", Required: true},
				"base":   {Type: schema.String, Desc: "The base ref to branch from (defaults to HEAD)"},
			}),
		},
		Execute: executeEnterWorktree,
	}
}

// ExitWorktreeTool returns a tool that leaves a git worktree and optionally cleans up.
// Mirrors the reference ExitWorktreeTool.
func ExitWorktreeTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "ExitWorktree",
			Desc: "Exit the current git worktree and return to the main working directory. " +
				"Optionally removes the worktree after exiting.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"remove": {Type: schema.Boolean, Desc: "Whether to remove the worktree after exiting (default: false)"},
			}),
		},
		Execute: executeExitWorktree,
	}
}

// worktreeState tracks the current worktree context.
var worktreeState struct {
	OriginalDir  string
	WorktreeDir  string
	WorktreeName string
}

func executeEnterWorktree(input string) (string, error) {
	var params struct {
		Branch string `json:"branch"`
		Base   string `json:"base"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("invalid EnterWorktree input: %w", err)
	}
	if params.Branch == "" {
		return "", fmt.Errorf("branch is required")
	}
	if params.Base == "" {
		params.Base = "HEAD"
	}

	// Get git root
	gitRoot, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("not in a git repository: %w", err)
	}
	rootDir := strings.TrimSpace(string(gitRoot))

	// Save original directory
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get cwd: %w", err)
	}

	// Create worktree directory
	worktreeDir := filepath.Join(rootDir, ".worktrees", params.Branch)
	if err := os.MkdirAll(filepath.Dir(worktreeDir), 0o755); err != nil {
		return "", fmt.Errorf("create worktree parent: %w", err)
	}

	// Create the worktree
	cmd := exec.Command("git", "worktree", "add", "-b", params.Branch, worktreeDir, params.Base)
	cmd.Dir = rootDir
	output, err := cmd.CombinedOutput() //nolint:ineffassign,staticcheck,wastedassign // output used in retry path
	if err != nil {
		// If branch already exists, try without -b
		cmd = exec.Command("git", "worktree", "add", worktreeDir, params.Branch)
		cmd.Dir = rootDir
		output, err = cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git worktree add failed: %s: %w", string(output), err)
		}
	}

	// Change to worktree directory
	if err := os.Chdir(worktreeDir); err != nil {
		return "", fmt.Errorf("chdir to worktree: %w", err)
	}

	// Save state for exit
	worktreeState.OriginalDir = cwd
	worktreeState.WorktreeDir = worktreeDir
	worktreeState.WorktreeName = params.Branch

	return fmt.Sprintf("Entered worktree at %s (branch: %s, base: %s)", worktreeDir, params.Branch, params.Base), nil
}

func executeExitWorktree(input string) (string, error) {
	var params struct {
		Remove bool `json:"remove"`
	}
	if input != "" && input != "{}" {
		if err := json.Unmarshal([]byte(input), &params); err != nil {
			return "", fmt.Errorf("invalid ExitWorktree input: %w", err)
		}
	}

	if worktreeState.OriginalDir == "" {
		return "Not currently in a worktree", nil
	}

	// Return to original directory
	if err := os.Chdir(worktreeState.OriginalDir); err != nil {
		return "", fmt.Errorf("chdir to original: %w", err)
	}

	result := fmt.Sprintf("Returned to %s", worktreeState.OriginalDir)

	// Optionally remove worktree
	if params.Remove && worktreeState.WorktreeDir != "" {
		cmd := exec.Command("git", "worktree", "remove", worktreeState.WorktreeDir)
		if output, err := cmd.CombinedOutput(); err != nil {
			result += fmt.Sprintf("\nWarning: failed to remove worktree: %s", string(output))
		} else {
			result += fmt.Sprintf("\nRemoved worktree at %s", worktreeState.WorktreeDir)
		}
	}

	// Clear state
	worktreeState.OriginalDir = ""
	worktreeState.WorktreeDir = ""
	worktreeState.WorktreeName = ""

	return result, nil
}

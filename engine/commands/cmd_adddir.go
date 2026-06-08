package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ActionAddDir signals the caller to add a working directory.
const ActionAddDir CommandAction = "add_dir"

// executeAddDir implements the /add-dir command.
// Validates the given path and signals the caller to add it as a working directory.
// Mirrors src/commands/add-dir/ from the reference.
func executeAddDir(ctx *CommandContext, args string) (*CommandResult, error) {
	if args == "" {
		return &CommandResult{
			Output: "Usage: /add-dir <path>\n  Adds a directory to the current session's working directories.",
		}, nil
	}

	dirPath := strings.TrimSpace(args)

	// Expand ~ to home directory.
	if strings.HasPrefix(dirPath, "~/") {
		home, _ := os.UserHomeDir()
		if home != "" {
			dirPath = filepath.Join(home, dirPath[2:])
		}
	}

	// Resolve relative paths against CWD.
	if !filepath.IsAbs(dirPath) {
		dirPath = filepath.Join(ctx.CWD, dirPath)
	}
	dirPath = filepath.Clean(dirPath)

	// Validate the path exists and is a directory.
	info, err := os.Stat(dirPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &CommandResult{Output: fmt.Sprintf("Path not found: %s", dirPath)}, nil
		}
		return &CommandResult{Output: fmt.Sprintf("Cannot access path: %v", err)}, nil
	}
	if !info.IsDir() {
		parent := filepath.Dir(dirPath)
		return &CommandResult{
			Output: fmt.Sprintf("Not a directory: %s\nDid you mean to add the parent directory? /add-dir %s", dirPath, parent),
		}, nil
	}

	// Check if already in the working path.
	if dirPath == ctx.CWD || strings.HasPrefix(ctx.CWD, dirPath+string(filepath.Separator)) {
		return &CommandResult{
			Output: fmt.Sprintf("Directory already in working path: %s", dirPath),
		}, nil
	}

	return &CommandResult{
		Output: fmt.Sprintf("Added working directory: %s", dirPath),
		Action: ActionAddDir,
		Data:   map[string]any{"path": dirPath},
	}, nil
}

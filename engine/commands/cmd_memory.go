package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	promptctx "github.com/abietic/yhc/engine/context"
)

// executeMemory implements the /memory command.
// Lists discovered CLAUDE.md memory files and optionally opens one in $EDITOR.
// Mirrors src/commands/memory/ — simplified to text-based listing + editor launch.
func executeMemory(ctx *CommandContext, args string) (*CommandResult, error) {
	cwd := ctx.CWD
	files, _ := promptctx.DiscoverClaudeMds(cwd)

	if args == "" {
		return memoryList(cwd, files), nil
	}

	// /memory edit [path] — open a memory file in $EDITOR.
	if strings.HasPrefix(args, "edit") {
		target := strings.TrimSpace(strings.TrimPrefix(args, "edit"))
		return memoryEdit(cwd, target, files)
	}

	// /memory user — open user-level CLAUDE.md.
	if args == "user" {
		home, _ := os.UserHomeDir()
		return memoryEdit(cwd, filepath.Join(home, ".claude", "CLAUDE.md"), files)
	}

	// /memory project — open project-level CLAUDE.md.
	if args == "project" {
		return memoryEdit(cwd, filepath.Join(cwd, "CLAUDE.md"), files)
	}

	return &CommandResult{
		Output: "Usage: /memory [user|project|edit <path>]\n  /memory          — list all memory files\n  /memory user     — edit user CLAUDE.md\n  /memory project  — edit project CLAUDE.md\n  /memory edit <p> — edit a specific file",
	}, nil
}

func memoryList(cwd string, files []promptctx.ClaudeMdFile) *CommandResult {
	if len(files) == 0 {
		return &CommandResult{
			Output: "No memory files found.\n\nCreate one with:\n  /init           — generate CLAUDE.md from codebase analysis\n  /memory user    — edit ~/.claude/CLAUDE.md\n  /memory project — edit ./CLAUDE.md",
		}
	}

	var sb strings.Builder
	sb.WriteString("Memory Files:\n\n")
	for i, f := range files {
		// Show relative path if possible.
		displayPath := f.Path
		if rel, err := filepath.Rel(cwd, f.Path); err == nil && !strings.HasPrefix(rel, "..") {
			displayPath = "./" + rel
		}
		lines := strings.Count(f.Content, "\n")
		sb.WriteString(fmt.Sprintf("  %d. [%s] %s (%d lines)\n", i+1, f.Source, displayPath, lines))
	}
	sb.WriteString("\nUse /memory edit <path> to edit a file, or /memory user|project for shortcuts.")
	return &CommandResult{Output: sb.String()}
}

func memoryEdit(cwd, target string, files []promptctx.ClaudeMdFile) (*CommandResult, error) {
	if target == "" {
		// Default to project CLAUDE.md.
		target = filepath.Join(cwd, "CLAUDE.md")
	}

	// Resolve relative paths.
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}

	// Ensure parent directory exists.
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return &CommandResult{Output: fmt.Sprintf("Error creating directory: %v", err)}, nil
	}

	// Create file if it doesn't exist.
	if _, err := os.Stat(target); os.IsNotExist(err) {
		if err := os.WriteFile(target, []byte("# Project Memory\n\n"), 0o644); err != nil {
			return &CommandResult{Output: fmt.Sprintf("Error creating file: %v", err)}, nil
		}
	}

	// Find editor.
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}

	// Launch editor.
	cmd := exec.Command(editor, target)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return &CommandResult{
			Output: fmt.Sprintf("Editor exited with error: %v\nFile: %s", err, target),
		}, nil
	}

	return &CommandResult{
		Output: fmt.Sprintf("Edited memory file: %s", target),
	}, nil
}

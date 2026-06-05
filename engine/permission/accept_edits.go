package permission

import (
	"path/filepath"
	"strings"
)

// SafeAutoModeAllowlistedTools are tools that are inherently safe (read-only,
// metadata-only, or UI interaction) and should auto-approve in auto mode
// without calling the expensive AI classifier.
// Mirrors classifierDecision.ts:56-94.
var SafeAutoModeAllowlistedTools = map[string]bool{
	// Read-only file operations
	"Read": true,
	// Search / read-only
	"Grep": true,
	"Glob": true,
	// Task management (metadata only)
	"TaskCreate": true,
	"TaskGet":    true,
	"TaskUpdate": true,
	"TaskList":   true,
	"TaskStop":   true,
	"TaskOutput": true,
}

// IsAutoModeAllowlistedTool returns true if the tool is on the safe allowlist
// and should skip the classifier in auto mode.
// Mirrors classifierDecision.ts:96-98.
func IsAutoModeAllowlistedTool(toolName string) bool {
	return SafeAutoModeAllowlistedTools[toolName]
}

// AcceptEditsAllowedBashCommands are filesystem commands auto-allowed in acceptEdits mode.
// Mirrors src/tools/BashTool/modeValidation.ts:8-16.
var AcceptEditsAllowedBashCommands = []string{
	"mkdir",
	"touch",
	"rm",
	"rmdir",
	"mv",
	"cp",
	"sed",
}

// FileEditToolNames are tools that perform file writes/edits.
// Auto-allowed in acceptEdits mode when the target path is within the working directory.
var FileEditToolNames = map[string]bool{
	"Write": true,
	"Edit":  true,
}

// AcceptEditsCheck evaluates whether a tool use should be auto-allowed
// under acceptEdits mode. Returns (true, "") if allowed, (false, "") if
// the mode does not apply (should fall through to normal permission check).
// Mirrors filesystem.ts:1360-1375 and modeValidation.ts:7-49.
func AcceptEditsCheck(toolName string, input map[string]any, cwd string) (allowed bool) {
	if cwd == "" {
		return false
	}

	// File edit tools: auto-allow if path is within cwd
	if FileEditToolNames[toolName] {
		filePath, _ := input["file_path"].(string)
		if filePath == "" {
			return false
		}
		return isPathInWorkingDir(filePath, cwd)
	}

	// Bash tool: auto-allow specific filesystem commands
	if toolName == "Bash" {
		command, _ := input["command"].(string)
		if command == "" {
			return false
		}
		return isBashFilesystemCommand(command)
	}

	return false
}

// isPathInWorkingDir checks if the given path is within the working directory.
// Mirrors filesystem.ts pathInAllowedWorkingPath.
func isPathInWorkingDir(path string, cwd string) bool {
	// Resolve to absolute path
	absPath := path
	if !filepath.IsAbs(path) {
		absPath = filepath.Join(cwd, path)
	}
	absPath = filepath.Clean(absPath)
	absCWD := filepath.Clean(cwd)

	// Path must be equal to or under the cwd
	if absPath == absCWD {
		return true
	}
	// Use separator-terminated prefix to avoid /foo matching /foobar
	prefix := absCWD
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(absPath, prefix)
}

// isBashFilesystemCommand checks if a bash command starts with one of the
// allowed filesystem commands for acceptEdits mode.
// Mirrors modeValidation.ts:validateCommandForMode.
func isBashFilesystemCommand(command string) bool {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return false
	}

	// Extract base command (first whitespace-delimited token)
	baseCmd := trimmed
	if idx := strings.IndexAny(trimmed, " \t"); idx >= 0 {
		baseCmd = trimmed[:idx]
	}

	for _, allowed := range AcceptEditsAllowedBashCommands {
		if baseCmd == allowed {
			return true
		}
	}
	return false
}

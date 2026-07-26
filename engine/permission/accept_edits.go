package permission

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

// FileEditToolNames are tools that perform file writes/edits.
// Auto-allowed in acceptEdits mode when the target path is within the working directory.
var FileEditToolNames = map[string]bool{
	"Write": true,
	"Edit":  true,
}

// AcceptEditsCheck evaluates whether a tool use should be auto-allowed
// under acceptEdits mode. Returns (true, "") if allowed, (false, "") if
// the mode does not apply (should fall through to normal permission check).
// Mirrors filesystem.ts:1360-1375.
func AcceptEditsCheck(toolName string, input map[string]any, cwd string, additionalDirs ...string) (allowed bool) {
	if cwd == "" {
		return false
	}

	// File edit tools: auto-allow if path is within cwd
	if FileEditToolNames[toolName] {
		filePath, _ := input["file_path"].(string)
		if filePath == "" {
			return false
		}
		roots := append([]string{cwd}, additionalDirs...)
		return PermissionPathsWithinRoots(ResolvePermissionPath(filePath, cwd), roots)
	}

	return false
}

// isPathInWorkingDir checks if the given path is within the working directory.
// Mirrors filesystem.ts pathInAllowedWorkingPath.
func isPathInWorkingDir(path, cwd string) bool {
	return PermissionPathsWithinRoots(ResolvePermissionPath(path, cwd), []string{cwd})
}

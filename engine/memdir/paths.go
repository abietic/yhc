// Package memdir manages the auto-memory directory system.
// Mirrors src/memdir/paths.ts from the reference.
package memdir

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

var (
	projectRoot   string
	projectRootMu sync.RWMutex
)

// SetProjectRoot sets the project root for memory path resolution.
func SetProjectRoot(root string) {
	projectRootMu.Lock()
	defer projectRootMu.Unlock()
	projectRoot = root
}

// GetProjectRoot returns the configured project root.
func GetProjectRoot() string {
	projectRootMu.RLock()
	defer projectRootMu.RUnlock()
	return projectRoot
}

// IsAutoMemoryEnabled returns whether auto-memory features are enabled.
// Mirrors the priority chain from paths.ts:
//  1. EINO_AGENT_DISABLE_AUTO_MEMORY env var (1/true -> OFF)
//  2. EINO_AGENT_SIMPLE (--bare) -> OFF
//  3. Default: enabled
func IsAutoMemoryEnabled() bool {
	if isEnvTruthy(os.Getenv("EINO_AGENT_DISABLE_AUTO_MEMORY")) {
		return false
	}
	if isEnvTruthy(os.Getenv("EINO_AGENT_SIMPLE")) {
		return false
	}
	return true
}

// GetMemoryBaseDir returns the base directory for persistent memory storage.
// Resolution order:
//  1. EINO_AGENT_REMOTE_MEMORY_DIR env var
//  2. ~/.eino-agent (default config home)
func GetMemoryBaseDir() string {
	if dir := os.Getenv("EINO_AGENT_REMOTE_MEMORY_DIR"); dir != "" {
		return dir
	}
	return GetConfigHomeDir()
}

// GetConfigHomeDir returns the user's config home directory (~/.eino-agent).
func GetConfigHomeDir() string {
	if dir := os.Getenv("EINO_AGENT_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), ".eino-agent")
	}
	return filepath.Join(home, ".eino-agent")
}

const (
	autoMemDirname        = "memory"
	autoMemEntrypointName = "MEMORY.md"
)

// GetAutoMemPath returns the auto-memory directory path for the current project.
// Resolution order:
//  1. EINO_AGENT_MEMORY_PATH_OVERRIDE env var (full-path override)
//  2. <memoryBase>/projects/<sanitized-project-root>/memory/
func GetAutoMemPath() string {
	return GetAutoMemPathForProject(GetProjectRoot())
}

// GetAutoMemPathForProject returns the auto-memory directory for a specific
// project without mutating the process-wide compatibility root.
func GetAutoMemPathForProject(root string) string {
	if override := os.Getenv("EINO_AGENT_MEMORY_PATH_OVERRIDE"); override != "" {
		validated := validateMemoryPath(override)
		if validated != "" {
			return validated
		}
	}

	projectsDir := filepath.Join(GetMemoryBaseDir(), "projects")
	if root == "" {
		if cwd, err := os.Getwd(); err == nil {
			root = cwd
		}
	}
	return filepath.Join(projectsDir, sanitizePath(root), autoMemDirname) + string(filepath.Separator)
}

// GetAutoMemEntrypoint returns the path to MEMORY.md inside the auto-memory dir.
func GetAutoMemEntrypoint() string {
	return filepath.Join(GetAutoMemPath(), autoMemEntrypointName)
}

// GetAutoMemEntrypointForProject returns the project-specific MEMORY.md path.
func GetAutoMemEntrypointForProject(root string) string {
	return filepath.Join(GetAutoMemPathForProject(root), autoMemEntrypointName)
}

// GetAutoMemDailyLogPath returns the daily log file path for the given date string (YYYY-MM-DD).
func GetAutoMemDailyLogPath(dateStr string) string {
	parts := strings.SplitN(dateStr, "-", 3)
	if len(parts) != 3 {
		return filepath.Join(GetAutoMemPath(), "logs", dateStr+".md")
	}
	yyyy, mm := parts[0], parts[1]
	return filepath.Join(GetAutoMemPath(), "logs", yyyy, mm, dateStr+".md")
}

// IsAutoMemPath checks if an absolute path is within the auto-memory directory.
func IsAutoMemPath(absolutePath string) bool {
	normalized := filepath.Clean(absolutePath)
	autoMemPath := GetAutoMemPath()
	return strings.HasPrefix(normalized, autoMemPath)
}

// HasAutoMemPathOverride returns true when the memory path override env var is set.
func HasAutoMemPathOverride() bool {
	override := os.Getenv("EINO_AGENT_MEMORY_PATH_OVERRIDE")
	return override != "" && validateMemoryPath(override) != ""
}

// GetAgentMemoryDir returns the agent memory directory for a given agent type and scope.
func GetAgentMemoryDir(agentType string, scope AgentMemoryScope) string {
	return GetAgentMemoryDirForProject(agentType, scope, GetProjectRoot())
}

// GetAgentMemoryDirForProject resolves agent memory without relying on process
// CWD, allowing parent and worktree child engines to share one stable root.
func GetAgentMemoryDirForProject(agentType string, scope AgentMemoryScope, projectRoot string) string {
	dirName := sanitizeAgentType(agentType)
	root := GetAgentMemoryRootForProject(scope, projectRoot)
	if root == "" {
		root = GetAgentMemoryRootForProject(ScopeUser, projectRoot)
	}
	return filepath.Join(root, dirName) + string(filepath.Separator)
}

// GetAgentMemoryRootForProject returns the unsuffixed root for one persistence
// scope, used by snapshot containment checks.
func GetAgentMemoryRootForProject(scope AgentMemoryScope, projectRoot string) string {
	switch scope {
	case ScopeProject:
		return filepath.Join(resolveProjectRoot(projectRoot), ".eino-agent", "agent-memory")
	case ScopeLocal:
		return getLocalAgentMemoryRootForProject(projectRoot)
	case ScopeUser:
		return filepath.Join(GetMemoryBaseDir(), "agent-memory")
	default:
		return ""
	}
}

// AgentMemoryScope defines the persistence scope for agent memory.
type AgentMemoryScope string

const (
	ScopeUser    AgentMemoryScope = "user"
	ScopeProject AgentMemoryScope = "project"
	ScopeLocal   AgentMemoryScope = "local"
)

// IsAgentMemoryPath checks if a path is within any agent memory directory.
func IsAgentMemoryPath(absolutePath string) bool {
	normalized := filepath.Clean(absolutePath)
	memoryBase := GetMemoryBaseDir()
	if strings.HasPrefix(normalized, filepath.Join(memoryBase, "agent-memory")+string(filepath.Separator)) {
		return true
	}
	cwd, _ := os.Getwd()
	return strings.HasPrefix(normalized, filepath.Join(cwd, ".eino-agent", "agent-memory")+string(filepath.Separator))
}

func getLocalAgentMemoryRootForProject(projectRoot string) string {
	if dir := os.Getenv("EINO_AGENT_REMOTE_MEMORY_DIR"); dir != "" {
		root := resolveProjectRoot(projectRoot)
		return filepath.Join(dir, "projects", sanitizePath(root), "agent-memory-local")
	}
	return filepath.Join(resolveProjectRoot(projectRoot), ".eino-agent", "agent-memory-local")
}

func sanitizeAgentType(agentType string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(agentType) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	value := strings.Trim(b.String(), "-_")
	if value == "" {
		return "agent"
	}
	return value
}

// ParseAgentMemoryScope validates a custom-agent memory scope.
func ParseAgentMemoryScope(raw string) AgentMemoryScope {
	switch AgentMemoryScope(strings.ToLower(strings.TrimSpace(raw))) {
	case ScopeUser:
		return ScopeUser
	case ScopeProject:
		return ScopeProject
	case ScopeLocal:
		return ScopeLocal
	default:
		return ""
	}
}

func resolveProjectRoot(root string) string {
	if strings.TrimSpace(root) != "" {
		if abs, err := filepath.Abs(root); err == nil {
			if resolved, resolveErr := filepath.EvalSymlinks(abs); resolveErr == nil {
				return resolved
			}
			return abs
		}
		return filepath.Clean(root)
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return os.TempDir()
}

func sanitizePath(p string) string {
	p = filepath.Clean(p)
	p = strings.ReplaceAll(p, string(filepath.Separator), "_")
	p = strings.ReplaceAll(p, ":", "_")
	p = strings.ReplaceAll(p, " ", "_")
	return p
}

func validateMemoryPath(raw string) string {
	if raw == "" {
		return ""
	}
	normalized := filepath.Clean(raw)
	if !filepath.IsAbs(normalized) {
		return ""
	}
	if len(normalized) < 3 {
		return ""
	}
	if strings.Contains(normalized, "\x00") {
		return ""
	}
	return normalized + string(filepath.Separator)
}

func isEnvTruthy(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "1", "true", "yes":
		return true
	}
	return false
}

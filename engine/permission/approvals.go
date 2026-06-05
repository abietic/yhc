package permission

import (
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ApprovalKey identifies a specific tool invocation pattern that has been approved.
// For bash commands, CommandPattern holds the command prefix.
// For file operations, PathPattern holds the path or directory.
// Mirrors classifierApprovals.ts approval tracking structure.
type ApprovalKey struct {
	ToolName       string
	CommandPattern string // for bash commands — the command prefix
	PathPattern    string // for file operations — the path or directory
}

// ApprovalEntry records a single approval decision.
type ApprovalEntry struct {
	Key           ApprovalKey
	ApprovedAt    time.Time
	Reason        string // "user", "classifier", "rule"
	SessionScoped bool   // only valid for this session
}

// ApprovalTracker tracks which tool invocations have been approved for auto-mode.
// Thread-safe for concurrent access.
// Mirrors classifierApprovals.ts CLASSIFIER_APPROVALS map.
type ApprovalTracker struct {
	approvals map[string]*ApprovalEntry
	mu        sync.RWMutex
}

// NewApprovalTracker creates a new empty approval tracker.
func NewApprovalTracker() *ApprovalTracker {
	return &ApprovalTracker{
		approvals: make(map[string]*ApprovalEntry),
	}
}

// Approve records an approval for the given key.
func (t *ApprovalTracker) Approve(key ApprovalKey, reason string, sessionScoped bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	k := makeKey(key)
	t.approvals[k] = &ApprovalEntry{
		Key:           key,
		ApprovedAt:    time.Now(),
		Reason:        reason,
		SessionScoped: sessionScoped,
	}
}

// IsApproved checks if there's a matching approval for the given tool invocation.
// For bash commands: matches if the command starts with an approved command prefix.
// For file operations: matches if the path is under an approved directory.
func (t *ApprovalTracker) IsApproved(toolName string, command string, path string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()

	for _, entry := range t.approvals {
		if entry.Key.ToolName != toolName {
			continue
		}

		// For bash-style tools: match command prefix
		if entry.Key.CommandPattern != "" && command != "" {
			if matchCommandPrefix(entry.Key.CommandPattern, command) {
				return true
			}
		}

		// For file operation tools: match path or parent directory
		if entry.Key.PathPattern != "" && path != "" {
			if matchPathPattern(entry.Key.PathPattern, path) {
				return true
			}
		}

		// Exact tool-name-only approval (no command or path constraints)
		if entry.Key.CommandPattern == "" && entry.Key.PathPattern == "" {
			return true
		}
	}

	return false
}

// Revoke removes all approvals for the given tool name.
func (t *ApprovalTracker) Revoke(toolName string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for k, entry := range t.approvals {
		if entry.Key.ToolName == toolName {
			delete(t.approvals, k)
		}
	}
}

// RevokeAll clears all approvals.
func (t *ApprovalTracker) RevokeAll() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.approvals = make(map[string]*ApprovalEntry)
}

// Count returns the number of active approvals.
func (t *ApprovalTracker) Count() int {
	t.mu.RLock()
	defer t.mu.RUnlock()

	return len(t.approvals)
}

// List returns a snapshot of all current approvals.
func (t *ApprovalTracker) List() []ApprovalEntry {
	t.mu.RLock()
	defer t.mu.RUnlock()

	entries := make([]ApprovalEntry, 0, len(t.approvals))
	for _, entry := range t.approvals {
		entries = append(entries, *entry)
	}
	return entries
}

// makeKey creates a string key for map lookup from an ApprovalKey.
func makeKey(key ApprovalKey) string {
	// Use a separator unlikely to appear in tool names, commands, or paths.
	return key.ToolName + "\x00" + key.CommandPattern + "\x00" + key.PathPattern
}

// matchCommandPrefix returns true if the command starts with the given prefix.
// Matches either an exact match or a prefix followed by a space (i.e. the prefix
// is the command name and additional args follow).
func matchCommandPrefix(pattern string, command string) bool {
	if command == pattern {
		return true
	}
	return strings.HasPrefix(command, pattern+" ")
}

// matchPathPattern returns true if path is equal to or is a child of the pattern directory.
// Handles both exact file paths and parent directory matching.
func matchPathPattern(pattern string, path string) bool {
	// Clean both paths for consistent comparison.
	cleanPattern := filepath.Clean(pattern)
	cleanPath := filepath.Clean(path)

	// Exact match
	if cleanPath == cleanPattern {
		return true
	}

	// Parent directory match: path is under the pattern directory.
	// Ensure the pattern acts as a directory prefix with a separator.
	dir := cleanPattern
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return strings.HasPrefix(cleanPath, dir)
}

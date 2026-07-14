package permission

import (
	"encoding/json"
	"fmt"
	"os"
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
	ToolName         string
	CommandPattern   string // for bash commands — the command prefix
	PathPattern      string // for file operations — the path or directory
	InputFingerprint string // canonical JSON for tools without a path/command scope
	ExactCommand     bool
	ExactPath        bool
	RecursivePath    bool
}

// ApprovalEntry records a single approval decision.
type ApprovalEntry struct {
	Key           ApprovalKey
	ApprovedAt    time.Time
	Reason        string // "user", "classifier", "rule"
	SessionScoped bool   // only valid for one root-session lineage
	RootSessionID string // empty for persistent and legacy session approvals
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
	t.approve(key, reason, sessionScoped, "")
}

// ApproveForRootSession records an in-memory approval scoped to one explicit
// root-session lineage. Parent and child engines share the same root ID.
func (t *ApprovalTracker) ApproveForRootSession(key ApprovalKey, reason, rootSessionID string) {
	t.approve(key, reason, true, strings.TrimSpace(rootSessionID))
}

func (t *ApprovalTracker) approve(key ApprovalKey, reason string, sessionScoped bool, rootSessionID string) {
	if !key.IsScoped() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	k := makeKey(key, rootSessionID)
	t.approvals[k] = &ApprovalEntry{
		Key:           key,
		ApprovedAt:    time.Now(),
		Reason:        reason,
		SessionScoped: sessionScoped,
		RootSessionID: rootSessionID,
	}
}

// IsApproved checks if there's a matching approval for the given tool invocation.
// For bash commands: matches if the command starts with an approved command prefix.
// For file operations: matches if the path is under an approved directory.
func (t *ApprovalTracker) IsApproved(toolName, command, path string) bool {
	return t.IsApprovedInvocation(toolName, command, path, "")
}

// IsApprovedInvocation checks a complete, parameter-scoped tool invocation.
func (t *ApprovalTracker) IsApprovedInvocation(toolName, command, path, inputFingerprint string) bool {
	return t.isApprovedInvocation(toolName, command, path, inputFingerprint, "")
}

// IsApprovedInvocationForRootSession checks persistent approvals plus session
// approvals belonging to the given root-session lineage.
func (t *ApprovalTracker) IsApprovedInvocationForRootSession(toolName, command, path, inputFingerprint, rootSessionID string) bool {
	return t.isApprovedInvocation(toolName, command, path, inputFingerprint, strings.TrimSpace(rootSessionID))
}

func (t *ApprovalTracker) isApprovedInvocation(toolName, command, path, inputFingerprint, rootSessionID string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()

	for _, entry := range t.approvals {
		if entry.SessionScoped && entry.RootSessionID != rootSessionID {
			continue
		}
		if entry.Key.MatchesInvocation(toolName, command, path, inputFingerprint) {
			return true
		}
	}

	return false
}

// MatchesInvocation reports whether this approval key matches the given tool
// invocation. It matches only when the tool names are equal and one of the
// key's command, path, or fingerprint constraints is satisfied.
func (key ApprovalKey) MatchesInvocation(toolName, command, path, inputFingerprint string) bool {
	if key.ToolName != toolName {
		return false
	}

	// For bash-style tools: match command prefix
	if key.CommandPattern != "" && command != "" {
		if (key.ExactCommand && key.CommandPattern == command) ||
			(!key.ExactCommand && matchCommandPrefix(key.CommandPattern, command)) {
			return true
		}
	}

	// For file operation tools: match path or parent directory
	if key.PathPattern != "" && path != "" {
		if (key.RecursivePath && matchPathPattern(key.PathPattern, path)) ||
			(key.ExactPath && filepath.Clean(key.PathPattern) == filepath.Clean(path)) {
			return true
		}
	}

	if key.InputFingerprint != "" && key.InputFingerprint == inputFingerprint {
		return true
	}

	return false
}

// IsScoped reports whether the key constrains approval to invocation parameters.
func (key ApprovalKey) IsScoped() bool {
	return key.ToolName != "" && (key.CommandPattern != "" || key.PathPattern != "" || key.InputFingerprint != "")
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
func makeKey(key ApprovalKey, rootSessionID string) string {
	// Use a separator unlikely to appear in tool names, commands, or paths.
	return fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%t\x00%t\x00%t\x00%s", key.ToolName, key.CommandPattern, key.PathPattern, key.InputFingerprint, key.ExactCommand, key.ExactPath, key.RecursivePath, rootSessionID)
}

// persistedApproval is the JSON-serializable form of an approval entry.
type persistedApproval struct {
	ToolName         string `json:"tool_name"`
	CommandPattern   string `json:"command_pattern,omitempty"`
	PathPattern      string `json:"path_pattern,omitempty"`
	InputFingerprint string `json:"input_fingerprint,omitempty"`
	ExactCommand     bool   `json:"exact_command,omitempty"`
	ExactPath        bool   `json:"exact_path,omitempty"`
	RecursivePath    bool   `json:"recursive_path,omitempty"`
	ApprovedAt       string `json:"approved_at"`
	Reason           string `json:"reason"`
}

// SaveTo persists non-session-scoped approvals to a JSON file.
// Creates parent directories as needed.
// Mirrors classifierApprovals.ts persistence.
func (t *ApprovalTracker) SaveTo(path string) error {
	t.mu.RLock()
	var entries []persistedApproval
	for _, entry := range t.approvals {
		if entry.SessionScoped {
			continue
		}
		entries = append(entries, persistedApproval{
			ToolName:         entry.Key.ToolName,
			CommandPattern:   entry.Key.CommandPattern,
			PathPattern:      entry.Key.PathPattern,
			InputFingerprint: entry.Key.InputFingerprint,
			ExactCommand:     entry.Key.ExactCommand,
			ExactPath:        entry.Key.ExactPath,
			RecursivePath:    entry.Key.RecursivePath,
			ApprovedAt:       entry.ApprovedAt.Format(time.RFC3339),
			Reason:           entry.Reason,
		})
	}
	t.mu.RUnlock()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create approvals dir: %w", err)
	}

	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal approvals: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write approvals: %w", err)
	}
	return nil
}

// LoadFrom reads persisted approvals from a JSON file.
// Returns nil error if the file does not exist.
func (t *ApprovalTracker) LoadFrom(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read approvals: %w", err)
	}

	var entries []persistedApproval
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("parse approvals: %w", err)
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	for _, e := range entries {
		approvedAt, _ := time.Parse(time.RFC3339, e.ApprovedAt)
		key := ApprovalKey{
			ToolName:         e.ToolName,
			CommandPattern:   e.CommandPattern,
			PathPattern:      e.PathPattern,
			InputFingerprint: e.InputFingerprint,
			ExactCommand:     e.ExactCommand,
			ExactPath:        e.ExactPath,
			RecursivePath:    e.RecursivePath,
		}
		// Legacy path approvals were recursive and predate explicit scope flags.
		if key.PathPattern != "" && !key.ExactPath && !key.RecursivePath {
			key.RecursivePath = true
		}
		if !key.IsScoped() {
			continue
		}
		k := makeKey(key, "")
		t.approvals[k] = &ApprovalEntry{
			Key:        key,
			ApprovedAt: approvedAt,
			Reason:     e.Reason,
		}
	}
	return nil
}

// matchCommandPrefix returns true if the command starts with the given prefix.
// Matches either an exact match or a prefix followed by a space (i.e. the prefix
// is the command name and additional args follow).
func matchCommandPrefix(pattern, command string) bool {
	if command == pattern {
		return true
	}
	return strings.HasPrefix(command, pattern+" ")
}

// matchPathPattern returns true if path is equal to or is a child of the pattern directory.
// Handles both exact file paths and parent directory matching.
func matchPathPattern(pattern, path string) bool {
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

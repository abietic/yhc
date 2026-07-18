// Package session — branch.go implements session branching/forking.
// Creates a new session that starts from a specific point in an existing
// session's history. Mirrors the reference --fork-session behavior from
// sessionStorage.ts and sessionRestore.ts.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"github.com/abietic/yhc/engine/transcript"
)

// BranchOptions configures session branching behavior.
type BranchOptions struct {
	// SourceSessionID is the session to branch from.
	SourceSessionID string
	// MessageIndex is the number of messages to include from the source session
	// (1-based count: 5 means copy the first 5 messages).
	MessageIndex int
	// NewSessionID overrides the generated session ID for the branch.
	// When empty, a new UUID is generated.
	NewSessionID string
	// Dir is the session storage directory (same as used for listing/resume).
	Dir string
	// ProjectDir is the project directory for session storage path resolution.
	ProjectDir string
}

// BranchResult contains the results of a successful branch operation.
type BranchResult struct {
	// NewSessionID is the UUID of the newly created branch session.
	NewSessionID string
	// ParentSessionID is the source session that was branched from.
	ParentSessionID string
	// MessagesCopied is how many messages were copied into the branch.
	MessagesCopied int
	// TranscriptPath is the file path of the new session's transcript.
	TranscriptPath string
}

// BranchSession creates a new session branching from an existing session at a
// specific point in its conversation history. The new session receives a copy
// of the first `opts.MessageIndex` messages from the source session.
//
// The parent session is not modified. The new session records its parent via
// metadata (parent_session_id, branch_point).
//
// This operation is atomic: a crash during branching cannot leave a partial
// branch file on disk.
func BranchSession(opts BranchOptions) (*BranchResult, error) {
	if opts.SourceSessionID == "" {
		return nil, errors.New("source session ID must not be empty")
	}
	if opts.MessageIndex <= 0 {
		return nil, errors.New("message index must be positive")
	}

	// Determine the session storage directory.
	dir := opts.Dir
	if dir == "" {
		dir = GetSessionDir(opts.ProjectDir)
	}

	// Generate new session ID if not provided.
	newID := opts.NewSessionID
	if newID == "" {
		newID = uuid.New().String()
	}

	// Create the source recorder and branch using the transcript-level Branch.
	sourceRec := transcript.NewRecorder(opts.SourceSessionID, dir)
	sourcePath := sourceRec.Path()
	if sourcePath == "" {
		return nil, fmt.Errorf("cannot resolve source session path for %s", opts.SourceSessionID)
	}
	if _, err := os.Stat(sourcePath); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("source session %s does not exist", opts.SourceSessionID)
		}
		return nil, fmt.Errorf("stat source session: %w", err)
	}

	newRec, err := sourceRec.Branch(newID, opts.MessageIndex)
	if err != nil {
		return nil, fmt.Errorf("branch transcript: %w", err)
	}

	return &BranchResult{
		NewSessionID:    newID,
		ParentSessionID: opts.SourceSessionID,
		MessagesCopied:  opts.MessageIndex,
		TranscriptPath:  newRec.Path(),
	}, nil
}

// ListBranches finds all sessions that were branched from the given parent
// session ID by scanning session files for parent_session_id metadata.
// This is a lightweight scan that reads only the first few KB of each file.
func ListBranches(parentSessionID, dir string) ([]string, error) {
	if parentSessionID == "" {
		return nil, errors.New("parent session ID must not be empty")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read session dir: %w", err)
	}

	// The parent metadata pattern we're searching for.
	parentPattern := fmt.Sprintf(`"meta_key":"parent_session_id","meta_value":"%s"`, parentSessionID)
	parentPatternSpaced := fmt.Sprintf(`"meta_key": "parent_session_id", "meta_value": "%s"`, parentSessionID)

	var branches []string
	for _, entry := range entries {
		name := entry.Name()
		if filepath.Ext(name) != ".jsonl" {
			continue
		}
		sessionID := name[:len(name)-len(".jsonl")]
		if sessionID == parentSessionID {
			continue // Don't list the parent itself.
		}

		// Read a small portion of the file to check for parent metadata.
		path := filepath.Join(dir, name)
		data, err := readFileHead(path, 32*1024) // 32KB should cover metadata entries
		if err != nil {
			continue
		}
		content := string(data)
		if contains(content, parentPattern) || contains(content, parentPatternSpaced) {
			branches = append(branches, sessionID)
		}
	}

	return branches, nil
}

// SessionLineage holds the parent/child relationship information for a session.
type SessionLineage struct {
	// ParentSessionID is the session this was branched from (empty if root).
	ParentSessionID string
	// BranchPoint is the message index where the branch occurred.
	BranchPoint int
	// Children are session IDs that branched from this session.
	Children []string
	// IsLeaf is true if no other sessions have branched from this one.
	IsLeaf bool
	// CreatedAt is when this session was created.
	CreatedAt time.Time
}

// GetSessionLineage retrieves the lineage information for a session.
func GetSessionLineage(sessionID, dir string) (*SessionLineage, error) {
	if sessionID == "" {
		return nil, errors.New("session ID must not be empty")
	}

	rec := transcript.NewRecorder(sessionID, dir)
	result, err := rec.LoadFull()
	if err != nil {
		return nil, fmt.Errorf("load session: %w", err)
	}

	lineage := &SessionLineage{}

	// Extract parent info from metadata.
	for _, meta := range result.Metadata {
		switch meta.Key {
		case "parent_session_id":
			lineage.ParentSessionID = meta.Value
		case "branch_point":
			_, _ = fmt.Sscanf(meta.Value, "%d", &lineage.BranchPoint)
		}
		if lineage.CreatedAt.IsZero() {
			lineage.CreatedAt = meta.Timestamp
		}
	}

	// Find children (sessions that branched from this one).
	children, err := ListBranches(sessionID, dir)
	if err != nil {
		// Non-fatal: we can still return what we have.
		children = nil
	}
	lineage.Children = children
	lineage.IsLeaf = len(children) == 0

	return lineage, nil
}

// --- helpers ---

// readFileHead reads up to maxBytes from the beginning of a file.
func readFileHead(path string, maxBytes int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck

	buf := make([]byte, maxBytes)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return nil, err
	}
	return buf[:n], nil
}

// contains is a simple string-in-string check (avoids importing strings for one use).
func contains(s, substr string) bool {
	return len(substr) <= len(s) && (s == substr || len(s) > 0 && containsImpl(s, substr))
}

func containsImpl(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// PersistedPlanStateVersion is the latest additive Plan checkpoint schema.
// Older readers ignore the nested record while newer readers can normalize
// unsupported versions without treating an approval reference as authority.
const PersistedPlanStateVersion = 1

// PersistedPlanState is the durable, presentation-free Plan snapshot. It never
// contains callback handles, terminal approval decisions, or permission grants.
type PersistedPlanState struct {
	Version           int    `json:"version"`
	Phase             string `json:"phase"`
	PlanFileIdentity  string `json:"plan_file_identity"`
	ReturnMode        string `json:"return_mode"`
	ApprovalRequestID string `json:"approval_request_id,omitempty"`
	Revision          uint64 `json:"revision"`
}

// SessionMetadataFull holds extended metadata for a session including lineage info.
// This is persisted as metadata entries in the transcript JSONL.
type SessionMetadataFull struct {
	// SessionID is the unique identifier.
	SessionID string `json:"session_id"`
	// ParentSessionID is set when this session was branched from another.
	ParentSessionID string `json:"parent_session_id,omitempty"`
	ParentThreadID  string `json:"parent_thread_id,omitempty"`
	ParentAgentID   string `json:"parent_agent_id,omitempty"`
	// BranchPoint is the message index where the branch occurred.
	BranchPoint int `json:"branch_point,omitempty"`
	// Model is the model identifier used in this session.
	Model string `json:"model,omitempty"`
	// Provider is the model provider (e.g., "openai", "claude", "ark").
	Provider       string `json:"provider,omitempty"`
	ThreadID       string `json:"thread_id,omitempty"`
	AgentID        string `json:"agent_id,omitempty"`
	AgentName      string `json:"agent_name,omitempty"`
	AgentRole      string `json:"agent_role,omitempty"`
	Status         string `json:"status,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	// QueryKernelVersion pins one query-loop owner for the lifetime of this
	// session. Unknown versions must fail closed rather than reinterpret the
	// transcript through another kernel.
	QueryKernelVersion         string `json:"query_kernel_version,omitempty"`
	QueryKernelCanaryStage     string `json:"query_kernel_canary_stage,omitempty"`
	QueryKernelIncompatibility string `json:"query_kernel_incompatibility,omitempty"`
	// PlanState is additive and versioned independently from the outer session
	// metadata so older binaries continue to read the existing fields.
	PlanState      *PersistedPlanState `json:"plan_state,omitempty"`
	WorktreePath   string              `json:"worktree_path,omitempty"`
	WorktreeBranch string              `json:"worktree_branch,omitempty"`
	// AdditionalDirs restores the explicitly expanded working scope.
	AdditionalDirs []string `json:"additional_dirs,omitempty"`
	// AgentIDs identifies child Agent records associated with this session.
	AgentIDs []string `json:"agent_ids,omitempty"`
	// PendingRequestIDs are diagnostic references only. Resume must intersect
	// them with live runtime state and must never recreate requests from disk.
	PendingRequestIDs []string `json:"pending_request_ids,omitempty"`
	// RuntimeRevision identifies the runtime snapshot used by this checkpoint.
	RuntimeRevision uint64 `json:"runtime_revision,omitempty"`
	// CreatedAt is when the session was first created.
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt is the last modification time.
	UpdatedAt time.Time `json:"updated_at"`
	// MessageCount is the total number of messages in the session.
	MessageCount int `json:"message_count"`
	// TokenUsage is the approximate total token count.
	TokenUsage int `json:"token_usage,omitempty"`
	// IsLeaf indicates whether this session has any branches.
	IsLeaf bool `json:"is_leaf"`
	// GitBranch is the git branch at session creation time.
	GitBranch string `json:"git_branch,omitempty"`
	// CWD is the working directory at session creation time.
	CWD string `json:"cwd,omitempty"`
}

// WriteSessionMetadata persists full session metadata as a single JSON metadata
// entry in the transcript. This is called periodically (e.g., after each turn)
// to keep the metadata up to date.
func WriteSessionMetadata(rec *transcript.Recorder, meta *SessionMetadataFull) error {
	if rec == nil || meta == nil {
		return nil
	}

	data, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("marshal metadata: %w", err)
	}

	return rec.RecordMetadata("session_metadata_full", string(data))
}

// ReadSessionMetadataFull extracts the latest full metadata entry from a loaded transcript.
// Returns nil if no full metadata entry exists.
func ReadSessionMetadataFull(result *transcript.LoadResult) *SessionMetadataFull {
	if result == nil {
		return nil
	}

	// Find the last session_metadata_full entry (last-wins semantics).
	var lastValue string
	for _, meta := range result.Metadata {
		if meta.Key == "session_metadata_full" {
			lastValue = meta.Value
		}
	}
	if lastValue == "" {
		return nil
	}

	var full SessionMetadataFull
	if err := json.Unmarshal([]byte(lastValue), &full); err != nil {
		return nil
	}
	return &full
}

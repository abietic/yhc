// Package session — delete.go implements session deletion and cleanup.
// Removes session transcript files and associated metadata, handles lineage
// updates (parent leaf status), and supports bulk deletion by criteria.
package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	runtimeInputSidecarSuffix = ".runtime-inputs.json"
	projectGraphSidecarSuffix = ".project-graph-checkpoint.json"
)

// DeleteOptions configures how a session is deleted.
type DeleteOptions struct {
	// SessionID is the session to delete.
	SessionID string
	// Dir is the session storage directory. If empty, uses GetSessionDir with ProjectDir.
	Dir string
	// ProjectDir is used to resolve Dir when Dir is empty.
	ProjectDir string
}

// DeleteResult contains information about a completed deletion.
type DeleteResult struct {
	// SessionID is the ID of the deleted session.
	SessionID string
	// TranscriptRemoved is true if the transcript file was successfully removed.
	TranscriptRemoved bool
	// ParentUpdated is true if a parent session's leaf status was updated.
	ParentUpdated bool
	// BytesFreed is the size of the removed transcript file.
	BytesFreed int64
}

// DeleteSession removes a session's transcript file and updates lineage.
// If the session has a parent, the parent's leaf status is recalculated.
// If the session has children (branches), those children become orphaned
// (their parent_session_id still references the deleted session, but no error occurs).
//
// Returns an error if the session does not exist or cannot be removed.
func DeleteSession(opts DeleteOptions) (*DeleteResult, error) {
	if !isValidSessionFileID(opts.SessionID) {
		return nil, errors.New("invalid session ID")
	}

	dir := opts.Dir
	if dir == "" {
		dir = GetSessionDir(opts.ProjectDir)
	}

	transcriptPath, info, err := preflightSessionDelete(dir, opts.SessionID)
	if err != nil {
		return nil, err
	}

	bytesFreed := info.Size()

	// Check for parent session to potentially update leaf status.
	parentSessionID := ""
	headData, err := readFileHead(transcriptPath, 32*1024)
	if err == nil {
		parentSessionID = extractMetaValue(string(headData), "parent_session_id")
	}

	// Remove the transcript file.
	if err := os.Remove(transcriptPath); err != nil {
		return nil, fmt.Errorf("remove transcript: %w", err)
	}

	// Also remove any .tmp file that might exist from an interrupted operation.
	_ = os.Remove(transcriptPath + ".tmp")
	for _, suffix := range []string{
		runtimeInputSidecarSuffix,
		projectGraphSidecarSuffix,
	} {
		if removeErr := os.Remove(transcriptPath + suffix); removeErr != nil &&
			!errors.Is(removeErr, os.ErrNotExist) {
			return nil, fmt.Errorf(
				"remove session sidecar %q: %w",
				suffix,
				removeErr,
			)
		}
	}

	result := &DeleteResult{
		SessionID:         opts.SessionID,
		TranscriptRemoved: true,
		BytesFreed:        bytesFreed,
	}

	// If the deleted session had a parent, check if the parent should be marked as leaf.
	// A parent becomes a leaf if this was its only child branch.
	if parentSessionID != "" {
		remaining, err := ListBranches(parentSessionID, dir)
		if err == nil && len(remaining) == 0 {
			// Parent has no more children — it is now a leaf.
			// We don't rewrite the parent's metadata here since IsLeaf is derived
			// from ListBranches at read time. The lineage is consistent.
			result.ParentUpdated = true
		}
	}

	return result, nil
}

// preflightSessionDelete resolves the configured root before building any target
// paths and verifies every existing owned file before deletion starts.
func preflightSessionDelete(dir, sessionID string) (string, os.FileInfo, error) {
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", nil, fmt.Errorf("resolve session directory: %w", err)
	}
	resolvedDir, err = filepath.Abs(resolvedDir)
	if err != nil {
		return "", nil, fmt.Errorf("resolve session directory: %w", err)
	}

	transcriptPath := filepath.Join(resolvedDir, sessionID+".jsonl")
	targets := []struct {
		path        string
		description string
		required    bool
	}{
		{path: transcriptPath, description: "transcript", required: true},
		{path: transcriptPath + ".tmp", description: "sidecar \".tmp\""},
		{path: transcriptPath + runtimeInputSidecarSuffix, description: "sidecar \"" + runtimeInputSidecarSuffix + "\""},
		{path: transcriptPath + projectGraphSidecarSuffix, description: "sidecar \"" + projectGraphSidecarSuffix + "\""},
	}

	var transcriptInfo os.FileInfo
	for _, target := range targets {
		if !pathWithin(resolvedDir, target.path) {
			return "", nil, fmt.Errorf("session %s %s escapes session directory", sessionID, target.description)
		}

		info, err := os.Lstat(target.path)
		if errors.Is(err, os.ErrNotExist) && !target.required {
			continue
		}
		if err != nil {
			if target.required && errors.Is(err, os.ErrNotExist) {
				return "", nil, fmt.Errorf("session %s does not exist: %w", sessionID, err)
			}
			return "", nil, fmt.Errorf("preflight session %s: %w", target.description, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return "", nil, fmt.Errorf("preflight session %s is not a regular file", target.description)
		}
		if target.required {
			transcriptInfo = info
		}
	}

	return transcriptPath, transcriptInfo, nil
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// BulkDeleteOptions configures bulk session deletion.
type BulkDeleteOptions struct {
	// Dir is the session storage directory.
	Dir string
	// ProjectDir is used to resolve Dir when Dir is empty.
	ProjectDir string
	// OlderThan deletes sessions last modified before this time.
	OlderThan time.Time
	// GitBranch deletes sessions associated with this git branch.
	GitBranch string
	// Model deletes sessions that used this model (matched via metadata).
	Model string
}

// BulkDeleteResult contains results of a bulk delete operation.
type BulkDeleteResult struct {
	// Deleted is the list of successfully deleted session IDs.
	Deleted []string
	// Errors maps session IDs to errors encountered during deletion.
	Errors map[string]error
	// TotalBytesFreed is the sum of bytes freed across all deleted sessions.
	TotalBytesFreed int64
}

// BulkDeleteSessions deletes multiple sessions matching the given criteria.
// At least one filter criterion must be specified to prevent accidental deletion of all sessions.
// Returns partial results if some deletions fail.
func BulkDeleteSessions(opts BulkDeleteOptions) (*BulkDeleteResult, error) {
	if opts.OlderThan.IsZero() && opts.GitBranch == "" && opts.Model == "" {
		return nil, errors.New("at least one filter criterion must be specified for bulk delete")
	}

	dir := opts.Dir
	if dir == "" {
		dir = GetSessionDir(opts.ProjectDir)
	}

	// List all sessions to identify candidates.
	sessions, err := ListSessions(ListOptions{TranscriptDir: dir})
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}

	result := &BulkDeleteResult{
		Errors: make(map[string]error),
	}

	for _, sess := range sessions {
		if !matchesBulkDeleteCriteria(sess, opts) {
			continue
		}

		deleteResult, err := DeleteSession(DeleteOptions{
			SessionID: sess.SessionID,
			Dir:       dir,
		})
		if err != nil {
			result.Errors[sess.SessionID] = err
			continue
		}

		result.Deleted = append(result.Deleted, sess.SessionID)
		result.TotalBytesFreed += deleteResult.BytesFreed
	}

	return result, nil
}

// matchesBulkDeleteCriteria checks if a session matches the bulk delete criteria.
// All specified criteria are ANDed.
func matchesBulkDeleteCriteria(sess SessionInfo, opts BulkDeleteOptions) bool {
	if !opts.OlderThan.IsZero() {
		if !sess.LastModified.Before(opts.OlderThan) {
			return false
		}
	}

	if opts.GitBranch != "" {
		if sess.GitBranch != opts.GitBranch {
			return false
		}
	}

	if opts.Model != "" {
		// Model info may be in the summary or custom title for lite reads.
		// For a more accurate match, we'd need full metadata. For now, we
		// do a best-effort substring match on available fields.
		modelLower := strings.ToLower(opts.Model)
		if !strings.Contains(strings.ToLower(sess.Summary), modelLower) &&
			!strings.Contains(strings.ToLower(sess.CustomTitle), modelLower) {
			return false
		}
	}

	return true
}

package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

// ResumeSessionInfo resumes a row selected by the paginated picker. The M6.3
// restore contract applies the selected execution context before continuation.
func (e *QueryEngine) ResumeSessionInfo(ctx context.Context, info session.SessionInfo) (*session.ResumedSession, error) {
	if e == nil {
		return nil, fmt.Errorf("query engine is nil")
	}
	if strings.TrimSpace(info.SessionID) == "" {
		return nil, fmt.Errorf("session ID is required")
	}
	sourceDir := info.TranscriptDir
	if sourceDir == "" && info.TranscriptPath != "" {
		sourceDir = filepath.Dir(info.TranscriptPath)
	}
	if sourceDir == "" {
		sourceDir = e.config.TranscriptDir
	}
	return e.resumeSessionWithOptions(ctx, session.ResumeOptions{
		SessionID:        info.SessionID,
		SessionDir:       sourceDir,
		ProjectDir:       firstSessionValue(info.CWD, e.config.CWD),
		ValidateMessages: true,
	})
}

// ForkSessionInfo branches the complete selected transcript and resumes the
// new branch. It does not mutate the selected source session.
func (e *QueryEngine) ForkSessionInfo(ctx context.Context, info session.SessionInfo) (*session.ResumedSession, *session.BranchResult, error) {
	loaded, err := session.InspectFull(info)
	if err != nil {
		return nil, nil, fmt.Errorf("inspect fork source: %w", err)
	}
	if len(loaded.Messages) == 0 {
		return nil, nil, fmt.Errorf("cannot fork an empty session")
	}
	sourceDir := info.TranscriptDir
	if sourceDir == "" {
		sourceDir = filepath.Dir(info.TranscriptPath)
	}
	result, err := session.BranchSession(session.BranchOptions{
		SourceSessionID: info.SessionID,
		MessageIndex:    len(loaded.Messages),
		Dir:             sourceDir,
	})
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	if e != nil && e.config.Clock != nil {
		now = e.config.Clock()
	}
	branchName := "fork-" + now.UTC().Format("20060102-150405")
	recorder := transcript.NewRecorder(result.NewSessionID, sourceDir)
	_ = recorder.RecordMetadata("branch_name", branchName)
	_ = recorder.RecordMetadata("forked", "true")
	_ = recorder.Flush()
	_ = recorder.Close()
	child := info
	child.SessionID = result.NewSessionID
	child.ParentSessionID = info.SessionID
	child.BranchName = branchName
	child.TranscriptDir = sourceDir
	child.TranscriptPath = result.TranscriptPath
	resumed, err := e.ResumeSessionInfo(ctx, child)
	if err != nil {
		return nil, result, err
	}
	return resumed, result, nil
}

func canonicalSessionDirectory(value string) string {
	abs, err := filepath.Abs(value)
	if err != nil {
		return filepath.Clean(value)
	}
	if resolved, resolveErr := filepath.EvalSymlinks(abs); resolveErr == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

func firstSessionValue(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

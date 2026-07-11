package engine

import (
	"context"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/auth"
	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/session"
)

const sessionGitBranchTimeout = 500 * time.Millisecond

// persistSessionCheckpoint appends one self-contained execution-context
// checkpoint after the transcript message rewrite. It persists references to
// pending interactions, never their payloads.
func (e *QueryEngine) persistSessionCheckpoint(status string) error {
	return e.persistSessionCheckpointMessages(status, nil)
}

func (e *QueryEngine) persistSessionCheckpointMessages(status string, checkpointMessages []*schema.Message) error {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	if strings.TrimSpace(status) != "" {
		e.sessionStatus = strings.TrimSpace(status)
	}
	recorder := e.transcript
	messages := append([]*schema.Message(nil), checkpointMessages...)
	if checkpointMessages == nil {
		messages = append([]*schema.Message(nil), e.messages...)
	}
	meta := session.SessionMetadataFull{
		SessionID:       e.config.SessionID,
		ParentSessionID: e.config.ParentSessionID,
		ParentThreadID:  e.config.ParentThreadID,
		ParentAgentID:   e.config.ParentAgentID,
		Model:           e.config.Model,
		Provider:        auth.DetectProvider(e.config.Model),
		ThreadID:        e.config.ThreadID,
		AgentID:         e.config.AgentID,
		Status:          e.sessionStatus,
		PermissionMode:  string(e.config.PermissionMode),
		WorktreePath:    e.config.WorktreePath,
		WorktreeBranch:  e.config.WorktreeBranch,
		AdditionalDirs:  append([]string(nil), e.config.AdditionalDirs...),
		CreatedAt:       e.sessionStartedAt,
		UpdatedAt:       e.config.Clock().UTC(),
		MessageCount:    len(messages),
		TokenUsage:      compact.EstimateTokenCount(messages),
		IsLeaf:          true,
		GitBranch:       e.sessionGitBranch,
		CWD:             e.config.CWD,
	}
	runtimeState := e.runtimeState
	e.mu.Unlock()

	if recorder == nil {
		return nil
	}
	if runtimeState != nil {
		snapshot := runtimeState.Snapshot(meta.ThreadID)
		meta.RuntimeRevision = snapshot.Revision
		meta.AgentIDs = relatedSessionAgentIDs(snapshot, meta.SessionID)
		meta.PendingRequestIDs = relatedSessionRequestIDs(snapshot, meta.SessionID, meta.AgentIDs)
	}
	if err := session.WriteSessionMetadata(recorder, &meta); err != nil {
		return err
	}
	return recorder.Flush()
}

func relatedSessionAgentIDs(snapshot RuntimeSnapshot, sessionID string) []string {
	selected := make(map[string]struct{})
	changed := true
	for changed {
		changed = false
		for id, agent := range snapshot.Agents {
			_, parentSelected := selected[agent.ParentAgentID]
			if agent.ParentSessionID != sessionID && !parentSelected {
				continue
			}
			if _, exists := selected[id]; !exists {
				selected[id] = struct{}{}
				changed = true
			}
		}
	}
	out := make([]string, 0, len(selected))
	for id := range selected {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func relatedSessionRequestIDs(snapshot RuntimeSnapshot, sessionID string, agentIDs []string) []string {
	agents := make(map[string]struct{}, len(agentIDs))
	for _, id := range agentIDs {
		agents[id] = struct{}{}
	}
	requests := make(map[string]struct{})
	for _, thread := range snapshot.Threads {
		_, relatedAgent := agents[thread.AgentID]
		if thread.SessionID != sessionID && thread.ParentSessionID != sessionID && !relatedAgent {
			continue
		}
		for id := range thread.PendingInteractions {
			requests[id] = struct{}{}
		}
	}
	out := make([]string, 0, len(requests))
	for id := range requests {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func detectSessionGitBranch(cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), sessionGitBranchTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "rev-parse", "--abbrev-ref", "HEAD")
	command.Dir = cwd
	output, err := command.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

package engine

import (
	"context"
	"fmt"

	"github.com/abietic/yhc/engine/worktree"
)

// WorktreeLifecycleService returns the engine-owned durable lifecycle service.
// AgentRunner binding remains owned by P18.1.
func (e *QueryEngine) WorktreeLifecycleService() *worktree.Service {
	if e == nil {
		return nil
	}
	return e.worktreeLifecycle
}

func (e *QueryEngine) reduceWorktreeLifecycleTransition(
	_ context.Context,
	transition worktree.Transition,
) error {
	if e == nil {
		return fmt.Errorf("engine: worktree lifecycle service has no engine owner")
	}
	record := transition.Record
	identity, clock := e.runtimeIdentitySnapshot()
	parentIdentity := identity
	identity.SessionID = firstNonEmptyString(record.Owner.SessionID, identity.SessionID)
	identity.ThreadID = firstNonEmptyString(record.Owner.ThreadID, identity.ThreadID)
	identity.AgentID = record.Owner.ID
	identity.ParentSessionID = firstNonEmptyString(
		record.Owner.ParentSessionID,
		parentIdentity.SessionID,
	)
	identity.ParentThreadID = firstNonEmptyString(
		record.Owner.ParentThreadID,
		parentIdentity.ThreadID,
	)
	identity.ParentAgentID = record.Owner.ParentAgentID
	identity.ParentToolUseID = record.Owner.ParentToolUseID
	event := QueryEvent{
		Type: EventWorktreeLifecycle,
		WorktreeLifecycle: &WorktreeLifecycleEvent{
			RecordID:           record.ID,
			OwnerKind:          record.Owner.Kind,
			OwnerID:            record.Owner.ID,
			FromState:          transition.From,
			State:              record.State,
			RecordRevision:     record.Revision,
			RepositoryIdentity: record.RepositoryIdentity,
			RepoRoot:           record.RepoRoot,
			Path:               record.Path,
			Branch:             record.Branch,
			BaseCommit:         record.BaseCommit,
			LastErrorCategory:  record.LastErrorCategory,
			LastError:          record.LastError,
		},
	}
	event.CausationID = record.ID
	_, accepted := e.decorateRuntimeEventWithIdentity(
		fmt.Sprintf("worktree-%s-%d", record.ID, record.Revision),
		identity,
		clock,
		event,
	)
	if !accepted {
		return fmt.Errorf("engine: worktree lifecycle reducer rejected record %q", record.ID)
	}
	return nil
}

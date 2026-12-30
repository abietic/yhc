package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/worktree"
	"github.com/abietic/yhc/tools"
)

// WorktreeLifecycleService returns the engine-owned durable lifecycle service.
// AgentRunner binding remains owned by P18.1.
func (e *QueryEngine) WorktreeLifecycleService() *worktree.Service {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.worktrees.service
}

// WorktreeRecoveryWarnings returns bounded startup discovery diagnostics.
func (e *QueryEngine) WorktreeRecoveryWarnings() []string {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.worktreeRecoveryWarnings...)
}

// The ledger follows the project root, while a new agent worktree is based on
// its parent's execution directory. These may differ in an embedded session.
type sessionWorktreeBinding struct {
	service        *worktree.Service
	sourceDir      string
	ownerSessionID string
}

func (b sessionWorktreeBinding) bindExecutor(child *SubAgentExecutor) {
	child.bindAgentWorktreeRuntime(b.service, b.sourceDir, b.ownerSessionID)
}

func (e *QueryEngine) startSessionWorktree(mode queryEngineConstructionOptions) {
	e.bindSessionWorktree(e.config.MemoryProjectRoot, e.config.CWD, e.config.SessionID, nil)
	if !mode.administration && !mode.restoreStaging {
		e.refreshWorktreeRecovery(context.Background())
	}
}

func (e *QueryEngine) bindSessionWorktree(projectRoot, sourceDir, ownerSessionID string, replacement *SubAgentExecutor) {
	binding := sessionWorktreeBinding{
		service: worktree.NewService(worktree.ServiceConfig{
			ProjectRoot:    projectRoot,
			Clock:          e.config.Clock,
			TransitionSink: e.reduceWorktreeLifecycleTransition,
			RestoreSnapshot: func(record worktree.RecoveryRecord) error {
				e.mu.Lock()
				state := e.runtimeState
				e.mu.Unlock()
				return state.RestoreWorktreeSnapshots([]worktree.RecoveryRecord{record})
			},
		}),
		sourceDir:      sourceDir,
		ownerSessionID: ownerSessionID,
	}
	e.mu.Lock()
	e.worktrees = binding
	child, scope, owned := e.subagentExecutor, e.runnerScope, e.ownsRunnerScope
	e.mu.Unlock()
	if replacement != nil {
		e.installSubagent(replacement, &e.sessionWorkBinding)
		return
	}
	if child == nil {
		return
	}
	if owned && scope != nil {
		scope.Rebind(nil)
	}
	binding.bindExecutor(child)
	if owned && scope != nil {
		scope.Rebind(child)
	}
}

func (e *QueryEngine) refreshWorktreeRecovery(ctx context.Context) []string {
	warnings := e.restoreWorktreeRecoveryMetadata(ctx)
	e.mu.Lock()
	e.worktreeRecoveryWarnings = append([]string(nil), warnings...)
	e.mu.Unlock()
	return warnings
}

func (e *QueryEngine) restoreWorktreeRecoveryMetadata(
	ctx context.Context,
) []string {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	service := e.worktrees.service
	runtimeState := e.runtimeState
	e.mu.Unlock()
	if service == nil || runtimeState == nil {
		return nil
	}
	discovery, err := service.Discover(ctx)
	if err != nil {
		return []string{"worktree recovery discovery is unavailable: " + err.Error()}
	}
	warnings := make([]string, 0, len(discovery.Diagnostics))
	for _, diagnostic := range discovery.Diagnostics {
		recordID := strings.TrimSpace(diagnostic.RecordID)
		if recordID == "" {
			recordID = "unknown"
		}
		warnings = append(
			warnings,
			fmt.Sprintf(
				"worktree record %s was rejected during recovery: %s",
				recordID,
				diagnostic.Message,
			),
		)
	}
	if err := runtimeState.RestoreWorktreeSnapshots(
		discovery.Records,
	); err != nil {
		warnings = append(
			warnings,
			"worktree runtime projection is unavailable: "+err.Error(),
		)
	}
	return warnings
}

// RetryAgentWorktreeCleanup resolves immutable ownership from the durable Agent
// snapshot instead of accepting caller-supplied owner fields. A fork has a new
// session identity and therefore cannot clean the source Agent's worktree.
func (e *QueryEngine) RetryAgentWorktreeCleanup(
	ctx context.Context,
	agentID string,
) (worktree.Record, error) {
	if e == nil {
		return worktree.Record{}, errors.New(
			"engine: worktree cleanup service is unavailable",
		)
	}
	e.mu.Lock()
	runner := e.agentRunner
	binding := e.worktrees
	service := binding.service
	sessionID := e.config.SessionID
	e.mu.Unlock()
	if runner == nil || service == nil {
		return worktree.Record{}, errors.New(
			"engine: worktree cleanup service is unavailable",
		)
	}
	if binding.ownerSessionID != sessionID {
		return worktree.Record{}, errors.New("engine: worktree cleanup session is not active")
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return worktree.Record{}, errors.New(
			"engine: Agent ID is required for worktree cleanup",
		)
	}
	running, found := runner.GetAgentSnapshot(agentID)
	if !found {
		var err error
		running, err = runner.LoadPersistedAgentSnapshot(agentID)
		if err != nil {
			return worktree.Record{}, fmt.Errorf(
				"engine: load Agent %q cleanup metadata: %w",
				agentID,
				err,
			)
		}
	}
	if strings.TrimSpace(running.ParentSessionID) == "" ||
		running.ParentSessionID != sessionID {
		return worktree.Record{}, fmt.Errorf(
			"engine: Agent %q worktree belongs to session %q, not %q",
			agentID,
			running.ParentSessionID,
			sessionID,
		)
	}
	if running.Worktree == nil ||
		strings.TrimSpace(running.Worktree.RecordID) == "" {
		return worktree.Record{}, fmt.Errorf(
			"engine: Agent %q has no durable worktree record",
			agentID,
		)
	}
	owner := worktreeOwnerFromRunningAgent(running)
	record, err := service.RetryCleanup(
		ctx,
		running.Worktree.RecordID,
		owner,
	)
	if err != nil {
		return record, fmt.Errorf(
			"engine: retry Agent %q worktree cleanup: %w",
			agentID,
			err,
		)
	}
	return record, nil
}

func worktreeOwnerFromRunningAgent(
	running tools.RunningAgent,
) worktree.Owner {
	return worktree.Owner{
		Kind:            worktree.OwnerAgent,
		ID:              running.ID,
		SessionID:       running.SessionID,
		ThreadID:        running.ThreadID,
		ParentSessionID: running.ParentSessionID,
		ParentThreadID:  running.ParentThreadID,
		ParentAgentID:   running.ParentAgentID,
		ParentToolUseID: running.ToolUseID,
	}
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

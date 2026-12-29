package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
)

// ErrRestoreStagingTransition reports a lifecycle operation that would weaken
// ordinary persistence or reuse an already aborted staging owner.
var ErrRestoreStagingTransition = errors.New("restore staging transition rejected")

type restoreStagingState uint8

const (
	restoreStagingStateStaged restoreStagingState = iota
	restoreStagingStateCommitting
	restoreStagingStateCommitted
	restoreStagingStateAborted
)

type restoreStagingLifecycle struct {
	mu               sync.RWMutex
	state            restoreStagingState
	closeDecisionSet bool
	closePersistence bool
}

type restoreStagingActivation struct {
	// Once the native owners have published, only failed extension bindings
	// may be retried. Replaying a native owner could repeat durable effects.
	runtimePublished         bool
	result                   *session.ResumedSession
	sessionID                string
	threadID                 string
	metadata                 session.SessionMetadata
	turn                     restoredTurn
	rebind                   *preparedSessionRebind
	restoredGraphInterrupt   *projectGraphHITLRequest
	restoredPlanState        PlanState
	restoredPermissionMode   permission.Mode
	preserveLivePlanApproval bool
	staged                   bool
	persistGoalCheckpoint    bool
	workBinding              *preparedSessionWork
	executor                 *SubAgentExecutor
}

func newRestoreStagingLifecycle(enabled bool) *restoreStagingLifecycle {
	if !enabled {
		return nil
	}
	return &restoreStagingLifecycle{state: restoreStagingStateStaged}
}

func cloneRestoreSessionMetadata(metadata session.SessionMetadata) session.SessionMetadata {
	cloned := metadata
	cloned.AdditionalDirs = append([]string(nil), metadata.AdditionalDirs...)
	cloned.AgentIDs = append([]string(nil), metadata.AgentIDs...)
	cloned.PendingRequestIDs = append([]string(nil), metadata.PendingRequestIDs...)
	cloned.GoalState = clonePersistedGoalState(metadata.GoalState)
	cloned.GoalBinding = clonePersistedGoalBinding(metadata.GoalBinding)
	cloned.ModelBinding = metadata.ModelBinding.Clone()
	return cloned
}

func (e *QueryEngine) beginRestoreLifecycle() (bool, func(), error) {
	if e == nil || e.restoreStaging == nil {
		return false, func() {}, nil
	}
	lifecycle := e.restoreStaging
	lifecycle.mu.RLock()
	switch lifecycle.state {
	case restoreStagingStateStaged:
		e.mu.Lock()
		alreadyRestored := e.pendingRestoreActivation != nil
		e.mu.Unlock()
		if alreadyRestored {
			lifecycle.mu.RUnlock()
			return false, func() {}, fmt.Errorf(
				"%w: staging owner already restored a session",
				ErrRestoreStagingTransition,
			)
		}
		return true, lifecycle.mu.RUnlock, nil
	case restoreStagingStateCommitted:
		return false, lifecycle.mu.RUnlock, nil
	case restoreStagingStateCommitting:
		lifecycle.mu.RUnlock()
		return false, func() {}, fmt.Errorf(
			"%w: staging commit is incomplete and must be retried",
			ErrRestoreStagingTransition,
		)
	default:
		lifecycle.mu.RUnlock()
		return false, func() {}, fmt.Errorf(
			"%w: staging owner is aborted",
			ErrRestoreStagingTransition,
		)
	}
}

func (e *QueryEngine) closePersistenceForLifecycle() bool {
	if e == nil || e.restoreStaging == nil {
		return true
	}
	lifecycle := e.restoreStaging
	lifecycle.mu.Lock()
	defer lifecycle.mu.Unlock()
	if !lifecycle.closeDecisionSet {
		lifecycle.closeDecisionSet = true
		switch lifecycle.state {
		case restoreStagingStateStaged:
			lifecycle.state = restoreStagingStateAborted
			lifecycle.closePersistence = false
		case restoreStagingStateCommitting:
			// A commit attempt may have durably advanced one of several
			// monotonic recovery owners. Close performs no additional write;
			// the next process reconciles the remaining owner.
			lifecycle.state = restoreStagingStateAborted
			lifecycle.closePersistence = false
		case restoreStagingStateAborted:
			lifecycle.closePersistence = false
		case restoreStagingStateCommitted:
			lifecycle.closePersistence = true
		}
	}
	return lifecycle.closePersistence
}

// AbortRestoreStaging releases a pre-commit staging owner without invoking
// checkpoint persistence or transcript sync. Repeated aborts are harmless.
func (e *QueryEngine) AbortRestoreStaging() error {
	if e == nil || e.restoreStaging == nil {
		return fmt.Errorf(
			"%w: ordinary engine cannot abort persistence",
			ErrRestoreStagingTransition,
		)
	}
	lifecycle := e.restoreStaging
	lifecycle.mu.Lock()
	switch lifecycle.state {
	case restoreStagingStateCommitted:
		lifecycle.mu.Unlock()
		return fmt.Errorf(
			"%w: committed engine cannot abort persistence",
			ErrRestoreStagingTransition,
		)
	case restoreStagingStateAborted:
		lifecycle.mu.Unlock()
		e.closeWithPersistence(false)
		return nil
	case restoreStagingStateCommitting:
		lifecycle.mu.Unlock()
		return fmt.Errorf(
			"%w: staging commit has started; retry commit or close",
			ErrRestoreStagingTransition,
		)
	case restoreStagingStateStaged:
		lifecycle.state = restoreStagingStateAborted
		if !lifecycle.closeDecisionSet {
			lifecycle.closeDecisionSet = true
			lifecycle.closePersistence = false
		}
		e.mu.Lock()
		e.pendingRestoreActivation = nil
		e.mu.Unlock()
		lifecycle.mu.Unlock()
		e.closeWithPersistence(false)
		return nil
	default:
		lifecycle.mu.Unlock()
		return fmt.Errorf(
			"%w: unknown staging state",
			ErrRestoreStagingTransition,
		)
	}
}

// CommitRestoreStaging durably commits every prepared recovery owner, activates
// the already-restored runtime, and restores the ordinary QueryEngine.Close
// persistence contract. Once a prepared commit starts, failures are retry-only
// because separate monotonic durable owners cannot be truthfully rolled back
// as one write-free operation.
func (e *QueryEngine) CommitRestoreStaging() error {
	if e == nil || e.restoreStaging == nil {
		return fmt.Errorf(
			"%w: ordinary engine has no staging lifecycle",
			ErrRestoreStagingTransition,
		)
	}
	lifecycle := e.restoreStaging
	lifecycle.mu.Lock()
	defer lifecycle.mu.Unlock()
	switch lifecycle.state {
	case restoreStagingStateCommitted:
		return nil
	case restoreStagingStateAborted:
		return fmt.Errorf(
			"%w: aborted staging owner cannot commit",
			ErrRestoreStagingTransition,
		)
	case restoreStagingStateStaged:
	case restoreStagingStateCommitting:
		// Retry the idempotent owner commits below.
	default:
		return fmt.Errorf(
			"%w: unknown staging state",
			ErrRestoreStagingTransition,
		)
	}
	if lifecycle.closeDecisionSet {
		return fmt.Errorf(
			"%w: staging owner is closing",
			ErrRestoreStagingTransition,
		)
	}
	e.mu.Lock()
	activation := e.pendingRestoreActivation
	e.mu.Unlock()
	if activation == nil {
		return fmt.Errorf(
			"%w: no restored session is ready to commit",
			ErrRestoreStagingTransition,
		)
	}
	if activation.runtimePublished {
		return e.finishStagedProjectBindings(lifecycle, activation)
	}
	var applied *session.PersistedGoalState
	if lifecycle.state == restoreStagingStateCommitting {
		applied = persistedGoalState(e.goalService.snapshot())
	}
	releaseWriter, err := activation.rebind.inputs.holdSessionLease(e.GetTranscript())
	if err != nil {
		return fmt.Errorf("%w: acquire restored session: %w", ErrRestoreStagingTransition, err)
	}
	defer releaseWriter()
	if activation.rebind.mcp.prepared == nil && activation.rebind.mcp.config == nil && !e.administrationOnly {
		if err := e.prepareProjectMCP(activation.rebind.cwd, false, &activation.rebind.mcp); err != nil {
			return fmt.Errorf("%w: %w", ErrRestoreStagingTransition, err)
		}
	}
	if lifecycle.state == restoreStagingStateStaged {
		// Commit spans the transcript checkpoint and runtime-input recovery
		// ledger. They are separate monotonic durable owners, so a failed
		// attempt is retry-only rather than falsely abortable as write-free.
		lifecycle.state = restoreStagingStateCommitting
	}
	// Construction is passive until commit. Keep the idle target on retries;
	// runner publication waits for both the board and live plugins.
	if activation.executor == nil {
		child, err := e.constructSubagent(activation.rebind.cwd)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrRestoreStagingTransition, err)
		}
		activation.executor = child
	}
	if err := activation.rebind.inputs.commitRestoredInputs(e.GetTranscript(), activation.metadata.GoalState, applied); err != nil {
		return fmt.Errorf(
			"%w: commit runtime input recovery: %w",
			ErrRestoreStagingTransition,
			err,
		)
	}
	// The first reader after a crash may be a staged host. Compare against
	// the writer's view after graph settlement, before publishing the root.
	if activation.persistGoalCheckpoint || activation.turn.needsCheckpoint(activation.rebind.inputs.controls.status) {
		if err := e.persistRestoredCheckpoint(); err != nil {
			return fmt.Errorf(
				"%w: persist normalized session checkpoint: %w",
				ErrRestoreStagingTransition,
				err,
			)
		}
		activation.persistGoalCheckpoint = false
	}
	continuationWarnings, err := e.reconcileRestoredGoalContinuation(
		activation.rebind.inputs,
	)
	if err != nil {
		return fmt.Errorf(
			"%w: reconcile Goal continuation: %w",
			ErrRestoreStagingTransition,
			err,
		)
	}
	if activation.result != nil {
		activation.result.Warnings = append(
			activation.result.Warnings,
			continuationWarnings...,
		)
	}
	if err := e.commitStagedWork(activation.workBinding); err != nil {
		return fmt.Errorf(
			"%w: commit WorkBoard activation: %w",
			ErrRestoreStagingTransition,
			err,
		)
	}
	activation.rebind.memory.publish()
	if err := e.startProfileScope(queryEngineConstructionOptions{restoreStaging: true}); err != nil {
		return fmt.Errorf("%w: activate session plugins: %w", ErrRestoreStagingTransition, err)
	}
	e.planMu.Lock()
	e.activateResumedRuntime(context.Background(), activation)
	e.planMu.Unlock()
	activation.runtimePublished = true
	return e.finishStagedProjectBindings(lifecycle, activation)
}

// The caller holds lifecycle.mu across publication and the commit decision.
func (e *QueryEngine) finishStagedProjectBindings(lifecycle *restoreStagingLifecycle, activation *restoreStagingActivation) error {
	if err := e.profileScope.PublishSessionProject(e.profileSessionIdentity()); err != nil {
		return fmt.Errorf("%w: bind staged project: %w", ErrRestoreStagingTransition, err)
	}
	e.mu.Lock()
	e.pendingRestoreActivation = nil
	e.mu.Unlock()
	lifecycle.state = restoreStagingStateCommitted
	// Snapshot readers do not take lifecycle.mu. Publish the request only
	// after the last fallible binding, including on a successful retry.
	if request := activation.restoredGraphInterrupt; request != nil && !e.administrationOnly {
		e.reprojectProjectGraphInterrupt(*request)
	}
	return nil
}

func (e *QueryEngine) ensureRestoreStagingCommitted() error {
	if e == nil || e.restoreStaging == nil {
		return nil
	}
	lifecycle := e.restoreStaging
	lifecycle.mu.RLock()
	defer lifecycle.mu.RUnlock()
	switch lifecycle.state {
	case restoreStagingStateCommitted:
		return nil
	case restoreStagingStateStaged:
		return fmt.Errorf(
			"%w: staging owner is not committed",
			ErrRestoreStagingTransition,
		)
	case restoreStagingStateCommitting:
		return fmt.Errorf(
			"%w: staging commit is incomplete and must be retried",
			ErrRestoreStagingTransition,
		)
	default:
		return fmt.Errorf(
			"%w: staging owner is aborted",
			ErrRestoreStagingTransition,
		)
	}
}

func (e *QueryEngine) activateResumedRuntime(
	ctx context.Context,
	activation *restoreStagingActivation,
) {
	if e == nil || activation == nil {
		return
	}
	result := activation.result
	appendWarning := func(warning string) {
		if result != nil && warning != "" {
			result.Warnings = append(result.Warnings, warning)
		}
	}
	if !activation.preserveLivePlanApproval {
		if cancelled := e.permissionCoordinator.cancelPlanApprovals(
			e.permissionEngineID,
			activation.sessionID,
			activation.threadID,
		); cancelled > 0 {
			appendWarning(fmt.Sprintf(
				"cancelled %d live Plan approval(s) that could not survive session restore",
				cancelled,
			))
		}
	}
	e.mu.Lock()
	activation.rebind.identityLocked.publish()
	e.mu.Unlock()
	e.rebindPermissionRuntime(
		activation.rebind.cwd,
		activation.sessionID,
	)
	identity, _ := e.runtimeIdentitySnapshot()
	if err := e.runtimeState.restoreTurnSnapshot(identity, activation.turn, activation.metadata.LastActiveAt); err != nil {
		appendWarning("could not rebuild the runtime turn projection: " + err.Error())
	}
	if !activation.preserveLivePlanApproval {
		if err := e.runtimeState.restorePlanSnapshot(
			identity,
			activation.restoredPlanState,
			string(activation.restoredPermissionMode),
			activation.metadata.LastActiveAt,
		); err != nil {
			appendWarning(
				"could not rebuild the runtime Plan projection: " + err.Error(),
			)
		}
	}
	e.goalMu.Lock()
	restoredGoal := cloneGoalState(e.goalState)
	e.goalMu.Unlock()
	if err := e.runtimeState.restoreGoalSnapshot(
		identity,
		restoredGoal,
		activation.metadata.LastActiveAt,
	); err != nil {
		appendWarning(
			"could not rebuild the runtime Goal projection: " + err.Error(),
		)
	}
	if e.administrationOnly {
		return
	}
	if !activation.staged {
		activation.rebind.memory.publish()
		if err := e.activities.Rebind(e.sessionActivityInputs()); err != nil {
			appendWarning("could not rebind session activities: " + err.Error())
		}
	}
	if !activation.staged && activation.restoredGraphInterrupt != nil {
		e.reprojectProjectGraphInterrupt(*activation.restoredGraphInterrupt)
	}
	worktreeWarnings := activation.rebind.publishProject(ctx, e, activation.sessionID, activation.executor)
	if result != nil {
		result.Warnings = append(result.Warnings, worktreeWarnings...)
	}
	restoredAgents, agentWarnings := e.restoreSessionAgents(
		activation.sessionID,
		activation.threadID,
		activation.metadata,
	)
	if result != nil {
		result.RestoredAgents = restoredAgents
		result.Warnings = append(result.Warnings, agentWarnings...)
	}
	if !activation.staged {
		if err := e.profileScope.PublishSessionProject(e.profileSessionIdentity()); err != nil {
			appendWarning(err.Error())
		}
	}
}

package engine

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"github.com/abietic/yhc/engine/internal/filelease"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

var errGoalSnapshotChanged = errors.New("saved Goal changed. Reopen the session before continuing")

// Between the final checkpoint and dormant enqueue, the original turn still
// owns the ledger even though the decision and its graph are already gone.
// A competing restore must not checkpoint a pause or reject that cursor.
// Keep the lease across normalization, graph recovery and queue reconciliation.
func (c *RuntimeInputCoordinator) holdGoalLease(required bool) (func(), error) {
	if !required || c.path == "" {
		return func() {}, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return nil, err
	}
	if err := c.tryLedgerLeaseLocked(); err != nil {
		if errors.Is(err, filelease.ErrBusy) {
			return nil, errRuntimeInputChanged
		}
		return nil, err
	}
	lease := c.ledgerLease
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.ledgerLease == lease {
			c.releaseLedgerLeaseLocked()
		}
	}, nil
}

// The input ledger commits first. A failed Goal read or checkpoint must
// leave that recovery durable and retryable by the staging owner.
func (c *RuntimeInputCoordinator) commitRestoredInputs(
	recorder *transcript.Recorder, source, applied *session.PersistedGoalState,
) error {
	if err := c.commitDeferredRecovery(); err != nil {
		return err
	}
	if source == nil || c.path == "" {
		return nil
	}
	return verifyGoalSnapshot(recorder, source, applied)
}

// A budget edit can leave the input ledger unchanged. Compare the durable
// Goal as well as the ledger while the same lease still excludes other hosts.
func verifyGoalSnapshot(recorder *transcript.Recorder, source, applied *session.PersistedGoalState) error {
	loaded, err := recorder.LoadRefProjection()
	if err != nil {
		return err
	}
	var saved *session.PersistedGoalState
	if meta := session.ReadSessionMetadataFull(loaded); meta != nil {
		saved = meta.GoalState
	}
	// A staged retry may already have persisted its normalized Goal.
	if !reflect.DeepEqual(saved, source) && (applied == nil || !reflect.DeepEqual(saved, applied)) {
		return errGoalSnapshotChanged
	}
	return nil
}

// Goal controls hold planMu and goalMu through publication and retirement
// of any superseded cursor.
func (e *QueryEngine) guardGoalMutationLocked(c *RuntimeInputCoordinator) (func(), error) {
	release, err := c.holdGoalLease(true)
	if err != nil {
		return nil, err
	}
	if err := verifyGoalSnapshot(e.GetTranscript(), persistedGoalState(e.goalState), nil); err != nil {
		release()
		if errors.Is(err, errGoalSnapshotChanged) {
			e.blockRuntimeInput(c, err)
		}
		return nil, err
	}
	return release, nil
}

// A live request must not be reconciled as abandoned by another host.
// endPlanTurn releases the lease, including on failure or waiting_input.
// Caller holds planMu and goalMu.
func (e *QueryEngine) holdGoalTurnLocked(c *RuntimeInputCoordinator) error {
	release, err := e.guardGoalMutationLocked(c)
	if err != nil {
		return err
	}
	e.releaseGoalTurnLease = release
	return nil
}

// A permission decision starts a new query without beginTurn. Recheck
// before dispatch, even when a cold restore paused the original Goal.
func (e *QueryEngine) holdGoalForGraphResume(turnID string) error {
	e.planMu.Lock()
	defer e.planMu.Unlock()
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	if e.goalState == nil {
		return nil
	}
	if e.planActiveTurnID != turnID {
		return errRuntimeInputChanged
	}
	c, _, err := e.runtimeInputOwner()
	if err != nil {
		return err
	}
	return e.holdGoalTurnLocked(c)
}

// Restore has verified the source Goal and still owns its lease. The
// normalized copy can differ from the source until this write succeeds.
func (e *QueryEngine) persistRestoredCheckpoint() error {
	e.planMu.Lock()
	defer e.planMu.Unlock()
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	return e.persistSessionCheckpointMessagesLocked("", nil, e.goalState)
}

// Close already owns the input lease. Its optional checkpoint must not
// undo a Goal edit committed since this session was opened.
func (e *QueryEngine) persistClosingCheckpoint() {
	e.planMu.Lock()
	defer e.planMu.Unlock()
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	if (e.goalState != nil || e.goalCapabilityConfigured()) &&
		verifyGoalSnapshot(e.GetTranscript(), persistedGoalState(e.goalState), nil) != nil {
		return
	}
	_ = e.persistSessionCheckpointMessagesLocked("", nil, e.goalState)
}

package engine

import (
	"errors"
	"fmt"
)

// ErrToolExecutionUncertain means the previous process may have run some
// or all of a tool batch. The original session must not be retried in place.
var ErrToolExecutionUncertain = errors.New("tool execution outcome is uncertain")

var errGraphDispatchNotRecorded = errors.New("could not record project graph tool dispatch")

var errGraphDecisionUnbound = errors.New("saved permission decision does not match the active interrupt. Verify the batch before continuing in a fork or a new session")

func graphDecisionNeedsReview(item RuntimeItem) bool {
	return item.Kind == RuntimeItemPermissionDecision && item.PermissionDecision != nil &&
		(item.State == RuntimeItemDispatching || item.PermissionDecision.Version == 1)
}

func graphDecisionReviewError(item RuntimeItem) error {
	return graphBatchReviewError(item.PermissionDecision.RequestID)
}

func graphBatchReviewError(requestID string) error {
	return fmt.Errorf(
		"%w for the batch at request %q. Please verify the effects before continuing in a fork or a new session",
		ErrToolExecutionUncertain, requestID,
	)
}

// A crash can leave the next interrupt on disk before the previous decision
// settles. Do not publish an unanswerable prompt or rewrite the old claim.
// Both recovery paths call this before publishing the new coordinator.
func (c *RuntimeInputCoordinator) validateRestoredGraphDecision(checkpoint *projectGraphCheckpointStore) error {
	// The same interrupt can be approved again after a cancelled claim.
	// A rolled-back ledger must not revive the earlier approval.
	var retired uint64
	if saved := c.controls.interrupt; saved != nil {
		retired = saved.RetiredDecisionSequence
		if c.nextSequence < retired {
			return errGraphDecisionUnbound
		}
	}
	for _, item := range c.items {
		if item.Kind != RuntimeItemPermissionDecision {
			continue
		}
		active, ok := checkpoint.ActiveInterrupt()
		if !ok || item.Sequence <= retired || item.ID != projectGraphPermissionDecisionItemID(active) || item.PermissionDecision == nil ||
			validateProjectGraphResumeDecision(active, *item.PermissionDecision) != nil {
			return errGraphDecisionUnbound
		}
	}
	return nil
}

func (c *RuntimeInputCoordinator) graphDecisionInFlight(request projectGraphHITLRequest) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, reserved := c.submitting[projectGraphPermissionDecisionItemID(request)]
	return reserved
}

// Reserve the authoritative claim before invoking Compose. A stale or modified
// copy must not run the graph or settle another invocation's checkpoint.
func (e *QueryEngine) reserveGraphDecision(item RuntimeItem) error {
	if err := e.ensureRestoreStagingCommitted(); err != nil {
		return err
	}
	coordinator, _, err := e.runtimeInputOwner()
	if err != nil {
		return err
	}
	e.mu.Lock()
	checkpoint := e.projectGraphCheckpoint
	e.mu.Unlock()
	active, ok := checkpoint.ActiveInterrupt()
	if !ok || item.ID != projectGraphPermissionDecisionItemID(active) {
		return errors.New("project graph decision does not target the active interrupt")
	}
	if err := validateProjectGraphResumeDecision(active, *item.PermissionDecision); err != nil {
		return err
	}
	coordinator.mu.Lock()
	defer coordinator.mu.Unlock()
	current, ok := runtimeItemByID(coordinator.items, item.ID)
	_, submitting := coordinator.submitting[item.ID]
	if !ok || submitting || current.State != RuntimeItemProcessing || !runtimeItemsEqual(current, item) {
		return errors.New("project graph decision is not an available processing claim")
	}
	coordinator.submitting[item.ID] = struct{}{}
	return nil
}

// beginGraphDispatch is the last replay-safe boundary. No hook or tool in this
// batch may run until the exact decision has left the recoverable claim state.
func (c *RuntimeInputCoordinator) beginGraphDispatch(request projectGraphHITLRequest, decision RuntimePermissionDecision) error {
	if c == nil {
		return errors.New("project graph decision has no coordinator")
	}
	id := projectGraphPermissionDecisionItemID(request)
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, item := range c.items {
		if item.ID != id {
			continue
		}
		if _, reserved := c.submitting[id]; !reserved || item.State != RuntimeItemProcessing ||
			item.Kind != RuntimeItemPermissionDecision || item.PermissionDecision == nil ||
			!permissionInteractionResultsEqual(item.PermissionDecision.Result, decision.Result) {
			break
		}
		next := cloneRuntimeItems(c.items)
		next[i].State = RuntimeItemDispatching
		if err := c.persistLocked(next, c.nextSequence, c.revision+1); err != nil {
			return err
		}
		c.items = next
		c.revision++
		return nil
	}
	return errors.New("project graph decision lost its processing claim")
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/abietic/yhc/engine/internal/filelease"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

var (
	errGoalSnapshotChanged   = errors.New("saved Goal changed. Reopen the session before continuing")
	errSessionHistoryChanged = fmt.Errorf("%w. Reopen the session before continuing", transcript.ErrTranscriptRevisionChanged)
)

// IsSessionWriterConflict identifies a busy or stale session writer. Only the
// synchronous SubmitMessage result establishes rejection before dispatch.
// A conflict while settling an already running turn can follow side effects.
func IsSessionWriterConflict(err error) bool {
	return errors.Is(err, errRuntimeInputChanged) || errors.Is(err, errSessionHistoryChanged) ||
		errors.Is(err, errGoalSnapshotChanged)
}

// Runtime counters and timestamps can change on a passive reopen. Compare
// the saved outcome and the controls that determine how a turn can continue.
type savedSessionControls struct {
	status         string
	generation     int64
	interrupt      *session.PersistedGraphInterrupt
	permissionMode string
	plan           *session.PersistedPlanState
	model          string
	provider       string
	binding        *session.PersistedModelBinding
	additionalDirs []string
	worktree       string
	goalBinding    *session.PersistedGoalBinding
}

func sessionControls(meta *session.SessionMetadataFull) savedSessionControls {
	if meta == nil {
		return savedSessionControls{}
	}
	return savedSessionControls{
		status: meta.Status, generation: meta.AgentGeneration, interrupt: meta.GraphInterrupt,
		permissionMode: meta.PermissionMode, plan: meta.PlanState,
		model: meta.Model, provider: meta.Provider, binding: meta.ModelBinding,
		additionalDirs: meta.AdditionalDirs, worktree: meta.WorktreePath, goalBinding: meta.GoalBinding,
	}
}

// Session creation and AgentRunner publication span multiple writes outside
// the lifetime of a query's input coordinator.
func holdRecorderWriter(recorder *transcript.Recorder) (func(), error) {
	path := recorder.Path()
	if path == "" {
		return nil, errors.New("session transcript path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	lease, err := filelease.TryEmpty(path + filelease.RuntimeInputLockSuffix)
	if err != nil {
		return nil, err
	}
	return bindSessionWriter(recorder, lease, lease.Close)
}

// One lease covers admission through the last durable change. The queue can
// still be steered through this coordinator. A busy staged restore may retry
// before publication, but a changed ledger requires a new binding.
func (c *RuntimeInputCoordinator) holdSessionLease(recorder *transcript.Recorder) (func(), error) {
	if c.path == "" {
		return func() {}, nil
	}
	lease, err := c.acquireSessionLease()
	if err != nil {
		return nil, err
	}
	return bindSessionWriter(recorder, lease, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.ledgerLease == lease {
			c.releaseLedgerLeaseLocked()
		}
	})
}

func bindSessionWriter(recorder *transcript.Recorder, lease *filelease.EmptyLock, release func()) (func(), error) {
	unbind, err := recorder.BindSessionWriter(lease)
	if err != nil {
		release()
		return nil, err
	}
	return func() {
		unbind()
		release()
	}, nil
}

func (c *RuntimeInputCoordinator) acquireSessionLease() (*filelease.EmptyLock, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return nil, err
	}
	if err := c.tryLedgerLeaseLocked(); err != nil {
		if errors.Is(err, filelease.ErrBusy) {
			return nil, fmt.Errorf("%w: %w", errRuntimeInputChanged, filelease.ErrBusy)
		}
		return nil, err
	}
	return c.ledgerLease, nil
}

// A direct prompt, reset or first Goal can change the transcript without
// changing any queue item. Compare against the provider, not its JSONL cache.
// An absent Goal is also a snapshot: another host may have created one.
func (c *RuntimeInputCoordinator) verifySessionWriter(recorder *transcript.Recorder, source *session.PersistedGoalState) error {
	if c.path == "" {
		return nil
	}
	head, meta, err := session.ReadWriterView(recorder)
	if err != nil {
		return err
	}
	return c.checkWriterView(head, meta, source, nil)
}

func (c *RuntimeInputCoordinator) checkWriterView(head string, meta *session.SessionMetadataFull, source, applied *session.PersistedGoalState) error {
	var saved *session.PersistedGoalState
	if meta != nil {
		saved = meta.GoalState
	}
	// A staged retry may already have persisted its normalized Goal.
	if !reflect.DeepEqual(saved, source) && (applied == nil || !reflect.DeepEqual(saved, applied)) {
		return errGoalSnapshotChanged
	}
	if head != c.historyHead || !reflect.DeepEqual(sessionControls(meta), c.controls) {
		return errSessionHistoryChanged
	}
	return nil
}

func (c *RuntimeInputCoordinator) commitRestoredInputs(
	recorder *transcript.Recorder, source, applied *session.PersistedGoalState,
) error {
	// Recovery owns the first commit, including the stronger full-prefix
	// check for a graph settlement. A failed Goal read remains retryable.
	settling := c.graphRecovery != nil
	if err := c.commitDeferredRecovery(); err != nil {
		return err
	}
	if settling {
		c.controls.status = "interrupted"
		c.controls.interrupt = nil
	}
	if c.path == "" {
		return nil
	}
	loaded, err := recorder.LoadRefProjection()
	if err != nil {
		return err
	}
	return c.checkWriterView(loaded.HistoryHead(), session.ReadSessionMetadataFull(loaded), source, applied)
}

// Caller holds planMu and goalMu. Never hold c.mu across storage operations.
func (e *QueryEngine) guardSessionWriterLocked(c *RuntimeInputCoordinator) (func(), error) {
	recorder := e.GetTranscript()
	release, err := c.holdSessionLease(recorder)
	if err != nil {
		return nil, err
	}
	c.observeLocalWrite(recorder)
	if err := c.verifySessionWriter(recorder, persistedGoalState(e.goalState)); err != nil {
		release()
		if errors.Is(err, errGoalSnapshotChanged) || errors.Is(err, errSessionHistoryChanged) {
			e.blockRuntimeInput(c, err)
		}
		return nil, err
	}
	e.publishBootstrapTurn(c)
	return release, nil
}

// A host can seed or checkpoint its own history before the next turn.
// Reading another writer's projection never grants this authority.
func (c *RuntimeInputCoordinator) observeLocalWrite(recorder *transcript.Recorder) bool {
	head, tracked := recorder.LastHistoryWrite()
	if tracked && head != c.localHead {
		c.localHead, c.historyHead = head, head
	}
	return tracked
}

// Keep the lease through the model, tools, terminal transaction and any
// Goal continuation enqueue. endPlanTurn also releases it on waiting_input.
func (e *QueryEngine) holdSessionTurnLocked(c *RuntimeInputCoordinator) error {
	if e.releaseSessionTurnLease != nil {
		return nil
	}
	release, err := e.guardSessionWriterLocked(c)
	if err != nil {
		return err
	}
	recorder := e.GetTranscript()
	e.releaseSessionTurnLease = func() {
		defer release()
		if c.path == "" || c.observeLocalWrite(recorder) {
			return
		}
		if loaded, err := recorder.LoadRefProjection(); err == nil {
			c.historyHead = loaded.HistoryHead()
		} else {
			e.blockRuntimeInput(c, err)
		}
	}
	return nil
}

// A losing claimant can briefly own the ledger lock while it checks the
// winner's committed digest. Only retry acquiring a claimed turn's lease,
// never a claim, a revision mismatch or a write. Drop engine locks between
// attempts, and cap the total backoff at 63 ms.
func (e *QueryEngine) holdSubmittedTurn(ctx context.Context, turnID, claimedID string) error {
	err := e.holdSessionTurn(turnID)
	if claimedID == "" || ctx == nil {
		return err
	}
	for delay := time.Millisecond; delay <= 32*time.Millisecond; delay *= 2 {
		if !errors.Is(err, filelease.ErrBusy) || !errors.Is(err, errRuntimeInputChanged) {
			break
		}
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-time.After(delay):
		}
		err = e.holdSessionTurn(turnID)
	}
	return err
}

func (e *QueryEngine) holdSessionTurn(turnID string) error {
	e.planMu.Lock()
	defer e.planMu.Unlock()
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	if e.planActiveTurnID != turnID {
		return errRuntimeInputChanged
	}
	c, _, err := e.runtimeInputOwner()
	if err != nil {
		return err
	}
	return e.holdSessionTurnLocked(c)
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

// Close already owns the input lease. Skip its optional checkpoint when a
// different writer has advanced the saved session since this host opened it.
func (e *QueryEngine) persistClosingCheckpoint(c *RuntimeInputCoordinator) {
	e.planMu.Lock()
	defer e.planMu.Unlock()
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	if c.historyOnly || c.verifySessionWriter(e.GetTranscript(), persistedGoalState(e.goalState)) != nil {
		return
	}
	_ = e.persistSessionCheckpointMessagesLocked("", nil, e.goalState)
}

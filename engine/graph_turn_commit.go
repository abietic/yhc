package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

var errGraphTurnCommit = errors.New("could not confirm the final answer. Reopen the session before continuing")

type graphTurnAnswer struct {
	ctx         context.Context
	coordinator *RuntimeInputCoordinator
	decisionID  string
	messages    []*schema.Message
}

// The Goal owner prepares its candidate under the same input lock that
// retires the decision. No queue write can slip between these observations.
type goalGraphTerminal struct {
	current, next *goalState
	prepare       func(steering bool, revision uint64) error
}

// Keep only a prospective final answer out of the durable history. A new
// tool node, hook continuation or compact boundary still checkpoints normally.
func (c *RuntimeInputCoordinator) hasGraphResults(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.graphResults != nil && c.graphResults.DecisionID == id
}

// commitGraphAnswer is entered only after a successful traversal. Keep the
// normal plan -> Goal -> session sampling order. Never hold the session
// mutex across provider I/O. The coordinator owns the input lease until
// both publications have returned.
func (e *QueryEngine) commitGraphAnswer(
	turnID string, identity RuntimeEventEnvelope, answer *graphTurnAnswer,
) error {
	e.planMu.Lock()
	defer e.planMu.Unlock()
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	return e.commitGraphAnswerLocked(turnID, identity, answer, nil)
}

// Both callers hold planMu and goalMu. A Goal additionally owns its
// provider boundary and runtime sequence until the terminal pair is reduced.
func (e *QueryEngine) commitGraphAnswerLocked(
	turnID string, identity RuntimeEventEnvelope, answer *graphTurnAnswer, goal *goalGraphTerminal,
) (err error) {
	c, messages := answer.coordinator, answer.messages
	e.mu.Lock()
	checkpoint := e.projectGraphCheckpoint
	active := e.planActiveTurnID == turnID && e.inputCoordinator == c && e.inputCoordinatorErr == nil &&
		!e.promptRouteClosed && e.sessionRunState.sessionState != nil
	e.mu.Unlock()
	// Publish the outcome to the same binding before releasing the checkpoint
	// locks. A concurrent settings change or Close must never write the old
	// count over a confirmed answer or retry an unconfirmed preview.
	defer func() {
		if err == nil {
			return
		}
		err = fmt.Errorf("%w: %w", errGraphTurnCommit, err)
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.inputCoordinator == c && e.planActiveTurnID == turnID && e.inputCoordinatorErr == nil {
			e.inputCoordinatorErr = err
			n := len(messages) - 1
			e.messages = messages[:n:n]
		}
	}()
	if !active || checkpoint == nil {
		return errRuntimeInputChanged
	}
	recorder, completed, err := e.sessionCheckpointLocked(string(TerminalCompleted), messages, e.goalState, nil)
	if err != nil {
		return err
	}
	if recorder == nil || completed.SessionID != identity.SessionID || completed.ThreadID != identity.ThreadID ||
		completed.AgentID != identity.AgentID || completed.AgentGeneration != identity.AgentGeneration ||
		checkpoint.path != projectGraphCheckpointPath(recorder.Path()) {
		return errRuntimeInputChanged
	}
	err = c.commitGraphAnswer(answer, checkpoint, recorder, completed, goal)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.inputCoordinator != c || e.transcript != recorder || e.inputCoordinatorErr != nil {
		e.mu.Unlock()
		return errRuntimeInputChanged
	}
	e.messages = messages
	e.transcriptCheckpointRequired = false
	e.sessionStatus = completed.Status
	c.controls = sessionControls(completed)
	c.historyOnly = false
	e.mu.Unlock()
	e.clearContextModelDispatchBlock(messages)
	return nil
}

func (c *RuntimeInputCoordinator) commitGraphAnswer(
	answer *graphTurnAnswer, checkpoint *projectGraphCheckpointStore, recorder *transcript.Recorder,
	completed *session.SessionMetadataFull, goal *goalGraphTerminal,
) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, id, messages := answer.ctx, answer.decisionID, answer.messages
	receipt := c.graphResults
	item, ok := runtimeItemByID(c.items, id)
	_, reserved := c.submitting[id]
	if !ok || !reserved || receipt == nil || receipt.Digest == "" || receipt.DecisionID != id ||
		receipt.digest(item) != receipt.Digest || !runtimeScopesEqual(item.Scope, c.scope) ||
		c.path != RuntimeInputPersistencePath(recorder.Path()) {
		return errRuntimeInputChanged
	}
	if err := c.checkLedgerLocked(); err != nil {
		return err
	}
	loaded, err := recorder.LoadRefProjection()
	if err != nil {
		return err
	}
	proof := graphResultRecovery{item: item, receipt: receipt}
	meta := session.ReadSessionMetadataFull(loaded)
	if len(loaded.Corruptions) != 0 || loaded.Revision == "" || len(loaded.Messages)+1 != len(messages) ||
		!proof.matches(checkpoint, meta) || meta.MessageCount != len(loaded.Messages) ||
		meta.AgentGeneration != completed.AgentGeneration || !proof.matches(checkpoint, completed) ||
		!receipt.matchesHistory(messages[:len(messages)-1], recorder.LatestMessageEntryIdentity) ||
		!receipt.matchesHistory(loaded.Messages, graphProjectionLookup(loaded)) {
		return graphDecisionReviewError(item)
	}
	// Reopen the sidecar too. A stale in-memory envelope cannot authorize
	// deletion of a different generation of the graph.
	checkBinding := func() error {
		if err := c.checkLedgerLocked(); err != nil {
			return err
		}
		current, err := newProjectGraphCheckpointStore(checkpoint.path, item.Scope, checkpoint.clock)
		if err != nil {
			return err
		}
		if !proof.matches(current, meta) || current.graphResultBinding() != receipt.Checkpoint {
			return graphDecisionReviewError(item)
		}
		return nil
	}
	if err := checkBinding(); err != nil {
		return err
	}
	if goal != nil {
		if c.revision == math.MaxUint64 || !reflect.DeepEqual(meta.GoalState, completed.GoalState) {
			return errRuntimeInputChanged
		}
		if _, err := inspectGoalUsageLedger(goal.current, loaded); err != nil {
			return fmt.Errorf("verify Goal usage before terminal: %w", err)
		}
		// Settle removes exactly this decision in one ledger revision.
		// The subsequent dormant enqueue is a separate, retryable write.
		if err := goal.prepare(hasPendingGoalSteering(c.items), c.revision+1); err != nil {
			return err
		}
		completed.GoalState = persistedGoalState(goal.next)
	}
	completed.GraphInterrupt = nil
	completed.PendingRequestIDs = proof.withoutRequest(completed.PendingRequestIDs)
	marker := *meta
	marker.GraphInterrupt = nil
	marker.PendingRequestIDs = proof.withoutRequest(marker.PendingRequestIDs)
	marker.Status = "interrupted"
	marker.GraphResultSettlement = receipt.Digest
	settlement, err := marker.TranscriptMetadata()
	if err != nil {
		return err
	}
	final, err := completed.TranscriptMetadata()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return recorder.CommitTurn(transcript.TurnCommit{
		Revision: loaded.Revision, Settlement: *settlement, Assistant: messages[len(messages)-1], Completed: *final,
		Retire: func() error {
			if err := checkBinding(); err != nil {
				return err
			}
			if err := checkpoint.Delete(ctx, checkpoint.checkpointID); err != nil {
				return fmt.Errorf("delete completed project graph checkpoint: %w", err)
			}
			if err := c.settleLocked(map[string]struct{}{id: {}}); err != nil {
				return fmt.Errorf("settle project graph decision: %w", err)
			}
			return nil
		},
	})
}

// Ref projections do not mutate the active recorder's pointer bindings. Use
// the record identities from this exact read, never the live message pointers.
func graphProjectionLookup(loaded *transcript.LoadResult) graphEntryLookup {
	entries := make(map[*schema.Message]transcript.MessageEntryIdentity)
	for _, entry := range loaded.Entries {
		if entry.Message != nil && entry.Message.Role == schema.Tool {
			entries[entry.Message] = transcript.MessageEntryIdentity{Record: entry.Identity}
		}
		for i, message := range entry.Messages {
			if message != nil && message.Role == schema.Tool {
				entries[message] = transcript.MessageEntryIdentity{Record: entry.Identity, Index: i}
			}
		}
	}
	return func(message *schema.Message) (transcript.MessageEntryIdentity, bool) {
		id, ok := entries[message]
		return id, ok
	}
}

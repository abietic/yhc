package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// turnEventEmitter serializes all event sources for one SubmitMessage call.
// Query-loop, hook, command, permission, and terminal events therefore share
// one sequence and one runtime reducer path.
type turnEventEmitter struct {
	engine *QueryEngine
	ctx    context.Context
	events chan<- QueryEvent
	turnID string
	// identity is frozen when SubmitMessage starts. Session-changing commands
	// may update the engine for the next turn, but the current command/result
	// turn must still terminate on its source thread.
	identity RuntimeEventEnvelope
	clock    func() time.Time

	mu     sync.Mutex
	closed bool
	// Installed by the owner of an admitted turn before handing the emitter
	// to producers. Held through the last durable write and reduction.
	release func()
}

func newTurnEventEmitter(ctx context.Context, engine *QueryEngine, events chan<- QueryEvent, turnID string) *turnEventEmitter {
	if ctx == nil {
		ctx = context.Background()
	}
	identity, clock := engine.runtimeIdentitySnapshot()
	return &turnEventEmitter{
		engine:   engine,
		ctx:      ctx,
		events:   events,
		turnID:   turnID,
		identity: identity,
		clock:    clock,
	}
}

func (e *turnEventEmitter) ownsGoalTurn() bool {
	return e.identity.GoalID != "" &&
		e.identity.SessionID == e.identity.GoalRootSessionID &&
		e.identity.ThreadID == e.identity.GoalRootThreadID &&
		e.identity.AgentID == e.identity.GoalRootAgentID
}

// Emit decorates and reduces an event before publishing it. Interactive and
// terminal events use lossless delivery. Replaceable tool progress can skip
// publication when the subscriber queue fills.
func (e *turnEventEmitter) Emit(evt QueryEvent) bool {
	if e == nil || e.engine == nil || e.events == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false
	}
	ownsGoalTurn := e.ownsGoalTurn()
	if evt.Type == EventPermissionRequest &&
		evt.PermissionRequest != nil &&
		ownsGoalTurn {
		waitEvent, changed, err := e.engine.goalService.pauseTurnFor(
			"permission:"+evt.PermissionRequest.ToolUseID,
			GoalLifecyclePermissionWaiting,
			e.clock().UTC(),
		)
		if err != nil {
			e.engine.recordRuntimeStateError(err)
		} else if changed {
			_, _, _ = e.reduceAndPublishLocked(waitEvent)
		}
	}
	if evt.Type == EventTerminal && evt.TerminalInfo != nil {
		end := decideTurnEnd(*evt.TerminalInfo, ownsGoalTurn)
		end = e.checkpointTerminal(end, string(end.terminal.Reason))
		delivered, _ := e.publishTurnEndLocked(end, nil)
		return delivered
	}
	decorated, reducerAccepted, delivered := e.reduceAndPublishLocked(evt)
	if reducerAccepted {
		derived := e.engine.deriveSubagentProgressEvent(evt)
		if derived != nil {
			_, _, _ = e.reduceAndPublishLocked(*derived)
		}
	}
	if reducerAccepted &&
		evt.Type == EventPermissionResolved &&
		evt.PermissionResolved != nil &&
		ownsGoalTurn {
		resumeEvent, changed, err := e.engine.goalService.resumeTurnFor(
			"permission:"+evt.PermissionResolved.ToolUseID,
			GoalLifecyclePermissionResumed,
			decorated.Timestamp,
		)
		if err != nil {
			e.engine.recordRuntimeStateError(err)
		} else if changed {
			_, _, _ = e.reduceAndPublishLocked(resumeEvent)
		}
	}
	return delivered
}

// Command admission still excludes a second session switch. After a switch
// checkpoint the target with its own status, keeping the writer check and
// failure handling even though the terminal belongs to the source.
func (e *turnEventEmitter) checkpointCommand(terminal Terminal) turnEndDecision {
	end := decideTurnEnd(terminal, false)
	e.engine.mu.Lock()
	same := e.identity.SessionID == e.engine.config.SessionID && e.identity.ThreadID == e.engine.config.ThreadID
	graph := e.engine.projectGraphCheckpoint
	e.engine.mu.Unlock()
	status := ""
	if same {
		_, waiting := graph.ActiveInterrupt()
		status = string(end.commandOutcome(waiting))
	}
	return e.checkpointTerminal(end, status)
}

func (e *turnEventEmitter) checkpointTerminal(end turnEndDecision, status string) turnEndDecision {
	if !end.commitGoal && end.terminal.Reason != TerminalPersistenceError {
		if err := e.engine.persistSessionCheckpoint(status); err != nil {
			return end.persistenceFailure(fmt.Errorf("persist terminal session checkpoint: %w", err))
		}
	}
	return end
}

// publishTurnEnd follows the session or graph write. Only a pending Goal
// transaction may still write. Return true only for a published success.
func (e *turnEventEmitter) publishTurnEnd(end turnEndDecision, answer *graphTurnAnswer) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false
	}
	_, completed := e.publishTurnEndLocked(end, answer)
	return completed
}

func (e *turnEventEmitter) publishTurnEndLocked(end turnEndDecision, answer *graphTurnAnswer) (delivered, completed bool) {
	e.closed = true
	evt := QueryEvent{Type: EventTerminal, TerminalInfo: &end.terminal}
	if !end.commitGoal {
		_, _, delivered = e.reduceAndPublishLocked(evt)
		return delivered, delivered && end.status == RuntimeThreadCompleted
	}
	events, err := e.engine.commitGoalTerminalEvents(e.turnID, e.identity, e.clock, evt, answer)
	if err != nil {
		if answer != nil {
			e.engine.blockRuntimeInput(answer.coordinator, fmt.Errorf("%w: %w", errGraphTurnCommit, err))
		}
		e.engine.goalService.abandonTurn(e.identity.GoalTurnID)
		failure := end.persistenceFailure(fmt.Errorf("commit Goal terminal boundary: %w", err))
		_, _, delivered = e.reduceAndPublishLocked(QueryEvent{Type: EventTerminal, TerminalInfo: &failure.terminal})
		return delivered, false
	}
	// The transaction has already reduced these ordered events.
	e.engine.recordExecutionTurnEvent(events[len(events)-1])
	for _, event := range events {
		e.sendLosslessLocked(event)
	}
	return true, end.status == RuntimeThreadCompleted
}

func (e *turnEventEmitter) reduceAndPublishLocked(evt QueryEvent) (QueryEvent, bool, bool) {
	var reducerAccepted bool
	evt, reducerAccepted = e.engine.decorateRuntimeEventWithIdentity(
		e.turnID,
		e.identity,
		e.clock,
		evt,
	)
	if !reducerAccepted {
		return evt, false, false
	}
	e.engine.recordExecutionTurnEvent(evt)
	// Tool progress is a replacement snapshot, including the final preview.
	// Leave room for tool output capture and result settlement under pressure.
	// Canonical start, input, and terminal facts stay on the lossless path.
	if (evt.Type == EventCanonicalProjection && evt.CanonicalProjection != nil &&
		evt.CanonicalProjection.Kind == CanonicalProjectionToolProgress) ||
		(evt.Type == EventToolProgress && evt.ToolProgress != nil) {
		select {
		case e.events <- evt:
			return evt, true, true
		default:
			return evt, true, false
		}
	}
	if IsLosslessRuntimeEvent(evt.Type) {
		e.sendLosslessLocked(evt)
		return evt, true, true
	}
	select {
	case e.events <- evt:
		return evt, true, true
	case <-e.ctx.Done():
		return evt, true, false
	}
}

// A consumer can submit its next turn as soon as it sees the terminal.
// Goal aftercare still precedes it, and a slow notification cannot hold
// admission or the session writer past this point.
func (e *turnEventEmitter) sendLosslessLocked(evt QueryEvent) {
	if evt.Type == EventTerminal {
		e.releaseLocked()
	}
	e.events <- evt
}

func (e *turnEventEmitter) releaseLocked() {
	if release := e.release; release != nil {
		e.release = nil
		release()
	}
}

// BindGoal freezes exact root Goal attribution for this already-admitted
// turn. It must run before the first turn event is emitted.
func (e *turnEventEmitter) BindGoal(identity *goalExecutionIdentity) {
	if e == nil || identity == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	identity.decorate(&e.identity)
}

func (e *turnEventEmitter) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	e.releaseLocked()
}

func (e *QueryEngine) decorateRuntimeEvent(turnID string, evt QueryEvent) QueryEvent {
	identity, clock := e.runtimeIdentitySnapshot()
	decorated, _ := e.decorateRuntimeEventWithIdentity(
		turnID,
		identity,
		clock,
		evt,
	)
	return decorated
}

func (e *QueryEngine) runtimeIdentitySnapshot() (RuntimeEventEnvelope, func() time.Time) {
	e.mu.Lock()
	identity := RuntimeEventEnvelope{
		SessionID:       e.config.SessionID,
		ThreadID:        e.config.ThreadID,
		AgentID:         e.config.AgentID,
		ParentSessionID: e.config.ParentSessionID,
		ParentThreadID:  e.config.ParentThreadID,
		ParentAgentID:   e.config.ParentAgentID,
		ParentToolUseID: e.config.ParentToolUseID,
		AgentGeneration: e.config.AgentGeneration,
	}
	if e.config.goalBinding != nil {
		e.config.goalBinding.decorate(&identity)
	}
	clock := e.config.Clock
	e.mu.Unlock()
	return identity, clock
}

func (e *QueryEngine) recordRuntimeStateError(err error) {
	if e == nil || err == nil {
		return
	}
	e.runtimeMu.Lock()
	if e.runtimeStateErr == nil {
		e.runtimeStateErr = err
	}
	e.runtimeMu.Unlock()
}

func (e *QueryEngine) decorateRuntimeEventWithIdentity(
	turnID string,
	identity RuntimeEventEnvelope,
	clock func() time.Time,
	evt QueryEvent,
) (QueryEvent, bool) {
	e.runtimeMu.Lock()
	defer e.runtimeMu.Unlock()
	decorated, err := e.decorateRuntimeEventWithIdentityLocked(
		turnID,
		identity,
		clock,
		evt,
	)
	return decorated, err == nil
}

func (e *QueryEngine) decorateRuntimeEventWithIdentityLocked(
	turnID string,
	identity RuntimeEventEnvelope,
	clock func() time.Time,
	evt QueryEvent,
) (QueryEvent, error) {
	sequence := e.runtimeSequences[identity.ThreadID]
	if e.runtimeState != nil {
		// A shared child QueryEngine can advance the same thread between
		// lifecycle transitions emitted by this engine-owned service.
		if shared := e.runtimeState.LastSequence(identity.ThreadID); shared > sequence {
			sequence = shared
		}
	}
	sequence++

	causationID := strings.TrimSpace(evt.CausationID)
	if causationID == "" {
		causationID = runtimeEventCausationID(evt)
	}
	if causationID == "" {
		causationID = identity.ParentToolUseID
	}

	identity.TurnID = turnID
	identity.Sequence = sequence
	identity.Timestamp = clock().UTC()
	identity.CausationID = causationID
	evt.RuntimeEventEnvelope = identity
	if e.runtimeState != nil {
		if err := e.runtimeState.Apply(evt); err != nil {
			if e.runtimeStateErr == nil {
				e.runtimeStateErr = err
			}
			return evt, err
		}
	}
	e.runtimeSequences[identity.ThreadID] = sequence
	return evt, nil
}

func runtimeEventCausationID(evt QueryEvent) string {
	_, toolUseID := runtimeEventToolIdentity(evt)
	if toolUseID != "" {
		return toolUseID
	}
	switch {
	case evt.TaskProgress != nil && evt.TaskProgress.TaskID != "":
		return evt.TaskProgress.TaskID
	case evt.TaskLifecycle != nil && evt.TaskLifecycle.TaskID != "":
		return evt.TaskLifecycle.TaskID
	case evt.CommandLifecycle != nil:
		return evt.CommandLifecycle.CommandUUID
	case evt.CommandResult != nil:
		return "command:" + evt.CommandResult.Command
	case evt.HookResponse != nil:
		return evt.HookResponse.HookID
	case evt.ToolUseSummary != nil:
		return evt.ToolUseSummary.UUID
	case evt.PlanStateTransition != nil:
		return evt.PlanStateTransition.RequestID
	case evt.GoalLifecycle != nil:
		return fmt.Sprintf(
			"goal:%s:%d",
			evt.GoalLifecycle.Goal.GoalID,
			evt.GoalLifecycle.Goal.Revision,
		)
	case evt.WorktreeLifecycle != nil:
		return evt.WorktreeLifecycle.RecordID
	case evt.ModelAttempt != nil &&
		evt.ModelAttempt.AttemptID != "":
		return evt.ModelAttempt.AttemptID
	case evt.TombstoneUUID != "":
		return evt.TombstoneUUID
	default:
		return ""
	}
}

// RuntimeSnapshot returns the canonical engine-owned runtime read model.
func (e *QueryEngine) RuntimeSnapshot() RuntimeSnapshot {
	if e == nil {
		return RuntimeSnapshot{Threads: map[string]RuntimeThreadSnapshot{}, Agents: map[string]RuntimeAgentSnapshot{}, Tasks: map[string]RuntimeTaskSnapshot{}, Worktrees: map[string]RuntimeWorktreeSnapshot{}}
	}
	e.mu.Lock()
	threadID := e.config.ThreadID
	e.mu.Unlock()
	return e.runtimeState.Snapshot(threadID)
}

// RuntimeThreadTiming returns one thread's engine-owned cumulative active
// execution time across turns.
func (e *QueryEngine) RuntimeThreadTiming(threadID string) (RuntimeThreadTimingSnapshot, bool) {
	if e == nil || e.runtimeState == nil {
		return RuntimeThreadTimingSnapshot{}, false
	}
	return e.runtimeState.ThreadTimingSnapshot(threadID)
}

// RuntimeStateError reports the first internal reducer rejection, if any.
// Engine-generated event streams should always return nil.
func (e *QueryEngine) RuntimeStateError() error {
	if e == nil {
		return nil
	}
	e.runtimeMu.Lock()
	defer e.runtimeMu.Unlock()
	return e.runtimeStateErr
}

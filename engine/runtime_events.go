package engine

import (
	"context"
	"strings"
	"sync"
)

// turnEventEmitter serializes all event sources for one SubmitMessage call.
// Query-loop, hook, command, permission, and terminal events therefore share
// one sequence and one runtime reducer path.
type turnEventEmitter struct {
	engine *QueryEngine
	ctx    context.Context
	events chan<- QueryEvent
	turnID string

	mu     sync.Mutex
	closed bool
}

func newTurnEventEmitter(ctx context.Context, engine *QueryEngine, events chan<- QueryEvent, turnID string) *turnEventEmitter {
	if ctx == nil {
		ctx = context.Background()
	}
	return &turnEventEmitter{engine: engine, ctx: ctx, events: events, turnID: turnID}
}

// Emit decorates and reduces the event before publishing it. Interactive and
// terminal events use lossless delivery; high-frequency events retain the
// historical context-cancelled best-effort channel behavior while still being
// recorded in the engine snapshot.
func (e *turnEventEmitter) Emit(evt QueryEvent) bool {
	if e == nil || e.engine == nil || e.events == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false
	}
	derived := e.engine.deriveSubagentProgressEvent(evt)
	accepted := e.emitOneLocked(evt)
	if derived != nil {
		e.emitOneLocked(*derived)
	}
	return accepted
}

func (e *turnEventEmitter) emitOneLocked(evt QueryEvent) bool {
	evt = e.engine.decorateRuntimeEvent(e.turnID, evt)
	if evt.Type == EventTerminal && evt.TerminalInfo != nil {
		_ = e.engine.persistSessionCheckpoint(string(evt.TerminalInfo.Reason))
	}
	if IsLosslessRuntimeEvent(evt.Type) {
		e.events <- evt
		return true
	}
	select {
	case e.events <- evt:
		return true
	case <-e.ctx.Done():
		return false
	}
}

func (e *turnEventEmitter) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
}

func (e *QueryEngine) decorateRuntimeEvent(turnID string, evt QueryEvent) QueryEvent {
	e.runtimeMu.Lock()
	defer e.runtimeMu.Unlock()

	e.mu.Lock()
	sessionID := e.config.SessionID
	threadID := e.config.ThreadID
	agentID := e.config.AgentID
	parentSessionID := e.config.ParentSessionID
	parentThreadID := e.config.ParentThreadID
	parentAgentID := e.config.ParentAgentID
	parentToolUseID := e.config.ParentToolUseID
	clock := e.config.Clock
	e.mu.Unlock()

	sequence := e.runtimeSequences[threadID]
	if sequence == 0 && e.runtimeState != nil {
		sequence = e.runtimeState.LastSequence(threadID)
	}
	sequence++
	e.runtimeSequences[threadID] = sequence

	causationID := strings.TrimSpace(evt.CausationID)
	if causationID == "" {
		causationID = runtimeEventCausationID(evt)
	}
	if causationID == "" {
		causationID = parentToolUseID
	}

	evt.RuntimeEventEnvelope = RuntimeEventEnvelope{
		SessionID:       sessionID,
		ThreadID:        threadID,
		TurnID:          turnID,
		AgentID:         agentID,
		ParentSessionID: parentSessionID,
		ParentThreadID:  parentThreadID,
		ParentAgentID:   parentAgentID,
		ParentToolUseID: parentToolUseID,
		Sequence:        sequence,
		Timestamp:       clock().UTC(),
		CausationID:     causationID,
	}
	if e.runtimeState != nil {
		if err := e.runtimeState.Apply(evt); err != nil && e.runtimeStateErr == nil {
			e.runtimeStateErr = err
		}
	}
	return evt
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
	case evt.HookResponse != nil:
		return evt.HookResponse.HookID
	case evt.ToolUseSummary != nil:
		return evt.ToolUseSummary.UUID
	case evt.PlanStateTransition != nil:
		return evt.PlanStateTransition.RequestID
	case evt.TombstoneUUID != "":
		return evt.TombstoneUUID
	default:
		return ""
	}
}

// RuntimeSnapshot returns the canonical engine-owned runtime read model.
func (e *QueryEngine) RuntimeSnapshot() RuntimeSnapshot {
	if e == nil {
		return RuntimeSnapshot{Threads: map[string]RuntimeThreadSnapshot{}, Agents: map[string]RuntimeAgentSnapshot{}, Tasks: map[string]RuntimeTaskSnapshot{}}
	}
	e.mu.Lock()
	threadID := e.config.ThreadID
	e.mu.Unlock()
	return e.runtimeState.Snapshot(threadID)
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

package engine

import (
	"sync/atomic"

	"github.com/abietic/yhc/engine/session"
)

// A command can resume another session before its turn returns. Each turn
// keeps the pair it started on, even after the engine publishes a new pair.
type sessionRunState struct {
	sessionState    *session.StateMachine
	activityTracker *session.ActivityTracker
	promptTurns     *atomic.Int64
}

func newSessionRunState() sessionRunState {
	return sessionRunState{
		sessionState:    session.NewStateMachine(),
		activityTracker: session.NewActivityTracker(),
		promptTurns:     new(atomic.Int64),
	}
}

// The caller holds engine.mu while changing the binding. The zero binding is
// released and stays released if a concurrent shutdown won the lock.
func (r *sessionRunState) rebind() {
	if r.activityTracker != nil {
		r.activityTracker.Close()
		*r = newSessionRunState()
	}
}

func (r *sessionRunState) release() {
	if r.activityTracker != nil {
		r.activityTracker.Close()
		*r = sessionRunState{}
	}
}

func (e *QueryEngine) currentSessionRunState() sessionRunState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sessionRunState
}

func (r sessionRunState) startTurn() {
	if r.sessionState != nil {
		r.sessionState.TransitionToRunning()
		r.activityTracker.Start(session.ActivityAPICall)
	}
}

func (r sessionRunState) finishTurn() {
	if r.sessionState != nil {
		r.activityTracker.Stop(session.ActivityAPICall)
		r.sessionState.TransitionToIdle()
	}
}

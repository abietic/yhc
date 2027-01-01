package engine

// A terminal ends the transport turn. A permission wait keeps its logical
// turn open. Only the root Goal transaction may finish a bound Goal turn.
type turnEndDecision struct {
	terminal   Terminal
	status     RuntimeThreadStatus
	commitGoal bool

	// Settlement can complete an input even if the model failed. A pending
	// Goal answer owns its own completion. A failed commit publishes neither.
	completedItemID string
	goalAnswer      *graphTurnAnswer
}

// Decide from the observed outcome, without sampling the clock, context or
// mutable engine state again. A later cancellation cannot undo a commit.
func decideTurnEnd(t Terminal, ownsGoal bool) turnEndDecision {
	if t.Reason == TerminalCompleted && t.Err != nil {
		t.Reason = TerminalModelError
	}
	status := t.Reason.ThreadStatus()
	return turnEndDecision{
		terminal:   t,
		status:     status,
		commitGoal: ownsGoal && status != RuntimeThreadWaitingInput,
	}
}

// ThreadStatus classifies a terminal even when it carries no Go error.
// A missing or unknown reason cannot establish successful completion.
func (r TerminalReason) ThreadStatus() RuntimeThreadStatus {
	switch r {
	case TerminalCompleted:
		return RuntimeThreadCompleted
	case TerminalWaitingInput:
		return RuntimeThreadWaitingInput
	case TerminalAbortedStreaming, TerminalAbortedTools:
		return RuntimeThreadAborted
	default:
		return RuntimeThreadFailed
	}
}

func (d turnEndDecision) persistenceFailure(err error) turnEndDecision {
	t := d.terminal
	t.Reason, t.Err = TerminalPersistenceError, err
	return decideTurnEnd(t, d.commitGoal)
}

// The command still publishes its own terminal on its source thread. It
// cannot complete the graph turn whose permission request is outstanding.
func (d turnEndDecision) commandOutcome(graphWaiting bool) TerminalReason {
	if graphWaiting {
		return TerminalWaitingInput
	}
	return d.terminal.Reason
}

type restoredTurn struct {
	sessionStatus string
	threadStatus  RuntimeThreadStatus
	interrupted   bool
}

func (t restoredTurn) needsCheckpoint(saved string) bool {
	return t.sessionStatus != saved && (t.sessionStatus == "interrupted" || t.threadStatus == RuntimeThreadWaitingInput)
}

// A verified graph interrupt takes precedence over an older checkpoint.
// A running process cannot be inferred from a saved status alone.
func decideRestoredTurn(saved string, graphWaiting, liveRequest bool) restoredTurn {
	status := firstSessionValue(saved, "idle")
	switch {
	case graphWaiting:
		status = string(TerminalWaitingInput)
	case !liveRequest && (status == "running" || status == string(TerminalWaitingInput)):
		return restoredTurn{sessionStatus: "interrupted", threadStatus: RuntimeThreadFailed, interrupted: true}
	case status == "running" || status == "idle":
		// Preserve an existing live projection or the store's idle default.
		return restoredTurn{sessionStatus: status}
	}
	return restoredTurn{sessionStatus: status, threadStatus: TerminalReason(status).ThreadStatus()}
}

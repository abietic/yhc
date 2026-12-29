package engine

// A terminal ends the transport turn. A permission wait keeps its logical
// turn open. Only the root Goal transaction may finish a bound Goal turn.
type turnEndDecision struct {
	terminal   Terminal
	status     RuntimeThreadStatus
	commitGoal bool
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

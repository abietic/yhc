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
	status := RuntimeThreadFailed
	switch t.Reason {
	case TerminalCompleted:
		status = RuntimeThreadCompleted
	case TerminalWaitingInput:
		status = RuntimeThreadWaitingInput
	case TerminalAbortedStreaming, TerminalAbortedTools:
		status = RuntimeThreadAborted
	}
	return turnEndDecision{
		terminal:   t,
		status:     status,
		commitGoal: ownsGoal && status != RuntimeThreadWaitingInput,
	}
}

func (d turnEndDecision) persistenceFailure(err error) turnEndDecision {
	t := d.terminal
	t.Reason, t.Err = TerminalPersistenceError, err
	return decideTurnEnd(t, d.commitGoal)
}

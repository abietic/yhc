package engine

import (
	"context"
	"errors"

	"github.com/abietic/yhc/engine/transcript"
)

// Commands and prompts compete for the same turn. Validate the kernel first,
// before taking ownership, applying overrides or changing the transcript.
// Only /new may escape an unusable session without writing to it.
func (e *QueryEngine) reserveTurn(ctx context.Context, turnID string, isCommand bool, prompt string) (queryKernel, planTurnSnapshot, Terminal) {
	var kernel queryKernel
	if !isNewSessionEscapeCommand(isCommand, prompt) {
		var err error
		kernel, err = e.queryKernelForTurn(ctx)
		if err != nil {
			reason := TerminalModelError
			if errors.Is(err, transcript.ErrIncompleteScan) || errors.Is(err, transcript.ErrRecordTooLarge) {
				reason = TerminalPersistenceError
			}
			return nil, planTurnSnapshot{}, Terminal{Reason: reason, Err: err}
		}
	}
	plan, err := e.beginPlanTurn(turnID)
	if err != nil {
		return nil, planTurnSnapshot{}, Terminal{Reason: TerminalModelError, Err: err}
	}
	return kernel, plan, Terminal{}
}

// Before reservation there is no turn to reduce, checkpoint or release.
// The complete reply fits in the buffer, including a failed command result.
func unsequencedRejection(terminal Terminal, command *CommandResultEvent) (<-chan QueryEvent, Terminal) {
	events := make(chan QueryEvent, 2)
	if command != nil {
		events <- QueryEvent{Type: EventCommandResult, CommandResult: command}
	}
	events <- QueryEvent{Type: EventTerminal, TerminalInfo: &terminal}
	close(events)
	return events, terminal
}

func rejectInput(reason TerminalReason, err error) (<-chan QueryEvent, Terminal) {
	return unsequencedRejection(Terminal{Reason: reason, Err: err}, nil)
}

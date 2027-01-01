package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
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

// Use only when no runtime event should be reduced or checkpointed.
// A caller that already reserved a turn must release it first.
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

// A permission decision resumes the existing logical turn. All other
// submissions must wait for its interrupt, even when their input is valid.
func (e *QueryEngine) checkPromptTurn(input *AdmittedPromptInput, plan planTurnSnapshot, kernel queryKernel, resume bool) Terminal {
	if input != nil {
		if err := e.activateAdmittedPrompt(input, plan); err != nil {
			return Terminal{Reason: TerminalPromptInputError, Err: err}
		}
	}
	if resume {
		if kernel.kind() != queryKernelProjectGraph {
			return Terminal{Reason: TerminalModelError, Err: fmt.Errorf(
				"project graph permission decision cannot resume query kernel %q", kernel.kind(),
			)}
		}
		return Terminal{}
	}
	if kernel.kind() == queryKernelProjectGraph && e.projectGraphCheckpoint != nil {
		if _, waiting := e.projectGraphCheckpoint.ActiveInterrupt(); waiting {
			return Terminal{Reason: TerminalWaitingInput, Err: errors.New(
				"project graph interaction must be resolved before a new prompt",
			)}
		}
	}
	return Terminal{}
}

// Plain prompts and continuations enter here before hooks. Typed prompts
// must first pass the post-hook route check, before any buffered status.
func (e *QueryEngine) admitPromptGoal(ctx context.Context, emitter *turnEventEmitter, continuation *RuntimeItem) Terminal {
	if err := ctx.Err(); err != nil {
		return Terminal{Reason: TerminalAbortedStreaming, Err: err}
	}
	event, identity, err := e.goalService.beginTurn(
		emitter.turnID, continuation == nil, continuation, emitter.clock().UTC(),
	)
	if err != nil {
		return Terminal{Reason: TerminalPersistenceError, Err: err}
	}
	if identity == nil {
		if continuation != nil {
			// A paused continuation must never become an ordinary prompt.
			return Terminal{Reason: TerminalAbortedStreaming}
		}
		return Terminal{}
	}
	emitter.BindGoal(identity)
	if !emitter.Emit(event) {
		return Terminal{Reason: TerminalPersistenceError, Err: errors.New("goal turn projection was rejected")}
	}
	return Terminal{}
}

// Only the rejection notice is durable. Its runtime metadata settles the
// queued item, so publish completion only after this write succeeds.
func (e *QueryEngine) recordPromptRejection(emitter *turnEventEmitter, reason string, extra map[string]any) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "rejected by user-prompt-submit hook"
	}
	rejectionExtra := cloneMessageExtra(extra)
	if rejectionExtra == nil {
		rejectionExtra = make(map[string]any)
	}
	rejectionExtra["is_meta"] = true
	rejectionExtra["attachment_kind"] = promptRejectionKind
	rejection := &schema.Message{
		Role: schema.User, Content: reason, Extra: rejectionExtra,
	}
	emitter.Emit(QueryEvent{
		Type:              EventAttachment,
		AttachmentMessage: rejection,
	})
	if err := e.recordTranscriptMessages([]*schema.Message{rejection}); err != nil {
		return fmt.Errorf("persist user prompt rejection: %w", err)
	}
	e.mu.Lock()
	e.messages = append(e.messages, rejection)
	e.mu.Unlock()
	return nil
}

package hooks

import (
	"context"
	"log"

	"github.com/cloudwego/eino/schema"
)

// ---------------------------------------------------------------------------
// Session lifecycle hooks
// ---------------------------------------------------------------------------

// SessionStartHookResult is the aggregated result from session-start hooks.
type SessionStartHookResult struct {
	Attachments []*schema.Message
	SkipDefault bool
}

// SessionStartHook fires when a session begins or resumes.
type SessionStartHook func(ctx context.Context, sessionID string, isResume bool) *SessionStartHookResult

// SessionEndHookResult is the aggregated result from session-end hooks.
// Empty for now; exists for future extension.
type SessionEndHookResult struct{}

// SessionEndHook fires when a session ends.
type SessionEndHook func(ctx context.Context, sessionID, reason string)

// ---------------------------------------------------------------------------
// Compaction hooks
// ---------------------------------------------------------------------------

// PreCompactHookResult is the aggregated result from pre-compaction hooks.
type PreCompactHookResult struct {
	MemoryEntries []string // additional memory to preserve
	Cancel        bool     // if true, cancel compaction
}

// PreCompactHook fires before compaction runs.
type PreCompactHook func(ctx context.Context, messageCount, tokenCount int) *PreCompactHookResult

// PostCompactHookResult is the aggregated result from post-compaction hooks.
type PostCompactHookResult struct {
	Attachments []*schema.Message
}

// PostCompactHook fires after compaction completes.
type PostCompactHook func(ctx context.Context, tokensBefore, tokensAfter int) *PostCompactHookResult

// ---------------------------------------------------------------------------
// Notification hook
// ---------------------------------------------------------------------------

// NotificationHook fires for runtime notifications (info, warning, error, etc.).
type NotificationHook func(ctx context.Context, level, message string, data map[string]any)

// ---------------------------------------------------------------------------
// Command hook
// ---------------------------------------------------------------------------

// CommandHookResult is the aggregated result from command hooks.
type CommandHookResult struct {
	Output  string
	Handled bool // if true, don't run the default command handler
}

// CommandHook fires when a slash command is issued.
type CommandHook func(ctx context.Context, command, args string) *CommandHookResult

// ---------------------------------------------------------------------------
// Turn lifecycle hooks
// ---------------------------------------------------------------------------

// TurnStartHookResult is the aggregated result from turn-start hooks.
type TurnStartHookResult struct {
	Attachments []*schema.Message
}

// TurnStartHook fires at the beginning of each agent turn.
type TurnStartHook func(ctx context.Context, turnNumber int, userMessage string) *TurnStartHookResult

// TurnEndHookResult is the aggregated result from turn-end hooks.
type TurnEndHookResult struct{}

// TurnEndHook fires at the end of each agent turn.
type TurnEndHook func(ctx context.Context, turnNumber int, assistantMessage string)

// ---------------------------------------------------------------------------
// Registration methods
// ---------------------------------------------------------------------------

// RegisterSessionStart registers a session-start hook.
func (e *Executor) RegisterSessionStart(h SessionStartHook) {
	e.SubscribeSessionStart(h)
}

// SubscribeSessionStart registers one callback and returns its idempotent release function.
func (e *Executor) SubscribeSessionStart(h SessionStartHook) func() {
	return e.sessionStartHooks.subscribe(h)
}

// RegisterSessionEnd registers a session-end hook.
func (e *Executor) RegisterSessionEnd(h SessionEndHook) {
	e.SubscribeSessionEnd(h)
}

// SubscribeSessionEnd registers one callback and returns its idempotent release function.
func (e *Executor) SubscribeSessionEnd(h SessionEndHook) func() {
	return e.sessionEndHooks.subscribe(h)
}

// RegisterPreCompact registers a pre-compaction hook.
func (e *Executor) RegisterPreCompact(h PreCompactHook) {
	e.SubscribePreCompact(h)
}

// SubscribePreCompact registers one callback and returns its idempotent release function.
func (e *Executor) SubscribePreCompact(h PreCompactHook) func() {
	return e.preCompactHooks.subscribe(h)
}

// RegisterPostCompact registers a post-compaction hook.
func (e *Executor) RegisterPostCompact(h PostCompactHook) {
	e.SubscribePostCompact(h)
}

// SubscribePostCompact registers one callback and returns its idempotent release function.
func (e *Executor) SubscribePostCompact(h PostCompactHook) func() {
	return e.postCompactHooks.subscribe(h)
}

// RegisterNotification registers a notification hook.
func (e *Executor) RegisterNotification(h NotificationHook) {
	e.SubscribeNotification(h)
}

// SubscribeNotification registers one callback and returns its idempotent release function.
func (e *Executor) SubscribeNotification(h NotificationHook) func() {
	return e.notificationHooks.subscribe(h)
}

// RegisterCommand registers a command hook.
func (e *Executor) RegisterCommand(h CommandHook) {
	e.SubscribeCommand(h)
}

// SubscribeCommand registers one callback and returns its idempotent release function.
func (e *Executor) SubscribeCommand(h CommandHook) func() {
	return e.commandHooks.subscribe(h)
}

// RegisterTurnStart registers a turn-start hook.
func (e *Executor) RegisterTurnStart(h TurnStartHook) {
	e.SubscribeTurnStart(h)
}

// RegisterTurnEnd registers a turn-end hook.
func (e *Executor) RegisterTurnEnd(h TurnEndHook) {
	e.SubscribeTurnEnd(h)
}

// SubscribeTurnStart registers a callback and returns an idempotent release.
// Dispatches already in progress retain their original snapshot.
func (e *Executor) SubscribeTurnStart(h TurnStartHook) func() {
	return e.turnStartHooks.subscribe(h)
}

// SubscribeTurnEnd has the same lifetime and ordering as SubscribeTurnStart.
func (e *Executor) SubscribeTurnEnd(h TurnEndHook) func() {
	return e.turnEndHooks.subscribe(h)
}

// ---------------------------------------------------------------------------
// Execution methods
// ---------------------------------------------------------------------------

// ExecuteSessionStart runs all session-start hooks and returns the aggregated result.
func (e *Executor) ExecuteSessionStart(ctx context.Context, sessionID string, isResume bool) *SessionStartHookResult {
	result := &SessionStartHookResult{}
	for _, h := range e.sessionStartHooks.snapshot() {
		r := h(ctx, sessionID, isResume)
		if r == nil {
			continue
		}
		if r.SkipDefault {
			result.SkipDefault = true
		}
		result.Attachments = append(result.Attachments, r.Attachments...)
	}
	return result
}

// ExecuteSessionEnd runs all session-end hooks.
func (e *Executor) ExecuteSessionEnd(ctx context.Context, sessionID, reason string) {
	for _, h := range e.sessionEndHooks.snapshot() {
		h(ctx, sessionID, reason)
	}
}

// ExecutePreCompact runs all pre-compaction hooks and returns the aggregated result.
func (e *Executor) ExecutePreCompact(ctx context.Context, messageCount, tokenCount int) *PreCompactHookResult {
	result := &PreCompactHookResult{}
	for _, h := range e.preCompactHooks.snapshot() {
		r := h(ctx, messageCount, tokenCount)
		if r == nil {
			continue
		}
		if r.Cancel {
			result.Cancel = true
		}
		result.MemoryEntries = append(result.MemoryEntries, r.MemoryEntries...)
	}
	return result
}

// ExecutePostCompact runs all post-compaction hooks and returns the aggregated result.
func (e *Executor) ExecutePostCompact(ctx context.Context, tokensBefore, tokensAfter int) *PostCompactHookResult {
	result := &PostCompactHookResult{}
	for _, h := range e.postCompactHooks.snapshot() {
		r := h(ctx, tokensBefore, tokensAfter)
		if r == nil {
			continue
		}
		result.Attachments = append(result.Attachments, r.Attachments...)
	}
	return result
}

// ExecuteNotification runs all notification hooks.
func (e *Executor) ExecuteNotification(ctx context.Context, level, message string, data map[string]any) {
	for _, h := range e.notificationHooks.snapshot() {
		h(ctx, level, message, data)
	}
}

// ExecuteCommand runs all command hooks and returns the aggregated result.
// The first hook that sets Handled=true wins; subsequent hooks are not called.
func (e *Executor) ExecuteCommand(ctx context.Context, command, args string) *CommandHookResult {
	result := &CommandHookResult{}
	for _, h := range e.commandHooks.snapshot() {
		r := h(ctx, command, args)
		if r == nil {
			continue
		}
		if r.Handled {
			result.Output = r.Output
			result.Handled = true
			return result
		}
		if r.Output != "" {
			result.Output = r.Output
		}
	}
	return result
}

// ExecuteTurnStart runs all turn-start hooks and returns the aggregated result.
func (e *Executor) ExecuteTurnStart(ctx context.Context, turnNumber int, userMessage string) *TurnStartHookResult {
	result := &TurnStartHookResult{}
	for _, h := range e.turnStartHooks.snapshot() {
		callTurnHook("TurnStart", func() {
			if r := h(ctx, turnNumber, userMessage); r != nil {
				result.Attachments = append(result.Attachments, r.Attachments...)
			}
		})
	}
	return result
}

// ExecuteTurnEnd runs all turn-end hooks.
func (e *Executor) ExecuteTurnEnd(ctx context.Context, turnNumber int, assistantMessage string) {
	for _, h := range e.turnEndHooks.snapshot() {
		callTurnHook("TurnEnd", func() { h(ctx, turnNumber, assistantMessage) })
	}
}

func callTurnHook(kind string, call func()) {
	defer func() {
		if recover() != nil {
			log.Printf("[hooks] %s callback panicked", kind)
		}
	}()
	call()
}

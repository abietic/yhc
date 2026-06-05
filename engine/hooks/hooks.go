package hooks

import (
	"context"

	"github.com/cloudwego/eino/schema"
)

// PostSamplingHook fires after model response, before tool execution.
// Non-blocking (fire-and-forget). Mirrors query.ts:999-1009.
type PostSamplingHook func(messages []*schema.Message)

// PreToolHookResult aggregates a single pre-tool hook decision.
// Minimal Go port of the TS PreToolUse lifecycle.
type PreToolHookResult struct {
	UpdatedInput        map[string]any
	DenyReason          string
	Stop                bool
	PreventContinuation bool
	StopReason          string
	Attachments         []*schema.Message
}

// PreToolHook fires before tool execution. Hooks may mutate input, block
// execution, or request that the loop stop after the current tool result.
type PreToolHook func(
	ctx context.Context,
	toolName string,
	toolUseID string,
	input map[string]any,
) *PreToolHookResult

// PostToolHookResult aggregates a single post-tool hook decision.
type PostToolHookResult struct {
	UpdatedResult       string
	ReplaceResult       bool
	PreventContinuation bool
	StopReason          string
	Attachments         []*schema.Message
}

// PostToolHook fires after a successful tool execution. Hooks may rewrite the
// result payload and emit attachments.
type PostToolHook func(
	ctx context.Context,
	toolName string,
	toolUseID string,
	input map[string]any,
	result string,
) *PostToolHookResult

// PostToolFailureHookResult aggregates a single failed-tool hook decision.
type PostToolFailureHookResult struct {
	PreventContinuation bool
	StopReason          string
	Attachments         []*schema.Message
}

// PostToolFailureHook fires after a failed tool execution.
type PostToolFailureHook func(
	ctx context.Context,
	toolName string,
	toolUseID string,
	input map[string]any,
	err error,
) *PostToolFailureHookResult

// StopHookResult aggregates stop hook evaluations.
type StopHookResult struct {
	PreventContinuation bool
	BlockingErrors      []*schema.Message
}

// StopHook evaluates whether to end the turn after model output.
// Two outcomes: PreventContinuation (end turn) or BlockingErrors (inject errors, retry).
// Mirrors query.ts:1267-1306.
type StopHook func(
	messagesForQuery []*schema.Message,
	assistantMessages []*schema.Message,
	stopHookActive bool,
) *StopHookResult

// StopFailureHook fires when model never produced a valid response.
// Cleanup only, never retries. Mirrors query.ts:1174, :1263.
type StopFailureHook func(lastMessage *schema.Message)

// PermissionDeniedHookResult aggregates a single permission-denied hook decision.
// Mirrors src/utils/hooks.ts executePermissionDeniedHooks output.
type PermissionDeniedHookResult struct {
	Retry       bool
	Attachments []*schema.Message
}

// PermissionDeniedHook fires after an auto-mode classifier denies a tool call.
// If the hook returns Retry=true, the engine tells the model it may retry.
type PermissionDeniedHook func(
	ctx context.Context,
	toolName string,
	toolUseID string,
	input map[string]any,
	reason string,
) *PermissionDeniedHookResult

// Executor manages hook execution.
type Executor struct {
	postSamplingHooks      []PostSamplingHook
	preToolHooks           []PreToolHook
	postToolHooks          []PostToolHook
	postToolFailureHooks   []PostToolFailureHook
	stopHooks              []StopHook
	stopFailureHooks       []StopFailureHook
	permissionDeniedHooks  []PermissionDeniedHook

	// Lifecycle hooks
	sessionStartHooks []SessionStartHook
	sessionEndHooks   []SessionEndHook
	preCompactHooks   []PreCompactHook
	postCompactHooks  []PostCompactHook
	notificationHooks []NotificationHook
	commandHooks      []CommandHook
	turnStartHooks    []TurnStartHook
	turnEndHooks      []TurnEndHook
}

// NewExecutor creates a new hook executor.
func NewExecutor() *Executor {
	return &Executor{}
}

// RegisterPostSampling registers a post-sampling hook.
func (e *Executor) RegisterPostSampling(h PostSamplingHook) {
	e.postSamplingHooks = append(e.postSamplingHooks, h)
}

// RegisterPreTool registers a pre-tool hook.
func (e *Executor) RegisterPreTool(h PreToolHook) {
	e.preToolHooks = append(e.preToolHooks, h)
}

// RegisterPostTool registers a post-tool hook.
func (e *Executor) RegisterPostTool(h PostToolHook) {
	e.postToolHooks = append(e.postToolHooks, h)
}

// RegisterPostToolFailure registers a post-tool-failure hook.
func (e *Executor) RegisterPostToolFailure(h PostToolFailureHook) {
	e.postToolFailureHooks = append(e.postToolFailureHooks, h)
}

// RegisterStop registers a stop hook.
func (e *Executor) RegisterStop(h StopHook) {
	e.stopHooks = append(e.stopHooks, h)
}

// RegisterStopFailure registers a stop-failure hook.
func (e *Executor) RegisterStopFailure(h StopFailureHook) {
	e.stopFailureHooks = append(e.stopFailureHooks, h)
}

// ExecutePostSampling fires all post-sampling hooks (goroutine, non-blocking).
func (e *Executor) ExecutePostSampling(messages []*schema.Message) {
	for _, h := range e.postSamplingHooks {
		go h(messages)
	}
}

// ExecutePreTool runs all pre-tool hooks and returns the aggregated result.
func (e *Executor) ExecutePreTool(
	ctx context.Context,
	toolName string,
	toolUseID string,
	input map[string]any,
) *PreToolHookResult {
	result := &PreToolHookResult{UpdatedInput: input}
	currentInput := input
	for _, h := range e.preToolHooks {
		r := h(ctx, toolName, toolUseID, currentInput)
		if r == nil {
			continue
		}
		if r.UpdatedInput != nil {
			currentInput = r.UpdatedInput
			result.UpdatedInput = r.UpdatedInput
		}
		if r.DenyReason != "" {
			result.DenyReason = r.DenyReason
		}
		if r.Stop {
			result.Stop = true
		}
		if r.PreventContinuation {
			result.PreventContinuation = true
		}
		if r.StopReason != "" {
			result.StopReason = r.StopReason
		}
		result.Attachments = append(result.Attachments, r.Attachments...)
	}
	return result
}

// ExecutePostTool runs all post-tool hooks and returns the aggregated result.
func (e *Executor) ExecutePostTool(
	ctx context.Context,
	toolName string,
	toolUseID string,
	input map[string]any,
	resultText string,
) *PostToolHookResult {
	result := &PostToolHookResult{}
	currentResult := resultText
	for _, h := range e.postToolHooks {
		r := h(ctx, toolName, toolUseID, input, currentResult)
		if r == nil {
			continue
		}
		if r.ReplaceResult {
			currentResult = r.UpdatedResult
			result.UpdatedResult = r.UpdatedResult
			result.ReplaceResult = true
		}
		if r.PreventContinuation {
			result.PreventContinuation = true
		}
		if r.StopReason != "" {
			result.StopReason = r.StopReason
		}
		result.Attachments = append(result.Attachments, r.Attachments...)
	}
	return result
}

// ExecutePostToolFailure runs all post-tool-failure hooks and aggregates the result.
func (e *Executor) ExecutePostToolFailure(
	ctx context.Context,
	toolName string,
	toolUseID string,
	input map[string]any,
	err error,
) *PostToolFailureHookResult {
	result := &PostToolFailureHookResult{}
	for _, h := range e.postToolFailureHooks {
		r := h(ctx, toolName, toolUseID, input, err)
		if r == nil {
			continue
		}
		if r.PreventContinuation {
			result.PreventContinuation = true
		}
		if r.StopReason != "" {
			result.StopReason = r.StopReason
		}
		result.Attachments = append(result.Attachments, r.Attachments...)
	}
	return result
}

// ExecuteStop runs all stop hooks and returns aggregated results.
func (e *Executor) ExecuteStop(
	messagesForQuery []*schema.Message,
	assistantMessages []*schema.Message,
	stopHookActive bool,
) *StopHookResult {
	result := &StopHookResult{}
	for _, h := range e.stopHooks {
		r := h(messagesForQuery, assistantMessages, stopHookActive)
		if r == nil {
			continue
		}
		if r.PreventContinuation {
			result.PreventContinuation = true
		}
		result.BlockingErrors = append(result.BlockingErrors, r.BlockingErrors...)
	}
	return result
}

// ExecuteStopFailure fires all stop-failure hooks (goroutine, non-blocking).
func (e *Executor) ExecuteStopFailure(lastMessage *schema.Message) {
	for _, h := range e.stopFailureHooks {
		go h(lastMessage)
	}
}

// RegisterPermissionDenied registers a permission-denied hook.
func (e *Executor) RegisterPermissionDenied(h PermissionDeniedHook) {
	e.permissionDeniedHooks = append(e.permissionDeniedHooks, h)
}

// ExecutePermissionDenied runs all permission-denied hooks and returns the aggregated result.
// Mirrors src/utils/hooks.ts executePermissionDeniedHooks.
func (e *Executor) ExecutePermissionDenied(
	ctx context.Context,
	toolName string,
	toolUseID string,
	input map[string]any,
	reason string,
) *PermissionDeniedHookResult {
	if len(e.permissionDeniedHooks) == 0 {
		return nil
	}
	result := &PermissionDeniedHookResult{}
	for _, h := range e.permissionDeniedHooks {
		r := h(ctx, toolName, toolUseID, input, reason)
		if r == nil {
			continue
		}
		if r.Retry {
			result.Retry = true
		}
		result.Attachments = append(result.Attachments, r.Attachments...)
	}
	return result
}

// HasPermissionDeniedHooks returns true if any permission-denied hooks are registered.
func (e *Executor) HasPermissionDeniedHooks() bool {
	return len(e.permissionDeniedHooks) > 0
}

package hooks

import "github.com/cloudwego/eino/schema"

// PostSamplingHook fires after model response, before tool execution.
// Non-blocking (fire-and-forget). Mirrors query.ts:999-1009.
type PostSamplingHook func(messages []*schema.Message)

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

// Executor manages hook execution.
type Executor struct {
	postSamplingHooks []PostSamplingHook
	stopHooks         []StopHook
	stopFailureHooks  []StopFailureHook
}

// NewExecutor creates a new hook executor.
func NewExecutor() *Executor {
	return &Executor{}
}

// RegisterPostSampling registers a post-sampling hook.
func (e *Executor) RegisterPostSampling(h PostSamplingHook) {
	e.postSamplingHooks = append(e.postSamplingHooks, h)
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

// ExecuteStop runs all stop hooks and returns aggregated results.
func (e *Executor) ExecuteStop(
	messagesForQuery []*schema.Message,
	assistantMessages []*schema.Message,
	stopHookActive bool,
) *StopHookResult {
	result := &StopHookResult{}
	for _, h := range e.stopHooks {
		r := h(messagesForQuery, assistantMessages, stopHookActive)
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

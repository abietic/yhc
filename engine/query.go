package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/attachments"
	"github.com/abietic/yhc/engine/budget"
	"github.com/abietic/yhc/engine/compact"
	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/prefetch"
	"github.com/abietic/yhc/engine/queue"
	"github.com/abietic/yhc/engine/recovery"
)

// Query runs the agent loop. Events are yielded via the callback.
// Returns a Terminal when the loop ends.
// Mirrors query.ts:219-239.
func Query(ctx context.Context, params QueryParams, yieldFn func(QueryEvent)) Terminal {
	deps := params.Deps
	defaults := defaultDeps()
	if deps == nil {
		deps = defaults
	} else {
		if deps.UUID == nil {
			deps.UUID = defaults.UUID
		}
		if deps.CallModel == nil {
			deps.CallModel = defaults.CallModel
		}
	}

	consumedCommandUUIDs := make([]string, 0)
	terminal := queryLoop(ctx, params, deps, &consumedCommandUUIDs, yieldFn)
	return terminal
}

func defaultDeps() *QueryDeps {
	return &QueryDeps{
		UUID: func() string {
			return "" // placeholder
		},
		CallModel: execution.CallModel,
	}
}

// queryLoop is the main agent loop — mirrors query.ts:241-1729.
func queryLoop(
	ctx context.Context,
	params QueryParams,
	deps *QueryDeps,
	consumedCommandUUIDs *[]string,
	yield func(QueryEvent),
) Terminal {
	// Unpack immutable params
	systemPrompt := params.SystemPrompt
	userContext := params.UserContext
	systemContext := params.SystemContext
	fallbackModel := params.FallbackModel
	querySource := params.QuerySource
	maxTurns := params.MaxTurns
	skipCacheWrite := params.SkipCacheWrite

	// Silence unused warnings for partially-wired params
	_ = systemPrompt
	_ = fallbackModel
	_ = skipCacheWrite

	// Initialize subsystems
	hookExecutor := params.HookExecutor
	if hookExecutor == nil {
		hookExecutor = hooks.NewExecutor()
	}
	queueManager := queue.NewManager()
	attachmentProcessor := attachments.NewProcessor()
	memPrefetch := &prefetch.MemoryPrefetch{}
	tokenBudget := params.TokenBudgetTracker
	if tokenBudget == nil {
		tokenBudget = budget.NewTokenBudget(200000)
	}

	// Initialize state (mirrors query.ts:268-279)
	state := &QueryState{
		Messages:                params.Messages,
		ToolUseContext:          params.ToolUseContext,
		TurnCount:               1,
		MaxOutputTokensOverride: params.MaxOutputTokensOverride,
	}

	var taskBudgetRemaining *int
	var compactTracking *compact.CompactTracking

	// Main loop — mirrors query.ts:307-1728
	for {
		// Destructure state
		messages := state.Messages
		turnCount := state.TurnCount
		hasAttemptedReactiveCompact := state.HasAttemptedReactiveCompact
		maxOutputTokensRecoveryCount := state.MaxOutputTokensRecoveryCount
		maxOutputTokensOverride := state.MaxOutputTokensOverride
		stopHookActive := state.StopHookActive
		toolUseContext := state.ToolUseContext
		var queryTracking *QueryTracking

		// 1. Skill discovery prefetch (per-iteration, non-blocking)
		skillPrefetch := &prefetch.SkillPrefetch{}
		skillPrefetch.Start(messages)

		// 2. Yield stream_request_start
		yield(QueryEvent{Type: EventStreamRequestStart})

		// 3. Query tracking
		if toolUseContext != nil && toolUseContext.QueryTracking == nil {
			queryTracking = &QueryTracking{
				ChainID: deps.UUID(),
				Depth:   0,
			}
			toolUseContext.QueryTracking = queryTracking
		} else if toolUseContext != nil {
			queryTracking = &QueryTracking{
				ChainID: toolUseContext.QueryTracking.ChainID,
				Depth:   toolUseContext.QueryTracking.Depth + 1,
			}
			toolUseContext.QueryTracking = queryTracking
		}

		// 4. Message preparation pipeline
		messagesForQuery := compact.GetMessagesAfterCompactBoundary(messages)

		// 4b. Tool result budget
		messagesForQuery = compact.ApplyToolResultBudget(messagesForQuery, nil, nil, nil)

		// 4c. Snip compact
		snipResult := compact.SnipCompactIfNeeded(messagesForQuery)
		messagesForQuery = snipResult.Messages
		snipTokensFreed := snipResult.TokensFreed
		if snipResult.BoundaryMessage != nil {
			yield(QueryEvent{
				Type:                   EventCompactBoundary,
				CompactBoundaryMessage: snipResult.BoundaryMessage,
			})
		}

		// 4d. Microcompact
		microResult := compact.Microcompact(messagesForQuery, string(querySource))
		messagesForQuery = microResult.Messages

		// 4e. Context collapse
		collapseResult := compact.ApplyCollapsesIfNeeded(messagesForQuery, string(querySource))
		messagesForQuery = collapseResult.Messages

		fullSystemPrompt := promptctx.AppendSystemContext(systemPrompt, systemContext)

		// 4f. Auto-compact
		compactResult, consecutiveFailures, updatedTracking := compact.AutoCompact(
			messagesForQuery,
			string(querySource),
			compactTracking,
			snipTokensFreed,
		)
		compactTracking = updatedTracking
		_ = consecutiveFailures

		if compactResult != nil {
			// Update task budget if applicable
			if params.TaskBudget != nil {
				remaining := 0
				if taskBudgetRemaining != nil {
					remaining = *taskBudgetRemaining
				} else {
					remaining = params.TaskBudget.Total
				}
				remaining = remaining - compactResult.PreCompactTokenCount
				if remaining < 0 {
					remaining = 0
				}
				taskBudgetRemaining = &remaining
			}

			postCompactMessages := compact.BuildPostCompactMessages(compactResult)
			for _, msg := range postCompactMessages {
				yield(QueryEvent{
					Type:                   EventCompactBoundary,
					CompactBoundaryMessage: msg,
				})
			}
			messagesForQuery = postCompactMessages
		}

		// Hard preflight blocking limit. The TS runtime uses tokenCountWithEstimation,
		// which can still reflect pre-snip usage from the latest response; this Go
		// port currently estimates directly from the prepared messages, so we do not
		// subtract snipTokensFreed again here.
		if compactResult == nil && querySource != QuerySourceCompact {
			modelName := ""
			if toolUseContext != nil && toolUseContext.Options != nil {
				modelName = toolUseContext.Options.MainLoopModel
			}
			warningState := compact.CalculateTokenWarningState(compact.EstimateTokenCount(messagesForQuery), modelName)
			if warningState.IsAtBlockingLimit {
				yield(QueryEvent{Type: EventAssistant, AssistantMessage: newAPIErrorMessage("Prompt is too long", "invalid_request")})
				return Terminal{Reason: TerminalBlockingLimit}
			}
		}

		// Update toolUseContext with prepared messages
		if toolUseContext != nil {
			toolUseContext.Messages = messagesForQuery
		}

		// 6. Call model
		var assistantMessages []*schema.Message
		var toolUseBlocks []*schema.ToolCall
		var toolResults []*schema.Message
		needsFollowUp := false
		shouldPreventContinuation := state.ShouldPreventContinuation
		var withheldError *schema.Message
		var withheldReason string
		var streamingExecutor *execution.StreamingToolExecutor

		if params.ChatModel != nil {
			// Build tool infos for the model
			toolInfos := make([]*schema.ToolInfo, 0)
			var thinkingConfig *ThinkingConfig
			toolChoice := ""
			forcedToolName := ""
			currentModel := ""
			isNonInteractive := false
			if toolUseContext != nil && toolUseContext.Options != nil {
				toolInfos = toolUseContext.Options.Tools
				thinkingConfig = toolUseContext.Options.ThinkingConfig
				toolChoice = toolUseContext.Options.ToolChoice
				forcedToolName = toolUseContext.Options.ForcedToolName
				currentModel = toolUseContext.Options.MainLoopModel
				isNonInteractive = toolUseContext.Options.IsNonInteractiveSession
			}

			modelCtx := ctx
			if toolUseContext != nil && toolUseContext.AbortController != nil && toolUseContext.AbortController.Ctx != nil {
				modelCtx = toolUseContext.AbortController.Ctx
			}

			callOpts := execution.CallModelOptions{
				SystemPrompt:     fullSystemPrompt,
				UserContext:      userContext,
				ThinkingConfig:   thinkingConfig,
				Tools:            toolInfos,
				Signal:           modelCtx,
				Model:            currentModel,
				ToolChoice:       toolChoice,
				ForcedToolName:   forcedToolName,
				IsNonInteractive: isNonInteractive,
				FallbackModel:    fallbackModel,
				QuerySource:      string(querySource),
				QueryTracking:    toExecutionQueryTracking(queryTracking),
				AgentID:          getAgentID(toolUseContext),
				SessionID:        getSessionID(params, toolUseContext),
				SkipCacheWrite:   skipCacheWrite,
				MaxOutputTokens:  maxOutputTokensOverride,
			}
			if params.TaskBudget != nil {
				callOpts.TaskBudget = &execution.TaskBudget{
					Total: params.TaskBudget.Total,
				}
				if taskBudgetRemaining != nil {
					callOpts.TaskBudget.Remaining = taskBudgetRemaining
				}
			}

			preparedMessagesForCall := promptctx.PrependUserContext(messagesForQuery, userContext)

			for {
				assistantMessages = nil
				toolUseBlocks = nil
				toolResults = nil
				needsFollowUp = false
				shouldPreventContinuation = state.ShouldPreventContinuation
				withheldError = nil
				withheldReason = ""
				streamingExecutor = nil

				callOpts.Model = currentModel
				callResult, callErr := deps.CallModel(modelCtx, params.ChatModel,
					preparedMessagesForCall, fullSystemPrompt, toolInfos, callOpts)
				if fallbackErr, retryModel, ok := resolveFallbackRetry(callErr, currentModel, fallbackModel); ok {
					currentModel = retryModel
					handleFallbackRetry(yield, toolUseContext, assistantMessages, streamingExecutor, fallbackErr, retryModel)
					continue
				}
				if callErr != nil {
					// Model call error — yield error message and exit
					errMsg := &schema.Message{
						Role:    schema.Assistant,
						Content: "Model error: " + callErr.Error(),
						Extra:   map[string]any{"api_error": true},
					}
					yield(QueryEvent{Type: EventAssistant, AssistantMessage: errMsg})
					return Terminal{Reason: TerminalModelError, Err: callErr}
				}

				// Process the stream
				streamingExecutor = execution.NewStreamingToolExecutor(execution.StreamingToolExecutorConfig{
					Execute: func(toolCall *schema.ToolCall) *execution.ToolResult {
						execCtx := ctx
						if toolUseContext != nil && toolUseContext.AbortController != nil && toolUseContext.AbortController.Ctx != nil {
							execCtx = toolUseContext.AbortController.Ctx
						}
						outcome := executeToolCall(execCtx, params, hookExecutor, toolUseContext, toolCall)
						if outcome == nil {
							return nil
						}
						result := &execution.ToolResult{
							BeforeMessages:      append([]*schema.Message(nil), outcome.BeforeResults...),
							AfterMessages:       append([]*schema.Message(nil), outcome.AfterResults...),
							PreventContinuation: outcome.PreventContinuation,
						}
						if outcome.Result != nil {
							result.Message = outcome.Result
							result.Result = outcome.Result.Content
							result.ToolCallID = outcome.Result.ToolCallID
							result.ToolName = outcome.Result.ToolName
							if outcome.Result.Extra != nil {
								if isError, ok := outcome.Result.Extra["is_error"].(bool); ok && isError {
									result.IsError = true
								}
							}
						}
						return result
					},
					IsConcurrencySafe: func(toolCall *schema.ToolCall) bool {
						return isToolConcurrencySafe(toolCall, params.ToolRegistry)
					},
				})
				streamResult, streamErr := execution.ProcessStream(modelCtx,
					callResult.StreamReader, streamingExecutor,
					func(evt execution.QueryEvent) {
						yield(toEngineQueryEvent(evt))
					})
				if fallbackErr, retryModel, ok := resolveFallbackRetry(streamErr, currentModel, fallbackModel); ok {
					currentModel = retryModel
					handleFallbackRetry(yield, toolUseContext, assistantMessages, streamingExecutor, fallbackErr, retryModel)
					continue
				}
				if streamErr != nil {
					errMsg := &schema.Message{
						Role:    schema.Assistant,
						Content: "Stream error: " + streamErr.Error(),
					}
					yield(QueryEvent{Type: EventAssistant, AssistantMessage: errMsg})
					return Terminal{Reason: TerminalModelError, Err: streamErr}
				}

				assistantMessages = streamResult.AssistantMessages
				toolUseBlocks = streamResult.ToolUseBlocks
				toolResults = streamResult.ToolResults
				needsFollowUp = streamResult.NeedsFollowUp
				shouldPreventContinuation = shouldPreventContinuation || streamResult.PreventContinuation
				if streamResult.Withheld != nil {
					withheldError = streamResult.Withheld
					withheldReason = streamResult.WithheldReason
				}
				break
			}
		} else {
			// No model configured — complete immediately
			assistantMessages = make([]*schema.Message, 0)
			toolUseBlocks = make([]*schema.ToolCall, 0)
			toolResults = make([]*schema.Message, 0)
		}

		_ = taskBudgetRemaining
		_ = maxOutputTokensOverride

		// 8. Post-sampling hooks
		if len(assistantMessages) > 0 {
			allMessages := append(messagesForQuery, assistantMessages...)
			hookExecutor.ExecutePostSampling(allMessages)
		}

		// 9. Abort handling (streaming path)
		if toolUseContext != nil && toolUseContext.AbortController != nil && toolUseContext.AbortController.Aborted() {
			for _, completed := range drainStreamingToolResults(streamingExecutor, true) {
				shouldPreventContinuation = shouldPreventContinuation || completed.PreventContinuation
				emitStreamingToolResult(yield, &toolResults, completed)
			}
			abortReason := toolUseContext.AbortController.Reason
			if abortReason != "interrupt" {
				yield(QueryEvent{Type: EventUserInterruption, InterruptionToolUse: false})
			}
			return Terminal{Reason: TerminalAbortedStreaming}
		}

		// 10. Pending tool use summary (placeholder)
		if state.PendingToolUseSummary != nil && state.PendingToolUseSummary.Settled {
			state.PendingToolUseSummary = nil
		}

		// 11. End-turn recovery cascade
		if !needsFollowUp {
			// Check for withheld errors
			if withheldError != nil {
				switch withheldReason {
				case "413":
					// PreviousTransition must be cast: ContinueReason -> recovery.RecoveryReason
					ptlResult := recovery.TryPTLRecovery(
						withheldError,
						messagesForQuery,
						string(querySource),
						hasAttemptedReactiveCompact,
						recovery.RecoveryReason(state.Transition),
						func(msgs []*schema.Message, qs string) *recovery.DrainResultT {
							drained := compact.RecoverFromOverflow(msgs, qs)
							return &recovery.DrainResultT{
								Committed: drained.Committed,
								Messages:  drained.Messages,
							}
						},
						func(msgs []*schema.Message, qs string) []*schema.Message {
							res := compact.TryReactiveCompact(msgs, qs, "prompt_too_long")
							if res == nil {
								return nil
							}
							return res.Messages
						},
					)
					if ptlResult.Continue {
						yield(QueryEvent{
							Type:                   EventCompactBoundary,
							CompactBoundaryMessage: withheldError,
						})
						if ptlResult.Reason == "collapse_drain_retry" {
							state.Messages = compact.RecoverFromOverflow(messagesForQuery, string(querySource)).Messages
							state.Transition = ContinueCollapseDrainRetry
						} else {
							state.Messages = compact.TryReactiveCompact(messagesForQuery, string(querySource), "prompt_too_long").Messages
							state.HasAttemptedReactiveCompact = true
							state.Transition = ContinueReactiveCompactRetry
						}
						continue
					}
					if ptlResult.Terminal {
						yield(QueryEvent{Type: EventAssistant, AssistantMessage: withheldError})
						hookExecutor.ExecuteStopFailure(withheldError)
						return Terminal{Reason: TerminalPromptTooLong}
					}

				case "media_size":
					mediaResult := recovery.TryMediaRecovery(
						messagesForQuery,
						string(querySource),
						hasAttemptedReactiveCompact,
						func(msgs []*schema.Message, qs string) []*schema.Message {
							res := compact.TryReactiveCompact(msgs, qs, "media_size")
							if res == nil {
								return nil
							}
							return res.Messages
						},
					)
					if mediaResult.Continue {
						yield(QueryEvent{
							Type:                   EventCompactBoundary,
							CompactBoundaryMessage: withheldError,
						})
						state.Messages = compact.TryReactiveCompact(messagesForQuery, string(querySource), "media_size").Messages
						state.HasAttemptedReactiveCompact = true
						state.Transition = ContinueReactiveCompactRetry
						continue
					}
					if mediaResult.Terminal {
						yield(QueryEvent{Type: EventAssistant, AssistantMessage: withheldError})
						hookExecutor.ExecuteStopFailure(withheldError)
						return Terminal{Reason: TerminalImageError}
					}

				case "max_output_tokens":
					maxResult := recovery.TryMaxTokensRecovery(
						maxOutputTokensRecoveryCount,
						maxOutputTokensOverride,
						true,
					)
					if maxResult.Continue {
						if maxResult.MaxOutputTokensOverride != nil {
							state.MaxOutputTokensOverride = maxResult.MaxOutputTokensOverride
						}
						if maxResult.Reason == "max_output_tokens_recovery" {
							state.MaxOutputTokensOverride = nil
							state.MaxOutputTokensRecoveryCount = maxOutputTokensRecoveryCount + 1
							nextMessages := make([]*schema.Message, 0, len(messagesForQuery)+len(assistantMessages)+1)
							nextMessages = append(nextMessages, messagesForQuery...)
							nextMessages = append(nextMessages, assistantMessages...)
							if maxResult.RecoveryMessage != nil {
								yield(QueryEvent{Type: EventAttachment, AttachmentMessage: maxResult.RecoveryMessage})
								nextMessages = append(nextMessages, maxResult.RecoveryMessage)
							}
							state.Messages = nextMessages
							state.Transition = ContinueMaxOutputTokensRecovery
						} else {
							state.Messages = messagesForQuery
							state.Transition = ContinueMaxOutputTokensEscalate
						}
						continue
					}
					if maxResult.Terminal {
						yield(QueryEvent{Type: EventAssistant, AssistantMessage: withheldError})
						hookExecutor.ExecuteStopFailure(withheldError)
						return Terminal{Reason: TerminalCompleted}
					}
				}

				if isAPIErrorMessage(withheldError) {
					yield(QueryEvent{Type: EventAssistant, AssistantMessage: withheldError})
					hookExecutor.ExecuteStopFailure(withheldError)
					return Terminal{Reason: TerminalCompleted}
				}
			}

			if lastAssistant := lastAssistantMessage(assistantMessages); isAPIErrorMessage(lastAssistant) {
				hookExecutor.ExecuteStopFailure(lastAssistant)
				return Terminal{Reason: TerminalCompleted}
			}

			// Stop hooks
			stopResult := hookExecutor.ExecuteStop(messagesForQuery, assistantMessages, stopHookActive)
			if stopResult.PreventContinuation {
				return Terminal{Reason: TerminalStopHookPrevented}
			}
			if len(stopResult.BlockingErrors) > 0 {
				for _, msg := range stopResult.BlockingErrors {
					if msg != nil {
						yield(QueryEvent{Type: EventAttachment, AttachmentMessage: msg})
					}
				}
				newMessages := make([]*schema.Message, 0)
				newMessages = append(newMessages, messagesForQuery...)
				newMessages = append(newMessages, assistantMessages...)
				newMessages = append(newMessages, stopResult.BlockingErrors...)
				state.Messages = newMessages
				state.StopHookActive = true
				state.Transition = ContinueStopHookBlocking
				continue
			}

			// Token budget
			budgetDecision := tokenBudget.Check()
			if budgetDecision.Action == "continue" && budgetDecision.NudgeMessage != "" {
				nudge := &schema.Message{
					Role:    schema.User,
					Content: budgetDecision.NudgeMessage,
					Extra:   map[string]any{"is_meta": true, "attachment_kind": "token_budget_continuation"},
				}
				yield(QueryEvent{Type: EventAttachment, AttachmentMessage: nudge})
				newMessages := make([]*schema.Message, 0)
				newMessages = append(newMessages, messagesForQuery...)
				newMessages = append(newMessages, assistantMessages...)
				newMessages = append(newMessages, nudge)
				state.Messages = newMessages
				state.Transition = ContinueTokenBudgetContinuation
				continue
			}

			return Terminal{Reason: TerminalCompleted}
		}

		// 12. Tool execution
		if streamingExecutor != nil {
			for _, completed := range drainStreamingToolResults(streamingExecutor, false) {
				shouldPreventContinuation = shouldPreventContinuation || completed.PreventContinuation
				emitStreamingToolResult(yield, &toolResults, completed)
			}
		} else {
			for _, batch := range partitionToolCalls(toolUseBlocks, params.ToolRegistry) {
				outcomes := executeToolBatch(ctx, params, hookExecutor, toolUseContext, batch)
				for _, outcome := range outcomes {
					if outcome == nil {
						continue
					}
					for _, msg := range outcome.BeforeResults {
						yield(QueryEvent{Type: EventAttachment, AttachmentMessage: msg})
						toolResults = append(toolResults, msg)
					}
					if outcome.Result != nil {
						yield(QueryEvent{Type: EventToolResult, ToolResultMessage: outcome.Result})
						toolResults = append(toolResults, outcome.Result)
					}
					for _, msg := range outcome.AfterResults {
						yield(QueryEvent{Type: EventAttachment, AttachmentMessage: msg})
						toolResults = append(toolResults, msg)
					}
					if outcome.PreventContinuation {
						shouldPreventContinuation = true
					}
				}
			}
		}

		// 14. Abort handling (tools path)
		if toolUseContext != nil && toolUseContext.AbortController != nil && toolUseContext.AbortController.Aborted() {
			abortReason := toolUseContext.AbortController.Reason
			if abortReason != "interrupt" {
				yield(QueryEvent{Type: EventUserInterruption, InterruptionToolUse: true})
			}
			nextTurnCount := turnCount + 1
			if maxTurns != nil && nextTurnCount > *maxTurns {
				yield(QueryEvent{
					Type: EventMaxTurnsReached,
					MaxTurnsInfo: &MaxTurnsInfo{
						MaxTurns:  *maxTurns,
						TurnCount: nextTurnCount,
					},
				})
			}
			return Terminal{Reason: TerminalAbortedTools}
		}

		// 15. Hook stop check
		if shouldPreventContinuation {
			return Terminal{Reason: TerminalHookStopped}
		}

		// 16. Post-compact turn tracking
		if compactTracking != nil && compactTracking.Compacted {
			compactTracking.TurnCounter++
		}

		// 17. Attachments
		atts := attachmentProcessor.GetAttachments(messagesForQuery, toolResults)
		for _, a := range atts {
			yield(QueryEvent{Type: EventAttachment, AttachmentMessage: a})
			toolResults = append(toolResults, a)
		}

		// 18. Memory prefetch
		memResults := memPrefetch.Collect()
		for _, m := range memResults {
			yield(QueryEvent{Type: EventAttachment, AttachmentMessage: m})
			toolResults = append(toolResults, m)
		}

		// 19. Skill prefetch
		skillResults := skillPrefetch.Collect()
		for _, s := range skillResults {
			yield(QueryEvent{Type: EventAttachment, AttachmentMessage: s})
			toolResults = append(toolResults, s)
		}

		// 20. Max turns check
		nextTurnCount := turnCount + 1
		if maxTurns != nil && nextTurnCount > *maxTurns {
			yield(QueryEvent{
				Type: EventMaxTurnsReached,
				MaxTurnsInfo: &MaxTurnsInfo{
					MaxTurns:  *maxTurns,
					TurnCount: nextTurnCount,
				},
			})
			return Terminal{Reason: TerminalMaxTurns, TurnCount: nextTurnCount, MaxTurns: *maxTurns}
		}

		// 21. State transition -> continue loop
		newMessages := make([]*schema.Message, 0)
		newMessages = append(newMessages, messagesForQuery...)
		newMessages = append(newMessages, assistantMessages...)
		newMessages = append(newMessages, toolResults...)

		_ = queueManager
		_ = consumedCommandUUIDs

		*state = QueryState{
			Messages:                     newMessages,
			ToolUseContext:               toolUseContext,
			TurnCount:                    nextTurnCount,
			MaxOutputTokensRecoveryCount: 0,
			HasAttemptedReactiveCompact:  false,
			StopHookActive:               stopHookActive,
			Transition:                   ContinueNextTurn,
		}
	}
}

func getAgentID(ctx *ToolUseContext) string {
	if ctx == nil {
		return ""
	}
	return ctx.AgentID
}

func getSessionID(params QueryParams, ctx *ToolUseContext) string {
	if ctx != nil {
		if sessionID := strings.TrimSpace(ctx.SessionID); sessionID != "" {
			return sessionID
		}
	}
	return strings.TrimSpace(params.SessionID)
}

func toExecutionQueryTracking(tracking *QueryTracking) *execution.QueryTracking {
	if tracking == nil {
		return nil
	}
	return &execution.QueryTracking{
		ChainID: tracking.ChainID,
		Depth:   tracking.Depth,
	}
}

func drainStreamingToolResults(executor *execution.StreamingToolExecutor, ctxDone bool) []*execution.ToolResult {
	if executor == nil {
		return nil
	}
	return executor.GetRemainingResults(ctxDone)
}

func emitStreamingToolResult(yield func(QueryEvent), toolResults *[]*schema.Message, completed *execution.ToolResult) {
	if completed == nil {
		return
	}
	for _, msg := range completed.BeforeMessages {
		if msg == nil {
			continue
		}
		yield(QueryEvent{Type: EventAttachment, AttachmentMessage: msg})
		if toolResults != nil {
			*toolResults = append(*toolResults, msg)
		}
	}
	if completed.Message != nil {
		yield(QueryEvent{Type: EventToolResult, ToolResultMessage: completed.Message})
		if toolResults != nil {
			*toolResults = append(*toolResults, completed.Message)
		}
	}
	for _, msg := range completed.AfterMessages {
		if msg == nil {
			continue
		}
		yield(QueryEvent{Type: EventAttachment, AttachmentMessage: msg})
		if toolResults != nil {
			*toolResults = append(*toolResults, msg)
		}
	}
}

func toEngineQueryEvent(evt execution.QueryEvent) QueryEvent {
	engineEvt := QueryEvent{Type: QueryEventType(evt.Type), Message: evt.Message}
	switch evt.Type {
	case execution.QueryEventType("tool_result"):
		engineEvt.ToolResultMessage = evt.Message
	case execution.QueryEventType("attachment"):
		engineEvt.AttachmentMessage = evt.Message
	}
	return engineEvt
}

func resolveFallbackRetry(err error, currentModel string, configuredFallback string) (*execution.FallbackTriggeredError, string, bool) {
	if err == nil {
		return nil, "", false
	}
	var fallbackErr *execution.FallbackTriggeredError
	if !errors.As(err, &fallbackErr) {
		return nil, "", false
	}
	retryModel := strings.TrimSpace(fallbackErr.FallbackModel)
	if retryModel == "" {
		retryModel = strings.TrimSpace(configuredFallback)
	}
	if retryModel == "" || retryModel == strings.TrimSpace(currentModel) {
		return nil, "", false
	}
	return fallbackErr, retryModel, true
}

func handleFallbackRetry(
	yield func(QueryEvent),
	toolUseContext *ToolUseContext,
	assistantMessages []*schema.Message,
	streamingExecutor *execution.StreamingToolExecutor,
	fallbackErr *execution.FallbackTriggeredError,
	retryModel string,
) {
	yield(QueryEvent{Type: EventTombstone})
	execution.YieldMissingToolResults(assistantMessages, "Model fallback triggered", func(evt execution.QueryEvent) {
		yield(toEngineQueryEvent(evt))
	})
	if streamingExecutor != nil {
		streamingExecutor.Discard()
	}
	if toolUseContext != nil && toolUseContext.Options != nil {
		toolUseContext.Options.MainLoopModel = retryModel
	}
	yield(QueryEvent{Type: EventAttachment, AttachmentMessage: newFallbackWarningMessage(fallbackErr, retryModel)})
}

func newFallbackWarningMessage(fallbackErr *execution.FallbackTriggeredError, retryModel string) *schema.Message {
	originalModel := ""
	if fallbackErr != nil {
		originalModel = fallbackErr.OriginalModel
		if retryModel == "" {
			retryModel = fallbackErr.FallbackModel
		}
	}
	if originalModel == "" {
		originalModel = "the original model"
	}
	return &schema.Message{
		Role:    schema.User,
		Content: fmt.Sprintf("Switched to %s due to high demand for %s", retryModel, originalModel),
		Extra: map[string]any{
			"is_meta":         true,
			"attachment_kind": "model_fallback",
			"level":           "warning",
			"original_model":  originalModel,
			"fallback_model":  retryModel,
		},
	}
}

func newAPIErrorMessage(content string, errorType string) *schema.Message {
	msg := &schema.Message{
		Role:    schema.Assistant,
		Content: content,
		Extra: map[string]any{
			"api_error": true,
		},
	}
	if errorType != "" {
		msg.Extra["error_type"] = errorType
	}
	return msg
}

func isAPIErrorMessage(msg *schema.Message) bool {
	if msg == nil || msg.Extra == nil {
		return false
	}
	_, ok := msg.Extra["api_error"]
	return ok
}

func lastAssistantMessage(messages []*schema.Message) *schema.Message {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i] != nil && messages[i].Role == schema.Assistant {
			return messages[i]
		}
	}
	return nil
}

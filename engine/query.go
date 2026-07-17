package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/attachments"
	"github.com/abietic/yhc/engine/budget"
	"github.com/abietic/yhc/engine/compact"
	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/prefetch"
	"github.com/abietic/yhc/engine/queue"
	"github.com/abietic/yhc/engine/recovery"
	"github.com/abietic/yhc/tools"
)

// queryEventValidator is an optional event order validator attached to a query
// execution. When non-nil, the yield wrapper will validate event ordering.
// This is package-level state for test introspection only; production code
// uses the validator embedded in queryLoop via the composable helpers.
var debugEventValidator atomic.Pointer[EventOrderValidator]

// Query runs the agent loop. Events are yielded via the callback.
// Returns a Terminal when the loop ends.
// Mirrors query.ts:219-239.
func Query(ctx context.Context, params QueryParams, yieldFn func(QueryEvent)) Terminal {
	if params.MaxTurns != nil && *params.MaxTurns < 0 {
		panic("engine: MaxTurns must be zero (unlimited) or positive")
	}
	params.repeatedToolGuard = newRepeatedToolCallGuard()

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
	terminal := productionQueryKernel().run(ctx, queryKernelRequest{
		params:               params,
		deps:                 deps,
		consumedCommandUUIDs: &consumedCommandUUIDs,
		yield:                yieldFn,
	})

	// Emit lifecycle completed for all commands consumed during this query.
	// Moved from within the loop (step 24) to post-terminal to match
	// the TS reference's query.ts:1600-1643 timing.
	for _, uuid := range consumedCommandUUIDs {
		yieldFn(QueryEvent{
			Type: EventCommandLifecycle,
			CommandLifecycle: &CommandLifecycleEvent{
				CommandUUID: uuid,
				Phase:       CommandLifecycleCompleted,
			},
		})
	}

	return terminal
}

func defaultDeps() *QueryDeps {
	return &QueryDeps{
		UUID:      generateUUID,
		CallModel: execution.CallModel,
	}
}

// generateUUID produces a UUID v4 string.
func generateUUID() string {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	buf[6] = (buf[6] & 0x0f) | 0x40 // version 4
	buf[8] = (buf[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		buf[0:4], buf[4:6], buf[6:8], buf[8:10], buf[10:16])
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

	// Initialize subsystems
	hookExecutor := params.HookExecutor
	if hookExecutor == nil {
		hookExecutor = hooks.NewExecutor()
	}
	queueManager := params.QueueManager
	if queueManager == nil {
		queueManager = queue.NewManager()
	}
	queueLifecycle := queue.NewLifecycle()
	attachmentProcessor := attachments.NewProcessor()
	memPrefetch := prefetch.NewMemoryPrefetch(params.MemoryStore, 2000)
	memPrefetch.Start(params.Messages)
	deliveredAgentNotifications := make(map[string]bool)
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

	// --- Composable helpers initialization ---
	// TurnTracker: manages turn counting and max-turn enforcement.
	var turnTrackerMaxTurns int
	if maxTurns != nil {
		turnTrackerMaxTurns = *maxTurns
	}
	turnTracker := NewTurnTracker(turnTrackerMaxTurns)

	// RecoveryManager: bounded retry cascades per error category.
	recoveryMgr := NewRecoveryManager()

	// CancellationChain: hierarchical context cancellation for tool execution.
	// Created fresh per turn inside the loop.
	var cancellationChain *CancellationChain

	// EventOrderValidator: validates event emission ordering (advisory, non-blocking).
	eventValidator := NewEventOrderValidator()
	debugEventValidator.Store(eventValidator) // expose for test introspection

	// validatedYield wraps the yield function to observe event ordering.
	originalYield := yield
	yield = func(evt QueryEvent) {
		eventValidator.Observe(evt)
		originalYield(evt)
	}

	// Main loop — mirrors query.ts:307-1728
	for {
		// Destructure state
		messages := state.Messages
		asyncHookMessages := drainAsyncHookMessages(hookExecutor)
		for _, message := range asyncHookMessages {
			if message == nil {
				continue
			}
			messages = append(messages, message)
		}
		state.Messages = messages
		turnCount := state.TurnCount
		hasAttemptedReactiveCompact := state.HasAttemptedReactiveCompact
		maxOutputTokensRecoveryCount := state.MaxOutputTokensRecoveryCount
		maxOutputTokensOverride := state.MaxOutputTokensOverride
		stopHookActive := state.StopHookActive
		toolUseContext := state.ToolUseContext
		var queryTracking *QueryTracking

		// Pause only between completed query/tool rounds. The transition callback
		// keeps acknowledgement and resume in the canonical child event stream.
		if params.AgentPauseCheckpoint != nil && toolUseContext != nil && strings.TrimSpace(toolUseContext.AgentID) != "" {
			_, pauseErr := params.AgentPauseCheckpoint(ctx, toolUseContext.AgentID, func(lifecycle AgentLifecycleEvent) {
				transition := lifecycle
				yield(QueryEvent{Type: EventAgentLifecycle, AgentLifecycle: &transition})
			})
			if pauseErr != nil {
				if errors.Is(pauseErr, context.Canceled) || errors.Is(pauseErr, context.DeadlineExceeded) {
					yield(QueryEvent{Type: EventUserInterruption, InterruptionToolUse: false})
					return Terminal{Reason: TerminalAbortedStreaming, Err: pauseErr}
				}
				return Terminal{Reason: TerminalModelError, Err: pauseErr}
			}
		}

		// --- Per-turn composable helper setup ---
		// CancellationChain: create fresh chain for this turn's tool executions.
		cancellationChain = NewCancellationChain(ctx)
		_ = cancellationChain // used below in tool execution context

		// 1. Skill discovery prefetch (per-iteration, non-blocking)
		skillPrefetch := prefetch.NewSkillPrefetch(params.SkillRegistry)
		skillPrefetch.Start(messages)

		// 2. Yield stream_request_start
		yield(QueryEvent{Type: EventStreamRequestStart})
		for _, message := range asyncHookMessages {
			if message != nil {
				yield(QueryEvent{Type: EventAttachment, AttachmentMessage: message})
			}
		}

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
		modelName := ""
		if toolUseContext != nil && toolUseContext.Options != nil {
			modelName = toolUseContext.Options.MainLoopModel
		}

		// Run pre-compact hooks. If any hook cancels, skip compaction.
		// Mirrors TS query.ts PreCompact hook firing.
		preCompactCancelled := false
		if hookExecutor != nil {
			tokenEstimate := compact.EstimateTokenCount(messagesForQuery) - snipTokensFreed
			preHookResult := hookExecutor.ExecutePreCompact(ctx, len(messagesForQuery), tokenEstimate)
			if preHookResult != nil && preHookResult.Cancel {
				preCompactCancelled = true
			}
		}

		var compactResult *compact.AutoCompactResult
		var consecutiveFailures int
		if !preCompactCancelled {
			var updatedTrackingLocal *compact.CompactTracking
			compactResult, consecutiveFailures, updatedTrackingLocal = compact.AutoCompact(
				messagesForQuery,
				string(querySource),
				compactTracking,
				snipTokensFreed,
				modelName,
				&compact.AutoCompactParams{
					Ctx:       ctx,
					ChatModel: params.SummaryModel,
				},
			)
			compactTracking = updatedTrackingLocal
			if consecutiveFailures >= 3 && compactResult == nil {
				// Circuit breaker: too many consecutive auto-compact failures.
				yield(QueryEvent{
					Type: EventAttachment,
					AttachmentMessage: &schema.Message{
						Role:    schema.User,
						Content: "Auto-compaction has failed multiple times. Context window may be under pressure.",
						Extra: map[string]any{
							"is_meta":         true,
							"attachment_kind": "auto_compact_failure_warning",
							"level":           "warning",
						},
					},
				})
			}
		}

		if compactResult != nil {
			// Persist pre-compact transcript snapshot before messages are replaced.
			// Mirrors TS query.ts compact boundary persistence — ensures the full
			// conversation history is flushed to disk before compaction overwrites it.
			if deps.Transcript != nil {
				_ = deps.Transcript.Replace(messagesForQuery)
				_ = deps.Transcript.Flush()
			}

			// Run post-compact hooks. Mirrors TS query.ts PostCompact hook firing.
			if hookExecutor != nil {
				postHookResult := hookExecutor.ExecutePostCompact(ctx,
					compactResult.PreCompactTokenCount,
					compactResult.PostCompactTokenCount,
				)
				if postHookResult != nil && len(postHookResult.Attachments) > 0 {
					compactResult.HookResults = append(compactResult.HookResults, postHookResult.Attachments...)
				}
			}

			// Update task budget if applicable
			if params.TaskBudget != nil {
				remaining := 0
				if taskBudgetRemaining != nil {
					remaining = *taskBudgetRemaining
				} else {
					remaining = params.TaskBudget.Total
				}
				remaining -= compactResult.PreCompactTokenCount
				if remaining < 0 {
					remaining = 0
				}
				taskBudgetRemaining = &remaining
			}

			postCompactMessages := compact.BuildPostCompactMessages(compactResult)

			// Apply post-compact cleanup + file state reinjection.
			// Mirrors reference postCompactCleanup + createPostCompactFileAttachments.
			projectDir := ""
			if toolUseContext != nil && toolUseContext.Options != nil {
				projectDir = toolUseContext.Options.CWD
			}
			postCompactMessages, _ = compact.ApplyPostCompact(postCompactMessages, projectDir)

			// Add plan file reinjection if available.
			if toolUseContext != nil && toolUseContext.Options != nil && toolUseContext.Options.PlanFilePath != "" {
				if planMsg := compact.CreatePlanAttachmentIfNeeded(toolUseContext.Options.PlanFilePath); planMsg != nil {
					postCompactMessages = append(postCompactMessages, planMsg)
				}
			}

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
			warningState := compact.CalculateTokenWarningState(compact.EstimateTokenCount(messagesForQuery), modelName)
			if warningState.IsAtBlockingLimit {
				// Attempt reactive compact before giving up.
				if !hasAttemptedReactiveCompact {
					reactiveResult := compact.TryReactiveCompact(messagesForQuery, string(querySource), "blocking_limit")
					if reactiveResult != nil && len(reactiveResult.Messages) > 0 {
						messagesForQuery = reactiveResult.Messages //nolint:ineffassign,staticcheck,wastedassign // preserved via state.Messages
						state.Messages = reactiveResult.Messages
						state.HasAttemptedReactiveCompact = true
						state.Transition = ContinueReactiveCompactRetry
						hasAttemptedReactiveCompact = true //nolint:ineffassign,wastedassign // preserved via state
						continue
					}
				}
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
			effortValue := ""
			if toolUseContext != nil && toolUseContext.Options != nil {
				toolInfos = toolUseContext.Options.Tools
				thinkingConfig = toolUseContext.Options.ThinkingConfig
				toolChoice = toolUseContext.Options.ToolChoice
				forcedToolName = toolUseContext.Options.ForcedToolName
				currentModel = getRuntimeMainLoopModel(toolUseContext.Options, messagesForQuery)
				isNonInteractive = toolUseContext.Options.IsNonInteractiveSession
				effortValue = toolUseContext.Options.EffortValue
			}

			modelCtx := ctx
			if toolUseContext != nil && toolUseContext.AbortController != nil && toolUseContext.AbortController.Ctx != nil {
				modelCtx = toolUseContext.AbortController.Ctx
			} else if cancellationChain != nil {
				// Wire CancellationChain: use chain's model context for in-flight model calls
				// when no explicit AbortController is configured. This allows cancelling
				// the model call on interruption without affecting tools.
				modelCtx = cancellationChain.ModelContext()
			}

			callOpts := execution.CallModelOptions{
				SystemPrompt:     fullSystemPrompt,
				UserContext:      userContext,
				ThinkingConfig:   toExecutionThinkingConfig(thinkingConfig),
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
				EffortValue:      effortValue,
			}
			if params.TaskBudget != nil {
				callOpts.TaskBudget = &execution.TaskBudget{
					Total: params.TaskBudget.Total,
				}
				if taskBudgetRemaining != nil {
					callOpts.TaskBudget.Remaining = taskBudgetRemaining
				}
			}

			// Apply tool result budget before model call (mirrors query.ts:379).
			// This prevents oversized tool results from blowing up the context window.
			if toolUseContext != nil && toolUseContext.ContentReplacementState != nil {
				var skipTools map[string]bool
				if toolUseContext.Options != nil {
					skipTools = buildSkipToolNames(toolUseContext.Options.Tools, params.ToolRegistry)
				}
				budgetResult := ApplyToolResultBudget(messagesForQuery, toolUseContext.ContentReplacementState, skipTools)
				messagesForQuery = budgetResult.Messages
				// Persist newly-decided replacements to transcript (mirrors query.ts:384 recordContentReplacement)
				if len(budgetResult.NewReplacements) > 0 && deps.Transcript != nil {
					_ = deps.Transcript.RecordContentReplacements(budgetResult.NewReplacements)
				}
			}

			preparedMessagesForCall := promptctx.PrependUserContext(messagesForQuery, userContext)

			// Normalize messages before sending to API: merge consecutive roles,
			// filter empty assistants, convert system→user, strip trailing thinking.
			preparedMessagesForCall = normalizeMessagesForAPI(preparedMessagesForCall)

			for {
				assistantMessages = nil
				toolUseBlocks = nil //nolint:wastedassign
				toolResults = nil
				needsFollowUp = false //nolint:wastedassign
				shouldPreventContinuation = state.ShouldPreventContinuation
				withheldError = nil
				withheldReason = ""
				streamingExecutor = nil

				callOpts.Model = currentModel
				retryConfig := execution.RetryConfig{
					MaxRetries:    0, // use default
					Model:         currentModel,
					FallbackModel: fallbackModel,
					QuerySource:   string(querySource),
				}
				callResult, callErr := execution.CallModelWithRetry(
					modelCtx, retryConfig,
					func(retryCtx context.Context, attempt int) (*execution.CallModelResult, error) {
						return deps.CallModel(retryCtx, params.ChatModel,
							preparedMessagesForCall, fullSystemPrompt, toolInfos, callOpts)
					},
					func(info execution.RetryWaitInfo) {
						yield(QueryEvent{
							Type: EventAttachment,
							AttachmentMessage: &schema.Message{
								Role:    schema.User,
								Content: execution.FormatRetryMessage(info),
								Extra: map[string]any{
									"is_meta":         true,
									"attachment_kind": "system_api_error",
									"level":           "warning",
									"attempt":         info.Attempt,
									"is_429":          info.Is429,
									"is_529":          info.Is529,
								},
							},
						})
					},
				)
				if fallbackErr, retryModel, ok := resolveFallbackRetry(callErr, currentModel, fallbackModel); ok {
					currentModel = retryModel
					handleFallbackRetry(yield, toolUseContext, assistantMessages, streamingExecutor, fallbackErr, retryModel, &preparedMessagesForCall)
					continue
				}
				if callErr != nil {
					// Backfill missing tool results for any orphaned tool_use blocks.
					execution.YieldMissingToolResults(assistantMessages, callErr.Error(), func(evt execution.QueryEvent) {
						yield(toEngineQueryEvent(evt))
					})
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
					PrepareForExecution: func(toolCall *schema.ToolCall) *schema.ToolCall {
						return reserveRepeatedToolCall(toolCall, params.repeatedToolGuard)
					},
					Execute: func(toolCall *schema.ToolCall) *execution.ToolResult {
						execCtx := ctx
						if toolUseContext != nil && toolUseContext.AbortController != nil && toolUseContext.AbortController.Ctx != nil {
							execCtx = toolUseContext.AbortController.Ctx
						}
						// Wire CancellationChain: derive per-tool context from the chain.
						// This allows individual tool cancellation without affecting others.
						toolUseID := ""
						if toolCall != nil {
							toolUseID = toolCall.ID
						}
						if toolUseID != "" && cancellationChain != nil {
							execCtx = cancellationChain.ToolContext(toolUseID)
						}
						// Inject progress callback so tools can stream incremental updates.
						execCtx = tools.WithProgressFn(execCtx, func(evt tools.ToolProgressEvent) {
							yield(QueryEvent{
								Type: EventToolProgress,
								ToolProgress: &ToolProgressEvent{
									ToolName:  evt.ToolName,
									ToolUseID: evt.ToolUseID,
									Content:   evt.Content,
									IsFinal:   evt.IsFinal,
								},
							})
						})
						outcome := executeToolCall(execCtx, params, hookExecutor, toolUseContext, toolCall, yield)
						// Release tool context from chain after completion.
						if toolUseID != "" && cancellationChain != nil {
							cancellationChain.ReleaseTool(toolUseID)
						}
						if outcome == nil {
							return nil
						}
						if outcome.ContextModifier != nil {
							toolUseContext = outcome.ContextModifier(toolUseContext)
						}
						result := &execution.ToolResult{
							BeforeMessages:      append([]*schema.Message(nil), outcome.BeforeResults...),
							AfterMessages:       append([]*schema.Message(nil), outcome.AfterResults...),
							PreventContinuation: outcome.PreventContinuation,
							ContextModifier: func() {
								if outcome.ContextModifier != nil {
									toolUseContext = outcome.ContextModifier(toolUseContext)
								}
							},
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
					handleFallbackRetry(yield, toolUseContext, assistantMessages, streamingExecutor, fallbackErr, retryModel, &preparedMessagesForCall)
					continue
				}
				if streamErr != nil {
					// Backfill missing tool results for any orphaned tool_use blocks.
					execution.YieldMissingToolResults(assistantMessages, streamErr.Error(), func(evt execution.QueryEvent) {
						yield(toEngineQueryEvent(evt))
					})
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

		// 8. Post-sampling hooks
		if len(assistantMessages) > 0 {
			allMessages := append(append([]*schema.Message{}, messagesForQuery...), assistantMessages...)
			hookExecutor.ExecutePostSampling(allMessages)
		}

		// 9. Abort handling (streaming path)
		if toolUseContext != nil && toolUseContext.AbortController != nil && toolUseContext.AbortController.Aborted() {
			// Wire CancellationChain: cancel on interruption to propagate to all scopes.
			if cancellationChain != nil {
				cancellationChain.Cancel("abort_streaming")
			}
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

		// 10. Yield pending tool use summary from previous turn
		// The summary was fired async at the end of the previous turn and should be ready by now.
		// Mirrors reference query.ts:1054-1060.
		if state.PendingToolUseSummary != nil {
			state.PendingToolUseSummary.Wait()
			if state.PendingToolUseSummary.Summary != "" {
				yield(QueryEvent{
					Type: EventToolUseSummary,
					ToolUseSummary: &ToolUseSummaryEvent{
						Summary:             state.PendingToolUseSummary.Summary,
						PrecedingToolUseIDs: state.PendingToolUseSummary.ToolUseIDs,
						UUID:                deps.UUID(),
						Timestamp:           time.Now().UTC().Format(time.RFC3339),
					},
				})
			}
			state.PendingToolUseSummary = nil
		}

		// 11. End-turn recovery cascade
		if !needsFollowUp {
			// Check for withheld errors
			if withheldError != nil {
				switch withheldReason {
				case "413":
					// Wire RecoveryManager: consult before attempting PTL recovery.
					recoveryPlan := recoveryMgr.TryRecover(RecoveryCategoryPTL)
					if recoveryPlan.Action == RecoveryActionSurface {
						// Exhausted PTL retries — surface error immediately.
						yield(QueryEvent{Type: EventAssistant, AssistantMessage: withheldError})
						hookExecutor.ExecuteStopFailure(withheldError)
						return Terminal{Reason: TerminalPromptTooLong}
					}
					recoveryMgr.RecordAttempt(RecoveryCategoryPTL)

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
							CompactBoundaryMessage: newRecoveryBoundaryMessage(withheldError, ptlResult.Reason),
						})
						if ptlResult.Reason == "collapse_drain_retry" {
							state.Messages = ptlResult.Messages
							state.Transition = ContinueCollapseDrainRetry
						} else {
							state.Messages = ptlResult.Messages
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
							CompactBoundaryMessage: newRecoveryBoundaryMessage(withheldError, mediaResult.Reason),
						})
						state.Messages = mediaResult.Messages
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
					// Wire RecoveryManager: track max-tokens recovery attempts.
					recoveryMgr.RecordAttempt(RecoveryCategoryMaxTokens)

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
							nextMessages := make([]*schema.Message, 0, len(messagesForQuery)+len(assistantMessages)+len(toolResults)+1)
							nextMessages = append(nextMessages, messagesForQuery...)
							nextMessages = append(nextMessages, assistantMessages...)
							nextMessages = append(nextMessages, toolResults...)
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
			emitTaskLifecycleEvents(yield, params.TaskLifecycleDrainer)
		} else {
			reservedToolCalls := reserveRepeatedToolCalls(toolUseBlocks, params.repeatedToolGuard)
			for _, batch := range partitionToolCalls(reservedToolCalls, params.ToolRegistry) {
				// Wire CancellationChain: use chain's root context for batch tool execution.
				batchCtx := ctx
				if cancellationChain != nil {
					batchCtx = cancellationChain.RootContext()
				}
				outcomes := executeToolBatch(batchCtx, params, hookExecutor, toolUseContext, batch, yield)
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
					// Apply context modifier if present (serial tools only).
					// Mirrors query.ts:1402-1407 newContext propagation.
					if outcome.ContextModifier != nil && toolUseContext != nil {
						toolUseContext = outcome.ContextModifier(toolUseContext)
						// Preserve query tracking across context updates
						if queryTracking != nil {
							toolUseContext.QueryTracking = queryTracking
						}
					}
				}
				emitTaskLifecycleEvents(yield, params.TaskLifecycleDrainer)
			}
		}

		// 14. Abort handling (tools path)
		if toolUseContext != nil && toolUseContext.AbortController != nil && toolUseContext.AbortController.Aborted() {
			// Wire CancellationChain: cancel on tool-path interruption.
			if cancellationChain != nil {
				cancellationChain.Cancel("abort_tools")
			}
			abortReason := toolUseContext.AbortController.Reason
			if abortReason != "interrupt" {
				yield(QueryEvent{Type: EventUserInterruption, InterruptionToolUse: true})
			}
			nextTurnCount := turnCount + 1
			if maxTurns != nil && *maxTurns > 0 && nextTurnCount > *maxTurns {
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

		// 17. Queue drain — consume queued commands and inject as attachment messages
		// Mirrors query.ts:1547-1643.
		isMainThread := toolUseContext == nil || toolUseContext.AgentID == ""
		agentID := getAgentID(toolUseContext)
		sleepRan := checkSleepRan(toolResults)
		drained := queueManager.Drain(queue.PriorityNext, isMainThread, agentID, sleepRan)
		if isMainThread && params.AgentNotificationDrainer != nil {
			drained = append(drained, drainAgentNotificationsAsCommands(
				params.AgentNotificationDrainer,
				deps.UUID,
				deliveredAgentNotifications,
			)...)
		}
		if isMainThread && params.AgentProgressDrainer != nil {
			for _, progress := range drainAgentProgressEvents(params.AgentProgressDrainer) {
				yield(QueryEvent{Type: EventTaskProgress, TaskProgress: progress})
			}
		}
		if !isMainThread && params.AgentPendingMessageDrainer != nil {
			for _, msg := range params.AgentPendingMessageDrainer(agentID) {
				commandUUID := deps.UUID()
				if metadataUUID, ok := msg.Metadata["command_uuid"].(string); ok && strings.TrimSpace(metadataUUID) != "" {
					commandUUID = metadataUUID
				}
				drained = append(drained, &queue.Command{
					UUID:        commandUUID,
					Mode:        "prompt",
					AgentID:     agentID,
					Priority:    queue.PriorityNext,
					Prompt:      msg.Content,
					IsMeta:      true,
					Origin:      "coordinator",
					Provenance:  "send_message",
					PayloadFrom: msg.From,
					PayloadTo:   msg.To,
				})
			}
		}
		if len(drained) > 0 {
			params.repeatedToolGuard.reset()
		}
		for _, cmd := range drained {
			// Emit lifecycle started
			queueLifecycle.MarkStarted(cmd.UUID)
			yield(QueryEvent{
				Type: EventCommandLifecycle,
				CommandLifecycle: &CommandLifecycleEvent{
					CommandUUID: cmd.UUID,
					Phase:       CommandLifecycleStarted,
				},
			})
			// Convert command to attachment message
			attachMsg := commandToAttachmentMessage(cmd)
			yield(QueryEvent{Type: EventAttachment, AttachmentMessage: attachMsg})
			toolResults = append(toolResults, attachMsg)
			*consumedCommandUUIDs = append(*consumedCommandUUIDs, cmd.UUID)
		}

		// 18. Attachments
		atts := attachmentProcessor.GetAttachments(messagesForQuery, toolResults)
		for _, a := range atts {
			yield(QueryEvent{Type: EventAttachment, AttachmentMessage: a})
			toolResults = append(toolResults, a)
		}

		// 19. Memory prefetch
		memResults := memPrefetch.Collect()
		for _, m := range memResults {
			yield(QueryEvent{Type: EventAttachment, AttachmentMessage: m})
			toolResults = append(toolResults, m)
		}

		// 20. Skill prefetch
		skillResults := skillPrefetch.Collect()
		for _, s := range skillResults {
			yield(QueryEvent{Type: EventAttachment, AttachmentMessage: s})
			toolResults = append(toolResults, s)
		}

		// 20.5. Structured output retry limit check
		// Reference: QueryEngine.ts:1004-1048
		if params.JSONSchema != nil {
			maxRetries := params.MaxStructuredOutputRetries
			if maxRetries <= 0 {
				maxRetries = 5
			}
			calls := countSyntheticOutputCalls(messages)
			if calls >= maxRetries {
				terminal := Terminal{Reason: TerminalMaxStructuredOutputRetries}
				yield(QueryEvent{Type: EventTerminal, TerminalInfo: &terminal})
				return terminal
			}
		}
		// 21. Max turns check
		// Wire TurnTracker: advance the tracker and use it for exhaustion check.
		turnAdvance := turnTracker.Advance()
		nextTurnCount := turnCount + 1
		if !turnAdvance.Allowed || (maxTurns != nil && *maxTurns > 0 && nextTurnCount > *maxTurns) {
			maxTurnsInfo := turnAdvance.ToMaxTurnsInfo()
			if maxTurnsInfo == nil {
				// Fallback to inline calculation if tracker didn't catch it
				maxTurnsInfo = &MaxTurnsInfo{
					MaxTurns:  *maxTurns,
					TurnCount: nextTurnCount,
				}
			}
			yield(QueryEvent{
				Type:         EventMaxTurnsReached,
				MaxTurnsInfo: maxTurnsInfo,
			})
			// Mark turn ending in event validator before terminal.
			eventValidator.MarkTurnEnding()
			// Notify via hooks that max turns was reached.
			hookExecutor.ExecuteNotification(ctx, "warning",
				fmt.Sprintf("Max turns reached (%d/%d)", maxTurnsInfo.TurnCount, maxTurnsInfo.MaxTurns),
				map[string]any{"max_turns": maxTurnsInfo.MaxTurns, "turn_count": maxTurnsInfo.TurnCount})
			return Terminal{Reason: TerminalMaxTurns, TurnCount: maxTurnsInfo.TurnCount, MaxTurns: maxTurnsInfo.MaxTurns}
		}

		// 22. Tool refresh between turns (mirrors query.ts:1660-1671)
		if toolUseContext != nil && toolUseContext.Options != nil && toolUseContext.Options.RefreshTools != nil {
			refreshed := toolUseContext.Options.RefreshTools()
			if refreshed != nil {
				toolUseContext.Options.Tools = refreshed
			}
		}

		// 23. Fire async tool use summary generation (mirrors query.ts:1411-1481)
		var nextPendingToolUseSummary *ToolUseSummaryPromise
		if params.EmitToolUseSummaries &&
			params.SummaryModel != nil &&
			len(toolUseBlocks) > 0 &&
			(toolUseContext == nil || toolUseContext.AgentID == "") &&
			(toolUseContext == nil || toolUseContext.AbortController == nil || !toolUseContext.AbortController.Aborted()) {
			nextPendingToolUseSummary = generateToolUseSummaryAsync(
				ctx, params.SummaryModel,
				toolUseBlocks, toolResults, assistantMessages, deps,
			)
		}

		// 24. Command lifecycle completed emission moved to post-terminal in Query().
		// UUIDs are accumulated in consumedCommandUUIDs across the full query lifecycle.

		// 25. State transition -> continue loop
		// Wire RecoveryManager: reset counters on successful turn completion.
		recoveryMgr.ResetAll()
		// Wire EventOrderValidator: mark turn ending before next iteration.
		eventValidator.MarkTurnEnding()

		newMessages := make([]*schema.Message, 0)
		newMessages = append(newMessages, messagesForQuery...)
		newMessages = append(newMessages, assistantMessages...)
		newMessages = append(newMessages, toolResults...)

		*state = QueryState{
			Messages:                     newMessages,
			ToolUseContext:               toolUseContext,
			TurnCount:                    nextTurnCount,
			MaxOutputTokensRecoveryCount: 0,
			HasAttemptedReactiveCompact:  false,
			StopHookActive:               stopHookActive,
			PendingToolUseSummary:        nextPendingToolUseSummary,
			Transition:                   ContinueNextTurn,
		}
	}
}

func newRecoveryBoundaryMessage(message *schema.Message, reason string) *schema.Message {
	if message == nil {
		return nil
	}
	cloned := *message
	cloned.Extra = cloneMessageExtra(message.Extra)
	if cloned.Extra == nil {
		cloned.Extra = make(map[string]any)
	}
	cloned.Extra["subtype"] = "recovery_boundary"
	cloned.Extra["recovery_reason"] = reason
	return &cloned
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

func toExecutionThinkingConfig(config *ThinkingConfig) *execution.ThinkingConfig {
	if config == nil {
		return nil
	}
	return &execution.ThinkingConfig{
		Type:         config.Type,
		BudgetTokens: config.BudgetTokens,
	}
}

func drainStreamingToolResults(executor *execution.StreamingToolExecutor, ctxDone bool) []*execution.ToolResult {
	if executor == nil {
		return nil
	}
	return executor.GetRemainingResults(ctxDone)
}

// buildSkipToolNames builds the set of tool names whose results should skip budget enforcement.
// In the reference, tools with maxResultSizeChars=Infinity (like Read, Bash) are skipped.
// We derive this from ToolRegistry.SkipResultBudget or fall back to a known allowlist.
func buildSkipToolNames(toolInfos []*schema.ToolInfo, registry *tools.Registry) map[string]bool {
	skip := make(map[string]bool)
	if registry != nil {
		for _, info := range toolInfos {
			if info == nil {
				continue
			}
			if impl, ok := registry.Get(info.Name); ok && impl.SkipResultBudget {
				skip[info.Name] = true
			}
		}
	}
	if len(skip) == 0 {
		// Fallback allowlist matching reference behavior
		for _, name := range []string{"Read", "Bash", "Write"} {
			skip[name] = true
		}
	}
	return skip
}

func emitStreamingToolResult(yield func(QueryEvent), toolResults *[]*schema.Message, completed *execution.ToolResult) {
	if completed == nil {
		return
	}
	if completed.ContextModifier != nil {
		completed.ContextModifier()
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

func resolveFallbackRetry(err error, currentModel, configuredFallback string) (*execution.FallbackTriggeredError, string, bool) {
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
	preparedMessages *[]*schema.Message,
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

	// Strip signature blocks (thinking/redacted_thinking) from messages before retry.
	// Thinking signatures are model-bound; replaying protected-thinking blocks
	// from one model to a different fallback model causes 400 errors.
	// Mirrors query.ts:927-929.
	if preparedMessages != nil && os.Getenv("USER_TYPE") == "ant" {
		*preparedMessages = stripSignatureBlocks(*preparedMessages)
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

func newAPIErrorMessage(content, errorType string) *schema.Message {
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

// commandToAttachmentMessage converts a queued command into an attachment message
// injected between turns. Mirrors query.ts:1580-1597.
func commandToAttachmentMessage(cmd *queue.Command) *schema.Message {
	content := cmd.Prompt
	if content == "" {
		content = fmt.Sprintf("[%s command: %s]", cmd.Mode, cmd.UUID)
	}
	extra := map[string]any{
		"is_meta":          true,
		"attachment_kind":  "queued_command",
		"command_uuid":     cmd.UUID,
		"command_mode":     cmd.Mode,
		"command_priority": string(cmd.Priority),
	}
	if cmd.IsMeta {
		extra["is_meta"] = true
	} else {
		extra["is_meta"] = false
	}
	if cmd.AgentID != "" {
		extra["command_agent_id"] = cmd.AgentID
	}
	if cmd.Origin != "" {
		extra["command_origin"] = cmd.Origin
	}
	if cmd.Provenance != "" {
		extra["command_provenance"] = cmd.Provenance
	}
	if cmd.PayloadFrom != "" {
		extra["payload_from"] = cmd.PayloadFrom
	}
	if cmd.PayloadTo != "" {
		extra["payload_to"] = cmd.PayloadTo
	}
	if cmd.TaskNotificationStatus != "" {
		extra["task_notification_status"] = cmd.TaskNotificationStatus
	}
	if cmd.TaskNotificationAgentID != "" {
		extra["task_notification_agent_id"] = cmd.TaskNotificationAgentID
	}
	if cmd.TaskNotificationToolUseID != "" {
		extra["task_notification_tool_use_id"] = cmd.TaskNotificationToolUseID
	}
	if cmd.TaskNotificationDescription != "" {
		extra["task_notification_description"] = cmd.TaskNotificationDescription
	}
	if cmd.TaskNotificationOutputFile != "" {
		extra["task_notification_output_file"] = cmd.TaskNotificationOutputFile
	}
	message := &schema.Message{
		Role:    schema.User,
		Content: content,
		Extra:   extra,
	}
	if len(cmd.Images) > 0 {
		parts := []schema.MessageInputPart{{Type: schema.ChatMessagePartTypeText, Text: content}}
		for _, image := range cmd.Images {
			if image.Base64Data == "" || image.MIMEType == "" {
				continue
			}
			data := image.Base64Data
			parts = append(parts, schema.MessageInputPart{
				Type: schema.ChatMessagePartTypeImageURL,
				Image: &schema.MessageInputImage{MessagePartCommon: schema.MessagePartCommon{
					Base64Data: &data, MIMEType: image.MIMEType,
				}},
				Extra: map[string]any{"name": image.Name, "path": image.Path},
			})
		}
		message.UserInputMultiContent = parts
	}
	return message
}

func drainAgentNotificationsAsCommands(
	drain func() []tools.AgentNotification,
	uuid func() string,
	delivered map[string]bool,
) []*queue.Command {
	if drain == nil {
		return nil
	}
	if uuid == nil {
		uuid = generateUUID
	}
	notifications := drain()
	if len(notifications) == 0 {
		return nil
	}
	commands := make([]*queue.Command, 0, len(notifications))
	for _, notification := range notifications {
		if !isTerminalAgentNotificationStatus(notification.Status) || strings.TrimSpace(notification.Message) == "" {
			continue
		}
		key := agentNotificationDeliveryKey(notification)
		if delivered != nil {
			if delivered[key] {
				continue
			}
			delivered[key] = true
		}
		commandUUID := uuid()
		if strings.TrimSpace(commandUUID) == "" {
			commandUUID = generateUUID()
		}
		commands = append(commands, &queue.Command{
			UUID:                        commandUUID,
			Mode:                        "task-notification",
			Priority:                    queue.PriorityNext,
			Prompt:                      notification.Message,
			IsMeta:                      true,
			Origin:                      "task-notification",
			Provenance:                  "agent_notification",
			TaskNotificationStatus:      notification.Status,
			TaskNotificationAgentID:     notification.AgentID,
			TaskNotificationToolUseID:   notification.ToolUseID,
			TaskNotificationDescription: notification.Description,
			TaskNotificationOutputFile:  notification.OutputFile,
		})
	}
	return commands
}

func agentNotificationDeliveryKey(notification tools.AgentNotification) string {
	return strings.Join([]string{
		notification.AgentID,
		notification.ToolUseID,
		notification.Status,
		notification.Message,
	}, "\x00")
}

func isTerminalAgentNotificationStatus(status string) bool {
	switch status {
	case "completed", "failed", "aborted", "killed":
		return true
	default:
		return false
	}
}

func drainAgentProgressEvents(drain func() []tools.AgentProgressEvent) []*TaskProgressEvent {
	if drain == nil {
		return nil
	}
	snapshots := drain()
	if len(snapshots) == 0 {
		return nil
	}
	events := make([]*TaskProgressEvent, 0, len(snapshots))
	for _, snapshot := range snapshots {
		if snapshot.Type != "system" || snapshot.Subtype != "task_progress" || strings.TrimSpace(snapshot.TaskID) == "" {
			continue
		}
		recent := make([]TaskProgressActivity, 0, len(snapshot.RecentActivities))
		for _, activity := range snapshot.RecentActivities {
			recent = append(recent, TaskProgressActivity{
				ToolName:    activity.ToolName,
				Description: activity.ActivityDescription,
				IsSearch:    activity.IsSearch,
				IsRead:      activity.IsRead,
			})
		}
		events = append(events, &TaskProgressEvent{
			Type:        snapshot.Type,
			Subtype:     snapshot.Subtype,
			TaskID:      snapshot.TaskID,
			ToolUseID:   snapshot.ToolUseID,
			Description: snapshot.Description,
			Usage: TaskProgressUsage{
				TotalTokens: snapshot.Usage.TotalTokens,
				ToolUses:    snapshot.Usage.ToolUses,
				DurationMS:  snapshot.Usage.DurationMS,
			},
			LastToolName:     snapshot.LastToolName,
			Summary:          snapshot.Summary,
			RecentActivities: recent,
		})
	}
	return events
}

func emitTaskLifecycleEvents(yield func(QueryEvent), drain func() []tools.TaskLifecycleEvent) {
	if yield == nil || drain == nil {
		return
	}
	for _, evt := range drain() {
		if evt.Task == nil {
			continue
		}
		yield(QueryEvent{
			Type: EventTaskLifecycle,
			TaskLifecycle: &TaskLifecycleEvent{
				Phase:         string(evt.Phase),
				TaskID:        evt.Task.ID,
				Subject:       evt.Task.Subject,
				Description:   evt.Task.Description,
				ActiveForm:    evt.Task.ActiveForm,
				Status:        string(evt.Task.Status),
				Owner:         evt.Task.Owner,
				UpdatedFields: append([]string(nil), evt.UpdatedFields...),
				UpdatedAt:     evt.Task.UpdatedAt,
			},
		})
	}
}

// getRuntimeMainLoopModel selects the model for this iteration based on
// the user-specified model setting and permission mode.
// Mirrors src/utils/model/model.ts:getRuntimeMainLoopModel.
func getRuntimeMainLoopModel(opts *ToolUseOptions, messages []*schema.Message) string {
	if opts == nil {
		return ""
	}
	mainLoopModel := opts.MainLoopModel
	modelSetting := opts.ModelSetting
	permMode := opts.PermissionMode

	if modelSetting == "" {
		return mainLoopModel
	}

	// "opusplan": use Opus in plan mode unless context exceeds 200k tokens.
	if modelSetting == "opusplan" && permMode == permission.ModePlan {
		if !doesMostRecentAssistantMessageExceed200k(messages) {
			return getDefaultOpusModel()
		}
	}

	// "haiku" in plan mode: upgrade to Sonnet ("sonnetplan" by default).
	if modelSetting == "haiku" && permMode == permission.ModePlan {
		return getDefaultSonnetModel()
	}

	return mainLoopModel
}

// getDefaultOpusModel returns the default Opus model name.
// Mirrors src/utils/model/model.ts:getDefaultOpusModel.
func getDefaultOpusModel() string {
	if v := os.Getenv("ANTHROPIC_DEFAULT_OPUS_MODEL"); v != "" {
		return v
	}
	return "claude-3-opus-20240229"
}

// getDefaultSonnetModel returns the default Sonnet model name.
// Mirrors src/utils/model/model.ts:getDefaultSonnetModel.
func getDefaultSonnetModel() string {
	if v := os.Getenv("ANTHROPIC_DEFAULT_SONNET_MODEL"); v != "" {
		return v
	}
	return "claude-sonnet-4-20250514"
}

// doesMostRecentAssistantMessageExceed200k checks whether the most recent
// assistant message's estimated token usage exceeds 200,000 tokens.
// Mirrors src/utils/tokens.ts:doesMostRecentAssistantMessageExceed200k.
func doesMostRecentAssistantMessageExceed200k(messages []*schema.Message) bool {
	const threshold = 200000
	lastAsst := lastAssistantMessage(messages)
	if lastAsst == nil {
		return false
	}
	return compact.EstimateTokenCount([]*schema.Message{lastAsst}) > threshold
}

// stripSignatureBlocks removes thinking/reasoning content from all assistant
// messages. Thinking signatures are bound to the model/API key that generated
// them; replaying them to a different model causes 400 errors.
// Mirrors src/utils/messages.ts:stripSignatureBlocks.
func stripSignatureBlocks(messages []*schema.Message) []*schema.Message {
	changed := false
	result := make([]*schema.Message, len(messages))
	for i, msg := range messages {
		if msg == nil || msg.Role != schema.Assistant {
			result[i] = msg
			continue
		}
		if msg.ReasoningContent == "" {
			result[i] = msg
			continue
		}
		// Clone the message without the reasoning content.
		clone := *msg
		clone.ReasoningContent = ""
		result[i] = &clone
		changed = true
	}
	if !changed {
		return messages
	}
	return result
}

// normalizeMessagesForAPI prepares the message list for API submission.
// Implements the full normalization pipeline ported from
// src/utils/messages.ts:normalizeMessagesForAPI:
//   - Filters nil entries and virtual (display-only) messages
//   - Converts system-role messages to user-role with "[system] " prefix
//   - Filters empty-content assistant messages
//   - Merges consecutive user messages
//   - Merges consecutive assistant messages
//   - Strips trailing thinking/reasoning from the last assistant message
//   - Ensures non-empty assistant content when ToolCalls are present
//   - Sanitizes error tool result content
func normalizeMessagesForAPI(messages []*schema.Message) []*schema.Message {
	if len(messages) == 0 {
		return messages
	}

	// hasSpecialSubtype returns true if a message carries metadata that should
	// prevent it from being merged with adjacent messages of the same role.
	hasSpecialSubtype := func(msg *schema.Message) bool {
		if msg == nil || msg.Extra == nil {
			return false
		}
		if _, ok := msg.Extra["subtype"]; ok {
			return true
		}
		if _, ok := msg.Extra["is_meta"]; ok {
			return true
		}
		return false
	}

	result := make([]*schema.Message, 0, len(messages))
	for _, msg := range messages {
		// Step 1: Filter nil messages.
		if msg == nil {
			continue
		}

		// Step 2: Filter virtual (display-only) messages.
		if msg.Extra != nil {
			if v, ok := msg.Extra["virtual"]; ok {
				if bv, isBool := v.(bool); isBool && bv {
					continue
				}
			}
		}

		// Step 3: Convert system-role messages to user-role with prefix.
		// Many APIs don't support system role mid-conversation.
		if msg.Role == schema.System {
			converted := &schema.Message{
				Role:    schema.User,
				Content: "[system] " + msg.Content,
				Extra:   msg.Extra,
			}
			// Merge with previous user message if present, but skip merging
			// when either message has special metadata (compact boundaries, etc.).
			if len(result) > 0 && result[len(result)-1].Role == schema.User &&
				!hasSpecialSubtype(result[len(result)-1]) && !hasSpecialSubtype(converted) {
				last := result[len(result)-1]
				merged := *last
				if merged.Content != "" && converted.Content != "" {
					merged.Content = merged.Content + "\n\n" + converted.Content
				} else if converted.Content != "" {
					merged.Content = converted.Content
				}
				result[len(result)-1] = &merged
			} else {
				result = append(result, converted)
			}
			continue
		}

		// Step 4: Filter assistant messages with no Content and no ToolCalls.
		// These are orphaned thinking-only messages left by compaction,
		// fallback retry, or stream interruptions. An assistant message
		// with only ReasoningContent is illegal for the API — stripping
		// reasoning in Step 7 would leave an empty message that causes:
		// "Invalid assistant message: content or tool_calls must be set".
		if msg.Role == schema.Assistant && msg.Content == "" && len(msg.ToolCalls) == 0 {
			continue
		}

		// Step 5: Merge consecutive user messages (required by Bedrock,
		// harmless for 1P API which merges automatically).
		// Skip merging if either message has special metadata (e.g., compact boundaries).
		if msg.Role == schema.User && len(result) > 0 {
			last := result[len(result)-1]
			if last.Role == schema.User && !hasSpecialSubtype(last) && !hasSpecialSubtype(msg) {
				merged := *last
				if merged.Content != "" && msg.Content != "" {
					merged.Content = merged.Content + "\n\n" + msg.Content
				} else if msg.Content != "" {
					merged.Content = msg.Content
				}
				result[len(result)-1] = &merged
				continue
			}
		}

		// Step 6: Merge consecutive assistant messages.
		// Skip merging if either message has special metadata.
		if msg.Role == schema.Assistant && len(result) > 0 {
			last := result[len(result)-1]
			if last.Role == schema.Assistant && !hasSpecialSubtype(last) && !hasSpecialSubtype(msg) {
				merged := *last
				// Merge Content.
				if merged.Content != "" && msg.Content != "" {
					merged.Content = merged.Content + "\n\n" + msg.Content
				} else if msg.Content != "" {
					merged.Content = msg.Content
				}
				// Merge ToolCalls.
				if len(msg.ToolCalls) > 0 {
					merged.ToolCalls = append(merged.ToolCalls, msg.ToolCalls...)
				}
				// Merge ReasoningContent.
				if merged.ReasoningContent != "" && msg.ReasoningContent != "" {
					merged.ReasoningContent = merged.ReasoningContent + "\n\n" + msg.ReasoningContent
				} else if msg.ReasoningContent != "" {
					merged.ReasoningContent = msg.ReasoningContent
				}
				result[len(result)-1] = &merged
				continue
			}
		}

		result = append(result, msg)
	}

	// Step 7: Strip trailing thinking/reasoning from the last assistant message.
	// If the last assistant has ReasoningContent, strip it to avoid confusing
	// the next API call. Covers both cases: when Content is present (partial
	// thinking left from streaming) and when only thinking remains.
	if len(result) > 0 {
		last := result[len(result)-1]
		if last.Role == schema.Assistant && last.ReasoningContent != "" {
			clone := *last
			clone.ReasoningContent = ""
			result[len(result)-1] = &clone
		}
	}

	// Step 8: Ensure non-empty assistant content.
	// If an assistant message has ToolCalls but empty Content, set Content to
	// a single space (API requirement for some providers).
	for i, msg := range result {
		if msg.Role == schema.Assistant && msg.Content == "" && len(msg.ToolCalls) > 0 {
			clone := *msg
			clone.Content = " "
			result[i] = &clone
		}
	}

	// Step 9: Sanitize error tool results.
	// Tool messages with is_error=true that have empty Content should get
	// a placeholder to prevent API rejection.
	for i, msg := range result {
		if msg.Role == schema.Tool && msg.Extra != nil {
			if v, ok := msg.Extra["is_error"]; ok {
				if bv, isBool := v.(bool); isBool && bv {
					if strings.TrimSpace(msg.Content) == "" {
						clone := *msg
						clone.Content = "[Tool execution error]"
						result[i] = &clone
					}
				}
			}
		}
	}

	// Step 10: Ensure every assistant tool_call has a matching tool result.
	// After interruptions, compaction, or other message pipeline operations,
	// an assistant message with ToolCalls may lack corresponding tool result
	// messages. The API requires each tool_call_id to have a following tool
	// message. Synthesize placeholders for any that are missing.
	result = ensureToolCallResultPairing(result)

	return result
}

// ensureToolCallResultPairing checks that every tool call in assistant messages
// has a corresponding tool result message IMMEDIATELY following it (before any
// non-tool message). The API requires tool results to be adjacent to their
// assistant message. If any are missing or misplaced (due to interruption,
// compaction, message reordering, or other pipeline operations), synthetic
// placeholder results are inserted immediately after the assistant message's
// tool result group. Orphaned tool messages (those not adjacent to a matching
// assistant) are removed to prevent API rejection.
func ensureToolCallResultPairing(messages []*schema.Message) []*schema.Message {
	// Quick check: scan for any assistant with tool_calls that might need repair.
	hasToolCalls := false
	for _, msg := range messages {
		if msg != nil && msg.Role == schema.Assistant && len(msg.ToolCalls) > 0 {
			hasToolCalls = true
			break
		}
	}
	if !hasToolCalls {
		return messages
	}

	// Rebuild: adjacent tool results are consumed by the inner loop after each
	// assistant message. Any tool message encountered in the OUTER loop is
	// therefore non-adjacent (orphaned) and gets dropped.
	out := make([]*schema.Message, 0, len(messages)+4)
	for i := 0; i < len(messages); i++ {
		msg := messages[i]
		if msg == nil {
			continue
		}

		// Drop orphaned tool results — they are not adjacent to any assistant
		// with matching tool_calls. Adjacent tool results are consumed by the
		// inner loop below, so they never reach this check.
		if msg.Role == schema.Tool {
			continue
		}

		out = append(out, msg)

		if msg.Role != schema.Assistant || len(msg.ToolCalls) == 0 {
			continue
		}

		// Collect tool_call_ids that need results for this assistant.
		needed := make(map[string]string, len(msg.ToolCalls)) // id → function name
		for _, tc := range msg.ToolCalls {
			if tc.ID != "" {
				needed[tc.ID] = tc.Function.Name
			}
		}

		// Consume immediately adjacent tool result messages that belong to this
		// assistant. Streaming persistence can leave delayed or duplicate results
		// next to a later assistant message; forwarding those results makes the
		// provider see a tool_call_id that was never issued by that assistant.
		for i+1 < len(messages) && messages[i+1] != nil && messages[i+1].Role == schema.Tool {
			i++
			toolResult := messages[i]
			toolName, expected := needed[toolResult.ToolCallID]
			if !expected {
				continue
			}
			if toolResult.ToolName == "" && toolName != "" {
				clone := *toolResult
				clone.ToolName = toolName
				toolResult = &clone
			}
			out = append(out, toolResult)
			delete(needed, toolResult.ToolCallID)
		}

		// Synthesize placeholders for tool_calls not answered in the
		// immediate group (even if they exist elsewhere in the conversation).
		for _, tc := range msg.ToolCalls {
			if tc.ID == "" {
				continue
			}
			if _, still := needed[tc.ID]; !still {
				continue
			}
			out = append(out, &schema.Message{
				Role:       schema.Tool,
				Content:    "[Tool result unavailable - execution was interrupted]",
				ToolCallID: tc.ID,
				ToolName:   tc.Function.Name,
			})
			delete(needed, tc.ID)
		}
	}
	return out
}

// checkSleepRan returns true if any tool result in this turn was from the Sleep tool.
func checkSleepRan(toolResults []*schema.Message) bool {
	for _, msg := range toolResults {
		if msg != nil && msg.ToolName == "Sleep" {
			return true
		}
	}
	return false
}

// countSyntheticOutputCalls counts how many times the SyntheticOutput tool
// was called across all messages. Used for the structured output retry limit.
// Reference: QueryEngine.ts:1004-1010 (countToolCalls with SYNTHETIC_OUTPUT_TOOL_NAME)
func countSyntheticOutputCalls(messages []*schema.Message) int {
	count := 0
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		for _, tc := range msg.ToolCalls {
			if tc.Function.Name == "SyntheticOutput" {
				count++
			}
		}
	}
	return count
}

package engine

import (
	"context"

	"github.com/cloudwego/eino/schema"

	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/tools"
)

// canonicalModelRoundInput contains the live dependencies for one model
// boundary invocation. It is deliberately passed on the node execution stack
// and must never be persisted in Compose Graph local state.
type canonicalModelRoundInput struct {
	params                    QueryParams
	deps                      *QueryDeps
	messagesForQuery          []*schema.Message
	fullSystemPrompt          *schema.Message
	userContext               map[string]string
	queryTracking             *QueryTracking
	taskBudgetRemaining       *int
	maxOutputTokensOverride   *int
	toolUseContext            *ToolUseContext
	cancellationChain         *CancellationChain
	hookExecutor              *hooks.Executor
	shouldPreventContinuation bool
	deferToolExecution        bool
	yield                     func(QueryEvent)
}

// canonicalModelRoundResult is returned only after ProcessStream has classified
// and committed or rejected the complete provider stream. Graph branches may
// inspect this value; partial stream chunks never cross this boundary.
type canonicalModelRoundResult struct {
	messagesForQuery          []*schema.Message
	assistantMessages         []*schema.Message
	toolUseBlocks             []*schema.ToolCall
	toolResults               []*schema.Message
	needsFollowUp             bool
	toolCallsCommitted        bool
	shouldPreventContinuation bool
	withheldError             *schema.Message
	withheldReason            string
	streamingExecutor         *execution.StreamingToolExecutor
	toolUseContext            *ToolUseContext
	terminal                  *Terminal
}

// runCanonicalModelRound owns the model-facing part of one query iteration:
// request preparation, model-visible tool projection, exact provider options,
// retry/fallback, streamed-message normalization, and the terminal commit
// classification. ProjectGraph uses this as its single model-round boundary.
func runCanonicalModelRound(
	ctx context.Context,
	input canonicalModelRoundInput,
) canonicalModelRoundResult {
	result := canonicalModelRoundResult{
		messagesForQuery:          input.messagesForQuery,
		shouldPreventContinuation: input.shouldPreventContinuation,
		toolUseContext:            input.toolUseContext,
	}
	if input.params.ChatModel == nil {
		result.assistantMessages = make([]*schema.Message, 0)
		result.toolUseBlocks = make([]*schema.ToolCall, 0)
		result.toolResults = make([]*schema.Message, 0)
		return result
	}

	toolInfos := make([]*schema.ToolInfo, 0)
	var thinkingConfig *ThinkingConfig
	toolChoice := ""
	forcedToolName := ""
	currentModel := ""
	isNonInteractive := false
	effortValue := ""
	if result.toolUseContext != nil && result.toolUseContext.Options != nil {
		toolInfos = result.toolUseContext.Options.Tools
		thinkingConfig = result.toolUseContext.Options.ThinkingConfig
		toolChoice = result.toolUseContext.Options.ToolChoice
		forcedToolName = result.toolUseContext.Options.ForcedToolName
		currentModel = getRuntimeMainLoopModel(result.toolUseContext.Options, result.messagesForQuery)
		isNonInteractive = result.toolUseContext.Options.IsNonInteractiveSession
		effortValue = result.toolUseContext.Options.EffortValue
	}

	modelCtx := ctx
	if result.toolUseContext != nil &&
		result.toolUseContext.AbortController != nil &&
		result.toolUseContext.AbortController.Ctx != nil {
		modelCtx = result.toolUseContext.AbortController.Ctx
	} else if input.cancellationChain != nil {
		modelCtx = input.cancellationChain.ModelContext()
	}

	callOpts := execution.CallModelOptions{
		SystemPrompt:     input.fullSystemPrompt,
		UserContext:      input.userContext,
		ThinkingConfig:   toExecutionThinkingConfig(thinkingConfig),
		Tools:            toolInfos,
		Signal:           modelCtx,
		Model:            currentModel,
		ToolChoice:       toolChoice,
		ForcedToolName:   forcedToolName,
		IsNonInteractive: isNonInteractive,
		FallbackModel:    input.params.FallbackModel,
		QuerySource:      string(input.params.QuerySource),
		QueryTracking:    toExecutionQueryTracking(input.queryTracking),
		AgentID:          getAgentID(result.toolUseContext),
		SessionID:        getSessionID(input.params, result.toolUseContext),
		SkipCacheWrite:   input.params.SkipCacheWrite,
		MaxOutputTokens:  input.maxOutputTokensOverride,
		EffortValue:      effortValue,
	}
	initialModel := currentModel
	if input.params.TaskBudget != nil {
		callOpts.TaskBudget = &execution.TaskBudget{
			Total: input.params.TaskBudget.Total,
		}
		if input.taskBudgetRemaining != nil {
			callOpts.TaskBudget.Remaining = input.taskBudgetRemaining
		}
	}

	if result.toolUseContext != nil && result.toolUseContext.ContentReplacementState != nil {
		var skipTools map[string]bool
		if result.toolUseContext.Options != nil {
			skipTools = buildSkipToolNames(result.toolUseContext.Options.Tools, input.params.ToolRegistry)
		}
		budgetResult := ApplyToolResultBudget(
			result.messagesForQuery,
			result.toolUseContext.ContentReplacementState,
			skipTools,
		)
		result.messagesForQuery = budgetResult.Messages
		if len(budgetResult.NewReplacements) > 0 && input.deps.Transcript != nil {
			_ = input.deps.Transcript.RecordContentReplacements(budgetResult.NewReplacements)
		}
	}

	preparedMessagesForCall := promptctx.PrependUserContext(
		result.messagesForQuery,
		input.userContext,
	)
	preparedMessagesForCall = normalizeMessagesForAPI(preparedMessagesForCall)

	for {
		result.assistantMessages = nil
		result.toolUseBlocks = nil
		result.toolResults = nil
		result.needsFollowUp = false
		result.shouldPreventContinuation = input.shouldPreventContinuation
		result.withheldError = nil
		result.withheldReason = ""
		result.streamingExecutor = nil

		callOpts.Model = currentModel
		callOpts.EffortValue = effortValue
		if currentModel != initialModel {
			// The active-model capability gate does not authorize a fallback
			// provider. A fallback is therefore sent without provider-specific
			// reasoning effort unless a future resolver proves that route too.
			callOpts.EffortValue = ""
		}
		retryConfig := execution.RetryConfig{
			MaxRetries:    0,
			Model:         currentModel,
			FallbackModel: input.params.FallbackModel,
			QuerySource:   string(input.params.QuerySource),
		}
		callResult, callErr := execution.CallModelWithRetry(
			modelCtx,
			retryConfig,
			func(retryCtx context.Context, _ int) (*execution.CallModelResult, error) {
				return input.deps.CallModel(
					retryCtx,
					input.params.ChatModel,
					preparedMessagesForCall,
					input.fullSystemPrompt,
					toolInfos,
					callOpts,
				)
			},
			func(info execution.RetryWaitInfo) {
				input.yield(QueryEvent{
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
		if fallbackErr, retryModel, ok := resolveFallbackRetry(
			callErr,
			currentModel,
			input.params.FallbackModel,
		); ok {
			currentModel = retryModel
			handleFallbackRetry(
				input.yield,
				result.toolUseContext,
				result.assistantMessages,
				result.streamingExecutor,
				fallbackErr,
				retryModel,
				&preparedMessagesForCall,
			)
			continue
		}
		if callErr != nil {
			execution.YieldMissingToolResults(
				result.assistantMessages,
				callErr.Error(),
				func(event execution.QueryEvent) {
					input.yield(toEngineQueryEvent(event))
				},
			)
			input.yield(QueryEvent{
				Type: EventAssistant,
				AssistantMessage: &schema.Message{
					Role:    schema.Assistant,
					Content: "Model error: " + callErr.Error(),
					Extra:   map[string]any{"api_error": true},
				},
			})
			terminal := Terminal{Reason: TerminalModelError, Err: callErr}
			result.terminal = &terminal
			return result
		}

		var streamingExecutor *execution.StreamingToolExecutor
		if input.deferToolExecution {
			streamingExecutor = execution.NewStreamingToolExecutor(
				execution.StreamingToolExecutorConfig{
					Ctx:            modelCtx,
					DeferExecution: true,
				},
			)
		} else {
			result.streamingExecutor = execution.NewStreamingToolExecutor(
				execution.StreamingToolExecutorConfig{
					IsInterrupted: func() bool {
						return modelCtx.Err() != nil
					},
					OnInterrupt: func(toolCall *schema.ToolCall) {
						if toolCall != nil &&
							input.params.CancelToolInteraction != nil {
							input.params.CancelToolInteraction(toolCall.ID)
						}
					},
					PrepareForExecution: func(toolCall *schema.ToolCall) *schema.ToolCall {
						return reserveRepeatedToolCall(toolCall, input.params.repeatedToolGuard)
					},
					Execute: func(toolCall *schema.ToolCall) *execution.ToolResult {
						execCtx := ctx
						if result.toolUseContext != nil &&
							result.toolUseContext.AbortController != nil &&
							result.toolUseContext.AbortController.Ctx != nil {
							execCtx = result.toolUseContext.AbortController.Ctx
						}
						toolUseID := ""
						if toolCall != nil {
							toolUseID = toolCall.ID
						}
						if toolUseID != "" && input.cancellationChain != nil {
							execCtx = input.cancellationChain.ToolContext(toolUseID)
						}
						execCtx = tools.WithProgressFn(execCtx, func(event tools.ToolProgressEvent) {
							input.yield(QueryEvent{
								Type: EventToolProgress,
								ToolProgress: &ToolProgressEvent{
									ToolName:  event.ToolName,
									ToolUseID: event.ToolUseID,
									Content:   event.Content,
									IsFinal:   event.IsFinal,
								},
							})
						})
						outcome := executeToolCall(
							execCtx,
							input.params,
							input.hookExecutor,
							result.toolUseContext,
							toolCall,
							input.yield,
						)
						if toolUseID != "" && input.cancellationChain != nil {
							input.cancellationChain.ReleaseTool(toolUseID)
						}
						if outcome == nil {
							return nil
						}
						toolResult := &execution.ToolResult{
							BeforeMessages:      append([]*schema.Message(nil), outcome.BeforeResults...),
							AfterMessages:       append([]*schema.Message(nil), outcome.AfterResults...),
							PreventContinuation: outcome.PreventContinuation,
							ContextModifier: func() (func(), error) {
								if outcome.ContextModifier != nil {
									updated, publish, err := outcome.ContextModifier(
										result.toolUseContext,
									)
									if err != nil {
										return nil, err
									}
									result.toolUseContext = updated
									return publish, nil
								}
								return nil, nil
							},
						}
						if outcome.Result != nil {
							toolResult.Message = outcome.Result
							toolResult.Result = outcome.Result.Content
							toolResult.ToolCallID = outcome.Result.ToolCallID
							toolResult.ToolName = outcome.Result.ToolName
							if outcome.Result.Extra != nil {
								if isError, ok := outcome.Result.Extra["is_error"].(bool); ok && isError {
									toolResult.IsError = true
								}
							}
						}
						return toolResult
					},
					IsConcurrencySafe: func(toolCall *schema.ToolCall) bool {
						return isToolConcurrencySafe(toolCall, input.params.ToolRegistry)
					},
					GetInterruptBehavior: func(toolName string) string {
						return canonicalToolInterruptBehavior(
							input.params.ToolRegistry,
							toolName,
						)
					},
				},
			)
			streamingExecutor = result.streamingExecutor
		}
		streamResult, streamErr := execution.ProcessStream(
			modelCtx,
			callResult.StreamReader,
			streamingExecutor,
			func(event execution.QueryEvent) {
				input.yield(toEngineQueryEvent(event))
			},
		)
		if input.deferToolExecution {
			streamingExecutor.Discard()
		}
		if fallbackErr, retryModel, ok := resolveFallbackRetry(
			streamErr,
			currentModel,
			input.params.FallbackModel,
		); ok {
			currentModel = retryModel
			handleFallbackRetry(
				input.yield,
				result.toolUseContext,
				result.assistantMessages,
				result.streamingExecutor,
				fallbackErr,
				retryModel,
				&preparedMessagesForCall,
			)
			continue
		}
		if streamErr != nil {
			execution.YieldMissingToolResults(
				result.assistantMessages,
				streamErr.Error(),
				func(event execution.QueryEvent) {
					input.yield(toEngineQueryEvent(event))
				},
			)
			input.yield(QueryEvent{
				Type: EventAssistant,
				AssistantMessage: &schema.Message{
					Role:    schema.Assistant,
					Content: "Stream error: " + streamErr.Error(),
					Extra:   map[string]any{"api_error": true},
				},
			})
			terminal := Terminal{Reason: TerminalModelError, Err: streamErr}
			result.terminal = &terminal
			return result
		}

		result.assistantMessages = streamResult.AssistantMessages
		result.toolUseBlocks = streamResult.ToolUseBlocks
		result.toolResults = streamResult.ToolResults
		result.needsFollowUp = streamResult.NeedsFollowUp
		result.toolCallsCommitted = streamResult.ToolCallsCommitted
		result.shouldPreventContinuation = result.shouldPreventContinuation || streamResult.PreventContinuation
		if streamResult.Withheld != nil {
			result.withheldError = streamResult.Withheld
			result.withheldReason = streamResult.WithheldReason
		}
		return result
	}
}

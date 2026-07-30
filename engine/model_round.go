package engine

import (
	"context"
	"strings"

	"github.com/cloudwego/eino/schema"

	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/recovery"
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
	shouldPreventContinuation bool
	providerMessagesForCall   []*schema.Message
	modelOverride             string
	routeGuard                func(string) error
	disableGenericFallback    bool
	usageLogicalRoundID       string
	mediaRecoveryAttempt      mediaRecoveryAttempt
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
	toolUseContext            *ToolUseContext
	attemptedModel            string
	usageLogicalRoundID       string
	mediaRecoveryAttempt      mediaRecoveryAttempt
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
		mediaRecoveryAttempt:      input.mediaRecoveryAttempt,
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
	if override := strings.TrimSpace(input.modelOverride); override != "" {
		currentModel = override
	}
	modelRole := ""
	modelProfile := ""
	modelProvider := ""
	modelEffort := effortValue
	if identity := input.params.modelCall; identity != nil {
		modelRole = identity.Role
		if modelCallIdentityMatches(identity, currentModel) {
			modelProfile = identity.Profile
			modelProvider = identity.Provider
			modelEffort = identity.Reasoning
		} else {
			modelEffort = ""
		}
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
		Provider:         modelProvider,
		ModelRole:        modelRole,
		ModelProfile:     modelProfile,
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
		EffortValue:      modelEffort,
		ProviderUsage:    input.deps.ProviderUsage,
	}
	if input.usageLogicalRoundID != "" {
		callOpts.UsageLogicalRoundID = input.usageLogicalRoundID
	} else if input.deps.ProviderUsage != nil {
		callOpts.UsageLogicalRoundID = input.deps.ProviderUsage.NewLogicalRoundID()
	}
	result.usageLogicalRoundID = callOpts.UsageLogicalRoundID
	initialModel := currentModel
	if input.params.TaskBudget != nil {
		callOpts.TaskBudget = &execution.TaskBudget{
			Total: input.params.TaskBudget.Total,
		}
		if input.taskBudgetRemaining != nil {
			callOpts.TaskBudget.Remaining = input.taskBudgetRemaining
		}
	}

	if input.providerMessagesForCall == nil &&
		result.toolUseContext != nil &&
		result.toolUseContext.ContentReplacementState != nil {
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

	messagesForCall := result.messagesForQuery
	if input.providerMessagesForCall != nil {
		messagesForCall = input.providerMessagesForCall
	}
	preparedMessagesForCall := promptctx.PrependUserContext(
		messagesForCall,
		input.userContext,
	)
	preparedMessagesForCall = normalizeMessagesForAPI(preparedMessagesForCall)

	routeGuard := input.routeGuard
	if routeGuard == nil {
		routeGuard = input.params.promptRouteGuard
	}
	dispatchGuard := input.params.modelDispatchGuard
	fallbackModel := input.params.FallbackModel
	if input.disableGenericFallback {
		fallbackModel = ""
	}
	callOpts.FallbackModel = fallbackModel
	for {
		result.assistantMessages = nil
		result.toolUseBlocks = nil
		result.toolResults = nil
		result.needsFollowUp = false
		result.shouldPreventContinuation = input.shouldPreventContinuation
		result.withheldError = nil
		result.withheldReason = ""

		if input.mediaRecoveryAttempt != mediaRecoveryAttemptNone {
			if err := modelCtx.Err(); err != nil {
				terminal := Terminal{
					Reason: TerminalAbortedStreaming,
					Err:    err,
				}
				result.terminal = &terminal
				return result
			}
		}
		if dispatchGuard != nil {
			if err := dispatchGuard(currentModel); err != nil {
				terminal := Terminal{
					Reason: TerminalPromptInputError,
					Err:    err,
				}
				result.terminal = &terminal
				return result
			}
		}
		if routeGuard != nil {
			if err := routeGuard(currentModel); err != nil {
				if input.mediaRecoveryAttempt != mediaRecoveryAttemptNone {
					result.withheldError = recovery.TerminalMessage(
						mediaRecoveryStage(input.mediaRecoveryAttempt),
					)
					result.withheldReason = "media_recovery_failure"
					result.attemptedModel = currentModel
					return result
				}
				terminal := Terminal{
					Reason: TerminalPromptInputError,
					Err:    err,
				}
				result.terminal = &terminal
				return result
			}
		}
		callOpts.Model = currentModel
		callOpts.EffortValue = modelEffort
		if currentModel != initialModel ||
			input.mediaRecoveryAttempt == mediaRecoveryAttemptFallback {
			// The active-model capability gate does not authorize a fallback
			// provider. A fallback is therefore sent without provider-specific
			// reasoning effort unless a future resolver proves that route too.
			callOpts.EffortValue = ""
			callOpts.Provider = ""
			callOpts.ModelProfile = ""
		}
		retryConfig := execution.RetryConfig{
			MaxRetries:    0,
			Model:         currentModel,
			FallbackModel: fallbackModel,
			QuerySource:   string(input.params.QuerySource),
		}
		if input.mediaRecoveryAttempt != mediaRecoveryAttemptNone {
			if err := modelCtx.Err(); err != nil {
				terminal := Terminal{
					Reason: TerminalAbortedStreaming,
					Err:    err,
				}
				result.terminal = &terminal
				return result
			}
		}
		var attemptDispatchErr error
		callResult, callErr := execution.CallModelWithRetry(
			modelCtx,
			retryConfig,
			func(retryCtx context.Context, _ int) (*execution.CallModelResult, error) {
				if dispatchGuard != nil {
					if err := dispatchGuard(currentModel); err != nil {
						attemptDispatchErr = err
						return nil, err
					}
				}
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
				if input.mediaRecoveryAttempt != mediaRecoveryAttemptNone {
					return
				}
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
		if attemptDispatchErr != nil {
			terminal := Terminal{
				Reason: TerminalPromptInputError,
				Err:    attemptDispatchErr,
			}
			result.terminal = &terminal
			return result
		}
		if fallbackErr, retryModel, ok := resolveFallbackRetry(
			callErr,
			currentModel,
			fallbackModel,
		); ok {
			if dispatchGuard != nil {
				if err := dispatchGuard(retryModel); err != nil {
					terminal := Terminal{
						Reason: TerminalPromptInputError,
						Err:    err,
					}
					result.terminal = &terminal
					return result
				}
			}
			if routeGuard != nil {
				if err := routeGuard(retryModel); err != nil {
					terminal := Terminal{
						Reason: TerminalPromptInputError,
						Err:    err,
					}
					result.terminal = &terminal
					return result
				}
			}
			currentModel = retryModel
			handleFallbackRetry(
				input.yield,
				result.toolUseContext,
				result.assistantMessages,
				fallbackErr,
				retryModel,
				&preparedMessagesForCall,
			)
			continue
		}
		if callErr != nil {
			if input.mediaRecoveryAttempt != mediaRecoveryAttemptNone {
				result.withheldError = recovery.TerminalMessage(
					mediaRecoveryStage(input.mediaRecoveryAttempt),
				)
				result.withheldReason = "media_recovery_failure"
				result.attemptedModel = currentModel
				return result
			}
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

		streamingExecutor := execution.NewStreamingToolExecutor(
			execution.StreamingToolExecutorConfig{
				Ctx:            modelCtx,
				DeferExecution: true,
			},
		)
		streamResult, streamErr := execution.ProcessStream(
			modelCtx,
			callResult.StreamReader,
			streamingExecutor,
			func(event execution.QueryEvent) {
				input.yield(toEngineQueryEvent(event))
			},
		)
		streamingExecutor.Discard()
		if streamErr != nil {
			streamErr = execution.MarkProviderUsageAmbiguous(
				callResult.ProviderUsageCall,
				streamErr,
			)
		}
		if fallbackErr, retryModel, ok := resolveFallbackRetry(
			streamErr,
			currentModel,
			fallbackModel,
		); ok {
			if dispatchGuard != nil {
				if err := dispatchGuard(retryModel); err != nil {
					terminal := Terminal{
						Reason: TerminalPromptInputError,
						Err:    err,
					}
					result.terminal = &terminal
					return result
				}
			}
			if routeGuard != nil {
				if err := routeGuard(retryModel); err != nil {
					terminal := Terminal{
						Reason: TerminalPromptInputError,
						Err:    err,
					}
					result.terminal = &terminal
					return result
				}
			}
			currentModel = retryModel
			handleFallbackRetry(
				input.yield,
				result.toolUseContext,
				result.assistantMessages,
				fallbackErr,
				retryModel,
				&preparedMessagesForCall,
			)
			continue
		}
		if streamErr != nil {
			if input.mediaRecoveryAttempt != mediaRecoveryAttemptNone {
				result.withheldError = recovery.TerminalMessage(
					mediaRecoveryStage(input.mediaRecoveryAttempt),
				)
				result.withheldReason = "media_recovery_failure"
				result.attemptedModel = currentModel
				return result
			}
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
		if usageErr := execution.CompleteProviderUsage(
			callResult.ProviderUsageCall,
			streamResult.AssistantMessages,
		); usageErr != nil {
			if input.mediaRecoveryAttempt != mediaRecoveryAttemptNone {
				result.withheldError = recovery.TerminalMessage(
					mediaRecoveryStage(input.mediaRecoveryAttempt),
				)
				result.withheldReason = "media_recovery_failure"
				result.attemptedModel = currentModel
				return result
			}
			input.yield(QueryEvent{
				Type: EventAttachment,
				AttachmentMessage: &schema.Message{
					Role:    schema.User,
					Content: "Provider usage error: " + usageErr.Error(),
					Extra: map[string]any{
						"is_meta":         true,
						"attachment_kind": "provider_usage_error",
						"level":           "error",
						"api_error":       true,
					},
				},
			})
			terminal := Terminal{Reason: TerminalModelError, Err: usageErr}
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
		result.attemptedModel = currentModel
		return result
	}
}

func mediaRecoveryStage(attempt mediaRecoveryAttempt) string {
	if attempt == mediaRecoveryAttemptFallback {
		return recovery.MediaStageFallback
	}
	return recovery.MediaStageSelected
}

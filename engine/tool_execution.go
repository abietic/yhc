package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/permission"
)

type toolExecutionOutcome struct {
	BeforeResults       []*schema.Message
	Result              *schema.Message
	AfterResults        []*schema.Message
	PreventContinuation bool
	// ContextModifier optionally modifies the ToolUseContext after this tool
	// completes. Only honored for tools that run serially (not concurrency-safe).
	// Mirrors ToolResult.contextModifier from the reference.
	ContextModifier func(*ToolUseContext) *ToolUseContext
}

func executeToolCall(
	ctx context.Context,
	params QueryParams,
	hookExecutor *hooks.Executor,
	toolCtx *ToolUseContext,
	toolCall *schema.ToolCall,
) *toolExecutionOutcome {
	if toolCall == nil {
		return nil
	}

	toolName := toolCall.Function.Name
	toolUseID := toolCall.ID
	input, originalJSON, parseErr := parseToolInput(toolCall.Function.Arguments)
	if parseErr != nil {
		return &toolExecutionOutcome{
			Result: newToolResultMessage(toolCall, fmt.Sprintf("invalid tool input JSON for %s: %v", toolName, parseErr), true),
		}
	}

	outcome := &toolExecutionOutcome{}
	currentInput := cloneInputMap(input)
	inputChanged := false
	preToolPreventContinuation := false
	preToolStopReason := ""

	if hookExecutor != nil {
		preResult := hookExecutor.ExecutePreTool(ctx, toolName, toolUseID, cloneInputMap(currentInput))
		if preResult != nil {
			outcome.BeforeResults = append(outcome.BeforeResults, preResult.Attachments...)
			if preResult.UpdatedInput != nil {
				currentInput = cloneInputMap(preResult.UpdatedInput)
				inputChanged = true
			}
			if preResult.PreventContinuation {
				outcome.PreventContinuation = true
				preToolPreventContinuation = true
				preToolStopReason = preResult.StopReason
			}
			if preResult.Stop {
				reason := preResult.StopReason
				if reason == "" {
					reason = fmt.Sprintf("tool execution stopped by pre-tool hook for %s", toolName)
				}
				outcome.Result = newToolResultMessage(toolCall, reason, true)
				return outcome
			}
			if preResult.DenyReason != "" {
				outcome.Result = newToolResultMessage(toolCall, preResult.DenyReason, true)
				return outcome
			}
		}
	}

	if params.CanUseTool != nil {
		checker := permission.NewChecker(func(innerCtx context.Context, toolName string, input map[string]any) (bool, string) {
			return params.CanUseTool(withToolUseID(innerCtx, toolUseID), toolName, input, toolCtx)
		})
		allowed, reason := checker.Check(ctx, toolName, toolUseID, cloneInputMap(currentInput))
		if !allowed {
			outcome.Result = newToolResultMessage(toolCall, formatPermissionDenied(toolName, reason), true)

			// Run PermissionDenied hooks. If any hook returns Retry=true,
			// tell the model it may retry the command.
			// Mirrors toolExecution.ts permission-denied hook path.
			if hookExecutor != nil && hookExecutor.HasPermissionDeniedHooks() {
				hookResult := hookExecutor.ExecutePermissionDenied(ctx, toolName, toolUseID, cloneInputMap(currentInput), reason)
				if hookResult != nil {
					outcome.AfterResults = append(outcome.AfterResults, hookResult.Attachments...)
					if hookResult.Retry {
						outcome.AfterResults = append(outcome.AfterResults, newPermissionDeniedRetryMessage(toolName, toolUseID))
					}
				}
			}

			return outcome
		}
	}

	jsonInput := originalJSON
	if inputChanged {
		encoded, err := json.Marshal(currentInput)
		if err != nil {
			outcome.Result = newToolResultMessage(toolCall, fmt.Sprintf("failed to encode tool input for %s: %v", toolName, err), true)
			return outcome
		}
		jsonInput = string(encoded)
	}

	if params.ToolExecutor == nil {
		outcome.Result = newToolResultMessage(toolCall, "tool executor not configured", true)
		return outcome
	}

	result, execErr := params.ToolExecutor(ctx, toolName, jsonInput)
	if execErr != nil {
		if hookExecutor != nil {
			failureResult := hookExecutor.ExecutePostToolFailure(ctx, toolName, toolUseID, cloneInputMap(currentInput), execErr)
			if failureResult != nil {
				outcome.AfterResults = append(outcome.AfterResults, failureResult.Attachments...)
				if failureResult.PreventContinuation {
					outcome.PreventContinuation = true
				}
			}
		}
		outcome.Result = newToolResultMessage(toolCall, execErr.Error(), true)
		return outcome
	}

	finalResult := result
	postToolAttachments := make([]*schema.Message, 0)
	postToolPreventContinuation := false
	postToolStopReason := ""
	if hookExecutor != nil {
		postResult := hookExecutor.ExecutePostTool(ctx, toolName, toolUseID, cloneInputMap(currentInput), finalResult)
		if postResult != nil {
			if postResult.ReplaceResult {
				finalResult = postResult.UpdatedResult
			}
			postToolAttachments = append(postToolAttachments, postResult.Attachments...)
			if postResult.PreventContinuation {
				outcome.PreventContinuation = true
				postToolPreventContinuation = true
				postToolStopReason = postResult.StopReason
			}
		}
	}

	if preToolPreventContinuation {
		outcome.AfterResults = append(outcome.AfterResults, newHookStoppedContinuationMessage(
			toolName,
			toolUseID,
			"PreToolUse",
			preToolStopReason,
			"Execution stopped by hook",
		))
	}
	outcome.AfterResults = append(outcome.AfterResults, postToolAttachments...)
	if postToolPreventContinuation {
		outcome.AfterResults = append(outcome.AfterResults, newHookStoppedContinuationMessage(
			toolName,
			toolUseID,
			"PostToolUse",
			postToolStopReason,
			"Execution stopped by PostToolUse hook",
		))
	}

	outcome.Result = newToolResultMessage(toolCall, finalResult, false)
	return outcome
}

func parseToolInput(raw string) (map[string]any, string, error) {
	if raw == "" {
		raw = "{}"
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(raw), &input); err != nil {
		return nil, raw, err
	}
	if input == nil {
		input = make(map[string]any)
	}
	return input, raw, nil
}

func cloneInputMap(input map[string]any) map[string]any {
	if input == nil {
		return map[string]any{}
	}
	cloned := make(map[string]any, len(input))
	for k, v := range input {
		cloned[k] = v
	}
	return cloned
}

func newToolResultMessage(toolCall *schema.ToolCall, content string, isError bool) *schema.Message {
	msg := &schema.Message{
		Role:    schema.Tool,
		Content: content,
	}
	if toolCall != nil {
		msg.ToolCallID = toolCall.ID
		msg.ToolName = toolCall.Function.Name
	}
	if isError {
		msg.Extra = map[string]any{"is_error": true}
	}
	return msg
}

func newHookStoppedContinuationMessage(toolName, toolUseID, hookEvent, stopReason, fallback string) *schema.Message {
	message := stopReason
	if message == "" {
		message = fallback
	}
	return &schema.Message{
		Role:    schema.User,
		Content: message,
		Extra: map[string]any{
			"is_meta":         true,
			"attachment_kind": "hook_stopped_continuation",
			"hook_name":       fmt.Sprintf("%s:%s", hookEvent, toolName),
			"hook_event":      hookEvent,
			"tool_use_id":     toolUseID,
		},
	}
}

func formatPermissionDenied(toolName, reason string) string {
	if reason == "" {
		return fmt.Sprintf("permission denied for tool %s", toolName)
	}
	return fmt.Sprintf("permission denied for tool %s: %s", toolName, reason)
}

func newPermissionDeniedRetryMessage(toolName, toolUseID string) *schema.Message {
	return &schema.Message{
		Role:    schema.User,
		Content: "The PermissionDenied hook indicated this command is now approved. You may retry it if you would like.",
		Extra: map[string]any{
			"is_meta":         true,
			"attachment_kind": "permission_denied_retry",
			"tool_name":       toolName,
			"tool_use_id":     toolUseID,
		},
	}
}

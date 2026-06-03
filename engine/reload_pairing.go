package engine

import "github.com/cloudwego/eino/schema"

const (
	syntheticToolResultPlaceholder = "[Tool result missing due to internal error]"
	toolUseInterruptedPlaceholder  = "[Tool use interrupted]"
)

func repairLoadedMessages(messages []*schema.Message) []*schema.Message {
	if len(messages) == 0 {
		return nil
	}

	repaired := make([]*schema.Message, 0, len(messages))
	seenToolUseIDs := make(map[string]struct{})
	pendingToolCalls := make([]schema.ToolCall, 0)
	pendingToolCallByID := make(map[string]schema.ToolCall)

	flushPending := func() {
		if len(pendingToolCallByID) == 0 {
			return
		}
		for _, toolCall := range pendingToolCalls {
			toolCallID := repairedToolCallID(toolCall)
			if toolCallID == "" {
				continue
			}
			pending, ok := pendingToolCallByID[toolCallID]
			if !ok {
				continue
			}
			repaired = append(repaired, newToolResultMessage(&pending, syntheticToolResultPlaceholder, true))
			delete(pendingToolCallByID, toolCallID)
		}
		pendingToolCalls = pendingToolCalls[:0]
	}

	for _, msg := range messages {
		if msg == nil {
			continue
		}

		if shouldFlushPendingToolResults(msg, pendingToolCallByID) {
			flushPending()
		}

		switch msg.Role {
		case schema.Assistant:
			assistant, toolCalls := repairAssistantToolCallsForReload(msg, seenToolUseIDs)
			if assistant != nil {
				repaired = append(repaired, assistant)
			}
			for _, toolCall := range toolCalls {
				toolCallID := repairedToolCallID(toolCall)
				if toolCallID == "" {
					continue
				}
				pendingToolCalls = append(pendingToolCalls, toolCall)
				pendingToolCallByID[toolCallID] = toolCall
			}
		case schema.Tool:
			toolResult, ok := repairToolResultForReload(msg, pendingToolCallByID)
			if ok {
				repaired = append(repaired, toolResult)
			}
		default:
			repaired = append(repaired, cloneMessage(msg))
		}
	}

	flushPending()
	return repaired
}

func shouldFlushPendingToolResults(msg *schema.Message, pending map[string]schema.ToolCall) bool {
	if msg == nil || len(pending) == 0 {
		return false
	}
	switch msg.Role {
	case schema.User, schema.Assistant, schema.System:
		return true
	default:
		return false
	}
}

func repairAssistantToolCallsForReload(msg *schema.Message, seenToolUseIDs map[string]struct{}) (*schema.Message, []schema.ToolCall) {
	if msg == nil {
		return nil, nil
	}

	cloned := cloneMessage(msg)
	if cloned == nil {
		return nil, nil
	}

	if len(cloned.ToolCalls) == 0 {
		if assistantMessageEmpty(cloned) {
			return nil, nil
		}
		return cloned, nil
	}

	keptToolCalls := make([]schema.ToolCall, 0, len(cloned.ToolCalls))
	seenLocal := make(map[string]struct{})
	removedToolCall := false

	for _, toolCall := range cloned.ToolCalls {
		toolCall = normalizeToolCallForReload(toolCall)
		toolCallID := repairedToolCallID(toolCall)
		if toolCallID == "" {
			removedToolCall = true
			continue
		}
		if _, ok := seenLocal[toolCallID]; ok {
			removedToolCall = true
			continue
		}
		if _, ok := seenToolUseIDs[toolCallID]; ok {
			removedToolCall = true
			continue
		}
		seenLocal[toolCallID] = struct{}{}
		seenToolUseIDs[toolCallID] = struct{}{}
		keptToolCalls = append(keptToolCalls, toolCall)
	}

	cloned.ToolCalls = keptToolCalls
	if removedToolCall && len(keptToolCalls) == 0 && assistantVisibleContentEmpty(cloned) {
		cloned.Content = toolUseInterruptedPlaceholder
	}
	if assistantMessageEmpty(cloned) {
		return nil, nil
	}
	return cloned, keptToolCalls
}

func repairToolResultForReload(msg *schema.Message, pending map[string]schema.ToolCall) (*schema.Message, bool) {
	if msg == nil {
		return nil, false
	}
	if msg.ToolCallID == "" {
		return cloneMessage(msg), true
	}
	toolCall, ok := pending[msg.ToolCallID]
	if !ok {
		return nil, false
	}
	delete(pending, msg.ToolCallID)

	cloned := cloneMessage(msg)
	if cloned.ToolName == "" {
		cloned.ToolName = toolCall.Function.Name
	}
	return cloned, true
}

func repairedToolCallID(toolCall schema.ToolCall) string {
	if toolCall.ID != "" {
		return toolCall.ID
	}
	return toolCall.Function.Name
}

func normalizeToolCallForReload(toolCall schema.ToolCall) schema.ToolCall {
	if toolCall.ID == "" {
		toolCall.ID = toolCall.Function.Name
	}
	if toolCall.Type == "" {
		toolCall.Type = "function"
	}
	if toolCall.Function.Arguments == "" {
		toolCall.Function.Arguments = "{}"
	}
	return toolCall
}

func assistantVisibleContentEmpty(msg *schema.Message) bool {
	if msg == nil {
		return true
	}
	return msg.Content == "" && msg.ReasoningContent == "" && len(msg.AssistantGenMultiContent) == 0
}

func assistantMessageEmpty(msg *schema.Message) bool {
	if msg == nil {
		return true
	}
	return assistantVisibleContentEmpty(msg) && len(msg.ToolCalls) == 0
}

func cloneMessage(msg *schema.Message) *schema.Message {
	if msg == nil {
		return nil
	}
	cloned := *msg
	if len(msg.MultiContent) > 0 {
		cloned.MultiContent = append([]schema.ChatMessagePart(nil), msg.MultiContent...)
	}
	if len(msg.UserInputMultiContent) > 0 {
		cloned.UserInputMultiContent = append([]schema.MessageInputPart(nil), msg.UserInputMultiContent...)
	}
	if len(msg.AssistantGenMultiContent) > 0 {
		cloned.AssistantGenMultiContent = append([]schema.MessageOutputPart(nil), msg.AssistantGenMultiContent...)
	}
	if len(msg.ToolCalls) > 0 {
		cloned.ToolCalls = append([]schema.ToolCall(nil), msg.ToolCalls...)
	}
	return &cloned
}

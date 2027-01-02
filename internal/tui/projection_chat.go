package tui

import (
	"cmp"
	"fmt"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine"
)

// EventStream carries text and reasoning only. EventAssistant can carry
// tool calls in either the completed message or a legacy delta.
func (a *App) projectAssistant(evt engine.QueryEvent, attemptID string) {
	msg := evt.Message
	complete := evt.Type == engine.EventAssistant && evt.AssistantMessage != nil
	switch {
	case complete:
		msg = evt.AssistantMessage
	case evt.Type == engine.EventStream:
		msg = evt.StreamEvent
	}
	if msg == nil {
		return
	}

	a.composerSuggestionTurnSeen = true
	a.spinnerState.RecordEvent()
	if msg.ReasoningContent != "" {
		a.chat.StreamThinkingDeltaAttempt(msg.ReasoningContent, attemptID)
		if !a.thinkingInd.IsActive() {
			a.thinkingInd.Start()
		}
		if complete {
			a.finishThinking()
		}
	}
	if msg.Content != "" {
		a.spinnerState.Mode = SpinnerResponding
		if complete {
			a.chat.AppendOrUpdateAssistantAttempt(msg.Content, attemptID)
		} else {
			if !a.streamingCtx.IsStreaming() {
				a.streamingCtx.BeginStreaming()
			}
			a.streamingCtx.OnStreamDelta(msg.Content)
			a.chat.StreamAssistantDeltaAttempt(msg.Content, attemptID)
		}
	}
	if evt.Type == engine.EventStream || len(msg.ToolCalls) == 0 {
		return
	}
	a.finishThinking()
	for _, call := range msg.ToolCalls {
		name, input := call.Function.Name, call.Function.Arguments
		a.spinnerState.Mode = SpinnerToolUse
		a.spinnerState.ToolName = name
		a.chat.AppendOrUpdateToolAttempt(call.ID, name, input, attemptID)
		a.trackToolStart(call.ID, name, input, attemptID)
	}
}

func (a *App) finishThinking() {
	a.chat.FinishThinking()
	a.thinkingInd.Stop()
}

func (a *App) projectToolResult(evt engine.QueryEvent) {
	a.spinnerState.RecordEvent()
	msg := evt.ToolResultMessage
	isError := false
	if msg != nil {
		// Only the dedicated result uses the presence of this marker.
		_, isError = msg.Extra["is_error"]
	} else {
		msg = evt.Message
	}
	id, name, content := "", "tool", ""
	if msg != nil {
		id, content = msg.ToolCallID, msg.Content
		name = cmp.Or(msg.ToolName, name)
	}
	if isError {
		a.chat.UpdateToolError(id, name, content)
		a.trackToolComplete(id, ToolError)
		return
	}
	a.chat.UpdateToolResult(id, name, content)
	a.trackToolComplete(id, ToolSuccess)
}

func (a *App) projectCompactBoundary(msg *schema.Message) {
	if msg == nil {
		return
	}
	subtype, _ := msg.Extra["subtype"].(string)
	if subtype == "snip_boundary" {
		stats := "History snipped"
		if tokensFreed, ok := msg.Extra["tokens_freed"].(int); ok && tokensFreed > 0 {
			stats = fmt.Sprintf("History snipped, ~%s tokens freed", formatTokensShort(tokensFreed))
		}
		a.chat.AppendCompactBoundary(stats)
		return
	}
	if subtype == "recovery_boundary" {
		stats := "Recovering context"
		switch reason, _ := msg.Extra["recovery_reason"].(string); reason {
		case "collapse_drain_retry":
			stats = "Context overflow, retrying staged collapse"
		case "reactive_compact_retry":
			stats = "Context overflow, compacting history"
		}
		a.chat.AppendCompactBoundary(stats)
		return
	}
	if subtype != "compact_boundary" {
		// Skip summary and preserved-tail boundary events.
		return
	}

	// The compaction model call reports the input used to build the summary,
	// not the active post-compact context. Until the next main-loop response
	// there is no provider-reported post-compact token fact to render.
	a.chat.AppendCompactBoundaryWithStats(0, 0, 0, 0)
	a.showNotification("Context compacted", NotifySuccess)
}

func (a *App) projectAttachment(msg *schema.Message) {
	if msg == nil {
		return
	}
	kind, _ := msg.Extra["attachment_kind"].(string)
	switch kind {
	case "session_started", "session_resumed":
		if a.engine != nil {
			a.rebindLeaderThreadView(a.engine.ThreadID())
		}
		if kind == "session_resumed" {
			msgCount := len(a.engine.GetMessages())
			a.reloadChatFromEngine()
			a.chat.AppendCompactSummary(msgCount)
		}
	case "image", "file", "pdf":
		name, _ := msg.Extra["filename"].(string)
		a.chat.AppendSystem(fmt.Sprintf("[Attached: %s]", cmp.Or(name, kind)))
	case "skill_prefetch", "memory", "context":
		src, _ := msg.Extra["source"].(string)
		a.chat.AppendSystem(fmt.Sprintf("[Context loaded: %s]", cmp.Or(src, kind)))
	case "queued_command":
		// The command lifecycle promotes the matching queued row into a
		// user message. Avoid a duplicate generic attachment marker.
	default:
		if kind != "" {
			a.chat.AppendSystem(fmt.Sprintf("[Attached: %s]", kind))
		}
	}
}

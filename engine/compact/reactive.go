package compact

import (
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// ReactiveCompactResult holds the post-recovery message set after a reactive
// compact/strip retry. It is intentionally smaller than the reference runtime's
// full compaction result, but keeps the same visible shape: a compact boundary,
// a summary message, and a small preserved tail.
type ReactiveCompactResult struct {
	Messages []*schema.Message
}

// TryReactiveCompact builds a reduced post-recovery context after a real API
// overflow/media failure. The Go port currently uses a deterministic summary +
// preserved tail in place of the reference implementation's LLM summarization.
func TryReactiveCompact(messages []*schema.Message, querySource string, reason string) *ReactiveCompactResult {
	if querySource == "compact" {
		return nil
	}
	if len(messages) == 0 {
		return nil
	}

	preserved := buildReactivePreservedTail(messages, reason)
	if len(preserved) == 0 {
		return nil
	}

	boundary := &schema.Message{
		Role:    schema.System,
		Content: "",
		Extra: map[string]any{
			"subtype": "compact_boundary",
			"trigger": "reactive_compact",
			"reason":  reason,
		},
	}
	summary := &schema.Message{
		Role:    schema.System,
		Content: buildReactiveSummary(messages, reason),
		Extra: map[string]any{
			"subtype": "compact_summary",
			"trigger": "reactive_compact",
			"reason":  reason,
		},
	}

	out := make([]*schema.Message, 0, len(preserved)+2)
	out = append(out, boundary, summary)
	out = append(out, preserved...)
	return &ReactiveCompactResult{Messages: out}
}

func buildReactivePreservedTail(messages []*schema.Message, reason string) []*schema.Message {
	preserved := make([]*schema.Message, 0, 3)
	for i := len(messages) - 1; i >= 0 && len(preserved) < 2; i-- {
		msg := sanitizeReactiveMessage(messages[i], reason)
		if msg == nil {
			continue
		}
		preserved = append([]*schema.Message{msg}, preserved...)
	}
	return preserved
}

func sanitizeReactiveMessage(msg *schema.Message, reason string) *schema.Message {
	if msg == nil {
		return nil
	}

	clone := cloneMessage(msg)
	if clone == nil {
		return nil
	}
	if clone.Extra != nil {
		if subtype, _ := clone.Extra["subtype"].(string); subtype == "compact_boundary" || subtype == "compact_summary" || subtype == "collapse_staged" {
			return nil
		}
	}

	if reason != "media_size" {
		return clone
	}

	textParts := make([]string, 0, len(clone.UserInputMultiContent))
	for _, part := range clone.UserInputMultiContent {
		if strings.TrimSpace(part.Text) != "" {
			textParts = append(textParts, strings.TrimSpace(part.Text))
		}
	}
	if strings.TrimSpace(clone.Content) == "" {
		switch {
		case len(textParts) > 0:
			clone.Content = strings.Join(textParts, "\n")
		case clone.Role == schema.User:
			clone.Content = "[media omitted after recovery]"
		case clone.Role == schema.Assistant:
			clone.Content = "[assistant media omitted after recovery]"
		}
	}
	clone.MultiContent = nil
	clone.UserInputMultiContent = nil
	clone.AssistantGenMultiContent = nil
	clone.ResponseMeta = nil
	if clone.Extra == nil {
		clone.Extra = map[string]any{}
	}
	clone.Extra["media_stripped"] = true
	return clone
}

func buildReactiveSummary(messages []*schema.Message, reason string) string {
	intro := "Conversation was reactively compacted after a prompt-too-long error."
	if reason == "media_size" {
		intro = "Conversation was reactively compacted after a media-size error. Oversized media was stripped from preserved context."
	}

	lines := []string{intro, "Preserved recent context:"}
	recent := make([]string, 0, 4)
	for i := len(messages) - 1; i >= 0 && len(recent) < 4; i-- {
		msg := messages[i]
		if msg == nil {
			continue
		}
		if msg.Extra != nil {
			if subtype, _ := msg.Extra["subtype"].(string); subtype == "compact_boundary" || subtype == "compact_summary" || subtype == "collapse_staged" {
				continue
			}
		}
		preview := strings.TrimSpace(msg.Content)
		if preview == "" {
			if len(msg.UserInputMultiContent) > 0 {
				parts := make([]string, 0, len(msg.UserInputMultiContent))
				for _, part := range msg.UserInputMultiContent {
					if strings.TrimSpace(part.Text) != "" {
						parts = append(parts, strings.TrimSpace(part.Text))
					}
				}
				preview = strings.Join(parts, " ")
			}
		}
		if preview == "" && len(msg.ToolCalls) > 0 {
			preview = fmt.Sprintf("%d tool call(s)", len(msg.ToolCalls))
		}
		if preview == "" {
			continue
		}
		preview = strings.Join(strings.Fields(preview), " ")
		if len(preview) > 160 {
			preview = preview[:157] + "..."
		}
		recent = append([]string{fmt.Sprintf("- %s: %s", msg.Role, preview)}, recent...)
	}
	if len(recent) == 0 {
		recent = append(recent, "- recent context unavailable")
	}
	lines = append(lines, recent...)
	lines = append(lines, "Continue from the preserved tail without repeating stripped or compacted history.")
	return strings.Join(lines, "\n")
}

func cloneMessage(msg *schema.Message) *schema.Message {
	if msg == nil {
		return nil
	}
	clone := *msg
	if msg.Extra != nil {
		clone.Extra = make(map[string]any, len(msg.Extra))
		for k, v := range msg.Extra {
			clone.Extra[k] = v
		}
	}
	if len(msg.MultiContent) > 0 {
		clone.MultiContent = append([]schema.ChatMessagePart(nil), msg.MultiContent...)
	}
	if len(msg.UserInputMultiContent) > 0 {
		clone.UserInputMultiContent = append([]schema.MessageInputPart(nil), msg.UserInputMultiContent...)
	}
	if len(msg.AssistantGenMultiContent) > 0 {
		clone.AssistantGenMultiContent = append([]schema.MessageOutputPart(nil), msg.AssistantGenMultiContent...)
	}
	if len(msg.ToolCalls) > 0 {
		clone.ToolCalls = append([]schema.ToolCall(nil), msg.ToolCalls...)
	}
	clone.ResponseMeta = msg.ResponseMeta
	return &clone
}

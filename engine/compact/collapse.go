package compact

import (
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const collapsePreservedTailMessages = 2

// CollapseResult holds the result of context collapse application.
type CollapseResult struct {
	Messages []*schema.Message
}

// ApplyCollapsesIfNeeded projects the collapsed context view and commits more collapses.
// Mirrors query.ts:440-447.
func ApplyCollapsesIfNeeded(
	messages []*schema.Message,
	querySource string,
) *CollapseResult {
	return &CollapseResult{Messages: messages}
}

// DrainResult holds the result of a collapse drain recovery.
type DrainResult struct {
	Committed int
	Messages  []*schema.Message
}

// RecoverFromOverflow drains staged collapses on a REAL API 413 error.
// Mirrors query.ts:1089-1117.
func RecoverFromOverflow(
	messages []*schema.Message,
	querySource string,
) *DrainResult {
	if querySource == "compact" {
		return &DrainResult{Committed: 0, Messages: messages}
	}
	if len(messages) <= collapsePreservedTailMessages {
		return &DrainResult{Committed: 0, Messages: messages}
	}
	if hasCommittedCompact(messages) || hasCollapseStaged(messages) {
		return &DrainResult{Committed: 0, Messages: messages}
	}

	cut := len(messages) - collapsePreservedTailMessages
	if cut <= 0 {
		return &DrainResult{Committed: 0, Messages: messages}
	}

	prefix := messages[:cut]
	preserved := messages[cut:]
	committed := countDrainableMessages(prefix)
	if committed == 0 {
		return &DrainResult{Committed: 0, Messages: messages}
	}

	summary := &schema.Message{
		Role:    schema.System,
		Content: buildCollapseDrainSummary(prefix),
		Extra: map[string]any{
			"subtype":   "collapse_staged",
			"trigger":   "collapse_drain",
			"committed": committed,
		},
	}

	out := make([]*schema.Message, 0, 1+len(preserved))
	out = append(out, summary)
	out = append(out, preserved...)
	return &DrainResult{Committed: committed, Messages: out}
}

func hasCommittedCompact(messages []*schema.Message) bool {
	for _, msg := range messages {
		if msg == nil || msg.Extra == nil {
			continue
		}
		subtype, _ := msg.Extra["subtype"].(string)
		if subtype == "compact_boundary" || subtype == "compact_summary" {
			return true
		}
	}
	return false
}

func hasCollapseStaged(messages []*schema.Message) bool {
	for _, msg := range messages {
		if msg == nil || msg.Extra == nil {
			continue
		}
		if subtype, _ := msg.Extra["subtype"].(string); subtype == "collapse_staged" {
			return true
		}
	}
	return false
}

func countDrainableMessages(messages []*schema.Message) int {
	count := 0
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		count++
	}
	return count
}

func buildCollapseDrainSummary(messages []*schema.Message) string {
	lines := []string{"Earlier context was collapsed after a prompt-too-long error.", "Collapsed context:"}
	previews := make([]string, 0, 4)
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		preview := collapsePreview(msg)
		if preview == "" {
			continue
		}
		previews = append(previews, fmt.Sprintf("- %s: %s", msg.Role, preview))
		if len(previews) == 4 {
			break
		}
	}
	if len(previews) == 0 {
		previews = append(previews, "- earlier context omitted")
	}
	lines = append(lines, previews...)
	lines = append(lines, "Continue from the preserved recent context.")
	return strings.Join(lines, "\n")
}

func collapsePreview(msg *schema.Message) string {
	if msg == nil {
		return ""
	}
	text := strings.TrimSpace(msg.Content)
	if text == "" && len(msg.UserInputMultiContent) > 0 {
		parts := make([]string, 0, len(msg.UserInputMultiContent))
		for _, part := range msg.UserInputMultiContent {
			if strings.TrimSpace(part.Text) != "" {
				parts = append(parts, strings.TrimSpace(part.Text))
			}
		}
		text = strings.Join(parts, " ")
	}
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 120 {
		text = text[:117] + "..."
	}
	return text
}

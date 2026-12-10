package engine

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

const (
	// MaxToolResultsPerMessageChars is the per-message aggregate character budget.
	// Mirrors toolLimits.ts:49.
	MaxToolResultsPerMessageChars = 200_000

	// toolResultPreviewSize is the number of bytes to show in the preview.
	// Mirrors toolResultStorage.ts PREVIEW_SIZE_BYTES.
	toolResultPreviewSize = 2000
)

// toolResultCandidate represents a tool result eligible for budget enforcement.
type toolResultCandidate struct {
	compact.ToolResultPreviewCandidate
	content  string
	msgIndex int
	priority int
}

// BudgetResult holds the output of tool result budget enforcement.
type BudgetResult struct {
	Messages        []*schema.Message
	NewReplacements []transcript.Replacement // only newly decided (not re-applied)
}

// ApplyToolResultBudget enforces per-message character budgets on tool results.
// Returns a new message slice with oversized results replaced by previews.
// Maintains cross-turn stability via ContentReplacementState.
// Mirrors toolResultStorage.ts:769-909.
func ApplyToolResultBudget(
	messages []*schema.Message,
	state *ContentReplacementState,
	skipToolNames map[string]bool,
) *BudgetResult {
	// Only the model boundary can reconcile an uncertain journal append.
	if state != nil && len(state.unconfirmedPreviewIDs) > 0 {
		return &BudgetResult{Messages: replaceToolResultContents(messages, state.Replacements)}
	}
	result, _ := applyToolResultBudget(messages, state, skipToolNames, nil, nil)
	return result
}

func applyToolResultBudget(
	messages []*schema.Message,
	state *ContentReplacementState,
	skipToolNames map[string]bool,
	policy compact.ToolResultPreviewPolicy,
	recorder *transcript.Recorder,
) (*BudgetResult, error) {
	if state == nil {
		return &BudgetResult{Messages: messages}, nil
	}

	// Each new decision is frozen raw (false) or shortened (true).
	decisions := make(map[string]bool)
	var newlyReplaced []transcript.Replacement

	// Collect candidates grouped by message
	groups := collectToolResultCandidates(messages, skipToolNames)

	for _, group := range groups {
		var fresh []toolResultCandidate
		totalSize := 0
		for _, c := range group {
			shortened, decided := decisions[c.ToolUseID]
			if shortened {
				continue
			}
			if _, ok := state.Replacements[c.ToolUseID]; ok {
				continue
			}
			totalSize += c.SizeBytes
			if !state.SeenIDs[c.ToolUseID] && !decided {
				fresh = append(fresh, c)
			}
		}
		for i := range fresh {
			decisions[fresh[i].ToolUseID] = false
		}
		if totalSize <= MaxToolResultsPerMessageChars {
			continue
		}
		selected := selectFreshToReplace(fresh, totalSize, policy)
		// Generate replacements for selected
		for _, c := range selected {
			preview := buildToolResultPreview(c.content, c.SizeBytes)
			decisions[c.ToolUseID] = true
			newlyReplaced = append(newlyReplaced, transcript.Replacement{
				ToolUseID:   c.ToolUseID,
				Replacement: preview,
			})
		}
	}

	// Publish after all rankings and the journal append. A failed append
	// leaves the same candidates eligible when the caller retries.
	if len(newlyReplaced) > 0 && recorder != nil {
		if err := recorder.RecordContentReplacements(newlyReplaced); err != nil {
			if transcript.IsDurabilityUncertain(err) {
				state.unconfirmedPreviewIDs = make(map[string]bool, len(newlyReplaced))
				for _, replacement := range newlyReplaced {
					state.unconfirmedPreviewIDs[replacement.ToolUseID] = true
				}
			}
			return nil, fmt.Errorf("record tool result previews: %w", err)
		}
	}
	for id := range decisions {
		state.SeenIDs[id] = true
	}
	for _, replacement := range newlyReplaced {
		state.Replacements[replacement.ToolUseID] = replacement.Replacement
	}
	return &BudgetResult{
		Messages:        replaceToolResultContents(messages, state.Replacements),
		NewReplacements: newlyReplaced,
	}, nil
}

// collectToolResultCandidates groups tool result candidates by their containing message.
func collectToolResultCandidates(messages []*schema.Message, skipToolNames map[string]bool) [][]toolResultCandidate {
	var groups [][]toolResultCandidate

	for i, msg := range messages {
		if msg == nil || msg.Role != schema.Tool {
			continue
		}

		// Check if this tool should be skipped
		toolName := ""
		if msg.ToolName != "" {
			toolName = msg.ToolName
		} else if msg.Extra != nil {
			if tn, ok := msg.Extra["tool_name"].(string); ok {
				toolName = tn
			}
		}
		if skipToolNames != nil && skipToolNames[toolName] {
			continue
		}

		toolUseID := previewToolUseID(msg)
		if toolUseID == "" {
			continue
		}

		content := msg.Content
		size := len(content)
		if size == 0 {
			continue
		}

		candidate := toolResultCandidate{
			ToolResultPreviewCandidate: compact.ToolResultPreviewCandidate{ToolUseID: toolUseID, ToolName: toolName, SizeBytes: size},
			content:                    content,
			msgIndex:                   i,
		}

		// Group candidates by consecutive tool messages (simulating per-user-message grouping)
		if len(groups) == 0 {
			groups = append(groups, []toolResultCandidate{candidate})
		} else {
			lastGroup := groups[len(groups)-1]
			lastCandidate := lastGroup[len(lastGroup)-1]
			// Same group if adjacent tool messages (consecutive indices)
			if i == lastCandidate.msgIndex+1 {
				groups[len(groups)-1] = append(groups[len(groups)-1], candidate)
			} else {
				groups = append(groups, []toolResultCandidate{candidate})
			}
		}
	}

	return groups
}

// The input contains only new candidates and can be reordered in place.
func selectFreshToReplace(fresh []toolResultCandidate, remaining int, policy compact.ToolResultPreviewPolicy) []toolResultCandidate {
	for i := range fresh {
		fresh[i].priority = fresh[i].SizeBytes
		if policy != nil {
			fresh[i].priority = policy.ToolResultPreviewPriority(fresh[i].ToolResultPreviewCandidate)
		}
	}
	slices.SortStableFunc(fresh, func(a, b toolResultCandidate) int {
		return cmp.Compare(b.priority, a.priority)
	})
	for i, c := range fresh {
		remaining -= c.SizeBytes
		if remaining <= MaxToolResultsPerMessageChars {
			return fresh[:i+1]
		}
	}
	return fresh
}

// buildToolResultPreview creates a truncated preview for an oversized tool result.
// Mirrors toolResultStorage.ts:189-199 (without disk path).
func buildToolResultPreview(content string, originalSize int) string {
	preview := content
	if len(preview) > toolResultPreviewSize {
		// Try to cut at last newline in latter half
		cutoff := toolResultPreviewSize
		halfPoint := toolResultPreviewSize / 2
		if idx := strings.LastIndex(preview[halfPoint:cutoff], "\n"); idx >= 0 {
			cutoff = halfPoint + idx + 1
		}
		preview = preview[:cutoff]
	}

	hasMore := len(content) > toolResultPreviewSize

	var b strings.Builder
	b.WriteString("<tool-result-budget-exceeded>\n")
	fmt.Fprintf(&b, "Output too large (%s). Showing preview (first %s):\n\n",
		formatByteSize(originalSize), formatByteSize(toolResultPreviewSize))
	b.WriteString(preview)
	if hasMore {
		b.WriteString("\n...\n")
	} else {
		b.WriteString("\n")
	}
	b.WriteString("</tool-result-budget-exceeded>")
	return b.String()
}

// replaceToolResultContents returns a new message slice with replaced contents.
// Messages that don't need replacement are shared by reference.
// Mirrors toolResultStorage.ts:699-726.
func previewToolUseID(msg *schema.Message) string {
	if msg.ToolCallID != "" {
		return msg.ToolCallID
	}
	id, _ := msg.Extra["tool_use_id"].(string)
	return id
}

func replaceToolResultContents(messages []*schema.Message, replacements map[string]string) []*schema.Message {
	if len(replacements) == 0 {
		return messages
	}
	var projected []*schema.Message
	for i, msg := range messages {
		if msg == nil || msg.Role != schema.Tool {
			continue
		}
		replacement, ok := replacements[previewToolUseID(msg)]
		if !ok || replacement == msg.Content {
			continue
		}
		if projected == nil {
			projected = slices.Clone(messages)
		}
		clone := *msg
		clone.Content = replacement
		projected[i] = &clone
	}
	if projected == nil {
		return messages
	}
	return projected
}

func formatByteSize(bytes int) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

// ReconstructContentReplacementState rebuilds the content replacement state from
// loaded messages and persisted replacement records. All tool_use_ids present in
// messages are marked as seen (frozen), and records repopulate the replacements map.
// Mirrors reference toolResultStorage.ts:960-988 reconstructContentReplacementState.
func ReconstructContentReplacementState(
	messages []*schema.Message,
	records []transcript.Replacement,
) *ContentReplacementState {
	state := NewContentReplacementState()

	// Collect all candidate tool_use_ids from messages
	candidateIDs := make(map[string]bool)
	for _, msg := range messages {
		if msg == nil || msg.Role != schema.Tool {
			continue
		}
		toolUseID := previewToolUseID(msg)
		if toolUseID != "" {
			candidateIDs[toolUseID] = true
		}
	}

	// All candidate IDs are marked "seen" → frozen against new replacement
	for id := range candidateIDs {
		state.SeenIDs[id] = true
	}

	// Records repopulate the replacements map (only for IDs still in messages)
	for _, r := range records {
		if candidateIDs[r.ToolUseID] {
			state.Replacements[r.ToolUseID] = r.Replacement
		}
	}

	return state
}

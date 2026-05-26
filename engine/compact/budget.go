package compact

import "github.com/cloudwego/eino/schema"

// ApplyToolResultBudget enforces per-message budget on aggregate tool result size.
// Mirrors query.ts:376-394. No-ops when replacementState is nil.
// replacementState and persistFn use interface{} to avoid circular import with engine package.
func ApplyToolResultBudget(
	messages []*schema.Message,
	replacementState interface{},
	persistFn interface{},
	unlimitedTools map[string]struct{},
) []*schema.Message {
	// v1: pass-through
	return messages
}

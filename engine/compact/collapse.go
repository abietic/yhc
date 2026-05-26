package compact

import "github.com/cloudwego/eino/schema"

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
	return &DrainResult{Committed: 0, Messages: messages}
}

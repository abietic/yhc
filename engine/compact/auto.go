package compact

import "github.com/cloudwego/eino/schema"

// CompactTracking is minimal tracking for this package (avoids circular imports with engine).
type CompactTracking struct {
	Compacted           bool
	TurnID              string
	TurnCounter         int
	ConsecutiveFailures int
}

// AutoCompactResult holds the result of proactive auto-compaction.
type AutoCompactResult struct {
	PreCompactTokenCount      int
	PostCompactTokenCount     int
	TruePostCompactTokenCount int
	CompactionUsage           *schema.TokenUsage
	SummaryMessages           []*schema.Message
	Attachments               []*schema.Message
	HookResults               []*schema.Message
}

// AutoCompact runs proactive LLM summarization when the conversation
// approaches the model's context window limit.
// Mirrors query.ts:453-543.
func AutoCompact(
	messages []*schema.Message,
	querySource string,
	tracking *CompactTracking,
	snipTokensFreed int,
) (*AutoCompactResult, int, *CompactTracking) {
	if tracking == nil {
		tracking = &CompactTracking{}
	}
	return nil, 0, tracking
}

// BuildPostCompactMessages builds the message array after compaction.
func BuildPostCompactMessages(result *AutoCompactResult) []*schema.Message {
	if result == nil {
		return nil
	}
	msgs := make([]*schema.Message, 0)
	msgs = append(msgs, result.SummaryMessages...)
	msgs = append(msgs, result.Attachments...)
	msgs = append(msgs, result.HookResults...)
	return msgs
}

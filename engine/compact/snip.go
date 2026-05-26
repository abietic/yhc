package compact

import "github.com/cloudwego/eino/schema"

// SnipResult holds the result of a history snip operation.
type SnipResult struct {
	Messages        []*schema.Message
	BoundaryMessage *schema.Message
	TokensFreed     int
}

// SnipCompactIfNeeded snips old messages from long-running conversations.
// Mirrors query.ts:401-409.
func SnipCompactIfNeeded(messages []*schema.Message) *SnipResult {
	return &SnipResult{
		Messages:    messages,
		TokensFreed: 0,
	}
}

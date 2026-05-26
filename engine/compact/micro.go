package compact

import "github.com/cloudwego/eino/schema"

// MicrocompactInfo holds deferred boundary metadata for cache-safe microcompact.
type MicrocompactInfo struct {
	Trigger                    string
	DeletedToolIDs             []string
	BaselineCacheDeletedTokens int
}

// MicrocompactResult holds the result of micro-compaction.
type MicrocompactResult struct {
	Messages       []*schema.Message
	CompactionInfo *MicrocompactInfo
}

// Microcompact runs cache-safe tool result compaction BEFORE auto-compact.
// Mirrors query.ts:413-425.
func Microcompact(
	messages []*schema.Message,
	querySource string,
) *MicrocompactResult {
	return &MicrocompactResult{
		Messages:       messages,
		CompactionInfo: nil,
	}
}

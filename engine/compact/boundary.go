package compact

import "github.com/cloudwego/eino/schema"

// GetMessagesAfterCompactBoundary returns messages after the last compact boundary.
// Mirrors the reference's getMessagesAfterCompactBoundary in query.ts.
func GetMessagesAfterCompactBoundary(messages []*schema.Message) []*schema.Message {
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg.Role == schema.System && msg.Extra != nil {
			if subtype, ok := msg.Extra["subtype"]; ok && subtype == "compact_boundary" {
				return messages[i+1:]
			}
		}
	}
	return messages
}

package recovery

import "github.com/cloudwego/eino/schema"

// MediaResult holds the result of media-size recovery.
type MediaResult struct {
	Retry    bool
	Continue bool
	Terminal bool
	Reason   string
	Messages []*schema.Message
}

// TryMediaRecovery attempts reactive compact strip-retry for media-size errors.
// Skips collapse drain (can't strip images from collapses).
// Mirrors query.ts:626-627, :1119-1175.
func TryMediaRecovery(
	messages []*schema.Message,
	querySource string,
	hasAttemptedReactiveCompact bool,
	tryReactiveCompact func(messages []*schema.Message, querySource string) []*schema.Message,
) *MediaResult {
	if hasAttemptedReactiveCompact {
		return &MediaResult{Terminal: true, Reason: "image_error"}
	}

	if tryReactiveCompact != nil {
		compacted := tryReactiveCompact(messages, querySource)
		if len(compacted) > 0 {
			return &MediaResult{
				Retry:    true,
				Continue: true,
				Reason:   "reactive_compact_retry",
				Messages: compacted,
			}
		}
	}

	return &MediaResult{Terminal: true, Reason: "image_error"}
}

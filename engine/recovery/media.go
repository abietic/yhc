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

// TryMediaRecovery fails closed for media-size errors until the runtime has
// durable current-turn identity. The parameters are retained so P30.3 can add
// bounded historical-only recovery without introducing a second policy seam.
// The reactive callback must not run while current and historical media are
// indistinguishable.
func TryMediaRecovery(
	_ []*schema.Message,
	_ string,
	_ bool,
	_ func(messages []*schema.Message, querySource string) []*schema.Message,
) *MediaResult {
	return &MediaResult{Terminal: true, Reason: "image_error"}
}

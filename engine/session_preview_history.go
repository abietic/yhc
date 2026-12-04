package engine

import (
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

// newSessionPreviewHistory creates the replacement history owned by one
// session. A transcript without replacement records predates this history and
// must leave its tool calls eligible for the current budget policy.
func newSessionPreviewHistory(
	messages []*schema.Message,
	loaded *transcript.LoadResult,
) *ContentReplacementState {
	if loaded == nil || len(loaded.Replacements) == 0 {
		return NewContentReplacementState()
	}
	return ReconstructContentReplacementState(messages, loaded.Replacements)
}

// bindSessionPreviewHistory publishes a fresh history after a durable session
// boundary has succeeded. Callers retain the existing history until then.
func (e *QueryEngine) bindSessionPreviewHistory(
	messages []*schema.Message,
	loaded *transcript.LoadResult,
) {
	e.contentReplacementState = newSessionPreviewHistory(messages, loaded)
}

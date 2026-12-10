package engine

import (
	"context"
	"fmt"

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

// A backend can report an uncertain commit after making the records visible.
// Read the same session on retry; older unrelated records must not freeze new IDs.
func (s *ContentReplacementState) reconcilePreviewAppend(ctx context.Context, recorder *transcript.Recorder) error {
	if len(s.unconfirmedPreviewIDs) == 0 {
		return nil
	}
	if recorder == nil {
		return fmt.Errorf("cannot reconcile tool result previews without the session recorder")
	}
	loaded, err := recorder.LoadFullContext(ctx)
	if err != nil {
		return fmt.Errorf("reload unconfirmed tool result previews: %w", err)
	}
	if loaded == nil {
		return fmt.Errorf("missing transcript while reconciling tool result previews")
	}
	for _, replacement := range loaded.Replacements {
		if s.unconfirmedPreviewIDs[replacement.ToolUseID] {
			s.Replacements[replacement.ToolUseID] = replacement.Replacement
			s.SeenIDs[replacement.ToolUseID] = true
		}
	}
	s.unconfirmedPreviewIDs = nil
	return nil
}

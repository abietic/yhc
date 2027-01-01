package engine

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

// turnTranscript tracks the durable prefix after prompt admission. Only
// snapshot failures can arrive concurrently from tool workers.
type turnTranscript struct {
	engine         *QueryEngine
	persisted      int
	repair         bool
	snapshotRepair atomic.Bool
	compactPending bool
	// A resumed graph needs both the transcript and its running checkpoint
	// before it can issue a receipt. A metadata failure alone does not
	// require rewriting messages that were already flushed.
	sessionUnconfirmed bool
}

func (t *turnTranscript) confirmed(count int) bool {
	return t.persisted == count && !t.repair && !t.sessionUnconfirmed && !t.snapshotRepair.Load()
}

// A successful append must not clear a concurrent snapshot repair request.
func (t *turnTranscript) confirm(count int, full bool) {
	t.persisted = count
	t.repair = false
	t.sessionUnconfirmed = false
	if full {
		t.snapshotRepair.Store(false)
	}
}

// A compact boundary replaces the entire active history. If its durability
// is uncertain, repair with a checkpoint instead of appending it twice.
func (t *turnTranscript) flush(messages []*schema.Message) error {
	if !t.compactPending {
		return t.write(messages, "")
	}
	err := t.write(messages, transcript.LifecycleCompact)
	t.compactPending = shouldRetryCompactBoundary(err)
	return err
}

// Without an explicit boundary, append only the new suffix unless the
// durable prefix needs repair or the active history has shrunk.
func (t *turnTranscript) write(messages []*schema.Message, boundary transcript.LifecycleBoundaryKind) error {
	if boundary == "" && (t.repair || t.snapshotRepair.Load() || len(messages) < t.persisted) {
		boundary = transcript.LifecycleCheckpoint
	}
	var err error
	if boundary == "" {
		err = t.engine.recordTranscriptMessages(messages[t.persisted:])
	} else {
		err = t.engine.recordTranscriptBoundary(boundary, messages)
	}
	if err != nil {
		t.repair = true
		return err
	}
	t.confirm(len(messages), boundary != "")
	return nil
}

// commit settles a turn without a pending graph answer. Only a rejected
// transcript record can make the preview too large to repair. A metadata
// failure keeps the messages available for the next checkpoint.
func (t *turnTranscript) commit(
	ctx context.Context, end turnEndDecision, messages []*schema.Message,
	kernel queryKernel, coordinator *RuntimeInputCoordinator, decisionID string,
) turnEndDecision {
	e := t.engine
	err := t.flush(messages)
	oversized := errors.Is(err, transcript.ErrRecordTooLarge)
	if err != nil {
		err = fmt.Errorf("persist final transcript checkpoint: %w", err)
		if oversized {
			err = fmt.Errorf("%w: %w", errGraphTurnCommit, err)
		}
	} else {
		var graph *projectGraphCheckpointStore
		if kernel.kind() == queryKernelProjectGraph {
			graph = e.projectGraphCheckpoint
		}
		err = e.checkpointTurnEnd(ctx, end, messages, graph, coordinator, decisionID)
	}

	// Publish the repair state and any input block to the same binding.
	// An uncertain dispatch must never become permission to execute again.
	e.mu.Lock()
	defer e.mu.Unlock()
	if !oversized {
		e.messages = messages
	}
	e.transcriptCheckpointRequired = err != nil
	if err == nil {
		return end
	}
	if oversized || decisionID != "" {
		e.blockRuntimeInputLocked(coordinator, err)
	}
	return end.persistenceFailure(err)
}

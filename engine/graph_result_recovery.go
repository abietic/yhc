package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/internal/filelease"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

// Only a session binding can attest to the active, unrepaired transcript.
// A queue opened by itself must still reject a dispatching decision.
type graphResultSource struct {
	recorder   *transcript.Recorder
	loaded     *transcript.LoadResult
	checkpoint *projectGraphCheckpointStore
}

type graphResultRecovery struct {
	recorder       *transcript.Recorder
	checkpoint     *projectGraphCheckpointStore
	receipt        *graphResultReceipt
	item           RuntimeItem
	revision       transcript.TranscriptRevision
	interrupt      *session.PersistedGraphInterrupt
	settlementBase []transcript.DurableEntry
	settlement     *transcript.MetadataEntry
}

// A result in the original transcript can contradict an older queue snapshot
// even when it cannot prove completion. Do not offer the interrupt again or
// turn a rolled-back processing claim into an executable approval.
func (s *graphResultSource) checkUnstartedBatch() error {
	if s == nil || s.loaded == nil {
		return nil
	}
	active, ok := s.checkpoint.ActiveInterrupt()
	if !ok {
		return nil
	}
	seenResult := false
	for i := len(s.loaded.Messages) - 1; i >= 0; i-- {
		msg := s.loaded.Messages[i]
		if msg == nil {
			continue
		}
		if msg.Role == schema.Tool {
			seenResult = true
		}
		if msg.Role != schema.Assistant {
			continue
		}
		// The original approval can cover further rounds. Stop at the
		// latest matching call, not at an unrelated later assistant.
		for _, call := range msg.ToolCalls {
			if call.ID == active.RequestID {
				if seenResult {
					return graphBatchReviewError(active.RequestID)
				}
				return nil
			}
		}
	}
	return nil
}

func (c *RuntimeInputCoordinator) prepareGraphResultRecovery(source *graphResultSource, receipt *graphResultReceipt) error {
	uncertain := fmt.Errorf("%w. Please verify the batch before continuing in a fork or a new session", ErrToolExecutionUncertain)
	if source == nil || source.loaded == nil || source.recorder == nil || source.checkpoint == nil ||
		len(source.loaded.Corruptions) != 0 || source.loaded.Revision == "" || receipt.Digest == "" {
		return uncertain
	}
	index := slices.IndexFunc(c.items, func(item RuntimeItem) bool { return item.ID == receipt.DecisionID })
	if index < 0 {
		return uncertain
	}
	item := c.items[index]
	for i, other := range c.items {
		if i != index && (other.ID == item.ID || other.Kind == RuntimeItemPermissionDecision) {
			return uncertain
		}
	}
	if item.Version != runtimeItemVersion || item.Sequence == 0 || item.Sequence > c.nextSequence ||
		!runtimeScopesEqual(item.Scope, c.scope) || receipt.digest(item) != receipt.Digest ||
		!receipt.matchesHistory(source.loaded.Messages, source.recorder.LatestMessageEntryIdentity) {
		return uncertain
	}
	meta := session.ReadSessionMetadataFull(source.loaded)
	recovery := &graphResultRecovery{
		recorder: source.recorder, checkpoint: source.checkpoint,
		receipt: receipt, item: item, revision: source.loaded.Revision,
	}
	if !recovery.matches(source.checkpoint, meta) || meta.MessageCount != len(source.loaded.Messages) {
		return graphDecisionReviewError(item)
	}
	recovery.interrupt = meta.GraphInterrupt
	// This store is private to the not-yet-published binding. The old graph
	// stays on disk until all preflights and any staged replay have succeeded.
	source.checkpoint.envelope = projectGraphCheckpointEnvelope{}
	c.items = slices.Delete(c.items, index, index+1)
	c.graphRecovery = recovery
	return nil
}

func (r *graphResultRecovery) matches(checkpoint *projectGraphCheckpointStore, meta *session.SessionMetadataFull) bool {
	if meta == nil || meta.SessionID != r.item.Scope.SessionID || meta.ThreadID != r.item.Scope.ThreadID ||
		meta.AgentID != r.item.Scope.AgentID || meta.QueryKernelVersion != queryKernelVersionProjectGraph {
		return false
	}
	settling := meta.GraphResultSettlement == r.receipt.Digest && meta.GraphInterrupt == nil &&
		meta.Status == "interrupted" && !slices.Contains(meta.PendingRequestIDs, r.item.PermissionDecision.RequestID)
	active, ok := checkpoint.ActiveInterrupt()
	if !ok {
		return settling && !checkpoint.HasOpaqueCheckpoint()
	}
	return runtimeScopesEqual(active.Scope, r.item.Scope) && r.receipt.Checkpoint == checkpoint.graphResultBinding() &&
		projectGraphPermissionDecisionItemID(active) == r.item.ID &&
		validateProjectGraphResumeDecision(active, *r.item.PermissionDecision) == nil &&
		(settling || meta.GraphResultSettlement == "" && persistedProjectGraphInterruptMatches(meta.GraphInterrupt, active))
}

func (r *graphResultRecovery) applyTo(resumed *session.ResumedSession) error {
	// The storage provider's projection must contain the same batch as the
	// recorder. Never substitute a repaired, truncated or stale projection.
	if !reflect.DeepEqual(resumed.Metadata.GraphInterrupt, r.interrupt) ||
		!r.receipt.matchesHistory(resumed.Messages, nil) {
		return graphDecisionReviewError(r.item)
	}
	resumed.Metadata.GraphInterrupt = nil
	resumed.Metadata.PendingRequestIDs = r.withoutRequest(resumed.Metadata.PendingRequestIDs)
	resumed.Metadata.Status = "interrupted"
	resumed.Warnings = append(resumed.Warnings, "Recovered recorded tool results. The interrupted model request was not retried.")
	return nil
}

func (r *graphResultRecovery) withoutRequest(ids []string) []string {
	return slices.DeleteFunc(ids, func(id string) bool { return id == r.item.PermissionDecision.RequestID })
}

// A process may stop after retiring the graph but before the final
// checkpoint. Its durable fallback must not point to a deleted interrupt.
// Only an existing receipt can prove a dispatched batch on restart.
func (r *graphResultRecovery) markSettlement(meta *session.SessionMetadataFull) {
	meta.GraphInterrupt = nil
	meta.PendingRequestIDs = r.withoutRequest(meta.PendingRequestIDs)
	meta.Status = "interrupted"
	if r.receipt != nil {
		meta.GraphResultSettlement = r.receipt.Digest
	}
}

// Only this activation's own settlement append may have advanced the
// revision that was replayed. Check both the original prefix and exact entry.
func (r *graphResultRecovery) matchesRevision(loaded *transcript.LoadResult) bool {
	if loaded.Revision == r.revision {
		return true
	}
	n := len(r.settlementBase)
	if r.settlement == nil || n == 0 || len(loaded.Entries) != n+1 {
		return false
	}
	last := loaded.Entries[n]
	return last.Kind == "metadata" && last.MetaKey == r.settlement.Key && last.MetaValue == r.settlement.Value &&
		reflect.DeepEqual(r.settlementBase, loaded.Entries[:n])
}

// Under the ledger lease, hide the old permission in durable metadata.
// A lost acknowledgement must remain retryable without a duplicate append.
func (r *graphResultRecovery) commitSettlement() error {
	current, err := newProjectGraphCheckpointStore(r.checkpoint.path, r.item.Scope, r.checkpoint.clock)
	if err != nil {
		return err
	}
	loaded, err := r.recorder.LoadRefProjection()
	if err != nil {
		return err
	}
	meta := session.ReadSessionMetadataFull(loaded)
	if !r.matches(current, meta) || len(loaded.Corruptions) != 0 || !r.matchesRevision(loaded) {
		return graphDecisionReviewError(r.item)
	}
	var entry *transcript.MetadataEntry
	if meta.GraphResultSettlement == "" {
		r.markSettlement(meta)
		r.settlementBase = loaded.Entries
		entry, err = meta.TranscriptMetadata()
		if err != nil {
			return err
		}
		r.settlement = entry
	}
	if err := r.recorder.CommitMetadataAtRevision(loaded.Revision, entry); err != nil {
		if errors.Is(err, transcript.ErrTranscriptRevisionChanged) || errors.Is(err, filelease.ErrBusy) || errors.Is(err, errors.ErrUnsupported) {
			return fmt.Errorf("%w: %w", graphDecisionReviewError(r.item), err)
		}
		return err
	}
	return nil
}

// A transaction can release its descriptor before the provider returns.
// Confirm the authoritative settlement again under the stable write lease,
// then retain that lease until the ledger has retired the dispatch too.
func (r *graphResultRecovery) retireCheckpoint() error {
	loaded, err := r.recorder.LoadRefProjection()
	if err != nil {
		return err
	}
	current, err := newProjectGraphCheckpointStore(r.checkpoint.path, r.item.Scope, r.checkpoint.clock)
	if err != nil {
		return err
	}
	meta := session.ReadSessionMetadataFull(loaded)
	if len(loaded.Corruptions) != 0 || !r.matchesRevision(loaded) ||
		!r.matches(current, meta) || meta.GraphResultSettlement != r.receipt.Digest {
		return graphDecisionReviewError(r.item)
	}
	return current.Delete(context.Background(), current.checkpointID)
}

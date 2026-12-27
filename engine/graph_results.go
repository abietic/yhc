package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/transcript"
)

// A receipt belongs to one dispatch, not to a tool name or an argument hash.
// Leave the item dispatching so an older reader still requires manual review.
// The only copy of the results, including any hook edits, is in the transcript.
type graphResultReceipt struct {
	Version    int                `json:"version"`
	DecisionID string             `json:"decision_id"`
	Checkpoint string             `json:"checkpoint_digest"`
	Batches    []graphResultBatch `json:"batches"`
	Digest     string             `json:"digest"`
}

type graphResultBatch struct {
	Round     int              `json:"round"`
	Assistant int              `json:"assistant_index"`
	Results   []graphResultRef `json:"results"`
	Digest    string           `json:"digest"`
}

type graphResultRef struct {
	Entry          string `json:"entry"`
	EffectiveInput string `json:"effective_input_digest"`
	Failed         bool   `json:"failed"`
}

var errGraphResultsNotRecorded = errors.New("could not commit project graph tool results")

func (s *projectGraphCheckpointStore) graphResultBinding() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := sha256.New()
	h.Write(s.envelope.Opaque)
	if json.NewEncoder(h).Encode(s.envelope.Interrupt) != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Hash only the small references on subsequent rounds. Re-read and verify
// every referenced batch against the original transcript on recovery.
func (r graphResultReceipt) digest(item RuntimeItem) string {
	if r.Version != 1 || r.DecisionID != item.ID || r.Checkpoint == "" || len(r.Batches) == 0 ||
		item.State != RuntimeItemDispatching || item.Kind != RuntimeItemPermissionDecision ||
		item.PermissionDecision == nil || item.PermissionDecision.Version != projectGraphHITLDecisionVersion {
		return ""
	}
	r.Digest = ""
	h := sha256.New()
	encoder := json.NewEncoder(h)
	if encoder.Encode(r) != nil || encoder.Encode(item) != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

type graphEntryLookup func(*schema.Message) (transcript.MessageEntryIdentity, bool)

func (r *graphResultReceipt) matchesHistory(history []*schema.Message, lookup graphEntryLookup) bool {
	end := len(history)
	for i := len(r.Batches) - 1; i >= 0; i-- {
		batch := &r.Batches[i]
		if batch.Digest == "" || batch.digest(history[:end], lookup) != batch.Digest {
			return false
		}
		end = batch.Assistant
	}
	return len(r.Batches) != 0
}

// Bind the original calls, effective inputs and model-visible payloads to
// durable entries in model order. Presentation events, delivery receipts
// and placeholders inserted by history repair cannot certify a result.
func (b *graphResultBatch) digest(history []*schema.Message, lookup graphEntryLookup) string {
	if b.Round < 1 || b.Assistant < 0 || b.Assistant >= len(history) || len(b.Results) == 0 {
		return ""
	}
	assistant := history[b.Assistant]
	if assistant == nil || assistant.Role != schema.Assistant || len(assistant.ToolCalls) != len(b.Results) {
		return ""
	}
	seen := make(map[string]bool, len(b.Results))
	index := 0
	for _, msg := range history[b.Assistant+1:] {
		if msg == nil || msg.Role == schema.Assistant {
			return ""
		}
		if msg.Role != schema.Tool {
			continue
		}
		if index >= len(b.Results) {
			return ""
		}
		call, ref := assistant.ToolCalls[index], b.Results[index]
		failed, _ := msg.Extra["is_error"].(bool)
		if call.ID == "" || seen[call.ID] || call.ID != msg.ToolCallID || call.Function.Name != msg.ToolName ||
			len(ref.EffectiveInput) != sha256.Size*2 || failed != ref.Failed {
			return ""
		}
		if lookup != nil {
			identity, ok := lookup(msg)
			if !ok || identity.Record.IsLegacy() || ref.Entry != identity.Key() {
				return ""
			}
		}
		seen[call.ID] = true
		index++
	}
	if index != len(b.Results) {
		return ""
	}
	h := sha256.New()
	encoder := json.NewEncoder(h)
	if encodeGraphResultMessage(encoder, assistant) != nil {
		return ""
	}
	for _, msg := range history[b.Assistant+1:] {
		if encodeGraphResultMessage(encoder, msg) != nil {
			return ""
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Extra can contain a typed child completion receipt in the live turn.
// JSONL decodes it as a map, whose keys have a different encoding order.
// Normalize only Extra to its wire shape, preserving every field and number
// and the existing v1 encoding of the surrounding schema.Message.
func encodeGraphResultMessage(encoder *json.Encoder, message *schema.Message) error {
	if len(message.Extra) == 0 {
		return encoder.Encode(message)
	}
	raw, err := json.Marshal(message.Extra)
	if err != nil {
		return err
	}
	projected := *message
	projected.Extra = nil
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&projected.Extra); err != nil {
		return err
	}
	return encoder.Encode(&projected)
}

// Only the original, fully reconciled tool node can certify a batch. A
// backend without durable entry identities keeps the P0 dispatch barrier.
func (c *RuntimeInputCoordinator) recordGraphResults(
	checkpoint *projectGraphCheckpointStore, recorder *transcript.Recorder, history []*schema.Message,
	round projectGraphRound, tool canonicalToolRoundResult, previous *graphResultReceipt,
) error {
	active, ok := checkpoint.ActiveInterrupt()
	if !ok || recorder == nil || len(round.ToolCalls) != len(tool.outcomes) {
		return nil
	}
	r := &graphResultReceipt{
		Version: 1, DecisionID: projectGraphPermissionDecisionItemID(active),
		Checkpoint: checkpoint.graphResultBinding(),
	}
	if previous != nil {
		if previous.DecisionID != r.DecisionID || previous.Checkpoint != r.Checkpoint {
			return nil
		}
		r.Batches = previous.Batches
	}
	b := graphResultBatch{Round: round.Number, Assistant: len(history) - 1}
	for b.Assistant >= 0 && (history[b.Assistant] == nil || history[b.Assistant].Role != schema.Assistant) {
		b.Assistant--
	}
	if b.Assistant < 0 || len(history[b.Assistant].ToolCalls) != len(round.ToolCalls) {
		return nil
	}
	for i, call := range round.ToolCalls {
		original := history[b.Assistant].ToolCalls[i]
		outcome := tool.outcomes[i].Outcome
		if original.ID != call.ID || original.Function != call.Function || tool.outcomes[i].CallID != call.ID ||
			outcome == nil || outcome.Result == nil || outcome.effectiveInputDigest == "" {
			return nil
		}
		identity, ok := recorder.LatestMessageEntryIdentity(outcome.Result)
		if !ok || identity.Record.IsLegacy() {
			return nil
		}
		failed, _ := outcome.Result.Extra["is_error"].(bool)
		b.Results = append(b.Results, graphResultRef{
			Entry: identity.Key(), EffectiveInput: outcome.effectiveInputDigest, Failed: failed,
		})
	}
	b.Digest = b.digest(history, recorder.LatestMessageEntryIdentity)
	if b.Digest == "" {
		return nil
	}
	r.Batches = append(r.Batches, b)
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := runtimeItemByID(c.items, r.DecisionID)
	if _, reserved := c.submitting[r.DecisionID]; !ok || !reserved || item.State != RuntimeItemDispatching {
		return errors.New("graph result has no active dispatch")
	}
	r.Digest = r.digest(item)
	if r.Digest == "" || c.path == "" {
		return nil
	}
	if c.releaseGraphLease != nil {
		return errRuntimeInputChanged
	}
	release, err := c.borrowLedgerLeaseLocked()
	if err != nil {
		return err
	}
	c.graphResults = r
	if err := c.persistLocked(c.items, c.nextSequence, c.revision+1); err != nil {
		c.graphResults = nil
		release()
		return fmt.Errorf("persist result references: %w", err)
	}
	c.releaseGraphLease = release
	c.revision++
	return nil
}

// The next tool node can have effects without asking for another permission.
// Retire the earlier receipt before probing that node or running any hook.
func (c *RuntimeInputCoordinator) retireGraphResults() (*graphResultReceipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	previous := c.graphResults
	if previous == nil {
		return nil, nil
	}
	c.graphResults = nil
	if err := c.persistLocked(c.items, c.nextSequence, c.revision+1); err != nil {
		return nil, err
	}
	c.revision++
	c.releaseGraphLeaseLocked()
	return previous, nil
}

func (c *RuntimeInputCoordinator) releaseGraphResults() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.graphResults = nil
	c.releaseGraphLeaseLocked()
}

func (c *RuntimeInputCoordinator) releaseGraphLeaseLocked() {
	if c.releaseGraphLease != nil {
		c.releaseGraphLease()
		c.releaseGraphLease = nil
	}
}

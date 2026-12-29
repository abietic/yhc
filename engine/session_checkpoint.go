package engine

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/auth"
	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

const sessionGitBranchTimeout = 500 * time.Millisecond

// checkpointTurnEnd writes the ordinary session outcome. A resumed graph
// needs a recoverable message count before retiring its decision. Its final
// answer, when eligible, goes through commitGraphAnswer instead.
func (e *QueryEngine) checkpointTurnEnd(
	ctx context.Context, end turnEndDecision, messages []*schema.Message,
	graph *projectGraphCheckpointStore, coordinator *RuntimeInputCoordinator, decisionID string,
) error {
	waiting := end.status == RuntimeThreadWaitingInput
	if decisionID != "" && !waiting {
		retired, err := e.checkpointGraphRetirement(messages, coordinator, decisionID)
		if err != nil {
			return fmt.Errorf("persist graph settlement: %w", err)
		}
		if retired {
			decisionID = ""
		}
	} else if decisionID != "" || end.commitGoal || !waiting && graph.HasOpaqueCheckpoint() {
		if err := e.persistSessionCheckpointMessages("running", messages); err != nil {
			return fmt.Errorf("persist session before settlement: %w", err)
		}
	}
	if graph != nil && !waiting {
		if err := graph.Delete(context.WithoutCancel(ctx), graph.checkpointID); err != nil {
			return fmt.Errorf("delete completed project graph checkpoint: %w", err)
		}
	}
	if decisionID != "" {
		if err := coordinator.Settle(decisionID); err != nil {
			return fmt.Errorf("settle project graph decision: %w", err)
		}
	}
	if !end.commitGoal {
		if err := e.persistSessionCheckpointMessages(string(end.terminal.Reason), messages); err != nil {
			return fmt.Errorf("persist final session checkpoint: %w", err)
		}
	}
	return nil
}

// The submitted turn still holds the session writer. Bind the interruption
// marker to its exact decision, never to an unverified replacement.
func (e *QueryEngine) checkpointGraphRetirement(messages []*schema.Message, c *RuntimeInputCoordinator, id string) (bool, error) {
	e.planMu.Lock()
	defer e.planMu.Unlock()
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	recorder, meta, err := e.sessionCheckpointLocked("interrupted", messages, e.goalState, nil)
	if err != nil {
		return false, err
	}
	c.mu.Lock()
	item, ok := runtimeItemByID(c.items, id)
	_, reserved := c.submitting[id]
	proof := graphResultRecovery{item: item, receipt: c.graphResults}
	c.mu.Unlock()
	if !ok || !reserved || item.PermissionDecision == nil ||
		proof.receipt != nil && proof.receipt.DecisionID != id ||
		meta.GraphInterrupt != nil && meta.GraphInterrupt.RequestID != item.PermissionDecision.RequestID {
		return false, errRuntimeInputChanged
	}
	if item.State == RuntimeItemProcessing && proof.receipt == nil && meta.GraphInterrupt != nil {
		// No dispatch took place. Retire the claim first, leaving the
		// original interrupt identifiable until the sidecar is removed.
		// A crash here must never turn the cancelled claim into approval.
		if err := c.Settle(id); err != nil {
			return false, err
		}
		meta.GraphInterrupt.RetiredDecisionSequence = item.Sequence
		meta.PendingRequestIDs = proof.withoutRequest(meta.PendingRequestIDs)
		return true, e.writeSessionCheckpointLocked(recorder, meta)
	}
	proof.markSettlement(meta)
	return false, e.writeSessionCheckpointLocked(recorder, meta)
}

// persistSessionCheckpoint appends one self-contained execution-context
// checkpoint after the transcript message rewrite. It persists references to
// pending interactions, never their payloads.
func (e *QueryEngine) persistSessionCheckpoint(status string) error {
	return e.persistSessionCheckpointMessages(status, nil)
}

func (e *QueryEngine) persistSessionCheckpointMessages(status string, checkpointMessages []*schema.Message) error {
	if e == nil {
		return nil
	}
	// Plan and Goal transitions use planMu -> goalMu -> mu. Keep checkpoint
	// sampling on the same lock order so their durable records and permission
	// mode are one coherent snapshot.
	e.planMu.Lock()
	defer e.planMu.Unlock()
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	release, err := e.guardCheckpointLocked()
	if err != nil {
		return err
	}
	defer release()
	err = e.persistSessionCheckpointMessagesLocked(status, checkpointMessages, e.goalState)
	if err == nil && checkpointMessages != nil {
		e.clearContextModelDispatchBlock(checkpointMessages)
	}
	return err
}

// persistSessionCheckpointMessagesLocked requires planMu and goalMu. It may
// hold them across transcript flush so a Goal candidate is durably committed
// before the transition service publishes it as live state.
func (e *QueryEngine) persistSessionCheckpointMessagesLocked(
	status string,
	checkpointMessages []*schema.Message,
	goalState *goalState,
) error {
	return e.persistSessionCheckpointMessagesLockedWithModel(
		status,
		checkpointMessages,
		goalState,
		nil,
	)
}

type sessionCheckpointModelOverride struct {
	binding  *session.PersistedModelBinding
	model    string
	provider string
}

// persistModelControlCheckpointLocked commits one model-control candidate.
// The caller holds planMu; the test seam verifies ordering and failure
// classification without weakening the production recorder contract.
func (e *QueryEngine) persistModelControlCheckpointLocked(
	binding *session.PersistedModelBinding,
	model string,
	modelProvider string,
) error {
	if e.modelCheckpointWriter != nil {
		return e.modelCheckpointWriter(
			binding.Clone(),
			model,
			modelProvider,
		)
	}
	e.goalMu.Lock()
	defer e.goalMu.Unlock()
	release, err := e.guardCheckpointLocked()
	if err != nil {
		return err
	}
	defer release()
	return e.persistSessionCheckpointMessagesLockedWithModel(
		"",
		nil,
		e.goalState,
		&sessionCheckpointModelOverride{
			binding:  binding,
			model:    model,
			provider: modelProvider,
		},
	)
}

// An idle checkpoint, including one from a settings change, must have the
// same authority as the turn whose state it would replace.
func (e *QueryEngine) guardCheckpointLocked() (func(), error) {
	if e.releaseSessionTurnLease != nil {
		return func() {}, nil
	}
	c, _, err := e.runtimeInputOwner()
	if err != nil {
		return nil, err
	}
	return e.guardSessionWriterLocked(c)
}

func (e *QueryEngine) persistSessionCheckpointMessagesLockedWithModel(
	status string,
	checkpointMessages []*schema.Message,
	goalState *goalState,
	modelOverride *sessionCheckpointModelOverride,
) error {
	recorder, meta, err := e.sessionCheckpointLocked(status, checkpointMessages, goalState, modelOverride)
	if err != nil {
		return err
	}
	return e.writeSessionCheckpointLocked(recorder, meta)
}

func (e *QueryEngine) writeSessionCheckpointLocked(recorder *transcript.Recorder, meta *session.SessionMetadataFull) error {
	if recorder != nil {
		if err := session.WriteSessionMetadata(recorder, meta); err != nil {
			return err
		}
		if err := recorder.Flush(); err != nil {
			return err
		}
	}
	e.mu.Lock()
	e.sessionStatus = meta.Status
	if e.inputCoordinator != nil {
		e.inputCoordinator.controls = sessionControls(meta)
		e.inputCoordinator.historyOnly = false
	} else if activation := e.pendingRestoreActivation; activation != nil {
		activation.rebind.inputs.controls = sessionControls(meta)
	}
	e.mu.Unlock()
	return nil
}

// Build a candidate without advertising its status before storage confirms it.
// As with ordinary checkpoint writes the caller holds planMu and goalMu.
func (e *QueryEngine) sessionCheckpointLocked(
	status string,
	checkpointMessages []*schema.Message,
	goalState *goalState,
	modelOverride *sessionCheckpointModelOverride,
) (*transcript.Recorder, *session.SessionMetadataFull, error) {
	planState := e.planState
	e.mu.Lock()
	if errors.Is(e.inputCoordinatorErr, errGraphTurnCommit) ||
		errors.Is(e.inputCoordinatorErr, errGoalResumeRequired) ||
		errors.Is(e.inputCoordinatorErr, errGoalSnapshotChanged) {
		err := e.inputCoordinatorErr
		e.mu.Unlock()
		return nil, nil, err
	}
	status = strings.TrimSpace(status)
	if status == "" {
		status = e.sessionStatus
	}
	recorder := e.transcript
	messages := append([]*schema.Message(nil), checkpointMessages...)
	if checkpointMessages == nil {
		messages = append([]*schema.Message(nil), e.messages...)
	}
	model := e.config.Model
	modelProvider := auth.DetectProvider(model)
	binding := e.modelBinding.Clone()
	if binding != nil && binding.ValidateV1() == nil {
		model = binding.APIModel
		modelProvider = binding.Provider
	}
	if modelOverride != nil {
		binding = modelOverride.binding.Clone()
		model = modelOverride.model
		modelProvider = modelOverride.provider
	}
	meta := session.SessionMetadataFull{
		SessionID:          e.config.SessionID,
		ParentSessionID:    e.config.ParentSessionID,
		ParentThreadID:     e.config.ParentThreadID,
		ParentAgentID:      e.config.ParentAgentID,
		ParentToolUseID:    e.config.ParentToolUseID,
		Model:              model,
		Provider:           modelProvider,
		ThreadID:           e.config.ThreadID,
		AgentID:            e.config.AgentID,
		AgentGeneration:    e.config.AgentGeneration,
		AgentName:          e.config.AgentName,
		AgentRole:          e.config.AgentRole,
		ModelRole:          e.config.ModelRole,
		Status:             status,
		PermissionMode:     string(e.config.PermissionMode),
		QueryKernelVersion: e.queryKernelSelection.version,
		QueryKernelStage: string(
			e.queryKernelSelection.stage,
		),
		QueryKernelIncompatibility: e.queryKernelSelection.
			incompatibility,
		PlanState:      persistedPlanState(planState),
		GoalState:      persistedGoalState(goalState),
		GoalBinding:    persistedGoalBinding(e.config.goalBinding),
		ModelBinding:   binding,
		WorktreePath:   e.config.WorktreePath,
		WorktreeBranch: e.config.WorktreeBranch,
		AdditionalDirs: append([]string(nil), e.config.AdditionalDirs...),
		CreatedAt:      e.sessionStartedAt,
		UpdatedAt:      e.config.Clock().UTC(),
		MessageCount:   len(messages),
		TokenUsage:     compact.EstimateTokenCount(messages),
		IsLeaf:         true,
		GitBranch:      e.sessionGitBranch,
		CWD:            e.config.CWD,
	}
	runtimeState := e.runtimeState
	graphCheckpoint := e.projectGraphCheckpoint
	var previousInterrupt *session.PersistedGraphInterrupt
	if e.inputCoordinator != nil {
		previousInterrupt = e.inputCoordinator.controls.interrupt
	} else if activation := e.pendingRestoreActivation; activation != nil {
		previousInterrupt = activation.rebind.inputs.controls.interrupt
		// Staging normalizes the checkpoint before publishing the runtime
		// or attaching children. Its empty store cannot replace the saved
		// lineage and diagnostic references from the verified revision.
		runtimeState = nil
		saved := activation.metadata
		meta.BranchPoint, meta.IsLeaf = saved.BranchPoint, saved.IsLeaf
		meta.RuntimeRevision = saved.RuntimeRevision
		meta.AgentIDs = append([]string(nil), saved.AgentIDs...)
		meta.PendingRequestIDs = append([]string(nil), saved.PendingRequestIDs...)
	}
	kernelSelectionErr := e.queryKernelSelection.err
	e.mu.Unlock()

	if kernelSelectionErr != nil {
		return nil, nil, fmt.Errorf(
			"persist session with invalid query kernel selection: %w",
			kernelSelectionErr,
		)
	}
	if recorder == nil {
		return nil, &meta, nil
	}
	if runtimeState != nil {
		snapshot := runtimeState.Snapshot(meta.ThreadID)
		meta.RuntimeRevision = snapshot.Revision
		meta.AgentIDs = relatedSessionAgentIDs(snapshot, meta.SessionID)
		meta.PendingRequestIDs = relatedSessionRequestIDs(snapshot, meta.SessionID, meta.AgentIDs)
	}
	if graphCheckpoint != nil {
		if active, ok := graphCheckpoint.ActiveInterrupt(); ok {
			meta.GraphInterrupt = persistedProjectGraphInterrupt(active)
			if persistedProjectGraphInterruptMatches(previousInterrupt, active) {
				meta.GraphInterrupt.RetiredDecisionSequence = previousInterrupt.RetiredDecisionSequence
			}
			meta.PendingRequestIDs = appendUniqueSorted(
				meta.PendingRequestIDs,
				active.RequestID,
			)
		}
	}
	return recorder, &meta, nil
}

func persistedProjectGraphInterrupt(
	request projectGraphHITLRequest,
) *session.PersistedGraphInterrupt {
	return &session.PersistedGraphInterrupt{
		Version:          request.Version,
		RequestID:        request.RequestID,
		InterruptID:      request.InterruptID,
		InvocationDigest: request.InvocationDigest,
		PolicyRevision:   request.PolicyRevision,
		Kind:             request.Kind,
	}
}

func appendUniqueSorted(values []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	values = append(values, value)
	sort.Strings(values)
	return values
}

func persistedPlanState(state PlanState) *session.PersistedPlanState {
	return &session.PersistedPlanState{
		Version:               session.PersistedPlanStateVersion,
		Phase:                 string(state.Phase),
		PlanFileIdentity:      state.PlanFileIdentity,
		ReturnMode:            string(state.ReturnMode),
		ApprovalRequestID:     state.ApprovalRequestID,
		ApprovalInitialDigest: state.ApprovalInitialDigest,
		Revision:              state.Revision,
	}
}

func relatedSessionAgentIDs(snapshot RuntimeSnapshot, sessionID string) []string {
	selected := make(map[string]struct{})
	changed := true
	for changed {
		changed = false
		for id, agent := range snapshot.Agents {
			_, parentSelected := selected[agent.ParentAgentID]
			if agent.ParentSessionID != sessionID && !parentSelected {
				continue
			}
			if _, exists := selected[id]; !exists {
				selected[id] = struct{}{}
				changed = true
			}
		}
	}
	out := make([]string, 0, len(selected))
	for id := range selected {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func relatedSessionRequestIDs(snapshot RuntimeSnapshot, sessionID string, agentIDs []string) []string {
	agents := make(map[string]struct{}, len(agentIDs))
	for _, id := range agentIDs {
		agents[id] = struct{}{}
	}
	requests := make(map[string]struct{})
	for _, thread := range snapshot.Threads {
		_, relatedAgent := agents[thread.AgentID]
		if thread.SessionID != sessionID && thread.ParentSessionID != sessionID && !relatedAgent {
			continue
		}
		for id := range thread.PendingInteractions {
			requests[id] = struct{}{}
		}
	}
	out := make([]string, 0, len(requests))
	for id := range requests {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func detectSessionGitBranch(cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), sessionGitBranchTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "rev-parse", "--abbrev-ref", "HEAD")
	command.Dir = cwd
	output, err := command.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

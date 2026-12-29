package engine

import (
	"errors"

	modelcaps "github.com/abietic/yhc/engine/model"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

var (
	errGoalResumeRequired = errors.New("saved Goal requires ResumeSession before accepting input")
	errPlanResumeRequired = errors.New("saved Plan requires ResumeSession before accepting input")
)

func (e *QueryEngine) loadBootstrapTranscript() *transcript.LoadResult {
	var loadedTranscript *transcript.LoadResult
	if loaded, err := e.transcript.LoadFull(); err == nil {
		loadedTranscript = loaded
		if len(loaded.Messages) > 0 {
			repaired, _ := repairLoadedMessagesWithInterruption(loaded.Messages, session.ReadSessionMetadataFull(loaded))
			promptErr := e.transcript.RebindPromptRecords(
				loaded.Messages,
				repaired,
			)
			originErr := e.transcript.RebindAssistantOrigins(
				loaded.Messages,
				repaired,
			)
			if promptErr != nil || originErr != nil {
				e.messages = append(
					[]*schema.Message(nil),
					loaded.Messages...,
				)
			} else {
				e.messages = repaired
			}
		}
	} else if errors.Is(err, transcript.ErrIncompleteScan) {
		// Never bind a new writer to a prefix. Explicit resume can still
		// select a different, fully readable session.
		e.inputCoordinatorErr = err
	}
	e.bindSessionUsage(loadedTranscript)
	e.bindSessionPreviewHistory(e.messages, loadedTranscript)
	return loadedTranscript
}

func (e *QueryEngine) initializeSessionInputs(loaded *transcript.LoadResult, construction queryEngineConstructionOptions) {
	if e.inputCoordinatorErr != nil {
		return
	}
	config := e.config
	scope := RuntimeInputScope{SessionID: config.SessionID, ThreadID: config.ThreadID, AgentID: config.AgentID}
	e.projectGraphCheckpoint, e.projectGraphCheckpointErr = newProjectGraphCheckpointBinding(
		e.transcript,
		scope,
		config.Clock,
	)
	e.inputCoordinator, e.inputCoordinatorErr = e.prepareSessionInputs(scope, e.transcript, loaded, e.projectGraphCheckpoint)
	if e.inputCoordinatorErr == nil {
		e.inputCoordinatorErr = e.inputCoordinator.validateRestoredGraphDecision(e.projectGraphCheckpoint)
	}
	if e.inputCoordinatorErr == nil && !construction.restoreStaging {
		// A saved ID loads history, not execution controls. Never publish
		// constructor defaults on a passive Close or bypass a saved Plan
		// or Goal before ResumeSession validates its approval and cursor.
		e.inputCoordinator.historyOnly = loaded != nil && loaded.Revision != ""
		if err := e.validateBootstrapControls(session.ReadSessionMetadataFull(loaded), construction); err != nil {
			e.inputCoordinatorErr = err
			e.inputCoordinator = nil
			return
		}
		recoveringResults := e.inputCoordinator.graphRecovery != nil
		if e.inputCoordinator.recoveryPending {
			release, err := e.inputCoordinator.holdSessionLease(e.transcript)
			if err == nil {
				err = e.inputCoordinator.commitRestoredInputs(e.transcript, nil, nil)
				release()
			}
			e.inputCoordinatorErr = err
		}
		if e.inputCoordinatorErr == nil && recoveringResults {
			// Match explicit ResumeSession. The verified batch is already
			// paired and must not acquire a synthetic continuation prompt.
			e.messages = append([]*schema.Message(nil), loaded.Messages...)
			e.bindSessionPreviewHistory(e.messages, loaded)
			e.sessionStatus = "interrupted"
		}
	}
	if e.inputCoordinatorErr != nil {
		// Failed bootstrap never owns this session. In particular, Close
		// must not checkpoint temporary metadata over a rejected source.
		e.inputCoordinator = nil
	}
}

func (e *QueryEngine) validateBootstrapControls(meta *session.SessionMetadataFull, construction queryEngineConstructionOptions) error {
	if meta != nil && meta.GoalState != nil {
		return errGoalResumeRequired
	}
	// Recorded results have already verified the original interrupt and
	// prepared its retirement. Their private checkpoint is now empty.
	if e.inputCoordinator.graphRecovery == nil {
		controls := e.inputCoordinator.controls
		if controls.interrupt != nil && e.projectGraphCheckpointErr != nil {
			return e.projectGraphCheckpointErr
		}
		if _, err := e.projectGraphCheckpoint.restoredInterrupt(controls.interrupt, controls.status); err != nil {
			return err
		}
	}
	child := construction.admittedChild
	if child != nil {
		if !currentChildAdmission(meta, *child, e.config.CWD) || meta.Status != "running" ||
			!samePersistedGoalBinding(meta.GoalBinding, persistedGoalBinding(e.config.goalBinding)) {
			return errSessionHistoryChanged
		}
	}
	if meta == nil || (meta.PermissionMode != string(permission.ModePlan) &&
		(meta.PlanState == nil || !planPhaseRequiresContainment(PlanPhase(meta.PlanState.Phase)))) {
		return nil
	}
	// AgentRunner persists the child's launch before it constructs the
	// engine. Only this admission can start directly in the saved Plan.
	if child == nil || e.config.PermissionMode != permission.ModePlan || meta.GraphInterrupt != nil {
		return errPlanResumeRequired
	}
	e.planState, _, _ = restorePersistedPlanState(meta.PlanState, meta.PermissionMode, meta.SessionID, meta.AgentID, permission.ModePlan, false)
	return nil
}

func (e *QueryEngine) initializeSessionCommands(construction queryEngineConstructionOptions) {
	if construction.administration {
		return
	}
	registry := e.ensureCommandRegistry()
	if !construction.restoreStaging {
		_ = e.promptCommands.bind(registry, e.prepareProjectCommands(e.config.CWD))
	}
}

func (e *QueryEngine) initializeModelDeprecation() {
	// Check for model deprecation and store warning for callers.
	if e.config.Model != "" {
		resolvedModel := e.config.Model
		if e.modelBinding != nil &&
			e.modelBinding.ValidateV1() == nil {
			resolvedModel = e.modelBinding.APIModel
		}
		e.deprecationWarning = modelcaps.CheckDeprecation(resolvedModel)
	}
}

func (e *QueryEngine) startInitialSettingsWatcher(construction queryEngineConstructionOptions) {
	if !construction.administration && !construction.restoreStaging {
		e.installSessionSettingsWatcher(e.config.PermissionProjectRoot)
	}
}

func (e *QueryEngine) selectInitialQueryKernel(loaded *transcript.LoadResult, construction queryEngineConstructionOptions) {
	if construction.administration {
		// Administration hosts do not submit turns. Keep the project-owned
		// version/stage identity without compiling the shared Graph; an explicit
		// resume or fork activation validates the selected durable session below.
		e.queryKernelSelection = sessionQueryKernelSelection{
			version: queryKernelVersionProjectGraph,
			stage:   queryKernelStageFull,
		}
	} else if construction.foregroundChild {
		e.queryKernelSelection = initialForegroundChildSessionQueryKernelSelection(
			e.config.AgentID,
			loaded,
		)
	} else {
		e.queryKernelSelection = initialSessionQueryKernelSelection(
			loaded,
		)
	}
	e.projectGraphHITLEnabled = projectGraphDurableInterruptEnabled(
		e.config.PermissionPrompt,
		e.queryKernelSelection,
	)
	// A host opened by ID may submit commands before explicit Resume.
	// Only project an interrupt backed by both the checkpoint and history.
	if !construction.administration && !construction.restoreStaging && e.queryKernelSelection.err == nil &&
		e.inputCoordinatorErr == nil && e.inputCoordinator != nil && e.inputCoordinator.controls.interrupt != nil {
		if request, ok := e.projectGraphCheckpoint.ActiveInterrupt(); ok {
			e.sessionStatus = string(TerminalWaitingInput)
			e.reprojectProjectGraphInterrupt(request)
		}
	}
}

package engine

import (
	"errors"

	modelcaps "github.com/abietic/yhc/engine/model"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

var errGoalResumeRequired = errors.New("saved Goal requires ResumeSession before accepting input")

func (e *QueryEngine) loadBootstrapTranscript() *transcript.LoadResult {
	var loadedTranscript *transcript.LoadResult
	if loaded, err := e.transcript.LoadFull(); err == nil {
		loadedTranscript = loaded
		if len(loaded.Messages) > 0 {
			repaired, _ := repairLoadedMessagesWithInterruption(loaded.Messages)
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
	}
	e.bindSessionUsage(loadedTranscript)
	e.bindSessionPreviewHistory(e.messages, loadedTranscript)
	return loadedTranscript
}

func (e *QueryEngine) initializeSessionInputs(loaded *transcript.LoadResult, construction queryEngineConstructionOptions) {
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
		// Constructing an engine with a saved ID loads history only. Restoring
		// a Goal requires the usage ledger, permission and cursor checks in
		// ResumeSession. Do not settle its approval or save an empty Goal on
		// Close before that boundary.
		if meta := session.ReadSessionMetadataFull(loaded); meta != nil && meta.GoalState != nil {
			e.inputCoordinatorErr = errGoalResumeRequired
			e.inputCoordinator = nil
			return
		}
		recoveringResults := e.inputCoordinator.graphRecovery != nil
		e.inputCoordinatorErr = e.inputCoordinator.commitDeferredRecovery()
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
}

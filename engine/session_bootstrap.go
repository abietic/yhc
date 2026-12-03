package engine

import (
	enginecfg "github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/internal/mediastore"
	modelcaps "github.com/abietic/yhc/engine/model"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/cloudwego/eino/schema"
)

func (e *QueryEngine) loadBootstrapTranscript() *transcript.LoadResult {
	var loadedTranscript *transcript.LoadResult
	if loaded, err := e.transcript.LoadFull(); err == nil {
		loadedTranscript = loaded
		e.restoreUsageSummary(loaded.Usage)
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
		if len(loaded.Replacements) > 0 {
			e.contentReplacementState = ReconstructContentReplacementState(
				e.messages, loaded.Replacements,
			)
		}
		if len(loaded.FileSnapshots) > 0 {
			e.reconstructFileStateCache(loaded.FileSnapshots)
		}
	}
	return loadedTranscript
}

func (e *QueryEngine) initializeSessionInputs(loaded *transcript.LoadResult, construction queryEngineConstructionOptions) {
	config := e.config
	inputCoordinator, inputCoordinatorErr := NewRuntimeInputCoordinator(
		RuntimeInputCoordinatorConfig{
			SessionID: config.SessionID,
			ThreadID:  config.ThreadID,
			AgentID:   config.AgentID,
			Path: RuntimeInputPersistencePath(
				e.transcript.Path(),
			),
			Clock:                    config.Clock,
			DeliveryLookup:           e.transcript.RuntimeItemDeliveryCoverage,
			QueueOrder:               config.RuntimeProfile.SchedulingProvider().InputQueueOrder(),
			DeferRecoveryPersistence: construction.restoreStaging,
			mediaStore: mediastore.New(
				e.transcript.Path() + ".media",
			),
		},
		runtimeItemIDsFromLoadedTranscript(loaded),
	)
	e.inputCoordinator = inputCoordinator
	e.inputCoordinatorErr = inputCoordinatorErr
	e.projectGraphCheckpoint, e.projectGraphCheckpointErr = newProjectGraphCheckpointStore(
		projectGraphCheckpointPath(e.transcript.Path()),
		RuntimeInputScope{
			SessionID: config.SessionID,
			ThreadID:  config.ThreadID,
			AgentID:   config.AgentID,
		},
		config.Clock,
	)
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
	// Start settings hot-reload watcher.
	if !construction.administration && !construction.restoreStaging {
		e.settingsWatcher = enginecfg.NewSettingsWatcher(e.config.PermissionProjectRoot, 0, func(newSettings *enginecfg.Settings) {
			// Reload permission rules on settings change.
			e.reloadPermissionRules()
		})
		e.settingsWatcher.Start()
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

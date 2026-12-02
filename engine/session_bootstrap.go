package engine

import (
	"strings"

	"github.com/abietic/yhc/engine/commands"
	enginecfg "github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/internal/mediastore"
	modelcaps "github.com/abietic/yhc/engine/model"
	"github.com/abietic/yhc/engine/services"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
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
	e.ensureCommandRegistry()
	e.pluginDirs = resolvePromptCommandDirs(e.config.PluginDirs, e.config.CWD)
	_, _ = e.ReloadPromptCommands()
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

func (e *QueryEngine) initializeSubagentExecutor(construction queryEngineConstructionOptions) {
	config := e.config
	// Register the sub-agent executor so the Agent tool can spawn nested query engines.
	if config.ChatModel != nil && config.ToolRegistry != nil {
		subExec := NewSubAgentExecutor(config.ChatModel, config.ToolRegistry, config.CWD)
		subExec.RuntimeProfile = config.RuntimeProfile
		subExec.MemoryProjectRoot = config.MemoryProjectRoot
		subExec.EnablePersistentMemory = config.EnablePersistentMemory
		subExec.PermissionMode = config.PermissionMode
		subExec.ParentCanUseTool = config.CanUseTool
		subExec.ParentPermissionPrompt = config.PermissionPrompt
		subExec.ParentRepeatedToolCallPrompt = config.RepeatedToolCallPrompt
		subExec.ParentApprovals = e.approvalTracker
		subExec.PermissionRegistry = e.permissionRegistry
		subExec.PermissionProjectRoot = config.PermissionProjectRoot
		subExec.RootSessionID = config.RootSessionID
		subExec.ParentModelName = e.config.Model
		subExec.parentModelCallSnapshot = e.modelCallIdentitySnapshot
		subExec.ModelResolver = config.ModelResolver
		subExec.PromptCapabilityResolver = config.PromptCapabilityResolver
		subExec.RuntimeState = e.runtimeState
		subExec.ToolSelection = config.ToolSelection
		subExec.SimpleTools = config.SimpleTools
		subExec.AgentRunner = e.agentRunner
		subExec.scheduleScope = config.scheduleScope
		subExec.TaskManager = e.taskManager
		subExec.workBoardShadow = e.workBoardShadow
		subExec.logicalWorkAdapter = e.logicalWorkAdapter
		subExec.sessionDeletionGate = e.sessionDeletionGate
		subExec.MCPManager = e.mcpManager
		subExec.ExecutionPolicy = e.executionPolicy
		subExec.ExecutionBindings = e.executionBindings
		subExec.SkillRegistry = e.skillRegistry
		subExec.WebFetchModel = e.webFetchModel
		subExec.goalBindingSnapshot = e.currentGoalExecutionIdentity
		subExec.goalUsageReporterFactory = e.bindGoalUsageReporterForChild
		subExec.RunUsage = config.RunUsage
		subExec.RunDeadline = config.RunDeadline
		if strings.TrimSpace(config.AgentID) == "" {
			subExec.beginGoalChildWait = e.goalService.beginForegroundChildWait
		}
		subExec.bindAgentWorktreeRuntime(
			e.worktreeLifecycle,
			config.CWD,
			config.SessionID,
		)
		subExec.ParentFileState = e.fileStateCache
		if !construction.restoreStaging {
			_ = subExec.InitializeAgentMemorySnapshots()
		}
		if config.SubagentModel != nil {
			subExec.SubagentModel = config.SubagentModel
			subExec.SubagentModelSelector = config.SubagentModelSelector
		}
		if e.ownsAgentRunner || !e.agentRunner.HasExecutor() {
			e.agentRunner.SetExecutor(subExec)
			e.subagentExecutorInstalled = true
		}
		e.subagentExecutor = subExec

		// Wire dynamic agent type descriptions into the Agent tool's prompt.
		agentTypes := make([]tools.AgentTypeInfo, 0, len(subExec.AgentDefinitions))
		for _, def := range subExec.AgentDefinitions {
			agentTypes = append(agentTypes, tools.AgentTypeInfo{
				Name:      def.Name,
				WhenToUse: def.WhenToUse,
				Tools:     def.Tools,
			})
		}
		tools.SetAgentTypeDescriptionsForRegistry(e.toolRegistry, agentTypes)
	}
}

func (e *QueryEngine) initializePromptSuggestions(construction queryEngineConstructionOptions) {
	config := e.config
	// Prompt suggestions are synchronous from the service's point of view. The
	// Interactive client owns the cancellable request, so no resident goroutine or
	// additional Close boundary is introduced here.
	if config.ChatModel != nil &&
		config.AgentID == "" &&
		config.EnablePromptSuggestions &&
		(config.CommandEntrypoint == commands.EntrypointTUI || config.CommandEntrypoint == commands.EntrypointAppServer) &&
		!construction.administration &&
		!construction.restoreStaging {
		e.promptSuggestionService = services.NewPromptSuggestionService(
			e.generatePromptSuggestionProvider,
		)
	}
}

func (e *QueryEngine) startInitialBackgroundServices(construction queryEngineConstructionOptions) {
	config := e.config
	// Start background services (session memory, auto-dream).
	if config.ChatModel != nil &&
		config.AgentID == "" &&
		config.EnableLongSessionServices &&
		!construction.restoreStaging {
		e.backgroundServices = newEngineBackgroundServices(
			config.ChatModel,
			config.TranscriptDir,
			config.SessionID,
			e.memoryStore,
			config.RuntimeProfile.SchedulingProvider(),
			e.callBackgroundProvider,
		)
		e.backgroundServices.Start()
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

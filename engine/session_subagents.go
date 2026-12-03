package engine

import (
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
)

// SubAgentExecutorFactory constructs an idle, fresh native executor for one
// engine. Use NewSubAgentExecutor to initialize its private execution state.
// The session binds inherited capabilities after successful construction.
type SubAgentExecutorFactory func(model.BaseChatModel, *tools.Registry, string) (*SubAgentExecutor, error)

var subagentConstructor = plugins.NewRuntimeService[SubAgentExecutorFactory]("subagent constructor")

// NewSubAgentExecutorModule contributes the constructor when this linked Go
// module is enabled. Two enabled constructors are a profile composition error.
func NewSubAgentExecutorModule(name string, factory SubAgentExecutorFactory) plugins.RuntimeModule {
	return plugins.RuntimeModule{Name: name, Configure: func(f *plugins.RuntimeFactories) error {
		if factory == nil {
			return fmt.Errorf("subagent module %q has no executor constructor", name)
		}
		return subagentConstructor.Provide(f, factory)
	}}
}

var pendingSubagent = plugins.NewScopeService[*SubAgentExecutor]("unbound subagent executor")

func (e *QueryEngine) constructSubagent(s *plugins.ModuleScope) error {
	cfg := &e.config
	if cfg.ChatModel == nil || cfg.ToolRegistry == nil {
		return pendingSubagent.Provide(s, nil)
	}
	var child *SubAgentExecutor
	if factory, ok := subagentConstructor.Lookup(cfg.RuntimeProfile.Factories()); ok {
		var err error
		child, err = factory(cfg.ChatModel, cfg.ToolRegistry, cfg.CWD)
		if err != nil {
			return fmt.Errorf("construct subagent executor: %w", err)
		}
	} else {
		child = NewSubAgentExecutor(cfg.ChatModel, cfg.ToolRegistry, cfg.CWD)
	}
	if child == nil || !child.sessionBound.CompareAndSwap(false, true) {
		return fmt.Errorf("subagent constructor must return a fresh executor")
	}
	if child.goalBindings == nil || child.admittedModelCalls == nil {
		return fmt.Errorf("subagent constructor returned an uninitialized executor")
	}
	return pendingSubagent.Provide(s, child)
}

func (e *QueryEngine) installSubagent(subExec *SubAgentExecutor, construction queryEngineConstructionOptions) {
	if subExec == nil {
		return
	}
	config := &e.config
	subExec.ChatModel = config.ChatModel
	subExec.ToolRegistry = config.ToolRegistry
	subExec.RuntimeProfile = config.RuntimeProfile
	subExec.EnablePersistentMemory = config.EnablePersistentMemory
	subExec.ParentCanUseTool = config.CanUseTool
	subExec.ParentPermissionPrompt = config.PermissionPrompt
	subExec.ParentRepeatedToolCallPrompt = config.RepeatedToolCallPrompt
	subExec.ParentApprovals = e.approvalTracker
	subExec.PermissionRegistry = e.permissionRegistry
	subExec.parentModelCallSnapshot = e.modelCallIdentitySnapshot
	subExec.ModelResolver = config.ModelResolver
	subExec.PromptCapabilityResolver = config.PromptCapabilityResolver
	subExec.RuntimeState = e.runtimeState
	subExec.ToolSelection = config.ToolSelection
	subExec.SimpleTools = config.SimpleTools
	subExec.AgentRunner = e.agentRunner
	subExec.scheduleScope = config.scheduleScope
	subExec.sessionDeletionGate = e.sessionDeletionGate
	subExec.MCPManager = e.mcpManager
	subExec.SkillRegistry = e.skillRegistry
	subExec.WebFetchModel = e.webFetchModel
	e.inheritSubagentIdentity(subExec)
	subExec.bindAgentWorktreeRuntime(
		e.worktreeLifecycle,
		config.CWD,
		config.SessionID,
	)
	if !construction.restoreStaging {
		_ = subExec.InitializeAgentMemorySnapshots()
	}
	if config.SubagentModel != nil {
		subExec.SubagentModel = config.SubagentModel
		subExec.SubagentModelSelector = config.SubagentModelSelector
	}
	if e.ownsAgentRunner {
		e.agentRunner.SetExecutor(subExec)
		e.subagentExecutorInstalled = true
	} else {
		e.subagentExecutorInstalled = e.agentRunner.InstallExecutorIfAbsent(subExec)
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

// Called before publication on startup and at the admitted identity switch on
// resume. The worktree binding has its own runner-generation handoff.
func (e *QueryEngine) inheritSubagentIdentity(child *SubAgentExecutor) {
	if child == nil {
		return
	}
	child.workBoardShadow = e.workBoardShadow
	child.TaskManager = e.taskManager
	child.logicalWorkAdapter = e.logicalWorkAdapter
	child.MemoryProjectRoot = e.config.MemoryProjectRoot
	child.PermissionProjectRoot = e.config.PermissionProjectRoot
	child.RootSessionID = e.config.RootSessionID
	child.PermissionMode = e.config.PermissionMode
	child.ParentModelName = e.config.Model
	child.ExecutionBindings = e.executionBindings
	child.ExecutionPolicy = e.executionPolicy
	child.ParentFileState = e.fileStateCache
	child.goalBindingSnapshot = e.currentGoalExecutionIdentity
	child.goalUsageReporterFactory = e.bindGoalUsageReporterForChild
	child.RunUsage = e.config.RunUsage
	child.RunDeadline = e.config.RunDeadline
	if e.goalService != nil && strings.TrimSpace(e.config.AgentID) == "" {
		child.beginGoalChildWait = e.goalService.beginForegroundChildWait
	} else {
		child.beginGoalChildWait = nil
	}
}

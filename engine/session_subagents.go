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

func (e *QueryEngine) constructSubagent(cwd string) (*SubAgentExecutor, error) {
	cfg := &e.config
	if cfg.ChatModel == nil || cfg.ToolRegistry == nil {
		return nil, nil
	}
	var child *SubAgentExecutor
	if factory, ok := subagentConstructor.Lookup(cfg.RuntimeProfile.Factories()); ok {
		var err error
		child, err = factory(cfg.ChatModel, cfg.ToolRegistry, cwd)
		if err != nil {
			return nil, fmt.Errorf("construct subagent executor: %w", err)
		}
	} else {
		child = NewSubAgentExecutor(cfg.ChatModel, cfg.ToolRegistry, cwd)
	}
	if child == nil || !child.sessionBound.CompareAndSwap(false, true) {
		return nil, fmt.Errorf("subagent constructor must return a fresh executor")
	}
	if child.goalBindings == nil || child.admittedModelCalls == nil {
		return nil, fmt.Errorf("subagent constructor returned an uninitialized executor")
	}
	return child, nil
}

func (e *QueryEngine) installSubagent(subExec *SubAgentExecutor, work *sessionWorkBinding) {
	if subExec == nil {
		if e.ownsRunnerScope {
			e.runnerScope.Publish(nil, false)
		}
		return
	}
	config := &e.config
	subExec.ChatModel = config.ChatModel
	subExec.ToolRegistry = config.ToolRegistry
	subExec.RuntimeProfile = config.RuntimeProfile
	subExec.pluginDirs = append([]string(nil), config.PluginDirs...)
	subExec.disableBundledWorkflows = config.DisableBundledWorkflows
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
	subExec.runnerScope = e.runnerScope
	subExec.bindProjectResources(e.skillRegistry, e.mcpManager)
	subExec.WebFetchModel = e.webFetchModel
	subExec.inheritWork(work)
	e.inheritSubagentIdentity(subExec)
	subExec.bindAgentWorktreeRuntime(
		e.worktreeLifecycle,
		config.CWD,
		config.SessionID,
	)
	_ = subExec.InitializeAgentMemorySnapshots()
	if config.SubagentModel != nil {
		subExec.SubagentModel = config.SubagentModel
		subExec.SubagentModelSelector = config.SubagentModelSelector
	}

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
	e.mu.Lock()
	owned := e.ownsAgentRunner || e.subagentExecutorInstalled
	e.mu.Unlock()
	installed := e.ownsRunnerScope && e.runnerScope.Publish(subExec, owned)
	e.mu.Lock()
	e.subagentExecutor, e.subagentExecutorInstalled = subExec, installed
	e.mu.Unlock()
}

// Called before publication on startup and at the admitted identity switch on
// resume. The worktree binding has its own runner-generation handoff.
func (e *QueryEngine) inheritSubagentIdentity(child *SubAgentExecutor) {
	if child == nil {
		return
	}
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

func (e *SubAgentExecutor) inheritWork(work *sessionWorkBinding) {
	if e == nil {
		return
	}
	e.TaskManager = work.taskManager
	e.workBoardShadow = work.workBoardShadow
	e.logicalWorkAdapter = work.logicalWorkAdapter
}

func (e *QueryEngine) currentSubagentExecutor() *SubAgentExecutor {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.subagentExecutor
}

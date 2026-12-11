package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
)

// bindSessionSubagentDependencies installs the borrowed root services and the
// current project snapshot on a newly constructed executor. The executor keeps
// the existing fields as the sole representation inherited by its child calls.
func (e *QueryEngine) bindSessionSubagentDependencies(child *SubAgentExecutor, work *sessionWorkBinding) {
	if child == nil {
		return
	}
	config := &e.config
	child.ChatModel = config.ChatModel
	child.ToolRegistry = config.ToolRegistry
	child.RuntimeProfile = config.RuntimeProfile
	child.pluginDirs = append([]string(nil), config.PluginDirs...)
	child.disableBundledWorkflows = config.DisableBundledWorkflows
	child.EnablePersistentMemory = config.EnablePersistentMemory
	child.ParentCanUseTool = config.CanUseTool
	child.ParentPermissionPrompt = config.PermissionPrompt
	child.ParentRepeatedToolCallPrompt = config.RepeatedToolCallPrompt
	e.sessionApprovalBinding.bindExecutor(child)
	child.PermissionRegistry = e.permissionRegistry
	child.parentModelCallSnapshot = e.modelCallIdentitySnapshot
	child.ModelResolver = config.ModelResolver
	child.PromptCapabilityResolver = config.PromptCapabilityResolver
	child.RuntimeState = e.runtimeState
	child.ToolSelection = config.ToolSelection
	child.SimpleTools = config.SimpleTools
	child.AgentRunner = e.agentRunner
	child.scheduleScope = config.scheduleScope
	child.sessionDeletionGate = e.sessionDeletionGate
	child.runnerScope = e.runnerScope
	child.bindProjectResources(e.skillRegistry, e.mcpManager)
	child.WebFetchModel = e.webFetchModel
	child.bindParentFileState(e.fileStateCache)
	child.inheritWork(work)
	e.bindSessionSubagentIdentity(child)
}

// bindSessionSubagentIdentity runs before publication and at an admitted
// restore. Worktree handoff remains with its dedicated runner-generation
// binding.
func (e *QueryEngine) bindSessionSubagentIdentity(child *SubAgentExecutor) {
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

// applyInheritedDependencies projects the executor's current borrowed owners
// and project snapshot into one isolated child configuration. Callers populate
// the per-admission identity, model binding, tool scope, and prompt first.
func (e *SubAgentExecutor) applyInheritedDependencies(
	ctx context.Context,
	config *QueryEngineConfig,
	cwd string,
	skillRegistry *skills.SkillRegistry,
	mcpManager *tools.MCPToolManager,
) error {
	if e == nil || config == nil {
		return fmt.Errorf("subagent inheritance requires executor and config")
	}
	if mcpManager == nil {
		mcpManager = tools.MCPManagerFromCtx(ctx)
	}
	agentRunner := e.AgentRunner
	if agentRunner == nil {
		agentRunner = tools.AgentRunnerFromCtx(ctx)
	}
	taskManager := e.TaskManager
	if taskManager == nil {
		taskManager = tools.TaskManagerFromCtx(ctx)
	}
	bindings, err := e.childExecutionBindings(ctx, cwd, config.AgentID)
	if err != nil {
		return fmt.Errorf("derive child execution bindings: %w", err)
	}
	config.RuntimeProfile = e.RuntimeProfile
	config.PluginDirs = append([]string(nil), e.pluginDirs...)
	config.DisableBundledWorkflows = e.disableBundledWorkflows
	config.MemoryProjectRoot = e.MemoryProjectRoot
	config.EnablePersistentMemory = e.EnablePersistentMemory
	config.RunUsage = e.RunUsage
	config.RunDeadline = e.RunDeadline
	config.RuntimeState = e.RuntimeState
	config.ModelResolver = e.ModelResolver
	config.PromptCapabilityResolver = e.PromptCapabilityResolver
	config.ToolRegistry = e.ToolRegistry
	config.ToolSelection = e.ToolSelection
	config.SimpleTools = e.SimpleTools
	config.ExecutionBindings = bindings
	config.CanUseTool = e.ParentCanUseTool
	config.PermissionPrompt = e.ParentPermissionPrompt
	config.PermissionRegistry = e.PermissionRegistry
	config.RootSessionID = e.RootSessionID
	config.ApprovalTracker = e.ParentApprovals
	config.RepeatedToolCallPrompt = e.ParentRepeatedToolCallPrompt
	config.AgentRunner = agentRunner
	config.scheduleScope = e.scheduleScope
	config.TaskManager = taskManager
	config.workBoardShadow = e.workBoardShadow
	config.logicalWorkAdapter = e.logicalWorkAdapter
	config.sessionDeletionGate = e.sessionDeletionGate
	config.runnerScope = e.runnerScope
	config.MCPManager = mcpManager
	config.SkillRegistry = skillRegistry
	config.WebFetchModel = e.WebFetchModel
	config.FileStateCache = e.cloneParentFileState()
	return nil
}

package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/containment"
	"github.com/abietic/yhc/engine/internal/workboard"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

func (e *QueryEngine) initializeLogicalWork(construction queryEngineConstructionOptions) {
	config := &e.config
	agentRunner, taskManager, deletionGate := e.agentRunner, e.taskManager, e.sessionDeletionGate
	var logicalWorkAdapter *workboard.LogicalWorkAdapter
	var logicalWorkErr error
	logicalWorkScope := tools.TodoScope{
		SessionID: config.SessionID,
		AgentID:   config.AgentID,
	}
	boundTaskAuthority, taskAuthorityBound := taskManager.BoundAuthority()
	switch {
	case config.logicalWorkAdapter != nil:
		logicalWorkAdapter = config.logicalWorkAdapter
		if !taskManager.AuthorityBound() {
			logicalWorkErr = fmt.Errorf(
				"workboard authority: shared TaskManager is not bound",
			)
		} else {
			logicalWorkErr = logicalWorkAdapter.RegisterTodoScope(
				logicalWorkScope,
				nil,
			)
		}
	case construction.administration || construction.restoreStaging:
		store, storeErr := workboard.NewStore(workboard.StoreConfig{
			Dir:       config.TranscriptDir,
			SessionID: config.SessionID,
		})
		if storeErr == nil {
			_, storeErr = store.Inspect()
		}
		logicalWorkErr = storeErr
	case taskAuthorityBound:
		var ok bool
		logicalWorkAdapter, ok = boundTaskAuthority.(*workboard.LogicalWorkAdapter)
		if !ok {
			logicalWorkErr = fmt.Errorf(
				"workboard authority: shared TaskManager has an incompatible authority",
			)
		} else {
			logicalWorkErr = logicalWorkAdapter.RegisterTodoScope(
				logicalWorkScope,
				nil,
			)
		}
	default:
		logicalWorkAdapter, logicalWorkErr = workboard.BindLogicalWorkAdapter(
			workboard.AdapterConfig{
				SessionID:          config.SessionID,
				Dir:                config.TranscriptDir,
				LeaderScope:        logicalWorkScope,
				Clock:              config.Clock,
				SettlementSnapshot: workboardSettlementSnapshot(agentRunner),
				MutationAdmission:  deletionGate.open,
			},
			taskManager,
		)
	}
	if logicalWorkAdapter != nil {
		logicalWorkAdapter.BindSettlementSnapshot(
			workboardSettlementSnapshot(agentRunner),
		)
		logicalWorkAdapter.BindMutationAdmission(deletionGate.open)
	}
	workBoardShadow := config.workBoardShadow
	if workBoardShadow == nil &&
		config.WorkBoardShadow &&
		strings.TrimSpace(config.AgentID) == "" &&
		!construction.administration &&
		!construction.restoreStaging {
		workBoardShadow = workboard.NewShadow(workboard.Config{
			SessionID: config.SessionID,
			Dir:       config.TranscriptDir,
		})
	}

	e.logicalWorkAdapter, e.logicalWorkErr, e.workBoardShadow = logicalWorkAdapter, logicalWorkErr, workBoardShadow
}

func (e *QueryEngine) initializeShell() {
	config := &e.config
	shellManager := config.ShellManager
	e.ownsShellManager = shellManager == nil
	guestBinding := config.ExecutionBindings.Guest()
	if shellManager == nil {
		var err error
		shellManager, err = tools.NewShellManagerWithGuestBinding(guestBinding)
		if err != nil {
			panic(fmt.Sprintf("engine: initialize Guest shell binding: %v", err))
		}
	} else if err := shellManager.BindGuestBinding(guestBinding); err != nil {
		panic(fmt.Sprintf("engine: bind Guest shell identity: %v", err))
	}
	e.shellManager = shellManager
	if guestBinding.Availability() == containment.BindingAvailable && containment.IsContainedAdapter(guestBinding.AdapterFamily()) {
		proof := shellManager.GuestExecutionProof()
		if proof.BindingDigest != guestBinding.Digest() || proof.PolicyDigest != guestBinding.PolicyDigest() {
			panic("engine: Guest execution proof does not match binding")
		}
	}
}

func (e *QueryEngine) initializeMCP(construction queryEngineConstructionOptions) {
	config := &e.config
	mcpManager := config.MCPManager
	e.ownsMCPManager = mcpManager == nil || config.OwnsMCPManager
	stdioMCPBinding := config.ExecutionBindings.StdioMCP()
	if mcpManager == nil {
		if construction.administration || construction.restoreStaging {
			mcpManager = tools.NewMCPToolManager()
		} else {
			mcpManager, _ = tools.InitMCPManagerWithConfigLoader(context.Background(), config.CWD, config.ToolRegistry, stdioMCPBinding, config.RuntimeProfile.LoadMCPConfig)
		}
	}
	if mcpManager == nil {
		mcpManager = tools.NewMCPToolManager()
	}
	e.mcpManager = mcpManager
	if digest := mcpManager.ExecutionBindingDigest(); digest == "" {
		if policyDigest := mcpManager.ExecutionPolicyDigest(); policyDigest != "" && policyDigest != stdioMCPBinding.PolicyDigest() {
			panic("engine: stdio MCP binding replacement rejected")
		}
		if err := mcpManager.BindExecutionBinding(stdioMCPBinding); err != nil {
			panic(fmt.Sprintf("engine: bind stdio MCP identity: %v", err))
		}
	} else if digest != stdioMCPBinding.Digest() {
		panic("engine: stdio MCP binding replacement rejected")
	}
}

func (e *QueryEngine) initializeModelAndSession(construction queryEngineConstructionOptions) {
	if e.config.ModelBinding != nil {
		e.initializeAdmittedModelBinding(e.config.ModelBinding)
	} else {
		e.initializeModelBinding()
	}
	e.sessionService = &SessionService{engine: e}
	e.goalService = &goalService{engine: e}
	e.worktreeLifecycle = e.newWorktreeLifecycleService(
		e.config.MemoryProjectRoot,
	)
	if !construction.administration && !construction.restoreStaging {
		e.worktreeRecoveryWarnings = e.restoreWorktreeRecoveryMetadata(
			context.Background(),
		)
	}
}

func (e *QueryEngine) initializeSessionSkills(construction queryEngineConstructionOptions) {
	config := &e.config
	if e.skillRegistry == nil && !construction.administration {
		e.skillRegistry, _ = config.RuntimeProfile.Factories().LoadSkills(config.CWD)
	}
	if e.skillRegistry != nil && e.toolRegistry != nil {
		if buildSkillTool := config.RuntimeProfile.Factories().SkillTool; buildSkillTool != nil {
			e.toolRegistry.Register(buildSkillTool(e.skillRegistry))
		}
	}
	e.webFetchModel = config.WebFetchModel
	if e.webFetchModel == nil && config.RuntimeProfile.UsesProcessDefaults() {
		e.webFetchModel = tools.WebFetchSideModel
	}
}

func (e *QueryEngine) initializeSessionPermissions(construction queryEngineConstructionOptions, loadApprovalTracker bool) {
	config := &e.config
	if !construction.administration {
		e.reloadPermissionRules()
		// Load persisted approvals from disk.
		if loadApprovalTracker {
			if approvalsPath, err := permission.ApprovalStorePath(config.PermissionProjectRoot); err == nil {
				_ = e.approvalTracker.LoadFrom(approvalsPath)
			}
		}
	}
	e.wrappedCanUseTool = e.wrapCanUseTool(config.CanUseTool)
}

func (e *QueryEngine) loadInitialShellHooks(construction queryEngineConstructionOptions) {
	config := &e.config
	// Load and register shell hooks from .claude/hooks.json (or .eino-agent/hooks.json).
	if config.HookExecutor != nil &&
		!construction.administration &&
		!construction.restoreStaging {
		shellCfg, _ := config.RuntimeProfile.Factories().LoadShellHooks(config.CWD)
		if shellCfg != nil && (len(shellCfg.PreToolHooks) > 0 || len(shellCfg.PostToolHooks) > 0 || len(shellCfg.UserPromptHooks) > 0) {
			config.HookExecutor.RegisterShellHooks(shellCfg)
		}
	}
}

func (e *QueryEngine) registerSessionCatalog(construction queryEngineConstructionOptions) {
	config := &e.config
	if config.SessionCatalogPath != "" && !construction.restoreStaging {
		_ = session.RegisterSessionRoot(
			config.SessionCatalogPath,
			config.CWD,
			config.RuntimeProfile.SessionCatalogRoot(config.TranscriptDir),
			config.Clock(),
		)
	}
}

func (e *QueryEngine) quiesceSession() {
	e.closeSideQuestions()
	e.closeWorkspaceRevisions()
	e.mediaLifecycleMu.Lock()
	e.mediaLifecycleClosed = true
	e.mediaLifecycleMu.Unlock()
	e.mu.Lock()
	e.promptRouteClosed = true
	e.promptRouteGeneration++
	activePromptMedia := make([]*turnMediaStore, 0, len(e.activePromptMedia))
	for store := range e.activePromptMedia {
		activePromptMedia = append(activePromptMedia, store)
		delete(e.activePromptMedia, store)
	}
	e.mu.Unlock()
	for _, store := range activePromptMedia {
		store.destroy()
	}
	e.cancelPermissionReviews()
}

func (e *QueryEngine) stopReviewAudit() {
	if e.permissionReviewAudit != nil {
		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			permissionReviewAuditCloseTimeout,
		)
		e.permissionReviewAudit.Close(shutdownCtx)
		cancel()
	}
}

func (e *QueryEngine) releaseSessionPermissions() {
	if e.permissionRegistry != nil {
		e.permissionRegistry.release(e.permissionProjectIdentity, e.permissionEngineID)
	}
}

func (e *QueryEngine) stopSessionBackground() {
	if e.backgroundServices != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = e.backgroundServices.Shutdown(shutdownCtx)
		cancel()
	}
}

func (e *QueryEngine) stopSessionHooks() {
	e.asyncHookMu.Lock()
	e.asyncHookClosed = true
	close(e.asyncHookDone)
	e.asyncHookMu.Unlock()
	if e.config.HookExecutor != nil {
		e.config.HookExecutor.CancelAsyncShellHooks()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = e.config.HookExecutor.ShutdownAsyncShellHooks(shutdownCtx)
		cancel()
		e.config.HookExecutor.SetAsyncShellCompletionHandler(nil)
	}
	e.asyncHookWG.Wait()
	close(e.asyncHookEvents)
}

func (e *QueryEngine) checkpointClosingSession() {
	if e.lifetime.persist && !e.administrationOnly {
		_ = e.persistSessionCheckpoint("")
	}
	if e.lifetime.persist && e.transcript != nil {
		_ = e.transcript.Close()
	}
}

func (e *QueryEngine) stopSettingsWatcher() {
	if e.settingsWatcher != nil {
		e.settingsWatcher.Stop()
	}
}

func (e *QueryEngine) stopAgentRunner() {
	if e.ownsAgentRunner && e.agentRunner != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = e.agentRunner.Shutdown(shutdownCtx)
		cancel()
	}
}

func (e *QueryEngine) stopShellManager() {
	if e.ownsShellManager && e.shellManager != nil {
		_ = e.shellManager.KillAll()
	}
}

func (e *QueryEngine) stopMCPManager() {
	if e.ownsMCPManager && e.mcpManager != nil {
		_ = e.mcpManager.DisconnectAll()
	}
}

package engine

import (
	"context"
	"time"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

func (e *QueryEngine) initializeModelAndSession() {
	if e.config.ModelBinding != nil {
		e.initializeAdmittedModelBinding(e.config.ModelBinding)
	} else {
		e.initializeModelBinding()
	}
	e.sessionService = &SessionService{engine: e}
	e.goalService = &goalService{engine: e}
}

func (e *QueryEngine) initializeSessionSkills(construction queryEngineConstructionOptions) {
	config := &e.config
	registry := config.SkillRegistry
	if registry == nil && !construction.administration && !construction.restoreStaging {
		registry, _ = e.loadProjectSkills(config.CWD)
	}
	e.bindSessionSkills(registry, construction.borrowSkillTool)
	e.webFetchModel = config.WebFetchModel
	if e.webFetchModel == nil && config.RuntimeProfile.UsesProcessDefaults() {
		e.webFetchModel = tools.WebFetchSideModel
	}
}

func (e *QueryEngine) initializeSessionPermissions(construction queryEngineConstructionOptions) {
	config := &e.config
	if !construction.administration {
		e.reloadPermissionRules()
	}
	e.sessionApprovalBinding.loadInitial(config.PermissionProjectRoot, construction.administration)
	e.wrappedCanUseTool = e.wrapCanUseTool(config.CanUseTool)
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
	e.sessionRunState.release()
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
	if !e.lifetime.persist {
		return
	}
	if !e.administrationOnly {
		c, _, err := e.runtimeInputOwner()
		if err != nil {
			e.closeActiveRecorder(false)
			return
		}
		lock, err := c.takeClosingLease()
		if err != nil {
			e.closeActiveRecorder(false)
			return
		}
		if lock != nil {
			defer lock.Close()
		}
		unbind, err := e.GetTranscript().BindSessionWriter(lock)
		if err != nil {
			e.closeActiveRecorder(false)
			return
		}
		defer unbind()
		e.persistClosingCheckpoint(c)
	}
	e.closeActiveRecorder(true)
}

func (e *QueryEngine) stopSettingsWatcher() {
	e.stopSessionSettingsWatcher()
}

func (e *QueryEngine) stopAgentRunner() {
	e.sessionAgentRunnerBinding.shutdown()
}

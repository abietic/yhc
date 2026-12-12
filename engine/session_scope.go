package engine

import (
	"sync"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

// A live session has a durability barrier: drain producers before its last
// checkpoint, then release its transports. A failed start has no checkpoint
// and simply unwinds the resources already acquired by the module graph.
type sessionCloseStage int

const (
	closeIngress sessionCloseStage = iota
	closeExtensions
	closeAudit
	closePermissions
	closeBackground
	closeHooks
	closeCheckpoint
	closeWatcher
	closeAgents
	closeShell
	closeMCP
	sessionCloseStages
)

type sessionLifetime struct {
	scope   *plugins.Scope
	persist bool
	release [sessionCloseStages][]func()
}

type sessionEffect struct {
	stage sessionCloseStage
	stop  func()
}

func (l *sessionLifetime) addEffect(s *plugins.ModuleScope, effect sessionEffect) error {
	var once sync.Once
	stop := func() { once.Do(effect.stop) }
	if err := s.OnDispose(stop); err != nil {
		return err
	}
	l.release[effect.stage] = append(l.release[effect.stage], stop)
	return nil
}

func (l *sessionLifetime) module(name string, requires []string, start func(), effects ...sessionEffect) plugins.ScopeModule {
	return plugins.ScopeModule{Name: name, Requires: requires, Start: func(s *plugins.ModuleScope) error {
		for _, effect := range effects {
			if err := l.addEffect(s, effect); err != nil {
				return err
			}
		}
		if start != nil {
			start()
		}
		return nil
	}}
}

func (l *sessionLifetime) close() {
	// If a plugin panics during shutdown, the scope still releases every
	// remaining owner. Each effect is shared with startup rollback.
	defer l.scope.Close()
	var firstPanic any
	for i, stage := range l.release {
		for _, release := range stage {
			if reason := runSessionRelease(release); reason != nil && firstPanic == nil {
				firstPanic = reason
			}
		}
		l.release[i] = nil
	}
	if firstPanic != nil {
		panic(firstPanic)
	}
}

func runSessionRelease(release func()) (reason any) {
	defer func() { reason = recover() }()
	release()
	return nil
}

var bootstrapTranscript = plugins.NewScopeService[*transcript.LoadResult]("bootstrap transcript")

func (e *QueryEngine) startSessionRuntime(mode queryEngineConstructionOptions) error {
	module := e.lifetime.module
	var ownedSchedule *tools.ScheduleScope
	if e.config.scheduleScope == nil {
		ownedSchedule = tools.NewScheduleScope(e.config.RuntimeProfile.SchedulingProvider())
		e.config.scheduleScope = ownedSchedule
	}
	modules := []plugins.ScopeModule{
		module("session", nil, nil, sessionEffect{closeIngress, e.quiesceSession}, sessionEffect{closeAgents, e.stopAgentRunner}, sessionEffect{closeBackground, ownedSchedule.Close}),
		module("session-memory", []string{"session"}, func() { e.bindSessionMemory(memoryOnOpen) }),
		module("result-storage", []string{"session"}, func() {
			e.resultStorageBinding.bind(e.config.TranscriptDir, e.config.SessionID)
		}),
		module("agent-definitions", []string{"session"}, func() {
			if !mode.restoreStaging {
				e.agentCatalog = loadSessionAgentCatalog(e.config.RuntimeProfile, e.config.CWD)
			}
		}),
		{Name: "subagent-constructor", Requires: []string{"extensions", "agent-definitions"}, Start: func(s *plugins.ModuleScope) error {
			if mode.restoreStaging || mode.administration {
				return pendingSubagent.Provide(s, nil)
			}
			child, err := e.constructSubagent(e.config.CWD)
			if err != nil {
				return err
			}
			return pendingSubagent.Provide(s, child)
		}},
		{Name: "workboard", Requires: []string{"subagent-constructor"}, Start: func(s *plugins.ModuleScope) error {
			if err := e.sessionAgentRunnerBinding.bindStorage(); err != nil {
				return err
			}
			e.sessionWorkBinding.start(&e.config, mode)
			return sessionWorkService.Provide(s, &e.sessionWorkBinding)
		}},
		{Name: "shell", Requires: []string{"session"}, Start: func(s *plugins.ModuleScope) error {
			return e.startSessionShell(s, mode)
		}},
		module("mcp", []string{"session"}, func() { e.initializeMCP(mode) }, sessionEffect{closeMCP, e.stopMCPManager}),
		module("hook-binding", []string{"session"}, func() {
			if err := e.config.HookExecutor.BindExecutionBinding(e.config.ExecutionBindings.ShellHooks()); err != nil {
				panic("engine: bind shell-hook identity: " + err.Error())
			}
		}),
		module("audit", []string{"session"}, func() {
			if e.config.ApprovalReviewAudit != nil {
				e.permissionReviewAudit = newReviewAuditDispatcher(reviewAuditDispatcherOptions{Capacity: permissionReviewAuditQueueCapacity, Sink: e.config.ApprovalReviewAudit})
			}
		}, sessionEffect{closeAudit, e.stopReviewAudit}),
		module("model-and-session", []string{"session"}, e.initializeModelAndSession),
		module("worktrees", []string{"model-and-session"}, func() { e.startSessionWorktree(mode) }),
		module("permission-coordinator", []string{"session"}, func() {
			e.permissionCoordinator, e.permissionProjectIdentity = e.permissionRegistry.acquire(e.config.PermissionProjectRoot, e.permissionEngineID)
		}, sessionEffect{closePermissions, e.releaseSessionPermissions}),
		module("hooks", []string{"hook-binding"}, func() { e.config.HookExecutor.SetAsyncShellCompletionHandler(e.handleAsyncShellHookCompletion) }, sessionEffect{closeHooks, e.stopSessionHooks}),
		module("skills", []string{"session"}, func() { e.initializeSessionSkills(mode) }),
		module("catalog", []string{"extensions"}, func() { e.registerSessionCatalog(mode) }),
		module("permissions", []string{"permission-coordinator"}, func() { e.initializeSessionPermissions(mode) }),
		module("shell-hooks", []string{"hooks", "permissions"}, func() { e.bindInitialProjectHooks(mode) }),
		{Name: "transcript", Requires: []string{"session"}, Start: func(s *plugins.ModuleScope) error {
			return bootstrapTranscript.Provide(s, e.loadBootstrapTranscript())
		}},
		{Name: "file-state", Requires: []string{"transcript"}, Start: func(s *plugins.ModuleScope) error {
			loaded, err := bootstrapTranscript.Get(s)
			if err != nil {
				return err
			}
			e.bindSessionFileState(e.config.FileStateCache, loaded)
			return nil
		}},
		{Name: "input", Requires: []string{"transcript"}, Start: func(s *plugins.ModuleScope) error {
			loaded, err := bootstrapTranscript.Get(s)
			if err != nil {
				return err
			}
			e.initializeSessionInputs(loaded, mode)
			return nil
		}},
		module("checkpoint", []string{"input"}, nil, sessionEffect{closeCheckpoint, e.checkpointClosingSession}),
		module("commands", []string{"session", "skills"}, func() { e.initializeSessionCommands(mode) }),
		module("deprecation", []string{"model-and-session"}, e.initializeModelDeprecation),
		module("settings", []string{"permissions"}, func() { e.startInitialSettingsWatcher(mode) }, sessionEffect{closeWatcher, e.stopSettingsWatcher}),
		{Name: "subagents", Requires: []string{"subagent-constructor", "workboard", "file-state", "shell", "mcp", "model-and-session", "worktrees", "skills", "permissions"}, Start: func(s *plugins.ModuleScope) error {
			child, err := pendingSubagent.Get(s)
			if err != nil {
				return err
			}
			work, err := sessionWorkService.Get(s)
			if err != nil {
				return err
			}
			e.installSubagent(child, work)
			return nil
		}},
		{Name: "query-kernel", Requires: []string{"input", "file-state", "transcript", "result-storage"}, Start: func(s *plugins.ModuleScope) error {
			loaded, err := bootstrapTranscript.Get(s)
			if err != nil {
				return err
			}
			e.selectInitialQueryKernel(loaded, mode)
			return nil
		}},
	}
	// The staging owner can acquire an extension scope only after it commits
	// the resumed session. A diagnostic or administration host never runs it.
	modules = append(modules, module("extensions-lifetime", []string{"session"}, nil, sessionEffect{closeExtensions, func() { e.profileScope.Close() }}))
	modules = append(modules, plugins.ScopeModule{Name: "extensions", Requires: []string{"extensions-lifetime", "agent-definitions", "commands", "hooks", "query-kernel", "model-and-session", "session-memory"}, Start: func(*plugins.ModuleScope) error {
		if mode.administration || mode.restoreStaging {
			return nil
		}
		return e.startProfileScope(mode)
	}})
	scope, err := plugins.OpenScope(modules...)
	if err != nil {
		return err
	}
	if err := e.profileScope.PublishSessionProject(e.profileSessionIdentity()); err != nil {
		scope.Close()
		return err
	}
	e.lifetime.scope = scope
	return nil
}

// A profile scope is a child of one engine instance. Resume can replace the
// durable identity of that instance, so consumers receive a live accessor.
func (e *QueryEngine) startProfileScope(mode queryEngineConstructionOptions) error {
	inputs := e.sessionActivityInputs()
	if mode.foregroundChild {
		inputs = plugins.ActivityInputs{}
	}
	startInputs := inputs
	if mode.restoreStaging {
		// Admit every other module before starting work for a staged identity.
		startInputs = plugins.ActivityInputs{}
	}
	modules := []plugins.ScopeModule{
		{Name: "engine.activities", Start: func(s *plugins.ModuleScope) error {
			return e.config.RuntimeProfile.BindActivities(s, &e.activities, startInputs)
		}},
		{Name: "engine.session", Start: func(s *plugins.ModuleScope) error {
			return plugins.SessionIdentityService.Provide(s, e.profileSessionIdentity)
		}},
		{Name: "engine.tools", Start: func(s *plugins.ModuleScope) error {
			return plugins.ProvideSessionTools(s, e.toolRegistry, mode.borrowSkillTool)
		}},
		{Name: "engine.commands", Start: func(s *plugins.ModuleScope) error {
			return plugins.SessionCommandsService.Provide(s, e.commandRegistry)
		}},
		{Name: "engine.hooks", Start: func(s *plugins.ModuleScope) error {
			return plugins.SessionHooksService.Provide(s, e.config.HookExecutor)
		}},
		{Name: "engine.agent-definitions", Start: func(s *plugins.ModuleScope) error {
			return plugins.SessionAgentDefinitionsService.Provide(s, e.sessionAgentDefinitions)
		}},
	}
	scope, err := plugins.OpenScope(append(modules, e.config.RuntimeProfile.SessionModules()...)...)
	if err != nil {
		return err
	}
	if mode.restoreStaging {
		// OpenScope has returned. Retain rollback ownership until the selected
		// activity factories also finish, including a panic from a linked module.
		defer func() {
			if e.profileScope != scope {
				scope.Close()
			}
		}()
		if err := e.activities.Rebind(inputs); err != nil {
			return err
		}
	}
	e.profileScope = scope
	return nil
}

func (e *QueryEngine) profileSessionIdentity() plugins.SessionIdentity {
	e.mu.Lock()
	defer e.mu.Unlock()
	return plugins.SessionIdentity{SessionID: e.config.SessionID, ThreadID: e.config.ThreadID, AgentID: e.config.AgentID, CWD: e.config.CWD}
}

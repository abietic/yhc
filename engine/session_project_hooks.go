package engine

import "github.com/abietic/yhc/engine/hooks"

// A staged restore can outlive the loader call. Keep the target generation
// isolated until the session publishes it to its own executor.
type preparedProjectHooks struct {
	executor *hooks.Executor
	config   *hooks.ShellHookConfig
}

func (e *QueryEngine) prepareProjectHooks(cwd string) (preparedProjectHooks, error) {
	config, err := e.config.RuntimeProfile.Factories().LoadShellHooks(cwd)
	return preparedProjectHooks{executor: e.config.HookExecutor, config: config.Clone()}, err
}

func (e *QueryEngine) bindInitialProjectHooks(mode queryEngineConstructionOptions) {
	if mode.administration || mode.restoreStaging || e.config.HookExecutor == nil {
		return
	}
	project, _ := e.prepareProjectHooks(e.config.CWD)
	// Startup is best-effort and preserves hooks injected by an embedder
	// when discovery contributes none. Restore replaces even an empty set.
	cfg := project.config
	if cfg != nil && len(cfg.PreToolHooks)+len(cfg.PostToolHooks)+len(cfg.UserPromptHooks) > 0 {
		project.activate()
	}
}

func (p preparedProjectHooks) activate() {
	p.executor.RegisterShellHooks(p.config)
}

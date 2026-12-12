package hooks

// HasWorkspaceMutationHooks conservatively treats host callbacks as potential
// writers. Native subscriptions and shell configuration may change after construction.
func (e *Executor) HasWorkspaceMutationHooks() bool {
	if e == nil {
		return false
	}
	if e.turnStartHooks.active() || e.turnEndHooks.active() ||
		e.postSamplingHooks.active() || e.preToolHooks.active() || e.postToolHooks.active() ||
		e.postToolFailureHooks.active() || e.stopHooks.active() || e.stopFailureHooks.active() ||
		e.HasPermissionDeniedHooks() || e.userPromptSubmitHooks.active() ||
		e.sessionStartHooks.active() || e.sessionEndHooks.active() ||
		e.preCompactHooks.active() || e.postCompactHooks.active() ||
		e.notificationHooks.active() || e.commandHooks.active() || e.HasPromptHooks() || e.HasAgentHooks() {
		return true
	}
	config := e.ShellHookSnapshot()
	return config != nil && len(config.PreToolHooks)+len(config.PostToolHooks)+len(config.UserPromptHooks) > 0
}

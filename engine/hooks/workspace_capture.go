package hooks

// HasWorkspaceMutationHooks conservatively treats host callbacks as potential
// writers. Turn subscriptions and shell configuration may change after construction.
func (e *Executor) HasWorkspaceMutationHooks() bool {
	if e == nil {
		return false
	}
	if e.turnStartHooks.active() || e.turnEndHooks.active() || len(e.postSamplingHooks)+len(e.preToolHooks)+len(e.postToolHooks)+len(e.postToolFailureHooks)+len(e.stopHooks)+len(e.stopFailureHooks)+len(e.permissionDeniedHooks)+len(e.userPromptSubmitHooks)+len(e.sessionStartHooks)+len(e.sessionEndHooks)+len(e.preCompactHooks)+len(e.postCompactHooks)+len(e.notificationHooks)+len(e.commandHooks)+len(e.promptHooks)+len(e.agentStartHooks)+len(e.agentCompleteHooks)+len(e.agentFailHooks) > 0 {
		return true
	}
	config := e.ShellHookSnapshot()
	return config != nil && len(config.PreToolHooks)+len(config.PostToolHooks)+len(config.UserPromptHooks) > 0
}

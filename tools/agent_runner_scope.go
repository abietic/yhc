package tools

import "context"

// AgentExecutionScope pairs a root's deletion admission with the executor
// used to continue its children. The runner still owns all concurrency slots.
type AgentExecutionScope struct {
	runner     *AgentRunner
	admitted   func() bool
	executor   AgentExecutor
	generation uint64
	closed     bool
}

func (r *AgentRunner) NewExecutionScope(admitted func() bool) *AgentExecutionScope {
	return &AgentExecutionScope{runner: r, admitted: admitted}
}

// Publish is called after the engine has wired the new executor. Election of
// the context-free default stays independent of the other roots' dispatch.
func (s *AgentExecutionScope) Publish(executor AgentExecutor, replace bool) bool {
	r := s.runner
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.closed {
		return false
	}
	s.executor = executor
	s.generation = r.nextBindingGenerationLocked()
	if replace && r.defaultScope != nil && r.defaultScope != s {
		replace = false
	}
	wasBound := r.executorAdmissionBound
	installed := r.installSessionExecutorLocked(executor, s.admitted, replace)
	if installed || (!wasBound && r.executorAdmissionBound) {
		r.defaultScope = s
	}
	return installed
}

// Rebind reserves the elected slot across a worktree identity handoff.
func (s *AgentExecutionScope) Rebind(executor AgentExecutor) {
	r := s.runner
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.closed {
		return
	}
	s.executor = executor
	s.generation = r.nextBindingGenerationLocked()
	if s == r.defaultScope && r.sessionExecutorOwned {
		r.executor = executor
		r.executorGeneration = r.nextBindingGenerationLocked()
	}
}

func (s *AgentExecutionScope) Close() {
	if s == nil {
		return
	}
	r := s.runner
	r.mu.Lock()
	defer r.mu.Unlock()
	s.closed = true
	if r.defaultScope == s && r.sessionExecutorOwned {
		r.executor = nil
		r.executorGeneration = r.nextBindingGenerationLocked()
		r.defaultScope = nil
		r.sessionExecutorOwned = false
		r.executorAdmissionBound = false
	}
	s.executor = nil
	s.generation = r.nextBindingGenerationLocked()
}

type agentExecutionScopeKey struct{}

// WithExecutor keeps nested launches on the calling engine while retaining
// the root scope for later messages, eviction, and explicit continuation.
func (s *AgentExecutionScope) WithExecutor(ctx context.Context, executor AgentExecutor) context.Context {
	return context.WithValue(WithAgentExecutor(ctx, executor), agentExecutionScopeKey{}, s)
}

// BindRestored attaches an already validated durable child to the restored
// root. An active child's in-process owner takes precedence over replays.
func (s *AgentExecutionScope) BindRestored(id string) {
	if s == nil {
		return
	}
	r := s.runner
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.closed || s.executor == nil || r.launchingAgents[id] != nil {
		return
	}
	previous := r.agentScopes[id]
	if previous != nil && !previous.closed {
		return
	}
	if active := r.activeAgents[id]; active != nil {
		active.mu.Lock()
		live := !isTerminalAgentStatus(active.Status)
		active.mu.Unlock()
		if live || previous == nil {
			return
		}
	}
	r.bindAgentScopeLocked(id, s)
}

func (r *AgentRunner) bindAgentScopeLocked(id string, s *AgentExecutionScope) {
	if s == nil {
		delete(r.agentScopes, id)
		return
	}
	if r.agentScopes == nil {
		r.agentScopes = make(map[string]*AgentExecutionScope)
	}
	r.agentScopes[id] = s
}

func (r *AgentRunner) scopeForAgentLocked(id string) *AgentExecutionScope {
	if _, evicted := r.evictedAgents[id]; !evicted && r.activeAgents[id] == nil && r.launchingAgents[id] == nil {
		if named := r.nameRegistry[id]; named != "" {
			id = named
		}
	}
	if pending := r.launchingAgents[id]; pending != nil {
		return pending.scope
	}
	return r.agentScopes[id]
}

func (r *AgentRunner) agentAdmitted(id string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.agentAdmittedLocked(id)
}

func (r *AgentRunner) agentAdmittedLocked(id string) bool {
	if scope := r.scopeForAgentLocked(id); scope != nil {
		return scope.admitted == nil || scope.admitted()
	}
	return r.lifecycleAdmittedLocked()
}

func (r *AgentRunner) agentExecutorLocked(id string) (AgentExecutor, uint64) {
	if scope := r.scopeForAgentLocked(id); scope != nil && scope != r.defaultScope {
		return scope.executor, scope.generation
	}
	return r.executor, r.executorGeneration
}

func (r *AgentRunner) nextBindingGenerationLocked() uint64 {
	r.bindingGeneration++
	return r.bindingGeneration
}

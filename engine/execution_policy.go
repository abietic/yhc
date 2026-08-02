package engine

import (
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/containment"
)

// ResolveDisabledExecutionPolicy resolves the P42.0 compatibility identity at
// a composition root. It describes ambient host authority and never claims
// that execution is sandboxed.
func ResolveDisabledExecutionPolicy(cwd string, entrypoint commands.Entrypoint) *containment.Snapshot {
	return containment.DisabledCompatibilitySnapshot(cwd, containmentEntrypoint(entrypoint))
}

func containmentEntrypoint(entrypoint commands.Entrypoint) containment.Entrypoint {
	switch entrypoint {
	case commands.EntrypointTUI:
		return containment.EntrypointTUI
	case commands.EntrypointPlain:
		return containment.EntrypointPlain
	case commands.EntrypointHeadless:
		return containment.EntrypointHeadless
	case commands.EntrypointHeadlessGoal:
		return containment.EntrypointHeadlessGoal
	case commands.EntrypointACP:
		return containment.EntrypointACP
	default:
		return containment.EntrypointEmbedded
	}
}

func bindExecutionPolicy(config *QueryEngineConfig) {
	if config.ExecutionPolicy == nil {
		config.ExecutionPolicy = ResolveDisabledExecutionPolicy(config.CWD, config.CommandEntrypoint)
	}
	if config.ExecutionPolicy == nil || config.ExecutionPolicy.Digest() == "" {
		panic("engine: execution policy snapshot must be valid")
	}
}

// ExecutionPolicySnapshot returns the immutable snapshot bound to this engine.
func (e *QueryEngine) ExecutionPolicySnapshot() *containment.Snapshot {
	if e == nil {
		return nil
	}
	return e.executionPolicy
}

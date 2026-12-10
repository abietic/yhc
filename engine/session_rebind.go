package engine

import (
	"context"
	"fmt"

	"github.com/abietic/yhc/engine/transcript"
)

// A prepared binding has no live effect until the host publishes it at its
// lock boundary. Discarding an unpublished binding only drops references.
type sessionPublication func()

func (p *sessionPublication) publish() {
	if *p != nil {
		(*p)()
		*p = nil
	}
}

type preparedSessionRebind struct {
	inputs *RuntimeInputCoordinator // also used by native Goal reconciliation

	// The host publishes the queue with the admitted identity under engine.mu,
	// and installs project hooks after the Plan and Goal projections are ready.
	identityLocked sessionPublication
	memory         sessionPublication
	cwd            string
	hooks          preparedProjectHooks
	mcp            restoredSessionMCP
}

func (e *QueryEngine) prepareInputRebind(scope RuntimeInputScope, recorder *transcript.Recorder, loaded *transcript.LoadResult) (*preparedSessionRebind, error) {
	inputs, err := e.prepareSessionInputs(scope, recorder, loaded, true)
	if err != nil {
		return nil, fmt.Errorf("restore runtime input coordinator: %w", err)
	}
	return &preparedSessionRebind{inputs: inputs, identityLocked: func() {
		e.inputCoordinator, e.inputCoordinatorErr = inputs, nil
	}}, nil
}

func (p *preparedSessionRebind) prepareProject(e *QueryEngine, cwd string, staged bool) error {
	p.cwd = cwd
	if e.administrationOnly {
		return nil
	}
	if err := e.prepareProjectMCP(cwd, staged, &p.mcp); err != nil {
		return err
	}
	hooks, err := e.prepareProjectHooks(cwd)
	if err != nil {
		return fmt.Errorf("restore project shell hooks: %w", err)
	}
	p.hooks = hooks
	// Activities require memory before they start. Staged plugin admission
	// can be retried after that publication and must reuse the same handle.
	p.memory = func() { e.bindSessionMemory(memoryOnRestore) }
	return nil
}

// Both restore modes reach this point after Plan and Goal projection. Preserve
// the order: install hooks, reload settings/permissions and MCP, then expose
// the project's worktree service to the admitted executor before Agent replay.
func (p *preparedSessionRebind) publishProject(ctx context.Context, e *QueryEngine, sessionID string, executor *SubAgentExecutor) []string {
	p.hooks.activate()
	e.reloadResumedExecutionContext(ctx, p.cwd, &p.mcp)
	e.bindSessionWorktree(p.cwd, p.cwd, sessionID, executor)
	return e.refreshWorktreeRecovery(ctx)
}

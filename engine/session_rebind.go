package engine

import (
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
	project        sessionPublication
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

func (p *preparedSessionRebind) prepareHooks(e *QueryEngine, cwd string) error {
	hooks, err := e.prepareProjectHooks(cwd)
	if err != nil {
		return fmt.Errorf("restore project shell hooks: %w", err)
	}
	p.project = hooks.activate
	return nil
}

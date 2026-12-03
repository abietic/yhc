package engine

import (
	"context"
	"fmt"

	"github.com/abietic/yhc/engine/containment"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

// SessionShellFactory allocates an idle, unbound native manager for one
// session directory. The host pins its Guest identity before publication.
type SessionShellFactory func(cwd string) (*tools.ShellManager, error)

var shellConstructor = plugins.NewRuntimeService[SessionShellFactory]("session shell constructor")

// NewSessionShellModule contributes one constructor to a linked Go host.
// Explicitly borrowed managers take precedence over this service.
func NewSessionShellModule(name string, factory SessionShellFactory) plugins.RuntimeModule {
	return plugins.RuntimeModule{Name: name, Configure: func(f *plugins.RuntimeFactories) error {
		if factory == nil {
			return fmt.Errorf("shell module %q has no constructor", name)
		}
		return shellConstructor.Provide(f, factory)
	}}
}

type sessionShellBinding struct {
	shellManager *tools.ShellManager
	owned        bool
	// Staging has a native placeholder until the first real target is known.
	pendingFactory bool
}

func bindSessionShell(cwd string, guest *containment.Binding, borrowed *tools.ShellManager, factory SessionShellFactory) (sessionShellBinding, error) {
	manager := borrowed
	var err error
	switch {
	case borrowed != nil:
		err = manager.BindGuestBinding(guest)
	case factory == nil:
		manager, err = tools.NewShellManagerWithGuestBinding(guest)
	default:
		manager, err = factory(cwd)
		if err == nil {
			err = manager.BindFreshGuestBinding(guest)
		}
	}
	if err != nil {
		return sessionShellBinding{}, fmt.Errorf("bind Guest shell: %w", err)
	}
	if guest.Availability() == containment.BindingAvailable && containment.IsContainedAdapter(guest.AdapterFamily()) {
		proof := manager.GuestExecutionProof()
		if proof.BindingDigest != guest.Digest() || proof.PolicyDigest != guest.PolicyDigest() {
			return sessionShellBinding{}, fmt.Errorf("shell execution proof does not match Guest binding")
		}
	}
	return sessionShellBinding{shellManager: manager, owned: borrowed == nil}, nil
}

func (b *sessionShellBinding) stopOwnedShells() {
	if b != nil && b.owned {
		_ = b.shellManager.KillAll()
	}
}

func (e *QueryEngine) startSessionShell(scope *plugins.ModuleScope, mode queryEngineConstructionOptions) error {
	factory, _ := shellConstructor.Lookup(e.config.RuntimeProfile.Factories())
	pending := mode.restoreStaging && factory != nil && e.config.ShellManager == nil
	if mode.administration || mode.restoreStaging {
		factory = nil
	}
	binding, err := bindSessionShell(e.config.CWD, e.executionBindings.Guest(), e.config.ShellManager, factory)
	if err != nil {
		return err
	}
	binding.pendingFactory = pending
	e.sessionShellBinding = binding
	return e.lifetime.addEffect(scope, sessionEffect{closeShell, e.stopOwnedShells})
}

type preparedResumedGuestExecution struct {
	bindings *containment.Bindings
	shell    sessionShellBinding
}

func (e *QueryEngine) prepareResumedGuestExecution(ctx context.Context, cwd, restoreIdentity string) (*preparedResumedGuestExecution, error) {
	if e.administrationOnly {
		return nil, nil
	}
	e.mu.Lock()
	current, shell := e.executionBindings, e.sessionShellBinding
	e.mu.Unlock()
	bindings, err := DeriveRestoredExecutionBindings(ctx, current, cwd, restoreIdentity)
	if err != nil {
		return nil, fmt.Errorf("restore Guest execution binding: %w", err)
	}
	if bindings.Guest().Digest() == current.Guest().Digest() && !shell.pendingFactory {
		return nil, nil
	}
	if !shell.owned {
		return nil, fmt.Errorf("restore Guest execution binding: externally owned shell manager cannot change root")
	}
	factory, _ := shellConstructor.Lookup(e.config.RuntimeProfile.Factories())
	target, err := bindSessionShell(cwd, bindings.Guest(), nil, factory)
	if err != nil {
		return nil, fmt.Errorf("restore Guest shell binding: %w", err)
	}
	return &preparedResumedGuestExecution{bindings: bindings, shell: target}, nil
}

// publish transfers the candidate to the session under e.mu. Until then any
// later restore rejection disposes only the candidate.
func (p *preparedResumedGuestExecution) publish(e *QueryEngine) {
	if p == nil {
		return
	}
	e.sessionShellBinding = p.shell
	p.shell = sessionShellBinding{}
	e.executionBindings = p.bindings
	e.executionPolicy = p.bindings.Guest().Policy()
	e.config.ExecutionBindings = p.bindings
	e.config.ExecutionPolicy = e.executionPolicy
}

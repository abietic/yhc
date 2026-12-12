package plugins

import (
	"errors"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/tools"
)

var borrowedToolRegistry = NewScopeService[bool]("engine.tools.borrowed")

// ProvideSessionTools marks whether this scope borrows a parent registry.
// Parent and child share dispatch, but their listeners are independent.
func ProvideSessionTools(s *ModuleScope, r *tools.Registry, borrowed bool) error {
	if err := SessionToolsService.Provide(s, r); err != nil {
		return err
	}
	return borrowedToolRegistry.Provide(s, borrowed)
}

func (s *ModuleScope) own(release func(), err error) error {
	if err != nil {
		return err
	}
	if err := s.OnDispose(release); err != nil {
		release()
		return err
	}
	return nil
}

// RegisterCommand owns the canonical name and all aliases until scope close.
func (s *ModuleScope) RegisterCommand(cmd *commands.Command) error {
	r, err := SessionCommandsService.Get(s)
	if err != nil {
		return err
	}
	return s.own(r.RegisterModuleCommand(s.name, cmd))
}

// RegisterTools publishes a batch only in the owning scope. A child inherits
// the parent's tools through its existing filtered view.
func (s *ModuleScope) RegisterTools(impls ...tools.ToolImpl) error {
	r, err := SessionToolsService.Get(s)
	if err != nil {
		return err
	}
	borrowed, err := borrowedToolRegistry.Get(s)
	if err != nil || borrowed {
		return err
	}
	return s.own(r.RegisterModuleTools(s.name, impls...))
}

// OnToolRegistered observes future registrations for the scope lifetime.
func (s *ModuleScope) OnToolRegistered(h tools.RegistryHook) error {
	return s.listen(h, (*tools.Registry).SubscribeRegister)
}

// OnToolUnregistered observes future removals for the scope lifetime.
func (s *ModuleScope) OnToolUnregistered(h tools.RegistryHook) error {
	return s.listen(h, (*tools.Registry).SubscribeUnregister)
}

func (s *ModuleScope) listen(h tools.RegistryHook, subscribe func(*tools.Registry, tools.RegistryHook) func()) error {
	r, err := SessionToolsService.Get(s)
	if err != nil {
		return err
	}
	if r == nil || h == nil {
		return errors.New("tool events require a registry and listener")
	}
	return s.own(subscribe(r, h), nil)
}

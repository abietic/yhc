package plugins

import (
	"errors"
	"fmt"
	"slices"
	"sync"
)

// OnSessionProject registers one project resource while a linked session module
// starts. Declare engine.session in SessionRequires. Acquire and release run
// synchronously at a host lifecycle boundary and must not reenter that boundary.
// A release returned with an acquisition error cleans up any partial resource.
func OnSessionProject(s *ModuleScope, acquire func(SessionIdentity) (func(), error)) error {
	if acquire == nil {
		return errors.New("project binding requires an acquire function")
	}
	if _, err := SessionIdentityService.Get(s); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active {
		return fmt.Errorf("scope module %q is no longer active", s.name)
	}
	effect := &projectEffect{name: s.name, acquire: acquire}
	// Retain the owner so publication can follow the same graph as OpenScope.
	s.projectEffects = append(s.projectEffects, effect)
	s.disposers = append(s.disposers, effect.stop)
	return nil
}

type projectEffect struct {
	name    string
	acquire func(SessionIdentity) (func(), error)
	release func()
	active  bool
}

func (p *projectEffect) stop() {
	release := p.release
	p.active, p.release = false, nil
	if release != nil {
		release()
	}
}

func (p *projectEffect) start(id SessionIdentity) error {
	if p.active {
		return nil
	}
	release, err := p.acquire(id)
	p.release = release
	if err != nil {
		p.stop()
		return fmt.Errorf("project binding %q: %w", p.name, err)
	}
	p.active = true
	return nil
}

// A notification panic after publication cannot roll back the durable identity.
func runProjectCallback(name string, call func() error) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("project binding %q panicked: %v", name, reason)
		}
	}()
	return call()
}

type sessionProjects struct {
	mu       sync.Mutex
	identity SessionIdentity
}

// PublishSessionProject switches opted-in resources after the host has admitted
// the identity. Release consumers first, then acquire in module start order.
// Retry failed and previously blocked acquisitions on the same identity.
func (s *Scope) PublishSessionProject(id SessionIdentity) error {
	if s == nil {
		return nil
	}
	p := &s.projects
	p.mu.Lock()
	defer p.mu.Unlock()
	var errs []error
	if p.identity != id {
		for _, module := range slices.Backward(s.started) {
			for _, effect := range slices.Backward(module.projectEffects) {
				if err := runProjectCallback(module.name, func() error { effect.stop(); return nil }); err != nil {
					errs = append(errs, err)
				}
			}
		}
		p.identity = id
	}
	// Include modules without callbacks: a service may relay a dependency.
	// Active effects survive a sibling failure and stay idle on retry.
	unavailable := make(map[string]bool)
	for _, module := range s.started {
		if slices.ContainsFunc(module.requires, func(dep string) bool { return unavailable[dep] }) {
			unavailable[module.name] = true
			continue
		}
		for _, effect := range module.projectEffects {
			if err := runProjectCallback(module.name, func() error { return effect.start(id) }); err != nil {
				unavailable[module.name] = true
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

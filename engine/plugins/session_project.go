package plugins

import (
	"errors"
	"fmt"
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
	// Start functions run in dependency order. Freeze the list when OpenScope returns.
	s.scope.projects.effects = append(s.scope.projects.effects, effect)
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
	effects  []*projectEffect
}

// PublishSessionProject switches opted-in resources after the host has admitted
// the identity. Release consumers first, then acquire in module start order.
// Publishing the same identity only retries previously failed acquisitions.
func (s *Scope) PublishSessionProject(id SessionIdentity) error {
	if s == nil {
		return nil
	}
	p := &s.projects
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.effects) == 0 {
		return nil
	}
	var errs []error
	if p.identity != id {
		for i := len(p.effects) - 1; i >= 0; i-- {
			effect := p.effects[i]
			if err := runProjectCallback(effect.name, func() error { effect.stop(); return nil }); err != nil {
				errs = append(errs, err)
			}
		}
		p.identity = id
	}
	for _, effect := range p.effects {
		if err := runProjectCallback(effect.name, func() error { return effect.start(id) }); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

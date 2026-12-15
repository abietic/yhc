package plugins

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// ScopeModule declares one session-local module. Start runs once after all of
// its direct requirements have started. It may register cleanup work and
// provide services through its ModuleScope.
type ScopeModule struct {
	Name      string
	Requires  []string
	Start     func(*ModuleScope) error
	Revocable bool // Allow this owner to be released before the whole scope closes.
}

// Scope owns the resources started for one session. It has no process-global
// registry, so separate sessions cannot observe each other's services.
type Scope struct {
	projects  sessionProjects
	services  map[any]scopeServiceValue
	started   []*ModuleScope
	revoked   map[string]struct{}
	closeOnce sync.Once
}

type scopeServiceValue struct {
	owner string
	value any
}

// ModuleScope is available only while its module's Start function executes.
// Retaining it cannot extend service visibility or resource ownership.
type ModuleScope struct {
	scope     *Scope
	name      string
	requires  []string
	revocable bool

	mu             sync.Mutex
	active         bool
	disposers      []func()
	projectEffects []*projectEffect
}

type scopeBinding[T any] struct{ value T }

// ScopeService identifies a typed service provided by a ScopeModule.
type ScopeService[T any] struct{ name string }

// NewScopeService creates a session-local service key. Keys are identified by
// address, allowing modules to use equal diagnostic names independently.
func NewScopeService[T any](name string) *ScopeService[T] {
	return &ScopeService[T]{name: name}
}

// OpenScope validates and starts modules in stable dependency order.
func OpenScope(modules ...ScopeModule) (*Scope, error) {
	ordered, err := orderScopeModules(modules)
	if err != nil {
		return nil, err
	}
	scope := &Scope{services: make(map[any]scopeServiceValue)}
	defer func() {
		if recovered := recover(); recovered != nil {
			closeModuleScopes(scope.started, false)
			panic(recovered)
		}
	}()
	for _, module := range ordered {
		moduleScope := &ModuleScope{
			scope:     scope,
			name:      module.Name,
			revocable: module.Revocable,
			requires:  slices.Clone(module.Requires),
			active:    true,
		}
		scope.started = append(scope.started, moduleScope)
		if err := startScopeModule(module, moduleScope); err != nil {
			closeModuleScopes(scope.started, false)
			return nil, fmt.Errorf("start scope module %q: %w", module.Name, err)
		}
	}
	scope.services = nil // Consumers retain their typed dependencies, not the startup registry.
	return scope, nil
}

func orderScopeModules(modules []ScopeModule) ([]ScopeModule, error) {
	for _, module := range modules {
		if module.Start == nil {
			return nil, fmt.Errorf("scope module %q requires a start function", module.Name)
		}
	}
	return dependencyOrder(modules, func(m ScopeModule) (string, []string) { return m.Name, m.Requires })
}

// Choose the first ready declaration. Profile configuration and live activation
// use the same order, including when independent modules decorate a registry.
func dependencyOrder[T any](modules []T, spec func(T) (string, []string)) ([]T, error) {
	known := make(map[string]bool, len(modules))
	for _, m := range modules {
		name, _ := spec(m)
		if err := validateSelectionName(name); err != nil {
			return nil, fmt.Errorf("module %q: %w", name, err)
		}
		if _, exists := known[name]; exists {
			return nil, fmt.Errorf("duplicate module %q", name)
		}
		known[name] = false
	}
	for _, m := range modules {
		name, deps := spec(m)
		for _, dep := range deps {
			if _, exists := known[dep]; !exists {
				return nil, fmt.Errorf("module %q requires unknown module %q", name, dep)
			}
		}
	}
	ordered := make([]T, 0, len(modules))
	for len(ordered) < len(modules) {
		next := slices.IndexFunc(modules, func(m T) bool {
			name, deps := spec(m)
			return !known[name] && !slices.ContainsFunc(deps, func(dep string) bool { return !known[dep] })
		})
		if next < 0 {
			var pending []string
			for _, m := range modules {
				name, _ := spec(m)
				if !known[name] {
					pending = append(pending, name)
				}
			}
			return nil, fmt.Errorf("module dependency cycle blocks %s", strings.Join(pending, ", "))
		}
		m := modules[next]
		name, _ := spec(m)
		known[name] = true
		ordered = append(ordered, m)
	}
	return ordered, nil
}

func startScopeModule(module ScopeModule, moduleScope *ModuleScope) (err error) {
	defer func() {
		moduleScope.mu.Lock()
		moduleScope.active = false
		moduleScope.mu.Unlock()
	}()
	err = module.Start(moduleScope)
	return err
}

// OnDispose registers a cleanup callback. Callbacks run in LIFO order.
func (s *ModuleScope) OnDispose(dispose func()) error {
	if s == nil || dispose == nil {
		return fmt.Errorf("scope disposal requires an active scope and callback")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active {
		return fmt.Errorf("scope module %q is no longer active", s.name)
	}
	s.disposers = append(s.disposers, dispose)
	return nil
}

// Provide publishes one service while its owning module starts.
func (s *ScopeService[T]) Provide(scope *ModuleScope, value T) error {
	if s == nil || s.name == "" || scope == nil || scope.scope == nil {
		return fmt.Errorf("scope service requires a named key and active module")
	}
	scope.mu.Lock()
	defer scope.mu.Unlock()
	if !scope.active {
		return fmt.Errorf("scope module %q is no longer active", scope.name)
	}
	if _, exists := scope.scope.services[s]; exists {
		return fmt.Errorf("scope service %q already provided", s.name)
	}
	scope.scope.services[s] = scopeServiceValue{owner: scope.name, value: scopeBinding[T]{value}}
	return nil
}

// Get returns a service only while a module is starting. A module may consume
// its own service or one directly declared as a requirement.
func (s *ScopeService[T]) Get(scope *ModuleScope) (T, error) {
	var zero T
	if s == nil || scope == nil || scope.scope == nil {
		return zero, fmt.Errorf("scope service requires an active module")
	}
	scope.mu.Lock()
	defer scope.mu.Unlock()
	if !scope.active {
		return zero, fmt.Errorf("scope module %q is no longer active", scope.name)
	}
	provided, exists := scope.scope.services[s]
	if !exists {
		return zero, fmt.Errorf("scope service %q is unavailable", s.name)
	}
	if provided.owner != scope.name {
		if !slices.Contains(scope.requires, provided.owner) {
			return zero, fmt.Errorf("scope module %q does not require service %q from %q", scope.name, s.name, provided.owner)
		}
	}
	value, ok := provided.value.(scopeBinding[T])
	if !ok {
		return zero, fmt.Errorf("scope service %q has incompatible value", s.name)
	}
	return value.value, nil
}

// RevokeModule releases a single explicitly revocable module. The owner must
// have no live consumers. A repeat is a no-op. As with project publication,
// callbacks run synchronously and must not reenter the scope lifecycle.
func (s *Scope) RevokeModule(name string) error {
	if s == nil {
		return fmt.Errorf("scope is not active")
	}
	s.projects.mu.Lock()
	defer s.projects.mu.Unlock()
	if _, ok := s.revoked[name]; ok {
		return nil
	}
	i := slices.IndexFunc(s.started, func(m *ModuleScope) bool { return m.name == name })
	if i < 0 {
		return fmt.Errorf("scope module %q is not active", name)
	}
	m := s.started[i]
	if !m.revocable {
		return fmt.Errorf("scope module %q does not permit revocation", name)
	}
	for _, other := range s.started {
		if slices.Contains(other.requires, name) {
			return fmt.Errorf("scope module %q is required by %q", name, other.name)
		}
	}
	s.started = slices.Delete(s.started, i, i+1)
	if s.revoked == nil {
		s.revoked = make(map[string]struct{})
	}
	s.revoked[name] = struct{}{}
	// Detaching first prevents a later project switch or retry from restarting
	// the module, even when one of its disposers panics.
	if recovered := closeModuleScope(m); recovered != nil {
		panic(recovered)
	}
	return nil
}

// Close releases every module in reverse startup order. It is safe to call
// repeatedly and concurrently. Cleanup continues after a panic, then rethrows
// the first panic.
func (s *Scope) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		s.projects.mu.Lock()
		// Detach the graph after any publication and before running disposers.
		started := s.started
		s.started = nil
		s.projects.mu.Unlock()
		closeModuleScopes(started, true)
	})
}

func closeModuleScopes(scopes []*ModuleScope, rethrow bool) {
	var firstPanic any
	for index := len(scopes) - 1; index >= 0; index-- {
		if recovered := closeModuleScope(scopes[index]); recovered != nil && firstPanic == nil {
			firstPanic = recovered
		}
	}
	if rethrow && firstPanic != nil {
		panic(firstPanic)
	}
}

func closeModuleScope(scope *ModuleScope) (recovered any) {
	if scope == nil {
		return nil
	}
	scope.mu.Lock()
	disposers := slices.Clone(scope.disposers)
	scope.disposers = nil
	scope.projectEffects = nil
	scope.active = false
	scope.mu.Unlock()
	for index := len(disposers) - 1; index >= 0; index-- {
		func() {
			defer func() {
				if panicValue := recover(); panicValue != nil && recovered == nil {
					recovered = panicValue
				}
			}()
			disposers[index]()
		}()
	}
	return recovered
}

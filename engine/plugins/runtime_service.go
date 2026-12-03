package plugins

import (
	"fmt"
	"maps"
)

// RuntimeService is a typed extension point shared by cooperating Go modules.
// The module defining the service exports one key, commonly for a per-session
// factory. The key's identity is its address; its name is for diagnostics.
type RuntimeService[T any] struct {
	name string
}

// NewRuntimeService declares a key without registering any process-wide state.
func NewRuntimeService[T any](name string) *RuntimeService[T] {
	return &RuntimeService[T]{name: name}
}

type runtimeServiceValue[T any] struct{ value T }

// Provide binds one implementation to this key in the current module's draft.
// Copy-on-write keeps previous drafts, compiled profiles and value copies isolated.
func (s *RuntimeService[T]) Provide(f *RuntimeFactories, value T) error {
	if s == nil || s.name == "" || f == nil {
		return fmt.Errorf("runtime service requires a named key and factory draft")
	}
	if _, exists := f.services[s]; exists {
		return fmt.Errorf("runtime service %q already provided", s.name)
	}
	next := maps.Clone(f.services)
	if next == nil {
		next = make(map[any]any)
	}
	next[s] = runtimeServiceValue[T]{value}
	f.services = next
	return nil
}

// Get returns the configured service, or an error identifying a missing key.
// Per-session callers invoke a factory service to obtain a fresh instance.
func (s *RuntimeService[T]) Get(f RuntimeFactories) (T, error) {
	var zero T
	if s == nil {
		return zero, fmt.Errorf("runtime service key is nil")
	}
	value, ok := s.Lookup(f)
	if !ok {
		return zero, fmt.Errorf("runtime service %q is unavailable", s.name)
	}
	return value, nil
}

// Lookup resolves an optional service without installing a default in the
// shared profile. The consumer owns the default when the key is absent.
func (s *RuntimeService[T]) Lookup(f RuntimeFactories) (T, bool) {
	value, ok := f.services[s].(runtimeServiceValue[T])
	return value.value, ok
}

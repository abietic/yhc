package hooks

import (
	"slices"
	"sync"
)

// Registrations have distinct identities even when they use the same function.
// A dispatch takes an ordered snapshot, then calls plugins without the lock.
type subscriptions[H any] struct {
	mu    sync.Mutex
	hooks []*H
}

func (s *subscriptions[H]) subscribe(h H) func() {
	s.mu.Lock()
	s.hooks = append(s.hooks, &h)
	s.mu.Unlock()
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.Index(s.hooks, &h)
		s.hooks = slices.Delete(s.hooks, i, i+1)
	})
}

func (s *subscriptions[H]) snapshot() []H {
	s.mu.Lock()
	defer s.mu.Unlock()
	callbacks := make([]H, len(s.hooks))
	for i, h := range s.hooks {
		callbacks[i] = *h
	}
	return callbacks
}

func (s *subscriptions[H]) active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.hooks) != 0
}

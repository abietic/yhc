package tools

import (
	"slices"
	"sync"
)

// Listener snapshots are part of the registry commit, including deferred MCP
// notifications. Invoke them only after releasing the registry lock.
type registryListeners []*RegistryHook

func (l registryListeners) snapshot() []RegistryHook {
	hooks := make([]RegistryHook, len(l))
	for i, h := range l {
		hooks[i] = *h
	}
	return hooks
}

func (l *registryListeners) subscribe(r *Registry, hook RegistryHook) func() {
	r.mu.Lock()
	*l = append(*l, &hook)
	r.mu.Unlock()
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if i := slices.Index(*l, &hook); i >= 0 {
			*l = slices.Delete(*l, i, i+1)
		}
	})
}

// SubscribeRegister returns a disposer for this registration only.
func (r *Registry) SubscribeRegister(hook RegistryHook) func() {
	if r == nil || hook == nil {
		return func() {}
	}
	return r.onRegisterHooks.subscribe(r, hook)
}

// SubscribeUnregister returns a disposer for this removal listener only.
func (r *Registry) SubscribeUnregister(hook RegistryHook) func() {
	if r == nil || hook == nil {
		return func() {}
	}
	return r.onUnregisterHooks.subscribe(r, hook)
}

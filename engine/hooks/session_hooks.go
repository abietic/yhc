package hooks

import (
	"slices"
	"sync"
	"time"
)

// SessionHookFn is an in-memory function hook (vs shell/HTTP hooks from config).
// Used by plugins and session-scoped hooks that don't need disk persistence.
//
// Reference: src/utils/hooks/sessionHooks.ts (447 lines)
type SessionHookFn func(event SessionHookEvent) error

// SessionHookEvent represents a hook event with its payload.
type SessionHookEvent struct {
	Type    string
	Payload map[string]interface{}
}

// SessionHookRegistry manages per-session in-memory function hooks.
// Separate from the file-based hook config manager.
type SessionHookRegistry struct {
	mu    sync.Mutex
	hooks map[string][]*SessionHookEntry
}

// SessionHookEntry is a registered session hook with metadata.
type SessionHookEntry struct {
	ID     string
	Source string
	Fn     SessionHookFn
	Once   bool
}

// NewSessionHookRegistry creates a new empty registry.
func NewSessionHookRegistry() *SessionHookRegistry {
	return &SessionHookRegistry{
		hooks: make(map[string][]*SessionHookEntry),
	}
}

// Register adds a session-scoped hook for the given event type.
func (r *SessionHookRegistry) Register(eventType string, entry SessionHookEntry) {
	r.Subscribe(eventType, entry)
}

// Subscribe owns a single entry even when another listener uses the same ID.
func (r *SessionHookRegistry) Subscribe(eventType string, entry SessionHookEntry) func() {
	r.mu.Lock()
	r.hooks[eventType] = append(r.hooks[eventType], &entry)
	r.mu.Unlock()
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		entries := r.hooks[eventType]
		if i := slices.Index(entries, &entry); i >= 0 {
			r.hooks[eventType] = slices.Delete(entries, i, i+1)
		}
	})
}

// Execute runs all registered hooks for the given event type.
// Claim once-hooks when taking the snapshot, before concurrent or nested emits.
func (r *SessionHookRegistry) Execute(event SessionHookEvent) []error {
	r.mu.Lock()
	entries := slices.Clone(r.hooks[event.Type])
	if len(entries) > 0 {
		r.hooks[event.Type] = slices.DeleteFunc(r.hooks[event.Type], func(e *SessionHookEntry) bool { return e.Once })
	}
	r.mu.Unlock()

	var errs []error
	for _, entry := range entries {
		if err := entry.Fn(event); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// Clear removes all registered hooks.
func (r *SessionHookRegistry) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.hooks)
}

// HookEventBroadcaster emits started/progress/response events for hook
// execution monitoring in the UI.
//
// Reference: src/utils/hooks/hookEvents.ts (192 lines)
type HookEventBroadcaster struct {
	listeners subscriptions[func(HookExecutionEvent)]
}

// HookExecutionEvent represents a hook lifecycle event.
type HookExecutionEvent struct {
	Phase     string // "started", "progress", "response", "error"
	HookID    string
	EventType string
	Timestamp time.Time
	Data      map[string]interface{}
}

// NewHookEventBroadcaster creates a broadcaster.
func NewHookEventBroadcaster() *HookEventBroadcaster {
	return &HookEventBroadcaster{}
}

// Subscribe registers a listener for hook execution events.
func (b *HookEventBroadcaster) Subscribe(cb func(HookExecutionEvent)) {
	b.Listen(cb)
}

// Listen returns the disposer for just this listener.
func (b *HookEventBroadcaster) Listen(cb func(HookExecutionEvent)) func() {
	return b.listeners.subscribe(cb)
}

// Emit broadcasts a hook execution event to all listeners.
func (b *HookEventBroadcaster) Emit(event HookExecutionEvent) {
	for _, cb := range b.listeners.snapshot() {
		cb(event)
	}
}

// HooksConfigSnapshot creates a stable snapshot of hook configuration
// during execution to prevent config changes from affecting in-flight hooks.
//
// Reference: src/utils/hooks/hooksConfigSnapshot.ts (133 lines)
type HooksConfigSnapshot struct {
	mu       sync.Mutex
	snapshot map[string]interface{}
	frozen   bool
}

// NewHooksConfigSnapshot creates a new snapshot from current config.
func NewHooksConfigSnapshot(config map[string]interface{}) *HooksConfigSnapshot {
	snap := make(map[string]interface{}, len(config))
	for k, v := range config {
		snap[k] = v
	}
	return &HooksConfigSnapshot{
		snapshot: snap,
		frozen:   true,
	}
}

// Get returns a config value from the frozen snapshot.
func (s *HooksConfigSnapshot) Get(key string) (interface{}, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.snapshot[key]
	return v, ok
}

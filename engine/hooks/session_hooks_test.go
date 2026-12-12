package hooks

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestSessionHookSubscriptionIdentity(t *testing.T) {
	r := NewSessionHookRegistry()
	var calls atomic.Int32
	event := SessionHookEvent{Type: "active"}
	entry := SessionHookEntry{ID: "same", Once: true, Fn: func(SessionHookEvent) error {
		calls.Add(1)
		return nil
	}}
	stale := r.Subscribe(event.Type, entry)
	r.Clear()
	r.Register(event.Type, entry)
	stop := r.Subscribe(event.Type, entry)
	stale()
	stop()
	stop()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { r.Execute(event) })
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("once handler called %d times", calls.Load())
	}
}

func TestHookEventListenerRemovalDoesNotRewriteSnapshot(t *testing.T) {
	b := NewHookEventBroadcaster()
	var stop func()
	var calls int
	b.Subscribe(func(HookExecutionEvent) { stop() })
	stop = b.Listen(func(HookExecutionEvent) { calls++ })
	b.Emit(HookExecutionEvent{})
	b.Emit(HookExecutionEvent{})
	if calls != 1 {
		t.Fatalf("got %d calls", calls)
	}
}

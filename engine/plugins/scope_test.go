package plugins

import (
	"errors"
	"reflect"
	"sync"
	"testing"
)

func TestOpenScopeStartsDependenciesAndClosesInReverseOrder(t *testing.T) {
	service := NewScopeService[string]("value")
	var events []string
	scope, err := OpenScope(
		ScopeModule{Name: "consumer", Requires: []string{"provider"}, Start: func(module *ModuleScope) error {
			value, err := service.Get(module)
			if err != nil || value != "ready" {
				t.Fatalf("Get() = %q, %v", value, err)
			}
			events = append(events, "consumer:start")
			return module.OnDispose(func() { events = append(events, "consumer:close") })
		}},
		ScopeModule{Name: "provider", Start: func(module *ModuleScope) error {
			if err := service.Provide(module, "ready"); err != nil {
				return err
			}
			events = append(events, "provider:start")
			return module.OnDispose(func() { events = append(events, "provider:close") })
		}},
	)
	if err != nil {
		t.Fatalf("OpenScope() error = %v", err)
	}
	scope.Close()
	want := []string{"provider:start", "consumer:start", "consumer:close", "provider:close"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %#v, want %#v", events, want)
	}
}

func TestScopeServicesAreActivationLocal(t *testing.T) {
	service := NewScopeService[int]("counter")
	var retained *ModuleScope
	_, err := OpenScope(ScopeModule{Name: "provider", Start: func(module *ModuleScope) error {
		retained = module
		return service.Provide(module, 7)
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(retained); err == nil {
		t.Fatal("Get() after activation succeeded")
	}
	if err := retained.OnDispose(func() {}); err == nil {
		t.Fatal("OnDispose() after activation succeeded")
	}
	if err := service.Provide(retained, 8); err == nil {
		t.Fatal("Provide() after activation succeeded")
	}
}

func TestScopeRejectsUndeclaredServiceDependency(t *testing.T) {
	service := NewScopeService[string]("token")
	_, err := OpenScope(
		ScopeModule{Name: "provider", Start: func(module *ModuleScope) error { return service.Provide(module, "ok") }},
		ScopeModule{Name: "observer", Start: func(module *ModuleScope) error {
			_, err := service.Get(module)
			return err
		}},
	)
	if err == nil {
		t.Fatal("OpenScope() accepted an undeclared dependency")
	}
}

func TestOpenScopeRejectsGraphBeforeStarting(t *testing.T) {
	started := false
	_, err := OpenScope(
		ScopeModule{Name: "first", Requires: []string{"missing"}, Start: func(*ModuleScope) error { started = true; return nil }},
	)
	if err == nil || started {
		t.Fatalf("OpenScope() error = %v, started = %v", err, started)
	}
	_, err = OpenScope(
		ScopeModule{Name: "one", Requires: []string{"two"}, Start: func(*ModuleScope) error { return nil }},
		ScopeModule{Name: "two", Requires: []string{"one"}, Start: func(*ModuleScope) error { return nil }},
	)
	if err == nil {
		t.Fatal("OpenScope() accepted a cycle")
	}
}

func TestOpenScopeRollsBackFailureAndPanic(t *testing.T) {
	var events []string
	_, err := OpenScope(
		ScopeModule{Name: "one", Start: func(module *ModuleScope) error { return module.OnDispose(func() { events = append(events, "one") }) }},
		ScopeModule{Name: "two", Start: func(module *ModuleScope) error {
			if err := module.OnDispose(func() { events = append(events, "two") }); err != nil {
				return err
			}
			return errors.New("stop")
		}},
	)
	if err == nil || !reflect.DeepEqual(events, []string{"two", "one"}) {
		t.Fatalf("err = %v, events = %#v", err, events)
	}
	events = nil
	func() {
		defer func() {
			if recover() != "boom" {
				t.Fatal("startup panic was not preserved")
			}
		}()
		_, _ = OpenScope(
			ScopeModule{Name: "one", Start: func(module *ModuleScope) error { return module.OnDispose(func() { events = append(events, "one") }) }},
			ScopeModule{Name: "two", Start: func(module *ModuleScope) error {
				_ = module.OnDispose(func() { events = append(events, "two") })
				panic("boom")
			}},
		)
	}()
	if !reflect.DeepEqual(events, []string{"two", "one"}) {
		t.Fatalf("panic rollback events = %#v", events)
	}
}

func TestScopeCloseIsConcurrentAndContinuesAfterPanic(t *testing.T) {
	var mu sync.Mutex
	var events []string
	scope, err := OpenScope(ScopeModule{Name: "only", Start: func(module *ModuleScope) error {
		_ = module.OnDispose(func() { mu.Lock(); events = append(events, "first"); mu.Unlock() })
		return module.OnDispose(func() { mu.Lock(); events = append(events, "panic"); mu.Unlock(); panic("close") })
	}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); defer func() { _ = recover() }(); scope.Close() }()
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(events, []string{"panic", "first"}) {
		t.Fatalf("events = %#v", events)
	}
}

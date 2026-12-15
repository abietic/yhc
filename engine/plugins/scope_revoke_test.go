package plugins

import (
	"reflect"
	"sync"
	"testing"
)

func TestRevokeModuleKeepsRequiredOwners(t *testing.T) {
	var events []string
	acquire := func(m *ModuleScope) error {
		return m.OnDispose(func() { events = append(events, m.name) })
	}
	scope, err := OpenScope(
		ScopeModule{Name: "core", Start: acquire},
		ScopeModule{Name: "parent", Revocable: true, Start: acquire},
		ScopeModule{Name: "child", Revocable: true, Requires: []string{"parent"}, Start: acquire},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer scope.Close()
	for _, name := range []string{"core", "parent", "unknown", ""} {
		if err := scope.RevokeModule(name); err == nil || len(events) != 0 {
			t.Fatalf("unsafe revocation %s: %v, %v", name, err, events)
		}
	}
	for _, name := range []string{"child", "child", "parent"} {
		if err := scope.RevokeModule(name); err != nil {
			t.Fatal(err)
		}
	}
	scope.Close()
	if !reflect.DeepEqual(events, []string{"child", "parent", "core"}) {
		t.Fatal(events)
	}
}

func TestRevokeModuleConcurrentCloseAndPublication(t *testing.T) {
	var events []string
	entered, finish := make(chan struct{}), make(chan struct{})
	scope, err := OpenScope(
		ScopeModule{Name: "parent", Start: func(s *ModuleScope) error { return s.OnDispose(func() { events = append(events, "parent") }) }},
		ScopeModule{Name: "child", Revocable: true, Requires: []string{"parent"}, Start: func(s *ModuleScope) error {
			return s.OnDispose(func() { close(entered); <-finish; events = append(events, "child") })
		}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := scope.RevokeModule("child"); err != nil {
			t.Error(err)
		}
	})
	<-entered
	wg.Go(scope.Close)
	wg.Go(func() {
		if err := scope.RevokeModule("child"); err != nil {
			t.Error(err)
		}
	})
	wg.Go(func() {
		if err := scope.PublishSessionProject(SessionIdentity{SessionID: "next"}); err != nil {
			t.Error(err)
		}
	})
	close(finish)
	wg.Wait()
	if !reflect.DeepEqual(events, []string{"child", "parent"}) {
		t.Fatal(events)
	}
}

func TestRevokeModuleDrainsDisposersAfterPanic(t *testing.T) {
	var events []int
	scope, err := OpenScope(ScopeModule{Name: "faulty", Revocable: true, Start: func(s *ModuleScope) error {
		for i := range 3 {
			if err := s.OnDispose(func() {
				events = append(events, i)
				if i == 1 {
					panic("failed")
				}
			}); err != nil {
				return err
			}
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() != "failed" {
				t.Fatal("lost disposal panic")
			}
		}()
		_ = scope.RevokeModule("faulty")
	}()
	if err := scope.RevokeModule("faulty"); err != nil {
		t.Fatal(err)
	}
	scope.Close()
	if !reflect.DeepEqual(events, []int{2, 1, 0}) {
		t.Fatal(events)
	}
}

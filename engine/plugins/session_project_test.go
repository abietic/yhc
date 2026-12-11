package plugins

import (
	"errors"
	"slices"
	"sync"
	"testing"
)

func TestSessionProjectSwitchOrdersAndRetriesOwnedResources(t *testing.T) {
	var events []string
	failed := errors.New("cannot open B")
	failOnce := true
	var late *ModuleScope
	provider := ScopeModule{Name: "engine.session", Start: func(s *ModuleScope) error {
		return SessionIdentityService.Provide(s, func() SessionIdentity { return SessionIdentity{} })
	}}
	bind := func(name string, requires ...string) ScopeModule {
		return ScopeModule{Name: name, Requires: append([]string{"engine.session"}, requires...), Start: func(s *ModuleScope) error {
			late = s
			return OnSessionProject(s, func(id SessionIdentity) (func(), error) {
				label := name + "/" + id.CWD
				events = append(events, "open "+label)
				stop := func() { events = append(events, "close "+label) }
				if name == "child" && id.CWD == "B" && failOnce {
					failOnce = false
					return stop, failed
				}
				return stop, nil
			})
		}}
	}
	scope, err := OpenScope(bind("child", "parent"), bind("parent"), provider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scope.Close)
	if err := OnSessionProject(late, func(SessionIdentity) (func(), error) { return nil, nil }); err == nil {
		t.Fatal("late registration accepted")
	}
	publish := func(cwd string) error { return scope.PublishSessionProject(SessionIdentity{CWD: cwd}) }
	if err := publish("A"); err != nil {
		t.Fatal(err)
	}
	if err := publish("B"); !errors.Is(err, failed) {
		t.Fatalf("first B = %v", err)
	}
	if err := publish("B"); err != nil {
		t.Fatal(err)
	}
	scope.Close()
	if err := publish("C"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"open parent/A", "open child/A", "close child/A", "close parent/A", "open parent/B", "open child/B", "close child/B", "open child/B", "close child/B", "close parent/B"}; !slices.Equal(events, want) {
		t.Fatalf("project lifetime = %v, want %v", events, want)
	}
}

func TestSessionProjectCloseDuringAcquisition(t *testing.T) {
	entered, advance := make(chan struct{}), make(chan struct{})
	var starts, stops int
	scope, err := OpenScope(ScopeModule{Name: "engine.session", Start: func(s *ModuleScope) error {
		if err := SessionIdentityService.Provide(s, func() SessionIdentity { return SessionIdentity{} }); err != nil {
			return err
		}
		return OnSessionProject(s, func(SessionIdentity) (func(), error) {
			starts++
			close(entered)
			<-advance
			return func() { stops++ }, nil
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := scope.PublishSessionProject(SessionIdentity{}); err != nil {
			t.Error(err)
		}
	}()
	<-entered
	go func() { defer wg.Done(); scope.Close() }()
	close(advance)
	wg.Wait()
	if err := scope.PublishSessionProject(SessionIdentity{CWD: "later"}); err != nil {
		t.Fatal(err)
	}
	if starts != 1 || stops != 1 {
		t.Fatalf("starts=%d stops=%d", starts, stops)
	}
}

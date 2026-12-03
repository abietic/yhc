package plugins

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/abietic/yhc/engine/services"
)

const (
	BackgroundModule        = "yhc.background"
	PromptSuggestionsModule = "yhc.prompt-suggestions"
)

// PromptSuggestions serves synchronous requests. The caller owns cancellation.
type PromptSuggestions interface {
	IsEnabled() bool
	GenerateSuggestionResult(context.Context, []string, int) (services.PromptSuggestionResult, error)
}

// BackgroundEvents receives notifications while a session worker is active.
type BackgroundEvents interface {
	RecordToolCall([]string)
	RecordTurn([]string)
}

// BackgroundWorker owns one session's jobs. Stop cancels them and returns
// only after they have joined, including after a partially failed Start.
// Record methods must return promptly.
type BackgroundWorker interface {
	BackgroundEvents
	Start() error
	Stop()
}

// Factories return fresh, idle, non-nil implementations. Background resources
// are acquired in Start so that scope rollback can always call Stop.
type (
	PromptSuggestionsFactory func(services.PromptSuggestionModelFn) PromptSuggestions
	BackgroundFactory        func(services.BackgroundServicesConfig) BackgroundWorker
)

// ActivityInputs contains only admitted capabilities. Nil omits that activity.
type ActivityInputs struct {
	Suggest    services.PromptSuggestionModelFn
	Background *services.BackgroundServicesConfig
}

// SessionActivities holds one scope's selected factories and live instances.
// Rebinding and disposal serialize with event delivery. Never hold an engine
// lock while accessing this owner: stopping a worker may join a provider call.
type SessionActivities struct {
	mu             sync.RWMutex
	newSuggestions PromptSuggestionsFactory
	newBackground  BackgroundFactory
	suggestions    PromptSuggestions
	worker         BackgroundWorker
}

func (a *SessionActivities) Suggestions() PromptSuggestions {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.suggestions
}

func (a *SessionActivities) WithBackground(record func(BackgroundEvents)) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.worker != nil {
		record(a.worker)
	}
}

func (a *SessionActivities) bindSuggestions(model services.PromptSuggestionModelFn) error {
	a.suggestions = nil
	if a.newSuggestions != nil && model != nil {
		a.suggestions = a.newSuggestions(model)
		if a.suggestions == nil {
			return fmt.Errorf("prompt suggestions factory returned nil")
		}
	}
	return nil
}

func (a *SessionActivities) bindBackground(cfg *services.BackgroundServicesConfig) error {
	if a.worker != nil {
		worker := a.worker
		a.worker = nil
		worker.Stop()
	}
	if a.newBackground != nil && cfg != nil {
		a.worker = a.newBackground(*cfg)
		if a.worker == nil {
			return fmt.Errorf("background factory returned nil")
		}
		if err := a.worker.Start(); err != nil {
			worker := a.worker
			a.worker = nil
			worker.Stop()
			return fmt.Errorf("start background worker: %w", err)
		}
	}
	return nil
}

// Rebind drops the previous identity's instances and starts the admitted ones
// for the new identity. Disposed or disabled modules cannot be resurrected.
func (a *SessionActivities) Rebind(in ActivityInputs) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	suggestionsErr := a.bindSuggestions(in.Suggest)
	return errors.Join(suggestionsErr, a.bindBackground(in.Background))
}

type memoryWorker struct{ *services.BackgroundServices }

func (w memoryWorker) Start() error {
	w.BackgroundServices.Start()
	return nil
}

type activityModules struct {
	background, suggestions func(*ModuleScope) error
}

var sessionActivitiesService = NewScopeService[activityModules]("session activities")

// BindActivities supplies the selected factories to their scoped module
// owners. Each module registers its cleanup before constructing the service.
func (p *RuntimeProfile) BindActivities(scope *ModuleScope, a *SessionActivities, in ActivityInputs) error {
	return sessionActivitiesService.Provide(scope, activityModules{
		background: func(s *ModuleScope) error {
			if err := s.OnDispose(func() {
				a.mu.Lock()
				defer a.mu.Unlock()
				a.newBackground = nil
				_ = a.bindBackground(nil)
			}); err != nil {
				return err
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			a.newBackground = p.BackgroundProvider()
			return a.bindBackground(in.Background)
		},
		suggestions: func(s *ModuleScope) error {
			if err := s.OnDispose(func() {
				a.mu.Lock()
				defer a.mu.Unlock()
				a.newSuggestions, a.suggestions = nil, nil
			}); err != nil {
				return err
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			a.newSuggestions = p.PromptSuggestionsProvider()
			return a.bindSuggestions(in.Suggest)
		},
	})
}

// BindSessionActivities retains the callback adapter for existing Go hosts.
// New hosts use RuntimeProfile.BindActivities for per-session ownership.
func BindSessionActivities(scope *ModuleScope, startBackground, startSuggestions func()) error {
	return sessionActivitiesService.Provide(scope, activityModules{
		background:  func(*ModuleScope) error { startBackground(); return nil },
		suggestions: func(*ModuleScope) error { startSuggestions(); return nil },
	})
}

func builtinSessionActivities() []RuntimeModule {
	activity := func(name string, start func(activityModules, *ModuleScope) error) RuntimeModule {
		return RuntimeModule{Name: name, SessionRequires: []string{"engine.activities"}, Session: func(scope *ModuleScope) error {
			host, err := sessionActivitiesService.Get(scope)
			if err != nil {
				return err
			}
			return start(host, scope)
		}}
	}
	return []RuntimeModule{
		activity(PromptSuggestionsModule, func(host activityModules, s *ModuleScope) error { return host.suggestions(s) }),
		activity(BackgroundModule, func(host activityModules, s *ModuleScope) error { return host.background(s) }),
	}
}

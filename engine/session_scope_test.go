package engine

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

type sessionScopeObservation struct {
	identity plugins.SessionIdentity
	tools    *tools.Registry
	commands *commands.Registry
	hooks    *hooks.Executor
}

type sessionScopeRecorder struct {
	mu           sync.Mutex
	observations []sessionScopeObservation
	events       []string
	fail         error
}

func (r *sessionScopeRecorder) session(scope *plugins.ModuleScope) error {
	identity, err := plugins.SessionIdentityService.Get(scope)
	if err != nil {
		return err
	}
	tools, err := plugins.SessionToolsService.Get(scope)
	if err != nil {
		return err
	}
	commands, err := plugins.SessionCommandsService.Get(scope)
	if err != nil {
		return err
	}
	hooks, err := plugins.SessionHooksService.Get(scope)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.observations = append(r.observations, sessionScopeObservation{
		identity: identity(),
		tools:    tools,
		commands: commands,
		hooks:    hooks,
	})
	r.events = append(r.events, "start:"+identity().SessionID)
	r.mu.Unlock()
	if err := scope.OnDispose(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.events = append(r.events, "stop:"+identity().SessionID)
	}); err != nil {
		return err
	}
	return r.fail
}

func (r *sessionScopeRecorder) snapshot() ([]sessionScopeObservation, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sessionScopeObservation(nil), r.observations...), append([]string(nil), r.events...)
}

func sessionScopeProfile(t *testing.T, recorder *sessionScopeRecorder) *plugins.RuntimeProfile {
	t.Helper()
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name: "test.session.scope",
		SessionRequires: []string{
			"engine.session",
			"engine.tools",
			"engine.commands",
			"engine.hooks",
		},
		Session: recorder.session,
	})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestOpenQueryEngineScopesPluginResourcesPerSession(t *testing.T) {
	recorder := &sessionScopeRecorder{}
	profile := sessionScopeProfile(t, recorder)
	root := t.TempDir()

	first, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		ToolRegistry:   profile.Factories().NewTools(),
		SessionID:      "scope-first",
		ThreadID:       "scope-first",
		CWD:            root,
		TranscriptDir:  filepath.Join(root, "transcripts"),
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		ToolRegistry:   profile.Factories().NewTools(),
		SessionID:      "scope-second",
		ThreadID:       "scope-second",
		CWD:            root,
		TranscriptDir:  filepath.Join(root, "transcripts"),
	})
	if err != nil {
		first.Close()
		t.Fatal(err)
	}
	observations, events := recorder.snapshot()
	if len(observations) != 2 || len(events) != 2 {
		first.Close()
		second.Close()
		t.Fatalf("session module observations=%d events=%v", len(observations), events)
	}
	if observations[0].identity.SessionID != "scope-first" || observations[1].identity.SessionID != "scope-second" {
		first.Close()
		second.Close()
		t.Fatalf("session identities = %#v", observations)
	}
	if observations[0].tools == observations[1].tools || observations[0].commands == observations[1].commands || observations[0].hooks == observations[1].hooks {
		first.Close()
		second.Close()
		t.Fatalf("session modules received shared runtime resources: %#v", observations)
	}
	first.Close()
	first.Close()
	second.Close()
	_, events = recorder.snapshot()
	if want := []string{"start:scope-first", "start:scope-second", "stop:scope-first", "stop:scope-second"}; !slices.Equal(events, want) {
		t.Fatalf("scope lifecycle = %v, want %v", events, want)
	}
}

func TestOpenQueryEngineRollsBackFailedSessionModuleWithoutCheckpoint(t *testing.T) {
	recorder := &sessionScopeRecorder{fail: errors.New("session activation failed")}
	profile := sessionScopeProfile(t, recorder)
	root := t.TempDir()
	_, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "scope-failure",
		ThreadID:       "scope-failure",
		CWD:            root,
		TranscriptDir:  filepath.Join(root, "transcripts"),
	})
	if !errors.Is(err, recorder.fail) {
		t.Fatalf("open error = %v, want session failure", err)
	}
	_, events := recorder.snapshot()
	if want := []string{"start:scope-failure", "stop:scope-failure"}; !slices.Equal(events, want) {
		t.Fatalf("failed scope lifecycle = %v, want %v", events, want)
	}
	if _, statErr := os.Stat(filepath.Join(root, "transcripts", "scope-failure.jsonl")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("failed session persisted a checkpoint: %v", statErr)
	}
}

func TestDisabledSessionModuleHasNoSideEffects(t *testing.T) {
	recorder := &sessionScopeRecorder{}
	profile := sessionScopeProfile(t, recorder)
	profile, err := profile.WithModules(map[string]bool{"test.session.scope": false})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "scope-disabled",
		ThreadID:       "scope-disabled",
		CWD:            root,
		TranscriptDir:  filepath.Join(root, "transcripts"),
	})
	if err != nil {
		t.Fatal(err)
	}
	engine.Close()
	observations, events := recorder.snapshot()
	if len(observations) != 0 || len(events) != 0 {
		t.Fatalf("disabled session module ran: observations=%v events=%v", observations, events)
	}
}

func TestOpenQueryEngineClosesSessionModulesInReverseActivationOrder(t *testing.T) {
	var mu sync.Mutex
	var events []string
	record := func(event string) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, event)
	}
	profile, err := plugins.NewRuntimeProfile(
		plugins.RuntimeModule{
			Name: "test.session.first",
			Session: func(scope *plugins.ModuleScope) error {
				record("start:first")
				return scope.OnDispose(func() { record("stop:first") })
			},
		},
		plugins.RuntimeModule{
			Name:     "test.session.second",
			Requires: []string{"test.session.first"},
			Session: func(scope *plugins.ModuleScope) error {
				record("start:second")
				return scope.OnDispose(func() { record("stop:second") })
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	engine, err := OpenQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "scope-order",
		ThreadID:       "scope-order",
		CWD:            root,
		TranscriptDir:  filepath.Join(root, "transcripts"),
	})
	if err != nil {
		t.Fatal(err)
	}
	engine.Close()
	engine.Close()
	mu.Lock()
	got := append([]string(nil), events...)
	mu.Unlock()
	if want := []string{"start:first", "start:second", "stop:second", "stop:first"}; !slices.Equal(got, want) {
		t.Fatalf("scope close order = %v, want %v", got, want)
	}
}

func TestAdministrationAndInspectionHostsSkipSessionModules(t *testing.T) {
	recorder := &sessionScopeRecorder{}
	profile := sessionScopeProfile(t, recorder)
	root := t.TempDir()
	administration := NewSessionAdministrationEngine(SessionAdministrationConfig{
		RuntimeProfile: profile,
		CWD:            root,
		TranscriptDir:  filepath.Join(root, "transcripts"),
	})
	inspection := NewInspectionAdministrationEngine(InspectionAdministrationConfig{
		RuntimeProfile: profile,
		CWD:            root,
		TranscriptDir:  filepath.Join(root, "transcripts"),
	})
	administration.Close()
	inspection.Close()
	observations, events := recorder.snapshot()
	if len(observations) != 0 || len(events) != 0 {
		t.Fatalf("read-only hosts started session module: observations=%v events=%v", observations, events)
	}
}

func TestRestoreStagingStartsSessionModuleOnceAfterCommit(t *testing.T) {
	recorder := &sessionScopeRecorder{}
	profile := sessionScopeProfile(t, recorder)
	transcriptDir := t.TempDir()
	const restoredSessionID = "scope-restored"
	writeP234aRestoreSource(t, transcriptDir, restoredSessionID, t.TempDir())
	config := p234aEngineConfig(t, transcriptDir, "scope-staging-host")
	config.RuntimeProfile = profile
	engine := NewRestoreStagingQueryEngine(config)
	if observations, events := recorder.snapshot(); len(observations) != 0 || len(events) != 0 {
		engine.Close()
		t.Fatalf("staging construction started module: observations=%v events=%v", observations, events)
	}
	if _, err := engine.ResumeSession(t.Context(), restoredSessionID); err != nil {
		engine.Close()
		t.Fatal(err)
	}
	if observations, events := recorder.snapshot(); len(observations) != 0 || len(events) != 0 {
		engine.Close()
		t.Fatalf("staging resume started module before commit: observations=%v events=%v", observations, events)
	}
	if err := engine.CommitRestoreStaging(); err != nil {
		engine.Close()
		t.Fatal(err)
	}
	if err := engine.CommitRestoreStaging(); err != nil {
		engine.Close()
		t.Fatal(err)
	}
	engine.Close()
	observations, events := recorder.snapshot()
	if len(observations) != 1 || observations[0].identity.SessionID != restoredSessionID {
		t.Fatalf("committed staged session observations = %#v", observations)
	}
	if want := []string{"start:scope-restored", "stop:scope-restored"}; !slices.Equal(events, want) {
		t.Fatalf("staged session lifecycle = %v, want %v", events, want)
	}
}

func TestConfiguredActivitiesStayDisabledOnRebind(t *testing.T) {
	var defaults *plugins.RuntimeProfile
	profile, err := defaults.WithModules(map[string]bool{plugins.BackgroundModule: false, plugins.PromptSuggestionsModule: false})
	if err != nil {
		t.Fatal(err)
	}
	e, err := OpenQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir(), EnablePromptSuggestions: true, EnableLongSessionServices: true, ChatModel: &promptSuggestionProbeModel{}, CommandEntrypoint: commands.EntrypointTUI, RuntimeProfile: profile})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	if err := e.activities.Rebind(e.sessionActivityInputs()); err != nil {
		t.Fatal(err)
	}
	if hasSessionBackground(e) || e.activities.Suggestions() != nil || e.LongSessionServicesEnabled() {
		t.Fatal("disabled activity started")
	}
}

func TestSessionDisposerPanicStillFinishesCheckpoint(t *testing.T) {
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "broken-release", Session: func(scope *plugins.ModuleScope) error {
		return scope.OnDispose(func() { panic("disposer failed") })
	}})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	e, err := OpenQueryEngine(QueryEngineConfig{RuntimeProfile: profile, CWD: root, TranscriptDir: root, SessionID: "release-panic"})
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if got := recover(); got != "disposer failed" {
				t.Fatalf("cleanup panic = %v", got)
			}
		}()
		e.Close()
	}()
	select {
	case <-e.asyncHookDone:
	default:
		t.Fatal("hooks were not drained")
	}
	if _, err := os.Stat(e.transcript.Path()); err != nil {
		t.Fatalf("final checkpoint: %v", err)
	}
	e.Close()
}

func hasSessionBackground(e *QueryEngine) bool {
	active := false
	e.activities.WithBackground(func(plugins.BackgroundEvents) { active = true })
	return active
}

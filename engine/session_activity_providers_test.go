package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/services"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

type sessionActivitySuggestionProbe struct {
	created atomic.Int64
	calls   atomic.Int64
}

func (p *sessionActivitySuggestionProbe) new(services.PromptSuggestionModelFn) plugins.PromptSuggestions {
	p.created.Add(1)
	return &sessionActivitySuggestion{probe: p}
}

type sessionActivitySuggestion struct {
	probe *sessionActivitySuggestionProbe
}

func (*sessionActivitySuggestion) IsEnabled() bool { return true }

func (s *sessionActivitySuggestion) GenerateSuggestionResult(
	context.Context,
	[]string,
	int,
) (services.PromptSuggestionResult, error) {
	s.probe.calls.Add(1)
	return services.PromptSuggestionResult{Status: services.PromptSuggestionAvailable, Suggestion: "module suggestion"}, nil
}

type sessionActivityBackgroundProbe struct {
	created  atomic.Int64
	started  atomic.Int64
	stopped  atomic.Int64
	opened   []string // sequential factory calls in these tests
	onStop   func()
	startErr error
}

func (p *sessionActivityBackgroundProbe) new(cfg services.BackgroundServicesConfig) plugins.BackgroundWorker {
	p.created.Add(1)
	p.opened = append(p.opened, cfg.MemoryDir)
	return &sessionActivityBackground{probe: p}
}

type sessionActivityBackground struct {
	probe *sessionActivityBackgroundProbe
}

func (s *sessionActivityBackground) Start() error { s.probe.started.Add(1); return s.probe.startErr }

func (s *sessionActivityBackground) Stop() {
	s.probe.stopped.Add(1)
	if s.probe.onStop != nil {
		s.probe.onStop()
	}
}
func (*sessionActivityBackground) RecordToolCall([]string) {}
func (*sessionActivityBackground) RecordTurn([]string)     {}

func sessionActivityProfile(
	t *testing.T,
	suggestions *sessionActivitySuggestionProbe,
	background *sessionActivityBackgroundProbe,
	extra ...plugins.RuntimeModule,
) *plugins.RuntimeProfile {
	t.Helper()
	modules := []plugins.RuntimeModule{
		plugins.NewPromptSuggestionsModule("test.activity-suggestions", suggestions.new),
		plugins.NewBackgroundModule("test.activity-background", background.new),
	}
	modules = append(modules, extra...)
	profile, err := plugins.NewRuntimeProfile(modules...)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"plugin_profile":{"version":1,"core":{"promptSuggestions":"test.activity-suggestions","background":"test.activity-background"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	selection, err := plugins.ReadSelection(path)
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.CommandProfile(path, selection)
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func sessionActivityConfig(
	t *testing.T,
	profile *plugins.RuntimeProfile,
	entrypoint commands.Entrypoint,
) QueryEngineConfig {
	t.Helper()
	return QueryEngineConfig{
		SessionID:                 "session-activities",
		ThreadID:                  "session-activities",
		CWD:                       t.TempDir(),
		TranscriptDir:             t.TempDir(),
		ChatModel:                 &promptSuggestionProbeModel{result: "unused"},
		Model:                     "test-model",
		RuntimeProfile:            profile,
		CommandEntrypoint:         entrypoint,
		EnablePromptSuggestions:   true,
		EnableLongSessionServices: true,
	}
}

func TestSessionActivityProvidersUseSelectedSuggestionForInteractiveEntrypoints(t *testing.T) {
	for _, entrypoint := range []commands.Entrypoint{commands.EntrypointTUI, commands.EntrypointAppServer} {
		t.Run(string(entrypoint), func(t *testing.T) {
			suggestions := &sessionActivitySuggestionProbe{}
			background := &sessionActivityBackgroundProbe{}
			eng := NewQueryEngine(sessionActivityConfig(t, sessionActivityProfile(t, suggestions, background), entrypoint))
			t.Cleanup(eng.Close)
			eng.SetResumedMessages([]*schema.Message{
				{Role: schema.User, Content: "first"},
				{Role: schema.Assistant, Content: "second"},
				{Role: schema.User, Content: "third"},
				{Role: schema.Assistant, Content: "fourth"},
			})

			result, err := eng.GeneratePromptSuggestionResult(t.Context())
			if err != nil || result.Suggestion != "module suggestion" || suggestions.created.Load() != 1 || suggestions.calls.Load() != 1 {
				t.Fatalf("result=%#v err=%v created=%d calls=%d", result, err, suggestions.created.Load(), suggestions.calls.Load())
			}
		})
	}
}

func TestSessionActivityProvidersSkipIneligibleHosts(t *testing.T) {
	for _, test := range []struct {
		name   string
		config func(QueryEngineConfig) QueryEngineConfig
		opts   queryEngineConstructionOptions
	}{
		{"disabled", func(c QueryEngineConfig) QueryEngineConfig {
			c.EnablePromptSuggestions = false
			c.EnableLongSessionServices = false
			return c
		}, queryEngineConstructionOptions{}},
		{"child", func(c QueryEngineConfig) QueryEngineConfig { c.AgentID = "child"; return c }, queryEngineConstructionOptions{}},
		{"foreground child", func(c QueryEngineConfig) QueryEngineConfig { return c }, queryEngineConstructionOptions{foregroundChild: true}},
		{"administration", func(c QueryEngineConfig) QueryEngineConfig { return c }, queryEngineConstructionOptions{administration: true}},
		{"restore staging", func(c QueryEngineConfig) QueryEngineConfig { return c }, queryEngineConstructionOptions{restoreStaging: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			suggestions := &sessionActivitySuggestionProbe{}
			background := &sessionActivityBackgroundProbe{}
			config := test.config(sessionActivityConfig(t, sessionActivityProfile(t, suggestions, background), commands.EntrypointTUI))
			eng, err := openQueryEngineWithOptions(config, test.opts)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(eng.Close)
			if suggestions.created.Load() != 0 || background.created.Load() != 0 {
				t.Fatalf("ineligible host constructed suggestions=%d background=%d", suggestions.created.Load(), background.created.Load())
			}
		})
	}
}

func TestSessionActivityBackgroundProvidersArePerSessionAndRollback(t *testing.T) {
	suggestions := &sessionActivitySuggestionProbe{}
	background := &sessionActivityBackgroundProbe{}
	profile := sessionActivityProfile(t, suggestions, background)
	first := NewQueryEngine(sessionActivityConfig(t, profile, commands.EntrypointTUI))
	second := NewQueryEngine(sessionActivityConfig(t, profile, commands.EntrypointTUI))
	first.Close()
	second.Close()
	if background.created.Load() != 2 || background.started.Load() != 2 || background.stopped.Load() != 2 {
		t.Fatalf("separate sessions background lifecycle created=%d started=%d stopped=%d", background.created.Load(), background.started.Load(), background.stopped.Load())
	}

	startErr := errors.New("background start failed")
	failing := &sessionActivityBackgroundProbe{startErr: startErr}
	_, err := OpenQueryEngine(sessionActivityConfig(t, sessionActivityProfile(t, suggestions, failing), commands.EntrypointTUI))
	if !errors.Is(err, startErr) || failing.stopped.Load() != 1 {
		t.Fatalf("partially started worker: err=%v stops=%d", err, failing.stopped.Load())
	}

	rollbackSuggestions := &sessionActivitySuggestionProbe{}
	rollbackBackground := &sessionActivityBackgroundProbe{}
	rollbackProfile := sessionActivityProfile(t, rollbackSuggestions, rollbackBackground, plugins.RuntimeModule{
		Name:     "test.activity-start-failure",
		Requires: []string{plugins.BackgroundModule},
		Session: func(*plugins.ModuleScope) error {
			return errors.New("fail after background activity startup")
		},
	})
	_, err = OpenQueryEngine(sessionActivityConfig(t, rollbackProfile, commands.EntrypointTUI))
	if err == nil || rollbackBackground.started.Load() != 1 || rollbackBackground.stopped.Load() != 1 {
		t.Fatalf("startup error=%v started=%d stopped=%d", err, rollbackBackground.started.Load(), rollbackBackground.stopped.Load())
	}
}

func TestSessionActivitySelectedProvidersFollowResumeIdentity(t *testing.T) {
	for _, staged := range []bool{true, false} {
		name := "ordinary"
		if staged {
			name = "staged"
		}
		t.Run(name, func(t *testing.T) {
			suggestions := &sessionActivitySuggestionProbe{}
			background := &sessionActivityBackgroundProbe{}
			reject := staged
			profile := sessionActivityProfile(t, suggestions, background, plugins.RuntimeModule{
				Name: "test.activity-admission", Requires: []string{plugins.BackgroundModule},
				Session: func(*plugins.ModuleScope) error {
					if reject {
						return errors.New("reject first staged commit")
					}
					return nil
				},
			})
			cfg := sessionActivityConfig(t, profile, commands.EntrypointAppServer)
			const target = "restored-activities"
			writeP234aRestoreSource(t, cfg.TranscriptDir, target, cfg.CWD)
			eng := newQueryEngineWithOptions(cfg, queryEngineConstructionOptions{restoreStaging: staged})
			t.Cleanup(eng.Close)
			if _, err := eng.ResumeSession(t.Context(), target); err != nil {
				t.Fatal(err)
			}
			restoredDir, err := filepath.EvalSymlinks(cfg.TranscriptDir)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{filepath.Join(restoredDir, target)}
			if staged {
				if err := eng.CommitRestoreStaging(); err == nil {
					t.Fatal("staged commit accepted a rejected module")
				}
				if suggestions.created.Load() != 0 || background.created.Load() != 0 {
					t.Fatal("rejected staged activation started activities")
				}
				reject = false
				for range 2 {
					if err := eng.CommitRestoreStaging(); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				want = append([]string{filepath.Join(cfg.TranscriptDir, cfg.SessionID)}, want...)
			}
			if !slices.Equal(background.opened, want) || background.stopped.Load() != int64(len(want)-1) || suggestions.created.Load() != int64(len(want)) {
				t.Fatalf("after resume opened=%v stopped=%d suggestions=%d", background.opened, background.stopped.Load(), suggestions.created.Load())
			}
			result, err := eng.GeneratePromptSuggestionResult(t.Context())
			if err != nil || result.Suggestion != "module suggestion" {
				t.Fatalf("resumed suggestion=%+v err=%v", result, err)
			}
			eng.Close()
			if background.stopped.Load() != int64(len(want)) {
				t.Fatalf("closed %d of %d workers", background.stopped.Load(), len(want))
			}
		})
	}
}

func TestSessionActivityCloseDrainsBeforeCheckpoint(t *testing.T) {
	suggestions := &sessionActivitySuggestionProbe{}
	background := &sessionActivityBackgroundProbe{}
	cfg := sessionActivityConfig(t, sessionActivityProfile(t, suggestions, background), commands.EntrypointTUI)
	eng := NewQueryEngine(cfg)
	path := eng.transcript.Path()
	background.onStop = func() {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("checkpoint already present during worker shutdown: %v", err)
		}
	}
	eng.Close()
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 || background.stopped.Load() != 1 {
		t.Fatalf("close checkpoint=%v err=%v stops=%d", info, err, background.stopped.Load())
	}
}

// Once a durable owner has committed, activation is retry-only. Closing an
// incomplete attempt must neither sync the preview nor restart its worker.
func TestSessionActivityCloseAfterFailedActivation(t *testing.T) {
	failure := errors.New("worker start failed")
	bg := &sessionActivityBackgroundProbe{startErr: failure}
	profile := sessionActivityProfile(t, &sessionActivitySuggestionProbe{}, bg)
	cfg := sessionActivityConfig(t, profile, commands.EntrypointAppServer)
	const target = "failed-activation"
	writeP234aRestoreSource(t, cfg.TranscriptDir, target, cfg.CWD)
	eng := NewRestoreStagingQueryEngine(cfg)
	t.Cleanup(eng.Close)
	if _, err := eng.ResumeSession(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	if err := eng.CommitRestoreStaging(); !errors.Is(err, failure) {
		t.Fatalf("commit = %v", err)
	}
	if err := eng.AbortRestoreStaging(); !errors.Is(err, ErrRestoreStagingTransition) {
		t.Fatalf("abort during incomplete commit = %v", err)
	}
	path := filepath.Join(cfg.TranscriptDir, target+".jsonl")
	before := readP234aTranscript(t, path)
	bg.startErr = nil
	eng.Close()
	eng.Close()
	if err := eng.CommitRestoreStaging(); !errors.Is(err, ErrRestoreStagingTransition) {
		t.Fatalf("commit after close = %v", err)
	}
	if err := eng.PrepareRestoreSessionMCP(t.Context(), []tools.SessionMCPServer{{}}); !errors.Is(err, ErrRestoreStagingTransition) {
		t.Fatalf("prepare MCP after close = %v", err)
	}
	if err := eng.AbortRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if bg.started.Load() != 1 || bg.stopped.Load() != 1 || hasSessionBackground(eng) {
		t.Fatalf("worker starts=%d stops=%d", bg.started.Load(), bg.stopped.Load())
	}
	if !bytes.Equal(before, readP234aTranscript(t, path)) {
		t.Fatal("close rewrote an incompletely activated session")
	}
}

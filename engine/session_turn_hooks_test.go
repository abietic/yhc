package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestProjectTurnSubscriptionsFollowRealSubmissions(t *testing.T) {
	dir, cwd := t.TempDir(), t.TempDir()
	writeP234aRestoreSource(t, dir, "target", cwd)
	target := session.SessionInfo{SessionID: "target", TranscriptDir: dir, CWD: cwd}
	var reports []string
	var submissions []string
	var revoke func()
	module := func(name string, subscribe func(*hooks.Executor, plugins.SessionIdentity) func()) plugins.RuntimeModule {
		return plugins.RuntimeModule{Name: name, SessionRequires: []string{"engine.session", "engine.hooks"}, Session: func(s *plugins.ModuleScope) error {
			h, err := plugins.SessionHooksService.Get(s)
			if err != nil {
				return err
			}
			return plugins.OnSessionProject(s, func(id plugins.SessionIdentity) (func(), error) {
				return subscribe(h, id), nil
			})
		}}
	}
	observer := module("test.replies", func(h *hooks.Executor, id plugins.SessionIdentity) func() {
		return h.SubscribeTurnEnd(func(_ context.Context, n int, reply string) {
			reports = append(reports, fmt.Sprintf("%s:%d:%s", id.SessionID, n, reply))
		})
	})
	annotator := module("test.annotations", func(h *hooks.Executor, id plugins.SessionIdentity) func() {
		stopSubmit := h.SubscribeUserPromptSubmit(func(_ context.Context, prompt string) *hooks.UserPromptSubmitHookResult {
			submissions = append(submissions, id.SessionID+"/"+prompt)
			return nil
		})
		stopStart := h.SubscribeTurnStart(func(_ context.Context, n int, prompt string) *hooks.TurnStartHookResult {
			return &hooks.TurnStartHookResult{Attachments: []*schema.Message{{Role: schema.System, Content: fmt.Sprintf("annotation:%s:%d:%s", id.SessionID, n, prompt)}}}
		})
		stopEnd := h.SubscribeTurnEnd(func(_ context.Context, n int, reply string) {
			reports = append(reports, fmt.Sprintf("annotation:%s:%d:%s", id.SessionID, n, reply))
		})
		revoke = func() {
			stopEnd()
			stopStart()
			stopSubmit()
		}
		return revoke
	})
	profile, err := plugins.NewRuntimeProfile(observer, annotator)
	if err != nil {
		t.Fatal(err)
	}
	var lastInput []*schema.Message
	config := func(id string) QueryEngineConfig {
		c := p234aEngineConfig(t, dir, id)
		c.RuntimeProfile = profile
		c.HookExecutor = hooks.NewExecutor()
		// A failing registration must not prevent the later project callbacks or
		// the terminal event. The independent unit test checks removal in isolation.
		if id == "source" {
			c.HookExecutor.RegisterTurnStart(func(context.Context, int, string) *hooks.TurnStartHookResult { panic("bad start") })
			c.HookExecutor.RegisterTurnEnd(func(context.Context, int, string) { panic("bad end") })
		}
		c.ChatModel = &funcModel{fn: func(_ context.Context, input []*schema.Message, _ ...model.Option) (*schema.Message, error) {
			lastInput = slices.Clone(input)
			return &schema.Message{Role: schema.Assistant, Content: "reply"}, nil
		}}
		return c
	}
	active, err := OpenQueryEngine(config("source"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(active.Close)
	run := func(e *QueryEngine, prompt, annotation, report string) {
		t.Helper()
		reports = nil
		lastInput = nil
		events, _ := e.SubmitMessage(t.Context(), prompt)
		evts := drainEngineEvents(t, events)
		if !slices.ContainsFunc(evts, func(ev QueryEvent) bool {
			return ev.TerminalInfo != nil && ev.TerminalInfo.Reason == TerminalCompleted
		}) {
			t.Fatalf("missing completed terminal: %v", evts)
		}
		wantReports := []string{report}
		if annotation != "" {
			wantReports = append(wantReports, "annotation:"+report)
		}
		if len(lastInput) == 0 || !slices.Equal(reports, wantReports) {
			t.Fatalf("reports=%v events=%v", reports, evts)
		}
		var annotations []string
		for _, event := range evts {
			if m := event.AttachmentMessage; m != nil && strings.HasPrefix(m.Content, "annotation:") {
				annotations = append(annotations, m.Content)
			}
		}
		if annotation == "" {
			if len(annotations) != 0 {
				t.Fatalf("revoked callback produced %v", annotations)
			}
		} else if !slices.Equal(annotations, []string{annotation}) || !slices.ContainsFunc(lastInput, func(m *schema.Message) bool { return m != nil && strings.Contains(m.Content, annotation) }) {
			t.Fatalf("expected one delivered attachment %q, got %v, model input %v", annotation, annotations, lastInput)
		}
	}
	run(active, "one", "annotation:source:1:one", "source:1:reply")
	revoke()
	run(active, "two", "", "source:2:reply")
	staged := NewRestoreStagingQueryEngine(config("staged"))
	t.Cleanup(staged.Close)
	if _, err := staged.ResumeSessionInfo(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	if err := staged.AbortRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	if staged.config.HookExecutor.HasWorkspaceMutationHooks() {
		t.Fatal("aborted staging retained a turn subscription")
	}
	run(active, "three", "", "source:3:reply")
	if _, err := active.ResumeSessionInfo(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	run(active, "after", "annotation:target:1:after", "target:1:reply")
	active.Close()
	reports = nil
	active.config.HookExecutor.ExecuteUserPromptSubmit(t.Context(), "closed")
	if !slices.Equal(submissions, []string{"source/one", "target/after"}) {
		t.Fatalf("prompt listener ownership: %v", submissions)
	}
	active.config.HookExecutor.ExecuteTurnEnd(t.Context(), 1, "closed")
	if len(reports) != 0 {
		t.Fatalf("closed scope reported %v", reports)
	}
}

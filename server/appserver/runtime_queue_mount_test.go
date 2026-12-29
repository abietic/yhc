package appserver

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/mcp"
)

// Keep the real session admission and MCP dispatch, but stop the model at
// submission so a manual-control transition can occur before its first tool.
type mountTurnEngine struct {
	*queueSessionEngine
	sessionGoalController
	goal      bool
	submitted chan context.Context
}

func (e *mountTurnEngine) GoalCommandAvailability() (bool, string)     { return e.goal, "" }
func (e *mountTurnEngine) SubscribeGoalContinuations() <-chan struct{} { return nil }
func (e *mountTurnEngine) ClaimNextGoalContinuation() (engine.RuntimeItem, bool, error) {
	if !e.goal {
		return engine.RuntimeItem{}, false, nil
	}
	e.goal = false
	return engine.RuntimeItem{ID: "continuation", Kind: engine.RuntimeItemGoalContinuation}, true, nil
}

func (e *mountTurnEngine) SubmitGoalContinuation(ctx context.Context, item engine.RuntimeItem) (<-chan engine.QueryEvent, engine.Terminal) {
	return e.SubmitRuntimeItem(ctx, item)
}

func (e *mountTurnEngine) SubmitRuntimeItem(ctx context.Context, item engine.RuntimeItem) (<-chan engine.QueryEvent, engine.Terminal) {
	e.submitted <- ctx
	return e.queueSessionEngine.SubmitRuntimeItem(ctx, item)
}

func (e *mountTurnEngine) SubmitMessage(ctx context.Context, prompt string) (<-chan engine.QueryEvent, engine.Terminal) {
	e.submitted <- ctx
	return e.queueSessionEngine.SubmitMessage(ctx, prompt)
}

func newMountTurn(t *testing.T, source string) (*session, *mountTurnEngine) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	e := &mountTurnEngine{goal: source == "goal", submitted: make(chan context.Context, 1)}
	s, err := newSession(t.Context(), func(_ context.Context, options EngineOptions) (SessionEngine, error) {
		e.queueSessionEngine = newQueueSessionEngine(options)
		return e, nil
	}, nil, "mount-test", CreateSessionRequest{CWD: t.TempDir()}, nil, defaultEventBuffer, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.close(ctx); err != nil {
			t.Error(err)
		}
	})
	if source == "queue" {
		if _, err := e.EnqueueUserInputWithID("11111111-1111-4111-8111-111111111111", engine.UserTurnInput{Prompt: "next", Display: "next"}); err != nil {
			t.Fatal(err)
		}
	}
	return s, e
}

func (e *mountTurnEngine) awaitTurn(t *testing.T) context.Context {
	t.Helper()
	select {
	case ctx := <-e.submitted:
		return ctx
	case <-time.After(3 * time.Second):
		t.Fatal("turn was never submitted")
		return nil
	}
}

func TestTurnControlAfterManualReturn(t *testing.T) {
	h := newCapabilityHost(t)
	installCapabilityPeers(t, h)
	for _, source := range []string{"direct", "queue", "goal"} {
		t.Run(source, func(t *testing.T) {
			s, e := newMountTurn(t, source)
			connect := func(side string) *capabilityMount {
				t.Helper()
				gate := mcp.NewToolCallGate("observe")
				mount := &capabilityMount{done: make(chan struct{}), gate: gate, control: &controlDirectory{released: true}}
				close(mount.done)
				name := source + "-" + side
				cfg := &mcp.ServerConfig{
					Name: name, Type: "stdio", Command: h.server.desktopBrowser.Node,
					Args: []string{h.server.desktopBrowser.Preview}, ToolGate: gate,
				}
				if err := h.manager.ConnectServer(t.Context(), name, cfg); err != nil {
					t.Fatal(err)
				}
				mount.serverName = name
				return mount
			}
			s.computerUse = connect("computer")
			s.browserUse = connect("browser")
			if source == "direct" {
				if _, err := s.startTurn(StartTurnRequest{Prompt: "read"}); err != nil {
					t.Fatal(err)
				}
			} else {
				s.tryStartNextRuntimeItem()
			}
			old := e.awaitTurn(t)
			observe := func(ctx context.Context, target *capabilityMount) error {
				_, err := h.manager.CallServerTool(ctx, target.serverName, "observe", map[string]any{})
				return err
			}
			for _, target := range []*capabilityMount{s.computerUse, s.browserUse} {
				// A handoff on the first mount must not invalidate the second.
				if err := observe(old, target); err != nil {
					t.Fatal(err)
				}
				gate := target.gate
				if err := gate.Transition("pause", 0); err != nil {
					t.Fatal(err)
				}
				if err := observe(old, target); err == nil {
					t.Fatal("observation while paused")
				}
				if err := gate.Transition("resume", 1); err != nil {
					t.Fatal(err)
				}
				if err := observe(gate.BindContext(t.Context()), target); err != nil {
					t.Fatal(err)
				}
				if err := observe(old, target); err == nil || !strings.Contains(err.Error(), "earlier manual-control epoch") {
					t.Fatalf("old %s observation after manual return: %v", target.serverName, err)
				}
			}
		})
	}
}

func TestPendingMountDefersRuntimeClaim(t *testing.T) {
	for _, source := range []string{"queue", "goal"} {
		t.Run(source, func(t *testing.T) {
			s, e := newMountTurn(t, source)
			mount := &capabilityMount{done: make(chan struct{}), control: &controlDirectory{released: true}}
			if source == "queue" {
				s.browserUse = mount
			} else {
				s.computerUse = mount
			}
			s.tryStartNextRuntimeItem()
			if s.summary().ActiveTurnID != "" {
				t.Fatal("claimed work while connecting")
			}
			close(mount.done)
			s.tryStartNextRuntimeItem()
			e.awaitTurn(t)
		})
	}
}

func TestCapabilitySetupWakesRuntimeQueue(t *testing.T) {
	h := newCapabilityHost(t)
	// The Chrome stdio handshake also runs on Windows, where local preview is unavailable.
	project := t.TempDir()
	h.server.desktopBrowser.Npx = writeChromeHandoffPeer(t, project)
	s := h.server.sessions["owned-session"]
	s.runtimeWake = make(chan struct{}, 1)
	mount := h.call("owned-session", "browser-use", "POST", chatBrowserRequest{Kind: "chrome", Profile: filepath.Join(project, "Default")}, 202)
	defer h.call("owned-session", "browser-use", "DELETE", chatBrowserRequest{ID: mount.ID}, 200)
	select {
	case <-s.runtimeWake:
		if _, ready := s.browserUse.turnGate(); !ready {
			t.Fatal("woke queue before handshake finished")
		}
		if !s.browserUse.connected {
			t.Fatal("Chrome handshake failed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no wake after handshake")
	}
}

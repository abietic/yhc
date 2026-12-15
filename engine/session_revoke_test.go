package engine

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func TestRevokeSessionModule(t *testing.T) {
	dir, cwd := t.TempDir(), t.TempDir()
	writeP234aRestoreSource(t, dir, "next", cwd)
	var events []string
	var e *QueryEngine
	observer := plugins.RuntimeModule{Name: "test.turns", SessionRevocable: true, SessionRequires: []string{"engine.hooks", "engine.session"}, Session: func(m *plugins.ModuleScope) error {
		h, err := plugins.SessionHooksService.Get(m)
		if err != nil {
			return err
		}
		return plugins.OnSessionProject(m, func(id plugins.SessionIdentity) (func(), error) {
			events = append(events, "open:"+id.SessionID)
			stop := h.SubscribeTurnEnd(func(_ context.Context, _ int, _ string) {
				events = append(events, "turn:"+id.SessionID)
				if err := e.RevokeSessionModule("test.turns"); !errors.Is(err, ErrPlanTransitionInFlight) {
					t.Errorf("active turn allowed revocation: %v", err)
				}
			})
			return func() { stop(); events = append(events, "stop:"+id.SessionID) }, nil
		})
	}}
	catalog := plugins.RuntimeModule{Name: "test.catalog", SessionRevocable: true, SessionRequires: []string{"engine.commands", "engine.tools"}, Session: func(m *plugins.ModuleScope) error {
		if err := m.RegisterCommand(&commands.Command{Name: "catalog-test", Aliases: []string{"c-test"}, Execute: func(context.Context, *commands.CommandContext) (*commands.CommandResult, error) {
			return &commands.CommandResult{Output: "ready"}, nil
		}}); err != nil {
			return err
		}
		if err := m.OnToolRegistered(func(name string, _ tools.ToolImpl) {
			if name == "TestProbe" {
				events = append(events, "add")
			}
		}); err != nil {
			return err
		}
		if err := m.OnToolUnregistered(func(name string, _ tools.ToolImpl) {
			if name == "TestProbe" {
				events = append(events, "remove")
			}
		}); err != nil {
			return err
		}
		return m.RegisterTools(tools.ToolImpl{Info: &schema.ToolInfo{Name: "TestCatalog"}, Execute: func(string) (string, error) { return "ready", nil }})
	}}
	profile, err := plugins.NewRuntimeProfile(observer, catalog)
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewBuiltinRegistry()
	c := p234aEngineConfig(t, dir, "source")
	c.RuntimeProfile = profile
	c.ToolRegistry = reg
	c.ChatModel = &fixedResponseModel{response: "ok"}
	e, err = OpenQueryEngine(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	for _, name := range []string{"engine.session", "yhc.tools", "test.missing"} {
		if err := e.RevokeSessionModule(name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	run := func() {
		t.Helper()
		ch, _ := e.SubmitMessage(t.Context(), "test")
		events := drainEngineEvents(t, ch)
		if !slices.ContainsFunc(events, func(ev QueryEvent) bool { return ev.TerminalInfo != nil && ev.TerminalInfo.Reason == TerminalCompleted }) {
			t.Fatal("turn did not finish")
		}
		reg.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "TestProbe"}})
		reg.Unregister("TestProbe")
	}
	run()
	for range 2 {
		if err := e.RevokeSessionModule("test.turns"); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if _, err := e.ResumeSessionInfo(t.Context(), session.SessionInfo{SessionID: "next", TranscriptDir: dir, CWD: cwd}); err != nil {
		t.Fatal(err)
	}
	run()
	r := e.GetCommandRegistry()
	if r.Get("c-test") == nil || !reg.Resolve("TestCatalog").Enabled {
		t.Fatal("unrelated module lost")
	}
	if err := e.RevokeSessionModule("test.catalog"); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(e.modelVisibleTools(), func(info *schema.ToolInfo) bool { return info.Name == "TestCatalog" }) {
		t.Fatal("revoked tool still advertised")
	}
	if r.Get("c-test") != nil || r.Get("catalog-test") != nil || reg.Resolve("TestCatalog").Registered || !reg.Resolve("Read").Enabled {
		t.Fatal("wrong contribution set after revocation")
	}
	run()
	e.Close()
	if err := e.RevokeSessionModule("test.turns"); err == nil {
		t.Fatal("closed engine admitted revocation")
	}
	if want := []string{"open:source", "turn:source", "add", "remove", "stop:source", "add", "remove", "add", "remove"}; !slices.Equal(events, want) {
		t.Fatalf("events %v, want %v", events, want)
	}
}

func TestRevokeSessionModuleHonorsProfileAndIsolation(t *testing.T) {
	var disposed int
	start := func(m *plugins.ModuleScope) error { return m.OnDispose(func() { disposed++ }) }
	profile, err := plugins.NewRuntimeProfile(
		plugins.RuntimeModule{Name: "fixed", Session: start},
		plugins.RuntimeModule{Name: "provider", SessionRevocable: true, Session: start},
		plugins.RuntimeModule{Name: "consumer", SessionRevocable: true, SessionRequires: []string{"provider"}, Session: start},
	)
	if err != nil {
		t.Fatal(err)
	}
	config := func(id string) QueryEngineConfig {
		c := p234aEngineConfig(t, t.TempDir(), id)
		c.RuntimeProfile = profile
		return c
	}
	staged := NewRestoreStagingQueryEngine(config("staged"))
	if err := staged.RevokeSessionModule("consumer"); err == nil {
		t.Fatal("staging admitted revocation")
	}
	staged.Close()
	open := func(id string) *QueryEngine {
		t.Helper()
		e, err := OpenQueryEngine(config(id))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(e.Close)
		return e
	}
	a, b := open("first"), open("second")
	for _, name := range []string{"provider", "fixed"} {
		if err := a.RevokeSessionModule(name); err == nil {
			t.Fatalf("unsafe revocation of %s", name)
		}
	}
	if disposed != 0 {
		t.Fatal("a failed request released resources")
	}
	for _, name := range []string{"consumer", "provider"} {
		if err := a.RevokeSessionModule(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.RevokeSessionModule("provider"); err == nil || disposed != 2 {
		t.Fatal("revocation crossed engine boundary")
	}
	a.Close()
	b.Close()
	if disposed != 6 {
		t.Fatalf("disposed %d, want 6", disposed)
	}
}

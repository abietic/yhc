package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/recovery"
	"github.com/abietic/yhc/engine/services"
)

func TestInstalledRecoveryPolicyOnlyNarrowsSelectedHost(t *testing.T) {
	var defaults *RuntimeProfile
	pkg := Plugin{Name: "ops", coreProviders: json.RawMessage(`{"skipRecovery":["switch_route","recover_media"]}`)}
	base, err := defaults.withPackageCore([]*Plugin{&pkg}, "")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := base.WithCore(CoreSelection{ModelRecovery: "package.ops.modelRecovery"})
	if err != nil {
		t.Fatal(err)
	}
	if selected.ModelRecoveryProvider().Allows(recovery.SwitchRoute) || selected.ModelRecoveryProvider().Allows(recovery.RecoverMedia) ||
		!selected.ModelRecoveryProvider().Allows(recovery.RetrySameRoute) || !defaults.ModelRecoveryProvider().Allows(recovery.SwitchRoute) {
		t.Fatal("recovery recipe leaked or changed other actions")
	}
	for _, data := range []string{`{"skipRecovery":["retry"]}`, `{"skipRecovery":[]}`, `{"skipRecovery":["switch_route","switch_route"]}`} {
		pkg.coreProviders = json.RawMessage(data)
		if _, err := pkg.coreModules(false); err == nil {
			t.Fatalf("accepted invalid recipe %s", data)
		}
	}
}

func TestInstalledPrefetchPolicyCanSelectKindsAndContext(t *testing.T) {
	pkg := Plugin{Name: "lean", coreProviders: json.RawMessage(`{"context":"budget-only","skipPrefetch":["memory"]}`)}
	var defaults *RuntimeProfile
	profile, err := defaults.withPackageCore([]*Plugin{&pkg}, "")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := profile.WithCore(CoreSelection{Context: "package.lean.context"})
	if err != nil {
		t.Fatal(err)
	}
	policy, ok := selected.ContextProvider().(compact.PrefetchPolicy)
	if !ok || policy.AllowsPrefetch(compact.PrefetchMemory) || !policy.AllowsPrefetch(compact.PrefetchSkill) {
		t.Fatalf("prefetch policy = %#v", selected.ContextProvider())
	}
	if _, ok := selected.ContextProvider().(packagePrefetchContext).ContextPreparation.(compact.BudgetOnlyContext); !ok {
		t.Fatalf("context policy = %#v", selected.ContextProvider())
	}
	for _, raw := range []string{
		`{"skipPrefetch":[]}`,
		`{"skipPrefetch":["memory","memory"]}`,
		`{"skipPrefetch":["unknown"]}`,
		`{"skipPrefetch":"memory"}`,
	} {
		pkg.coreProviders = json.RawMessage(raw)
		if _, err := pkg.coreModules(false); err == nil {
			t.Fatalf("accepted invalid prefetch policy %s", raw)
		}
	}
	pkg.coreProviders = json.RawMessage(`{"context":"budget-only","skipPrefetch":null}`)
	if _, err := pkg.coreModules(false); err != nil {
		t.Fatalf("rejected null optional prefetch policy: %v", err)
	}
}

func TestCoreSelectionValidatesRolesBeforeStartingContributions(t *testing.T) {
	var calls []string
	policy := NewPermissionModule("review.reads", func(context.Context, PermissionAction) error { return nil })
	policy.Configure = func(*RuntimeFactories) error { calls = append(calls, policy.Name); return nil }
	modules := append(BuiltinRuntimeModules(), policy)
	profile, err := NewRuntimeProfile(policy)
	if err != nil || len(calls) != 0 {
		t.Fatalf("unselected provider ran: %v, %v", calls, err)
	}
	for _, candidate := range []Selection{
		{Core: CoreSelection{Query: policy.Name}},
		{Core: CoreSelection{Permission: "missing"}},
		{Modules: map[string]bool{defaultCore.Permission: false}},
		{Core: CoreSelection{Permission: policy.Name}, Modules: map[string]bool{policy.Name: false}},
	} {
		if _, err := profile.CommandProfile("", candidate); err == nil || len(calls) != 0 {
			t.Fatalf("accepted invalid configuration or ran callback: %+v, %v, %v", candidate, calls, err)
		}
	}
	selected, err := ComposeConfiguredRuntimeProfile(Selection{Core: CoreSelection{Permission: policy.Name}, Modules: map[string]bool{defaultCore.Permission: false}}, append(modules, RuntimeModule{
		Name: "consumer", Requires: []string{policy.Name}, Configure: func(*RuntimeFactories) error { calls = append(calls, "consumer"); return nil },
	})...)
	if err != nil || !slices.Equal(calls, []string{policy.Name, "consumer"}) {
		t.Fatalf("startup: %v, %v", calls, err)
	}
	if selected.PermissionProvider() == nil || profile.PermissionProvider() != nil {
		t.Fatal("permission binding leaked between hosts")
	}
	for _, m := range selected.SessionModules() {
		if m.Name == defaultCore.Permission || m.Name == "yhc.jsonl-sync" {
			t.Fatalf("unselected module %q started", m.Name)
		}
	}
	if _, err := NewRuntimeProfile(NewPermissionModule("missing-callback", nil)); err == nil {
		t.Fatal("nil third-party policy accepted")
	}
	if _, err := NewRuntimeProfile(NewToolVisibilityModule("missing-visibility", nil)); err == nil {
		t.Fatal("nil third-party visibility predicate accepted")
	}
}

func TestPackageRejectsMalformedHideTools(t *testing.T) {
	for _, raw := range []string{`{"hideTools":[]}`, `{"hideTools":[""]}`, `{"hideTools":[" Write"]}`, `{"hideTools":"Write"}`} {
		pkg := Plugin{Name: "review", coreProviders: json.RawMessage(raw)}
		if _, err := pkg.coreModules(false); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestCoreProfilesPreserveDefaultsAndCanRereadSettings(t *testing.T) {
	var base *RuntimeProfile
	if base.CoreSelection() != defaultCore || base.PermissionProvider() != nil || base.PersistenceProvider() == nil || base.TraversalProvider() == nil {
		t.Fatal("nil profile defaults")
	}
	next, err := base.ConfigureInstalled("", Selection{Core: CoreSelection{Query: "yhc.bounded-graph", Permission: "yhc.read-only"}})
	if err != nil {
		t.Fatal(err)
	}
	if !next.UsesProcessDefaults() || next.CoreSelection().Persistence != defaultCore.Persistence {
		t.Fatal("changed unrelated default")
	}
	for _, a := range []PermissionAction{{"Read", true}, {"Write", false}} {
		if err := next.PermissionProvider()(t.Context(), a); (err == nil) != a.ReadOnly {
			t.Fatalf("read-only gate for %s: %v", a.Tool, err)
		}
	}
	reverted, err := next.CommandProfile("", Selection{})
	if err != nil || reverted.CoreSelection() != defaultCore || !reverted.UsesProcessDefaults() {
		t.Fatalf("clearing settings: %v, %v", reverted, err)
	}
}

func TestCoreSelectionJSONValidatesRoleShape(t *testing.T) {
	for _, core := range []string{`null`, `[]`, `{"unknown":"x"}`, `{"query":null}`, `{"query":"bad id"}`, `{"permission":""}`, `{"tui":""}`, `{"desktopRenderer":""}`, `{"promptSuggestions":""}`, `{"background":""}`} {
		if _, err := decodeSelection(json.RawMessage(`{"version":1,"core":` + core + `}`)); err == nil {
			t.Fatalf("accepted %s", core)
		}
	}
	encoded, err := json.Marshal(defaultSelection())
	if err != nil || string(encoded) != `{"version":1}` {
		t.Fatalf("legacy encoding: %s, %v", encoded, err)
	}
}

func TestActivityCoreRolesAreSelectedIndependently(t *testing.T) {
	var base *RuntimeProfile
	if base.PromptSuggestionsProvider() == nil || base.BackgroundProvider() == nil {
		t.Fatal("default activity providers are missing")
	}
	prompt := NewPromptSuggestionsModule("package.ops.prompt-suggestions", func(services.PromptSuggestionModelFn) PromptSuggestions { return nil })
	background := NewBackgroundModule("package.ops.background", func(services.BackgroundServicesConfig) BackgroundWorker { return nil })
	profile, err := NewRuntimeProfile(prompt, background)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := profile.WithCore(CoreSelection{PromptSuggestions: prompt.Name, Background: background.Name})
	if err != nil || selected.PromptSuggestionsProvider() == nil || selected.BackgroundProvider() == nil {
		t.Fatalf("selected activity providers: %v", err)
	}
	if profile.CoreSelection().PromptSuggestions != defaultCore.PromptSuggestions || profile.CoreSelection().Background != defaultCore.Background {
		t.Fatal("activity selection leaked into the source profile")
	}
	options := profile.CoreOptions()
	if !slices.Contains(options["promptSuggestions"], prompt.Name) || !slices.Contains(options["background"], background.Name) {
		t.Fatalf("activity options: %v", options)
	}
}

func TestPresentationCoreRolesAreIndependentAndDefaulted(t *testing.T) {
	var base *RuntimeProfile
	if got := base.TUIApplication(); got.Driver != TerminalDriverBubbleTea || got.WrapModel != nil {
		t.Fatalf("default tui: %+v", got)
	}
	if got := base.DesktopRenderer(); got != DesktopRendererWorkbench {
		t.Fatalf("default desktop renderer: %q", got)
	}
	selected, err := base.WithCore(CoreSelection{TUI: "yhc.plain", DesktopRenderer: "yhc.sessions"})
	if err != nil {
		t.Fatal(err)
	}
	if got := selected.TUIApplication(); got.Driver != TerminalDriverPlain || got.WrapModel != nil {
		t.Fatalf("selected tui: %+v", got)
	}
	if got := selected.DesktopRenderer(); got != DesktopRendererSessions {
		t.Fatalf("selected desktop renderer: %q", got)
	}
	if base.CoreSelection().TUI != defaultCore.TUI || base.CoreSelection().DesktopRenderer != defaultCore.DesktopRenderer {
		t.Fatal("presentation selection leaked into the default host")
	}
	options := base.CoreOptions()
	if !slices.Contains(options["tui"], defaultCore.TUI) {
		t.Fatalf("missing tui inventory: %v", options["tui"])
	}
	if !slices.Contains(options["desktopRenderer"], defaultCore.DesktopRenderer) {
		t.Fatalf("missing desktop inventory: %v", options["desktopRenderer"])
	}
}

func TestSelectedTerminalApplicationRetainsLinkedWrapper(t *testing.T) {
	called := false
	wrapped := NewTUIModule("screen.wrapped", TerminalApplication{
		Driver: TerminalDriverBubbleTea,
		WrapModel: func(model tea.Model) tea.Model {
			called = true
			return model
		},
	})
	profile, err := NewRuntimeProfile(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := profile.WithCore(CoreSelection{TUI: wrapped.Name})
	if err != nil {
		t.Fatal(err)
	}
	if selected.TUIApplication().WrapModel == nil {
		t.Fatal("selected terminal wrapper missing")
	}
	if selected.TUIApplication().WrapModel(nil) != nil || !called {
		t.Fatal("selected terminal wrapper was not preserved")
	}
}

func TestPresentationCoreRolesRejectInvalidOrMismatchedProviders(t *testing.T) {
	for _, module := range []RuntimeModule{
		NewTUIModule("bad-tui", TerminalApplication{Driver: "exec"}),
		NewTUIModule("bad-plain", TerminalApplication{Driver: TerminalDriverPlain, WrapModel: func(model tea.Model) tea.Model { return model }}),
		NewDesktopRendererModule("bad-desktop", "../workbench"),
	} {
		if _, err := NewRuntimeProfile(module); err == nil {
			t.Fatalf("accepted invalid presentation module %q", module.Name)
		}
	}
	var base *RuntimeProfile
	for _, selection := range []CoreSelection{
		{TUI: "yhc.sessions"},
		{DesktopRenderer: "yhc.plain"},
		{TUI: "missing"},
	} {
		if _, err := base.WithCore(selection); err == nil {
			t.Fatalf("accepted mismatched selection %+v", selection)
		}
	}
}

func TestPackagePresentationRecipesAreBoundedAndSelectable(t *testing.T) {
	pkg := Plugin{Name: "screen", coreProviders: json.RawMessage(`{"tui":"plain","desktopRenderer":"sessions"}`)}
	var base *RuntimeProfile
	profile, err := base.withPackageCore([]*Plugin{&pkg}, "")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := profile.WithCore(CoreSelection{TUI: "package.screen.tui", DesktopRenderer: "package.screen.desktopRenderer"})
	if err != nil {
		t.Fatal(err)
	}
	if selected.TUIApplication().Driver != TerminalDriverPlain || selected.DesktopRenderer() != DesktopRendererSessions {
		t.Fatalf("package selection: %+v, %q", selected.TUIApplication(), selected.DesktopRenderer())
	}
	for _, raw := range []string{
		`{"tui":""}`, `{"tui":"javascript"}`, `{"desktopRenderer":""}`, `{"desktopRenderer":"../../renderer"}`,
		`{"tui":null,"desktopRenderer":"workbench"}`, `{"tui":"plain","desktopRenderer":null}`,
	} {
		pkg.coreProviders = json.RawMessage(raw)
		if _, err := pkg.coreModules(false); err == nil {
			t.Fatalf("accepted invalid presentation recipe %s", raw)
		}
	}
}

// Use the public JSON keys as an independent inventory of selectable roles.
func TestCoreSelectionRoleConsistency(t *testing.T) {
	raw, err := json.Marshal(defaultCore)
	if err != nil {
		t.Fatal(err)
	}
	var defaults map[string]string
	if err := json.Unmarshal(raw, &defaults); err != nil {
		t.Fatal(err)
	}
	order := []string{"tui", "desktopRenderer", "query", "permission", "persistence", "context", "compaction", "toolVisibility", "modelRecovery", "scheduling", "promptSuggestions", "background"}
	if len(defaults) != len(order) || len(builtinProfile.CoreOptions()) != len(order) {
		t.Fatal("core role inventory changed")
	}
	modules := make(map[string]RuntimeModule)
	want := make([]string, len(order))
	for _, m := range builtinCoreModules() {
		modules[m.Name] = m
	}
	for i, role := range order {
		want[i] = defaults[role]
	}
	if !slices.Equal(defaultCore.names(), want) {
		t.Fatalf("validation order: %v, want %v", defaultCore.names(), want)
	}
	for i, role := range order {
		t.Run(role, func(t *testing.T) {
			original := defaults[role]
			alias := modules[original]
			alias.Name = "test." + role
			base, err := NewRuntimeProfile(alias)
			if err != nil {
				t.Fatal(err)
			}
			field := fmt.Sprintf(`{%q:%q}`, role, alias.Name)
			selection, err := decodeSelection(json.RawMessage(`{"version":1,"core":` + field + `}`))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := json.Marshal(selection.Core); err != nil || string(got) != field {
				t.Fatalf("configured role: %s, want %s, err=%v", got, field, err)
			}
			chosen, err := base.WithCore(selection.Core)
			if err != nil {
				t.Fatal(err)
			}
			names := slices.Clone(want)
			names[i] = alias.Name
			if !slices.Equal(chosen.core.names(), names) || !chosen.active[alias.Name] || chosen.active[original] || base.active[alias.Name] || base.core != defaultCore {
				t.Fatalf("wrong selection or leaked overlay: %+v", chosen.core)
			}
			_, err = chosen.WithModules(map[string]bool{alias.Name: false})
			if err == nil || err.Error() != fmt.Sprintf("core %s provider %q is missing or disabled", role, alias.Name) {
				t.Fatalf("disabled: %v", err)
			}
			other := defaults[order[(i+1)%len(order)]]
			if err := selection.Core.Set(role, other); err != nil {
				t.Fatal(err)
			}
			if _, err := base.WithCore(selection.Core); err == nil || err.Error() != fmt.Sprintf("module %q does not provide core %s", other, role) {
				t.Fatalf("wrong role: %v", err)
			}
		})
	}
	if _, err := builtinProfile.WithCore(CoreSelection{Query: "missing", Scheduling: "missing"}); err == nil || err.Error() != `core query provider "missing" is missing or disabled` {
		t.Fatalf("first error: %v", err)
	}
}

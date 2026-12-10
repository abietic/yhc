package plugins

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func TestRuntimeProfileComposesFactoriesPerHost(t *testing.T) {
	var configured *RuntimeFactories
	p, err := NewRuntimeProfile(RuntimeModule{Name: "review", Configure: func(f *RuntimeFactories) error {
		configured = f
		base := f.NewTools
		f.NewTools = func() *tools.Registry {
			r := base()
			r.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "Review"}})
			return r
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	configured.NewTools = nil
	a, b := p.Factories().NewTools(), p.Factories().NewTools()
	if _, ok := a.Get("Read"); !ok {
		t.Fatal("missing built-in")
	}
	if _, ok := a.Get("Review"); !ok {
		t.Fatal("missing plugin tool")
	}
	a.Disable("Review")
	if !b.IsEnabled("Review") {
		t.Fatal("registry shared across hosts")
	}
	var defaults *RuntimeProfile
	if _, ok := defaults.Factories().NewTools().Get("Review"); ok {
		t.Fatal("plugin leaked to default host")
	}
}

func TestRuntimeProfileRejectsInvalidModules(t *testing.T) {
	failure := errors.New("unavailable")
	module := RuntimeModule{Name: "example", Configure: func(*RuntimeFactories) error { return nil }}
	for _, modules := range [][]RuntimeModule{
		{{}},
		{module, module},
		{{Name: "x", Configure: func(f *RuntimeFactories) error { f.NewCommands = nil; return nil }}},
		{{Name: "x", Configure: func(*RuntimeFactories) error { return failure }}},
	} {
		if profile, err := NewRuntimeProfile(modules...); profile != nil || err == nil {
			t.Fatalf("invalid profile accepted: %v", err)
		}
	}
}

func TestRuntimeProfileToolSearchIsBoundToHost(t *testing.T) {
	r := tools.NewBuiltinRegistry()
	r.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "LocalOnlyProbe"}})
	other := tools.NewBuiltinRegistry()
	for _, tc := range []struct {
		registry *tools.Registry
		visible  bool
	}{{r, true}, {other, false}} {
		search, ok := tc.registry.Get("ToolSearch")
		if !ok {
			t.Fatal("missing ToolSearch")
		}
		result, err := search.Execute(`{"query":"LocalOnlyProbe"}`)
		if err != nil || strings.Contains(result, "Name: LocalOnlyProbe") != tc.visible {
			t.Fatalf("ToolSearch = %q, %v", result, err)
		}
	}
}

func TestRuntimeProfileOrdersDependenciesBeforeConfiguring(t *testing.T) {
	var order []string
	module := func(name string, deps ...string) RuntimeModule {
		return RuntimeModule{Name: name, Requires: deps, Configure: func(*RuntimeFactories) error {
			order = append(order, name)
			return nil
		}}
	}
	_, err := NewRuntimeProfile(module("consumer", "source"), module("other"), module("source", "yhc.tools"))
	if err != nil || !slices.Equal(order, []string{"other", "source", "consumer"}) {
		t.Fatalf("order %v, error %v", order, err)
	}
	for _, broken := range [][]RuntimeModule{{module("a", "b"), module("b", "a")}, {module("a", "absent")}, {module("a"), module("a")}} {
		order = nil
		_, err := NewRuntimeProfile(append([]RuntimeModule{module("independent")}, broken...)...)
		if err == nil || len(order) != 0 {
			t.Fatalf("invalid graph ran %v, error %v", order, err)
		}
	}
}

func TestRuntimeProfileKeepsLegacyDefaultRegistry(t *testing.T) {
	old := tools.DefaultRegistry
	t.Cleanup(func() { tools.DefaultRegistry = old })
	var defaults *RuntimeProfile
	compat := defaults.Factories().NewTools()
	if tools.DefaultRegistry != compat {
		t.Fatal("default host did not publish its compatibility registry")
	}
	isolated, err := NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	separate := isolated.Factories().NewTools()
	if tools.DefaultRegistry != compat || separate == compat {
		t.Fatal("explicit profile changed the process registry")
	}
}

func TestRuntimeServiceSuppliesCustomToolAcrossModules(t *testing.T) {
	source := NewRuntimeService[func() string]("review.text")
	extra := NewRuntimeService[string]("extra")
	producer := RuntimeModule{Name: "policy", Configure: func(f *RuntimeFactories) error {
		return source.Provide(f, func() string { return "approved" })
	}}
	consumer := RuntimeModule{Name: "review", Requires: []string{"policy"}, Configure: func(f *RuntimeFactories) error {
		text, err := source.Get(*f)
		if err != nil {
			return err
		}
		base := f.NewTools
		f.NewTools = func() *tools.Registry {
			r := base()
			r.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "Review"}, Execute: func(string) (string, error) { return text(), nil }})
			return r
		}
		return nil
	}}
	profile, err := NewRuntimeProfile(consumer, producer)
	if err != nil {
		t.Fatal(err)
	}
	review, ok := profile.Factories().NewTools().Get("Review")
	if !ok {
		t.Fatal("missing consuming tool")
	}
	if got, err := review.Execute("{}"); err != nil || got != "approved" {
		t.Fatalf("review: %q, %v", got, err)
	}
	copy := profile.Factories()
	if err := source.Provide(&copy, func() string { return "other" }); err == nil {
		t.Fatal("duplicate succeeded")
	}
	if err := extra.Provide(&copy, "local"); err != nil {
		t.Fatal(err)
	}
	if _, err := extra.Get(profile.Factories()); err == nil {
		t.Fatal("mutation escaped factory copy")
	}
	other, err := NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.Get(other.Factories()); err == nil {
		t.Fatal("service leaked to other host")
	}
}

func TestRuntimeProfileSelectsBuiltinModulesWithoutChangingDefaultHost(t *testing.T) {
	var defaultProfile *RuntimeProfile
	selected, err := defaultProfile.WithModules(map[string]bool{
		"yhc.tools":    false,
		"yhc.commands": false,
		"yhc.skills":   false,
		"yhc.hooks":    false,
		"yhc.models":   false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if selected == nil {
		t.Fatal("selection returned nil profile")
	}
	if _, ok := selected.Factories().NewTools().Get("Read"); ok {
		t.Fatal("disabled tools leaked built-in tool")
	}
	commands := selected.Factories().NewCommands()
	if commands.Get("quit") == nil || commands.Get("reload-plugins") == nil {
		t.Fatal("disabled command module lost host controls")
	}
	if commands.Get("new") != nil {
		t.Fatal("disabled commands leaked default command")
	}
	registry, err := selected.Factories().LoadSkills(t.TempDir())
	if err != nil || len(registry.List()) != 0 || selected.Factories().SkillTool != nil {
		t.Fatalf("disabled skills = %#v, %v, skill tool present=%t", registry, err, selected.Factories().SkillTool != nil)
	}
	if _, err := selected.Factories().NewModelRuntime(t.Context(), provider.ConfiguredRuntimeOptions{}); err == nil {
		t.Fatal("disabled model runtime constructed")
	}
	if _, ok := defaultProfile.Factories().NewTools().Get("Read"); !ok {
		t.Fatal("selection changed default host")
	}
}

func TestRuntimeProfileWithModulesPreservesRecipesAndDependencies(t *testing.T) {
	called := 0
	profile, err := NewRuntimeProfile(
		RuntimeModule{Name: "base", Configure: func(*RuntimeFactories) error { called++; return nil }},
		RuntimeModule{Name: "consumer", Requires: []string{"base"}, Configure: func(*RuntimeFactories) error { called++; return nil }},
	)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{
		"yhc.tools", "yhc.commands", "yhc.skills", "yhc.hooks", "yhc.models",
		"yhc.tools.agents", "yhc.tools.workspace", "yhc.tools.shell", "yhc.tools.web", "yhc.tools.tasks",
		"yhc.tools.interaction", "yhc.tools.plan", "yhc.tools.runtime", "yhc.tools.scheduling", "yhc.tools.mcp", "yhc.tools.session",
		PromptSuggestionsModule, BackgroundModule,
		"yhc.bubble-tea", "yhc.plain", "yhc.workbench", "yhc.sessions",
		"yhc.scheduling", "yhc.serial-agents", "yhc.model-suggestions", "yhc.session-memory",
		"yhc.model-recovery", "yhc.fail-fast",
		"yhc.project-graph", "yhc.permission", "yhc.jsonl", "yhc.bounded-graph", "yhc.read-only", "yhc.jsonl-sync",
		"yhc.context", "yhc.preview-oldest-first", "yhc.compaction", "yhc.budget-only", "yhc.partial-compact",
		"yhc.tool-visibility", "yhc.no-mcp-tools", "base", "consumer",
	}
	if names := profile.ModuleNames(); !slices.Equal(names, wantNames) {
		t.Fatalf("ModuleNames = %v", names)
	}
	if same, err := profile.WithModules(map[string]bool{"yhc.workflows": false, "base": true}); err != nil || same != profile {
		t.Fatalf("no-op selection = %p, %v", same, err)
	}
	if _, err := profile.WithModules(map[string]bool{"missing": false}); err == nil {
		t.Fatal("unknown module accepted")
	}
	if _, err := profile.WithModules(map[string]bool{"base": false}); err == nil {
		t.Fatal("dependent module allowed disabled requirement")
	}
	disabled, err := profile.WithModules(map[string]bool{"consumer": false})
	if err != nil {
		t.Fatal(err)
	}
	if called != 3 { // two on initial assembly and base only on rebuild
		t.Fatalf("Configure calls = %d", called)
	}
	reenabled, err := disabled.WithModules(map[string]bool{"consumer": true})
	if err != nil {
		t.Fatal(err)
	}
	if reenabled == disabled || called != 5 {
		t.Fatalf("re-enable = %p calls=%d", reenabled, called)
	}
}

func TestComposeSelectedRuntimeProfileSkipsDisabledConfigure(t *testing.T) {
	extra := RuntimeModule{Name: "optional", Configure: func(*RuntimeFactories) error {
		t.Fatal("disabled module ran at host startup")
		return nil
	}}
	profile, err := ComposeSelectedRuntimeProfile(map[string]bool{"optional": false, "yhc.skills": false}, append(BuiltinRuntimeModules(), extra)...)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := profile.Factories().NewTools().Get("Skill"); ok {
		t.Fatal("disabled Skill remained in the compiled registry")
	}
	if _, ok := profile.Factories().NewTools().Get("Read"); !ok {
		t.Fatal("disabling skills removed unrelated tools")
	}
}

func TestRuntimeProfileSessionModulesFollowEnabledSnapshot(t *testing.T) {
	profile, err := NewRuntimeProfile(
		RuntimeModule{
			Name:            "review",
			Requires:        []string{"yhc.tools"},
			SessionRequires: []string{"engine.session", "engine.tools"},
			Session: func(*ModuleScope) error {
				return nil
			},
		},
		RuntimeModule{Name: "disabled", Session: func(*ModuleScope) error { return nil }},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := profile.Factories().NewTools().Get("Read"); !ok {
		t.Fatal("session-only module changed compiled factories")
	}
	profile, err = profile.WithModules(map[string]bool{"disabled": false})
	if err != nil {
		t.Fatal(err)
	}
	modules := profile.SessionModules()
	names := make([]string, 0, len(modules))
	for _, module := range modules {
		names = append(names, module.Name)
		if module.Name == "review" {
			if !slices.Equal(module.Requires, []string{"yhc.tools", "engine.session", "engine.tools"}) {
				t.Fatalf("review requirements = %v", module.Requires)
			}
			module.Requires[0] = "mutated"
		}
	}
	if slices.Contains(names, "disabled") || !slices.Contains(names, "review") {
		t.Fatalf("enabled session recipes = %v", names)
	}
	for _, module := range profile.SessionModules() {
		if module.Name == "review" && module.Requires[0] != "yhc.tools" {
			t.Fatalf("session recipe leaked caller mutation: %v", module.Requires)
		}
	}
}

package plugins

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/abietic/yhc/engine/recovery"
)

func TestInstalledRecoveryPolicyOnlyNarrowsSelectedHost(t *testing.T) {
	var defaults *RuntimeProfile
	pkg := Plugin{Name: "ops", coreProviders: json.RawMessage(`{"skipRecovery":["switch_route","recover_media"]}`)}
	base, err := defaults.withPackageCore([]*Plugin{&pkg})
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
		if _, err := pkg.coreModules(); err == nil {
			t.Fatalf("accepted invalid recipe %s", data)
		}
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
		if _, err := pkg.coreModules(); err == nil {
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
	for _, core := range []string{`null`, `[]`, `{"unknown":"x"}`, `{"query":null}`, `{"query":"bad id"}`, `{"permission":""}`} {
		if _, err := decodeSelection(json.RawMessage(`{"version":1,"core":` + core + `}`)); err == nil {
			t.Fatalf("accepted %s", core)
		}
	}
	encoded, err := json.Marshal(defaultSelection())
	if err != nil || string(encoded) != `{"version":1}` {
		t.Fatalf("legacy encoding: %s, %v", encoded, err)
	}
}

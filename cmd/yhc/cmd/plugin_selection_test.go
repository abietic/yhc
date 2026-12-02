package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func TestEnableToolModuleRejectsCollisionBeforeSavingSelection(t *testing.T) {
	prepareInspectionCLIProject(t)
	module := plugins.RuntimeModule{Name: "catalog", Tools: func() []tools.ToolImpl {
		return []tools.ToolImpl{{Info: &schema.ToolInfo{Name: "Read"}, Execute: func(string) (string, error) { return "", nil }}}
	}}
	profile, err := plugins.NewRuntimeProfile(module)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := changePluginSelection(t.Context(), profile, "disable", "catalog"); err != nil {
		t.Fatal(err)
	}
	if _, err := changePluginSelection(t.Context(), profile, "enable", "catalog"); !errors.Is(err, tools.ErrRegistryNameCollision) {
		t.Fatalf("enable collision: %v", err)
	}
	selection, err := plugins.ReadSelection(config.UserPluginProfilePath())
	if enabled, found := selection.Modules["catalog"]; err != nil || !found || enabled {
		t.Fatalf("failed enable changed saved selection: %#v, %v", selection.Modules, err)
	}
}

func TestPluginSelectionMutationPreservesNativePanelsAndDetectsConcurrentPanelChange(t *testing.T) {
	prepareInspectionCLIProject(t)
	path := config.UserPluginProfilePath()
	native := []string{"changes", "activity"}
	if err := plugins.UpdateSelection(path, func(selection *plugins.Selection) error {
		selection.NativePanels = &native
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := changePluginSelection(t.Context(), nil, "disable", "yhc.workflows"); err != nil {
		t.Fatal(err)
	}
	saved, err := plugins.ReadSelection(path)
	if err != nil || !slices.Equal(saved.NativePanelIDs(), native) {
		t.Fatalf("CLI mutation lost native panels: %#v, %v", saved.NativePanelIDs(), err)
	}

	concurrent := []string{"tasks"}
	changed := false
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name: "late",
		Tools: func() []tools.ToolImpl {
			if !changed {
				changed = true
				if err := plugins.UpdateSelection(path, func(selection *plugins.Selection) error {
					selection.NativePanels = &concurrent
					return nil
				}); err != nil {
					panic(err)
				}
			}
			return []tools.ToolImpl{{Info: &schema.ToolInfo{Name: "Late"}, Execute: func(string) (string, error) { return "", nil }}}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := changePluginSelection(t.Context(), profile, "enable", "late"); err == nil || !strings.Contains(err.Error(), "changed during validation") {
		t.Fatalf("concurrent native panel change = %v", err)
	}
	saved, err = plugins.ReadSelection(path)
	if err != nil || !slices.Equal(saved.NativePanelIDs(), concurrent) || saved.Modules["late"] {
		t.Fatalf("CAS did not retain concurrent panels: %#v, %v", saved, err)
	}
}

func TestPluginSelectionPrefersLegacyPackageOverNewBuiltinGroup(t *testing.T) {
	prepareInspectionCLIProject(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"name":"yhc.tools.web"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	path := config.UserPluginProfilePath()
	if err := plugins.UpdateSelection(path, func(selection *plugins.Selection) error {
		selection.Packages["yhc.tools.web"] = plugins.SelectedPackage{Path: dir, Enabled: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := changePluginSelection(t.Context(), nil, "disable", "yhc.tools.web"); err != nil {
		t.Fatal(err)
	}
	selection, err := plugins.ReadSelection(path)
	if err != nil || selection.Packages["yhc.tools.web"].Enabled || selection.Modules["yhc.tools.web"] {
		t.Fatalf("legacy package selection = %#v, err=%v", selection, err)
	}
}

func TestPluginSelectionCLIInstallDisableAndRollback(t *testing.T) {
	prepareInspectionCLIProject(t)
	path := filepath.Join(t.TempDir(), "plugin.json")
	valid := []byte(`{"name":"example","commands":[{"name":"inspect","description":"test package"}]}`)
	if err := os.WriteFile(path, valid, 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) inspectionTestEnvelope {
		t.Helper()
		args = append(append([]string{"plugins"}, args...), "--output-format", "json")
		stdout, stderr, err := executeSessionCLI(context.Background(), t, args...)
		if err != nil || stderr != "" {
			t.Fatalf("%v: %v %s", args, err, stderr)
		}
		return decodeInspectionEnvelope(t, stdout)
	}
	list := func() pluginInspectionOutput {
		t.Helper()
		var result pluginInspectionOutput
		if err := json.Unmarshal(run("list").Result, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	run("install", filepath.Dir(path))
	if got := list(); !got.Packages["example"].Enabled || got.Candidate.EnabledPlugins != 1 {
		t.Fatalf("after install: %#v", got)
	}
	run("disable", "example")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := executeSessionCLI(context.Background(), t, "plugins", "enable", "example")
	if err == nil {
		t.Fatal("broken package was enabled")
	}
	if got := list(); got.Packages["example"].Enabled || got.Candidate.EnabledPlugins != 0 {
		t.Fatalf("after failed enable: %#v", got)
	}
	run("disable", "yhc.workflows")
	if got := list(); got.Modules["yhc.workflows"] || got.Candidate.BundledPacks != 0 {
		t.Fatalf("after disabling workflows: %#v", got)
	}
	if err := os.WriteFile(path, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	run("enable", "example")
	run("uninstall", "example")
	selection, err := plugins.ReadSelection(config.UserPluginProfilePath())
	if err != nil || len(selection.Packages) != 0 || selection.Modules["yhc.workflows"] {
		t.Fatalf("persisted profile: %#v, %v", selection, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("uninstall removed the source: %v", err)
	}
	if _, err := os.Stat(config.UserConfigPath()); !os.IsNotExist(err) {
		t.Fatalf("unexpected model settings write: %v", err)
	}
}

func TestWorkbenchPanelSelectionValidationAndRepair(t *testing.T) {
	prepareInspectionCLIProject(t)
	dir := t.TempDir()
	manifest := filepath.Join(dir, "plugin.json")
	write := func(panel string) {
		t.Helper()
		data := `{"name":"facts","workbenchPanels":[` + panel + `]}`
		if err := os.WriteFile(manifest, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const valid = `{"id":"info","title":"Info","fields":["workspace"]}`
	write(valid)
	if _, err := changePluginSelection(t.Context(), nil, "install", dir); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"list", "validate"} {
		stdout, _, err := executeSessionCLI(t.Context(), t, "plugins", verb, "--output-format", "json")
		if err != nil {
			t.Fatal(err)
		}
		var got pluginInspectionOutput
		if err := json.Unmarshal(decodeInspectionEnvelope(t, stdout).Result, &got); err != nil {
			t.Fatal(err)
		}
		if len(got.WorkbenchPanels) != 1 || got.WorkbenchPanels[0].Owner != "package.facts" {
			t.Fatalf("%s panel inventory: %+v", verb, got.WorkbenchPanels)
		}
	}
	write(valid + "," + valid)
	if _, err := changePluginSelection(t.Context(), nil, "disable", "facts"); err != nil {
		t.Fatal(err)
	}
	if _, err := changePluginSelection(t.Context(), nil, "enable", "facts"); err == nil {
		t.Fatal("enabled a package with duplicate panel IDs")
	}
	sel, err := plugins.ReadSelection(config.UserPluginProfilePath())
	if err != nil || sel.Packages["facts"].Enabled {
		t.Fatalf("invalid enable changed the saved profile: %+v, %v", sel, err)
	}
}

func TestPluginSelectionRejectsRemovingInstalledDependency(t *testing.T) {
	prepareInspectionCLIProject(t)
	root := t.TempDir()
	ctx := t.Context()
	for _, manifest := range []plugins.PluginManifest{{Name: "base"}, {Name: "review", RequiresPackages: []string{"base"}}} {
		dir := filepath.Join(root, manifest.Name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := executeSessionCLI(ctx, t, "plugins", "install", dir); err != nil {
			t.Fatal(err)
		}
	}
	path := config.UserPluginProfilePath()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"disable", "uninstall"} {
		if _, _, err := executeSessionCLI(ctx, t, "plugins", verb, "base"); err == nil {
			t.Fatalf("%s removed a required package", verb)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("%s changed the saved selection: %v", verb, err)
		}
	}
	if _, _, err := executeSessionCLI(ctx, t, "plugins", "disable", "review"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := executeSessionCLI(ctx, t, "plugins", "uninstall", "base"); err != nil {
		t.Fatal(err)
	}
}

func TestPluginCLISelectCoreAndRejectInvalidEditsAtomically(t *testing.T) {
	prepareInspectionCLIProject(t)
	run := func(args ...string) inspectionTestEnvelope {
		t.Helper()
		stdout, stderr, err := executeSessionCLI(t.Context(), t, append(append([]string{"plugins"}, args...), "--output-format", "json")...)
		if err != nil || stderr != "" {
			t.Fatalf("%v: %v %s", args, err, stderr)
		}
		return decodeInspectionEnvelope(t, stdout)
	}
	run("select", "query", "yhc.bounded-graph")
	run("select", "permission", "yhc.read-only")
	run("select", "persistence", "yhc.jsonl-sync")
	run("select", "promptSuggestions", "yhc.model-suggestions")
	run("select", "background", "yhc.session-memory")
	run("disable", "yhc.workflows")
	want := plugins.CoreSelection{TUI: "yhc.bubble-tea", DesktopRenderer: "yhc.workbench", Scheduling: "yhc.scheduling", ModelRecovery: "yhc.model-recovery", ToolVisibility: "yhc.tool-visibility", Context: "yhc.context", Compaction: "yhc.compaction", Query: "yhc.bounded-graph", Permission: "yhc.read-only", Persistence: "yhc.jsonl-sync", PromptSuggestions: "yhc.model-suggestions", Background: "yhc.session-memory"}
	for _, verb := range []string{"list", "validate"} {
		var result pluginInspectionOutput
		if err := json.Unmarshal(run(verb).Result, &result); err != nil || result.Core == nil || *result.Core != want {
			t.Fatalf("%s: %+v, %v", verb, result.Core, err)
		}
	}
	path := config.UserPluginProfilePath()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"select", "permission", "yhc.jsonl"}, {"disable", "yhc.read-only"}, {"select", "query", "missing"}, {"select", "promptSuggestions", "missing"}, {"select", "background", "missing"}, {"select", "other", "yhc.jsonl"}} {
		if _, _, err := executeSessionCLI(t.Context(), t, append([]string{"plugins"}, args...)...); err == nil {
			t.Fatalf("accepted %v", args)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("%v changed settings: %v", args, err)
		}
	}
	run("select", "permission", "yhc.permission")
	run("disable", "yhc.read-only")
}

func TestPluginCLIInstallsAndSelectsPackageCoreRoles(t *testing.T) {
	prepareInspectionCLIProject(t)
	dir := t.TempDir()
	manifest := []byte(`{"name":"review","coreProviders":{"maxGraphSteps":32,"denyTools":["Bash"],"hideTools":["wRiTe"],"transcript":"sync","context":"budget-only","compaction":"partial","skipRecovery":["switch_route"],"scheduling":{"maxConcurrentAgents":1},"tui":"plain","desktopRenderer":"sessions"}}`)
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if _, diagnostic, err := executeSessionCLI(t.Context(), t, append([]string{"plugins"}, args...)...); err != nil {
			t.Fatalf("%v: %v, %s", args, err, diagnostic)
		}
	}
	run("install", dir)
	stdout, _, err := executeSessionCLI(t.Context(), t, "plugins", "list", "--output-format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var inventory pluginInspectionOutput
	if err := json.Unmarshal(decodeInspectionEnvelope(t, stdout).Result, &inventory); err != nil {
		t.Fatal(err)
	}
	roles := []string{"query", "permission", "persistence", "context", "compaction", "toolVisibility", "modelRecovery", "scheduling", "tui", "desktopRenderer"}
	for _, role := range roles {
		if !slices.Contains(inventory.CoreOptions[role], "package.review."+role) {
			t.Fatalf("%s options: %v", role, inventory.CoreOptions[role])
		}
	}

	for _, role := range roles {
		run("select", role, "package.review."+role)
	}
	run("validate")
	saved, err := plugins.ReadSelection(config.UserPluginProfilePath())
	if err != nil {
		t.Fatal(err)
	}
	var base *plugins.RuntimeProfile
	profile, err := base.ConfigureInstalled("", saved)
	if err != nil {
		t.Fatal(err)
	}
	want := base.CoreSelection()
	for _, role := range roles {
		if err := want.Set(role, "package.review."+role); err != nil {
			t.Fatal(err)
		}
	}
	if got := profile.CoreSelection(); got != want {
		t.Fatalf("active: %+v", got)
	}
	if err := profile.PermissionProvider()(t.Context(), plugins.PermissionAction{Tool: "Bash"}); err == nil {
		t.Fatal("installed policy allowed Bash")
	}
	if visible := profile.ToolVisibilityProvider(); visible("Write") || !visible("Read") || !visible("Bash") {
		t.Fatal("installed hideTools leaked a hidden schema or modified an unrelated one")
	}
	if err := profile.PermissionProvider()(t.Context(), plugins.PermissionAction{Tool: "Read", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	var steps int
	if _, err := profile.TraversalProvider()(func(limit int) (plugins.Traversal, error) { steps = limit; return nil, nil }); err != nil || steps != 32 {
		t.Fatalf("package graph limit: %d, %v", steps, err)
	}
	for _, verb := range []string{"disable", "uninstall"} {
		if _, _, err := executeSessionCLI(t.Context(), t, "plugins", verb, "review"); err == nil {
			t.Fatalf("%s removed selected core providers", verb)
		}
	}
	run("select", "permission", "yhc.permission")
	run("select", "query", "yhc.project-graph")
	run("select", "persistence", "yhc.jsonl")
	run("select", "context", "yhc.context")
	run("select", "compaction", "yhc.compaction")
	run("select", "toolVisibility", "yhc.tool-visibility")
	run("select", "modelRecovery", "yhc.model-recovery")
	run("select", "scheduling", "yhc.scheduling")
	run("select", "tui", "yhc.bubble-tea")
	run("select", "desktopRenderer", "yhc.workbench")
	run("uninstall", "review")
}

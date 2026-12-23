package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeProfileConfigureInstalledContributesOnlySelectedPackage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	selectedDir := filepath.Join(workspace, "selected")
	writeInstalledProfilePlugin(t, selectedDir, "pack", "name", "remote.name")
	writeInstalledProfilePlugin(t, filepath.Join(workspace, ".claude", "plugins", "automatic"), "automatic", "ignored", "ignored")

	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	profile := configureInstalledProfile(t, settingsPath, Selection{
		Version: 1,
		Packages: map[string]SelectedPackage{
			"pack": {Path: selectedDir, Enabled: true},
		},
	})

	registry, err := profile.Factories().LoadSkills(workspace)
	if err != nil {
		t.Fatalf("LoadSkills: %v", err)
	}
	if _, ok := registry.Get("pack:name"); !ok {
		t.Fatal("selected package skill was not qualified and registered")
	}
	if _, ok := registry.Get("automatic:ignored"); ok {
		t.Fatal("auto-discovered package must not affect installed runtime profile")
	}

	hooks, err := profile.Factories().LoadShellHooks(workspace)
	if err != nil {
		t.Fatalf("LoadShellHooks: %v", err)
	}
	if len(hooks.PreToolHooks) != 1 || hooks.PreToolHooks[0].Command != "must-not-run" {
		t.Fatalf("registered hooks = %#v", hooks.PreToolHooks)
	}

	config, err := profile.LoadMCPConfig(workspace)
	if err != nil {
		t.Fatalf("LoadMCPConfig: %v", err)
	}
	server := config.Servers["pack-remote.name"]
	if server == nil || server.Command != "must-not-run-mcp" || len(server.Args) != 1 || server.Args[0] != "--stdio" || server.Env["PLUGIN_TOKEN"] != "initial" {
		t.Fatalf("installed MCP server = %#v", server)
	}
	if _, ok := config.Servers["automatic-ignored"]; ok {
		t.Fatal("auto-discovered package MCP server must not be installed")
	}

	// Loading configuration must return a detached value: callers can prepare
	// execution bindings without mutating the frozen startup profile.
	server.Args[0] = "mutated"
	server.Env["PLUGIN_TOKEN"] = "mutated"
	fresh, err := profile.LoadMCPConfig(workspace)
	if err != nil {
		t.Fatalf("second LoadMCPConfig: %v", err)
	}
	if got := fresh.Servers["pack-remote.name"]; got == nil || got.Args[0] != "--stdio" || got.Env["PLUGIN_TOKEN"] != "initial" {
		t.Fatalf("MCP config leaked caller mutation: %#v", got)
	}
}

func TestRuntimeProfileConfigureInstalledDisabledPackageContributesNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	packageDir := filepath.Join(workspace, "selected")
	writeInstalledProfilePlugin(t, packageDir, "pack", "name", "remote")

	profile := configureInstalledProfile(t, filepath.Join(t.TempDir(), "settings.json"), Selection{
		Version: 1,
		Packages: map[string]SelectedPackage{
			"pack": {Path: packageDir, Enabled: false},
		},
	})
	registry, err := profile.Factories().LoadSkills(workspace)
	if err != nil {
		t.Fatalf("LoadSkills: %v", err)
	}
	if _, ok := registry.Get("pack:name"); ok {
		t.Fatal("disabled package skill was registered")
	}
	hooks, err := profile.Factories().LoadShellHooks(workspace)
	if err != nil {
		t.Fatalf("LoadShellHooks: %v", err)
	}
	if len(hooks.PreToolHooks) != 0 {
		t.Fatalf("disabled package hooks = %#v", hooks.PreToolHooks)
	}
	config, err := profile.LoadMCPConfig(workspace)
	if err != nil {
		t.Fatalf("LoadMCPConfig: %v", err)
	}
	if _, ok := config.Servers["pack-remote"]; ok {
		t.Fatal("disabled package MCP server was registered")
	}
}

func TestRuntimeProfileLoadMCPConfigRejectsNormalizedProjectConflict(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	packageDir := filepath.Join(workspace, "selected")
	writeInstalledProfilePlugin(t, packageDir, "pack", "name", "remote.name")
	if err := os.WriteFile(filepath.Join(workspace, ".mcp.json"), []byte(`{"mcpServers":{"pack-remote_name":{"command":"already-configured"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	profile := configureInstalledProfile(t, filepath.Join(t.TempDir(), "settings.json"), Selection{
		Version: 1,
		Packages: map[string]SelectedPackage{
			"pack": {Path: packageDir, Enabled: true},
		},
	})
	if _, err := profile.LoadMCPConfig(workspace); err == nil {
		t.Fatal("normalized .mcp.json name conflict was accepted")
	}
}

func TestRuntimeProfileCommandSelectionRefreshesWithoutChangingInstalledSnapshot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	packageDir := filepath.Join(workspace, "selected")
	writeInstalledProfilePlugin(t, packageDir, "pack", "name", "remote")
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	initial := Selection{Version: 1, Modules: map[string]bool{}, Packages: map[string]SelectedPackage{
		"pack": {Path: packageDir, Enabled: true},
	}}
	if err := UpdateSelection(settingsPath, func(selection *Selection) error {
		*selection = initial
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	profile := configureInstalledProfile(t, settingsPath, initial)

	if err := UpdateSelection(settingsPath, func(selection *Selection) error {
		selection.Packages["pack"] = SelectedPackage{Path: packageDir, Enabled: false}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	current, err := profile.CommandSelection()
	if err != nil {
		t.Fatalf("CommandSelection: %v", err)
	}
	if current.Packages["pack"].Enabled {
		t.Fatalf("command selection did not reread settings: %#v", current)
	}

	registry, err := profile.Factories().LoadSkills(workspace)
	if err != nil {
		t.Fatalf("LoadSkills: %v", err)
	}
	if _, ok := registry.Get("pack:name"); !ok {
		t.Fatal("command selection mutation changed frozen startup skill snapshot")
	}
	hooks, err := profile.Factories().LoadShellHooks(workspace)
	if err != nil {
		t.Fatalf("LoadShellHooks: %v", err)
	}
	if len(hooks.PreToolHooks) != 1 {
		t.Fatalf("command selection mutation changed frozen startup hooks: %#v", hooks.PreToolHooks)
	}
	config, err := profile.LoadMCPConfig(workspace)
	if err != nil {
		t.Fatalf("LoadMCPConfig: %v", err)
	}
	if _, ok := config.Servers["pack-remote"]; !ok {
		t.Fatal("command selection mutation changed frozen startup MCP snapshot")
	}
}

func configureInstalledProfile(t *testing.T, settingsPath string, selection Selection) *RuntimeProfile {
	t.Helper()
	profile, err := NewRuntimeProfile()
	if err != nil {
		t.Fatalf("NewRuntimeProfile: %v", err)
	}
	configured, err := profile.ConfigureInstalled(settingsPath, selection)
	if err != nil {
		t.Fatalf("ConfigureInstalled: %v", err)
	}
	return configured
}

func writeInstalledProfilePlugin(t *testing.T, dir, packageName, skillName, serverName string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal(map[string]any{
		"name":    packageName,
		"version": "1.0.0",
		"skills":  []map[string]string{{"name": skillName, "filePath": "skill.md"}},
		"hooks":   []map[string]string{{"event": "PreToolUse", "type": "command", "command": "must-not-run"}},
		"mcpServers": []map[string]any{{
			"name": serverName, "command": "must-not-run-mcp", "args": []string{"--stdio"}, "env": map[string]string{"PLUGIN_TOKEN": "initial"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skill.md"), []byte("---\nname: "+skillName+"\ndescription: installed test skill\n---\nInstalled test skill."), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSharedSelectionOnlyAppliesModulesCompiledIntoHost(t *testing.T) {
	selection := Selection{Version: 1, Modules: map[string]bool{"custom": false, "yhc.workflows": false}}
	var base *RuntimeProfile
	profile, err := base.ConfigureInstalled("", selection)
	if err != nil {
		t.Fatalf("foreign module blocked standard host: %v", err)
	}
	configured, err := profile.CommandSelection()
	if err != nil || len(configured.Modules) != 2 {
		t.Fatalf("lost shared selection: %v %v", configured, err)
	}
	custom, err := NewRuntimeProfile(RuntimeModule{Name: "custom", Configure: func(*RuntimeFactories) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	custom, err = custom.ConfigureInstalled("", selection)
	if err != nil || custom.ModuleEnabled("custom") {
		t.Fatalf("custom host disregarded selection: %v", err)
	}
}

func TestInstalledPackageDependenciesOrderHooksAndRejectInvalidGeneration(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	selection := Selection{Version: 1, Packages: map[string]SelectedPackage{}}
	write := func(name string, deps ...string) {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		manifest := PluginManifest{Name: name, RequiresPackages: deps, Hooks: []PluginHook{{Event: "PreToolUse", Command: name}}}
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		selection.Packages[name] = SelectedPackage{Path: dir, Enabled: true}
	}
	write("consumer", "provider")
	write("provider")
	profile := configureInstalledProfile(t, "", selection)
	cfg, err := profile.Factories().LoadShellHooks(root)
	if err != nil || len(cfg.PreToolHooks) != 2 || cfg.PreToolHooks[0].Command != "provider" || cfg.PreToolHooks[1].Command != "consumer" {
		t.Fatalf("dependency order: %#v, %v", cfg, err)
	}
	write("provider", "consumer")
	loader := NewLoaderWithOptions(LoaderOptions{Selection: selection})
	if _, err := loader.BuildCommandGeneration(); err == nil {
		t.Fatal("accepted cyclic package generation")
	}
	write("provider")
	selection.Packages["provider"] = SelectedPackage{Path: filepath.Join(root, "provider"), Enabled: false}
	var defaults *RuntimeProfile
	if _, err := defaults.ConfigureInstalled("", selection); err == nil {
		t.Fatal("accepted a disabled dependency")
	}
}

func TestInstalledContextOnlySelectionLoadsPackage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"name":"review","coreProviders":{"context":"budget-only","compaction":"partial"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var base *RuntimeProfile
	for _, role := range []string{"context", "compaction"} {
		selected := Selection{Version: 1, Packages: map[string]SelectedPackage{"review": {Path: dir, Enabled: true}}}
		id := "package.review." + role
		if err := selected.Core.Set(role, id); err != nil {
			t.Fatal(err)
		}
		profile, err := base.CommandProfile("", selected)
		if err != nil || !profile.ModuleEnabled(id) {
			t.Fatalf("%s selection: %v", role, err)
		}
	}
}

func TestInstalledFailureOnlyShellHook(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	writePluginManifest(t, dir, `{"name":"errors","version":"1.0.0","hooks":[{"event":"PostToolUseFailure","type":"command","matcher":"Edit","command":"record-failure"}]}`)
	profile := configureInstalledProfile(t, filepath.Join(t.TempDir(), "settings.json"), Selection{
		Version: 1, Packages: map[string]SelectedPackage{"errors": {Path: dir, Enabled: true}},
	})
	cfg, err := profile.Factories().LoadShellHooks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Count() != 1 || len(cfg.PostToolFailureHooks) != 1 || cfg.PostToolFailureHooks[0].Command != "record-failure" {
		t.Fatalf("missing installed failure hook: %#v", cfg)
	}
}

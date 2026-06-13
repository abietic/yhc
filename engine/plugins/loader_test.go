package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePluginManifest(t *testing.T, dir string, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir plugin dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(content), 0o644); err != nil {
		t.Fatalf("write plugin manifest: %v", err)
	}
}

func TestLoaderLoadParsesManifestCapabilitiesAndLookup(t *testing.T) {
	root := t.TempDir()
	writePluginManifest(t, filepath.Join(root, "plugin-dir"), `{
		"name": "ExamplePlugin",
		"version": "1.2.3",
		"description": "example plugin",
		"skills": [{"name": "review", "description": "Review code", "filePath": "skills/review.md"}],
		"commands": [{"name": "hello", "description": "Say hello"}],
		"hooks": [{"event": "PreToolUse", "type": "command"}],
		"mcpServers": [{"name": "docs", "command": "docs-mcp"}]
	}`)

	loader := NewLoader(root)
	if err := loader.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	plugin, ok := loader.Get("exampleplugin")
	if !ok {
		t.Fatal("expected case-insensitive plugin lookup by manifest name")
	}
	if plugin.Name != "ExamplePlugin" || plugin.Version != "1.2.3" || plugin.Description != "example plugin" {
		t.Fatalf("unexpected plugin metadata: %#v", plugin)
	}
	if plugin.Directory != filepath.Join(root, "plugin-dir") || !plugin.Enabled {
		t.Fatalf("unexpected plugin directory/enabled state: %#v", plugin)
	}
	if len(plugin.Skills) != 1 || plugin.Skills[0].Name != "review" || plugin.Skills[0].FilePath != "skills/review.md" {
		t.Fatalf("unexpected skills: %#v", plugin.Skills)
	}
	if len(plugin.Commands) != 1 || plugin.Commands[0].Name != "hello" {
		t.Fatalf("unexpected commands: %#v", plugin.Commands)
	}
	if len(plugin.Hooks) != 1 || plugin.Hooks[0].Event != "PreToolUse" || plugin.Hooks[0].Type != "command" {
		t.Fatalf("unexpected hooks: %#v", plugin.Hooks)
	}
	if len(plugin.MCPServers) != 1 || plugin.MCPServers[0].Name != "docs" || plugin.MCPServers[0].Command != "docs-mcp" {
		t.Fatalf("unexpected MCP servers: %#v", plugin.MCPServers)
	}

	if !loader.Disable("EXAMPLEPLUGIN") {
		t.Fatal("expected case-insensitive disable")
	}
	if plugin.Enabled {
		t.Fatal("expected plugin disabled")
	}
	if !loader.Enable("exampleplugin") {
		t.Fatal("expected case-insensitive enable")
	}
	if !plugin.Enabled {
		t.Fatal("expected plugin enabled")
	}
}

func TestLoaderPrecedenceUsesLaterDirectories(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	writePluginManifest(t, filepath.Join(first, "shared"), `{
		"name": "shared",
		"version": "1.0.0",
		"description": "from first"
	}`)
	writePluginManifest(t, filepath.Join(second, "shared"), `{
		"name": "shared",
		"version": "2.0.0",
		"description": "from second"
	}`)

	loader := NewLoader(first, second)
	if err := loader.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	plugin, ok := loader.Get("shared")
	if !ok {
		t.Fatal("expected shared plugin")
	}
	if plugin.Version != "2.0.0" || plugin.Directory != filepath.Join(second, "shared") {
		t.Fatalf("expected later directory to override earlier one, got %#v", plugin)
	}
}

func TestLoaderSkipsInvalidAndNonDirectoryEntries(t *testing.T) {
	root := t.TempDir()
	writePluginManifest(t, filepath.Join(root, "valid"), `{"name":"valid","version":"1.0.0"}`)
	writePluginManifest(t, filepath.Join(root, "invalid-json"), `{not-json`)
	if err := os.WriteFile(filepath.Join(root, "not-a-dir"), []byte("ignored"), 0o644); err != nil {
		t.Fatalf("write file entry: %v", err)
	}

	loader := NewLoader(root, filepath.Join(root, "missing"))
	if err := loader.Load(); err != nil {
		t.Fatalf("Load should ignore invalid/missing plugin dirs, got: %v", err)
	}
	plugins := loader.List()
	if len(plugins) != 1 || plugins[0].Name != "valid" {
		t.Fatalf("expected only valid plugin to load, got %#v", plugins)
	}
}

func TestLoadPluginDefaultsNameToDirectory(t *testing.T) {
	root := t.TempDir()
	pluginDir := filepath.Join(root, "DirectoryName")
	writePluginManifest(t, pluginDir, `{"version":"0.1.0"}`)

	loader := NewLoader(root)
	plugin, err := loader.loadPlugin(pluginDir)
	if err != nil {
		t.Fatalf("loadPlugin failed: %v", err)
	}
	if plugin.Name != "DirectoryName" || !plugin.Enabled {
		t.Fatalf("expected directory name fallback and enabled plugin, got %#v", plugin)
	}
}

func TestDefaultPluginDirsOnlyIncludesExistingProjectPlugins(t *testing.T) {
	root := t.TempDir()
	configDir := filepath.Join(root, "config")
	cwd := filepath.Join(root, "project")

	dirs := DefaultPluginDirs(configDir, cwd)
	if len(dirs) != 1 || dirs[0] != filepath.Join(configDir, "plugins") {
		t.Fatalf("expected only config plugins dir before project dir exists, got %#v", dirs)
	}

	projectPlugins := filepath.Join(cwd, ".claude", "plugins")
	if err := os.MkdirAll(projectPlugins, 0o755); err != nil {
		t.Fatalf("create project plugins dir: %v", err)
	}
	dirs = DefaultPluginDirs(configDir, cwd)
	if len(dirs) != 2 || dirs[1] != projectPlugins {
		t.Fatalf("expected project plugins dir after it exists, got %#v", dirs)
	}
}

func TestValidateManifestFailuresAndSuccess(t *testing.T) {
	root := t.TempDir()
	if err := Validate(root); err == nil || err.Error() != "missing plugin.json" {
		t.Fatalf("expected missing plugin.json error, got %v", err)
	}

	invalidJSON := filepath.Join(root, "invalid")
	writePluginManifest(t, invalidJSON, `{not-json`)
	if err := Validate(invalidJSON); err == nil || !strings.Contains(err.Error(), "invalid plugin.json") {
		t.Fatalf("expected invalid plugin.json error, got %v", err)
	}

	missingName := filepath.Join(root, "missing-name")
	writePluginManifest(t, missingName, `{"version":"1.0.0"}`)
	if err := Validate(missingName); err == nil || err.Error() != "plugin name is required" {
		t.Fatalf("expected required-name error, got %v", err)
	}

	valid := filepath.Join(root, "valid")
	writePluginManifest(t, valid, `{"name":"valid","version":"1.0.0"}`)
	if err := Validate(valid); err != nil {
		t.Fatalf("Validate valid manifest failed: %v", err)
	}
}

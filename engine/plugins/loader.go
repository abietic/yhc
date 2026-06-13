package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/abietic/yhc/engine/skills"
)

// Plugin represents a loaded plugin with its metadata and capabilities.
//
// Reference: src/utils/plugins/ (~50 files)
type Plugin struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Description string            `json:"description"`
	Directory   string            `json:"directory"`
	Enabled     bool              `json:"enabled"`
	Skills      []PluginSkill     `json:"skills,omitempty"`
	Commands    []PluginCommand   `json:"commands,omitempty"`
	Hooks       []PluginHook      `json:"hooks,omitempty"`
	MCPServers  []PluginMCPServer `json:"mcpServers,omitempty"`
}

// PluginSkill is a skill contributed by a plugin.
type PluginSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	FilePath    string `json:"filePath"`
}

// PluginCommand is a command contributed by a plugin.
type PluginCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// PluginHook is a hook contributed by a plugin.
type PluginHook struct {
	Event string `json:"event"`
	Type  string `json:"type"` // "command", "http", "prompt"
}

// PluginMCPServer is an MCP server contributed by a plugin.
type PluginMCPServer struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}

// PluginManifest is the plugin.json file format.
type PluginManifest struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Description string            `json:"description"`
	Skills      []PluginSkill     `json:"skills,omitempty"`
	Commands    []PluginCommand   `json:"commands,omitempty"`
	Hooks       []PluginHook      `json:"hooks,omitempty"`
	MCPServers  []PluginMCPServer `json:"mcpServers,omitempty"`
}

// Loader discovers and loads plugins from configured directories.
type Loader struct {
	dirs    []string
	plugins map[string]*Plugin
}

// NewLoader creates a plugin loader for the given directories.
func NewLoader(dirs ...string) *Loader {
	return &Loader{
		dirs:    dirs,
		plugins: make(map[string]*Plugin),
	}
}

// DefaultPluginDirs returns the standard plugin search directories.
func DefaultPluginDirs(configDir, cwd string) []string {
	var dirs []string
	if configDir != "" {
		dirs = append(dirs, filepath.Join(configDir, "plugins"))
	}
	projectPlugins := filepath.Join(cwd, ".claude", "plugins")
	if info, err := os.Stat(projectPlugins); err == nil && info.IsDir() {
		dirs = append(dirs, projectPlugins)
	}
	return dirs
}

// Load discovers and loads all plugins from configured directories.
func (l *Loader) Load() error {
	for _, dir := range l.dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			pluginDir := filepath.Join(dir, entry.Name())
			plugin, err := l.loadPlugin(pluginDir)
			if err != nil {
				continue
			}
			l.plugins[pluginKey(plugin.Name)] = plugin
		}
	}
	return nil
}

func (l *Loader) loadPlugin(dir string) (*Plugin, error) {
	manifestPath := filepath.Join(dir, "plugin.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}

	var manifest PluginManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}

	if manifest.Name == "" {
		manifest.Name = filepath.Base(dir)
	}

	return &Plugin{
		Name:        manifest.Name,
		Version:     manifest.Version,
		Description: manifest.Description,
		Directory:   dir,
		Enabled:     true,
		Skills:      manifest.Skills,
		Commands:    manifest.Commands,
		Hooks:       manifest.Hooks,
		MCPServers:  manifest.MCPServers,
	}, nil
}

// Get returns a plugin by name.
func (l *Loader) Get(name string) (*Plugin, bool) {
	p, ok := l.plugins[pluginKey(name)]
	return p, ok
}

// List returns all loaded plugins.
func (l *Loader) List() []*Plugin {
	result := make([]*Plugin, 0, len(l.plugins))
	for _, p := range l.plugins {
		result = append(result, p)
	}
	return result
}

// Enable enables a plugin by name.
func (l *Loader) Enable(name string) bool {
	if p, ok := l.plugins[pluginKey(name)]; ok {
		p.Enabled = true
		return true
	}
	return false
}

// Disable disables a plugin by name.
func (l *Loader) Disable(name string) bool {
	if p, ok := l.plugins[pluginKey(name)]; ok {
		p.Enabled = false
		return true
	}
	return false
}

func pluginKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// Validate checks a plugin manifest for correctness.
func Validate(dir string) error {
	manifestPath := filepath.Join(dir, "plugin.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("missing plugin.json")
	}
	var manifest PluginManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("invalid plugin.json: %w", err)
	}
	if manifest.Name == "" {
		return fmt.Errorf("plugin name is required")
	}
	return nil
}

// RegisterSkills loads enabled plugin-contributed skills into the provided
// skill registry. It supports both explicit manifest skill file paths and the
// conventional plugin-local skills/ directory.
func (l *Loader) RegisterSkills(registry *skills.SkillRegistry) error {
	if l == nil || registry == nil {
		return nil
	}
	for _, plugin := range l.plugins {
		if plugin == nil || !plugin.Enabled {
			continue
		}
		if err := registerPluginSkills(plugin, registry); err != nil {
			return err
		}
	}
	return nil
}

func registerPluginSkills(plugin *Plugin, registry *skills.SkillRegistry) error {
	loaded := make(map[string]bool)
	for _, declared := range plugin.Skills {
		if declared.FilePath == "" {
			continue
		}
		path := declared.FilePath
		if !filepath.IsAbs(path) {
			path = filepath.Join(plugin.Directory, path)
		}
		if !isPathWithin(path, plugin.Directory) {
			return fmt.Errorf("plugins: skill path %q escapes plugin directory", declared.FilePath)
		}
		if err := loadSkillPath(path, registry); err != nil {
			return err
		}
		loaded[filepath.Clean(path)] = true
	}

	defaultSkillsDir := filepath.Join(plugin.Directory, "skills")
	if info, err := os.Stat(defaultSkillsDir); err == nil && info.IsDir() && !loaded[filepath.Clean(defaultSkillsDir)] {
		if err := registry.LoadFromDirectory(defaultSkillsDir); err != nil {
			return fmt.Errorf("plugins: load skills directory for %s: %w", plugin.Name, err)
		}
	}
	return nil
}

func loadSkillPath(path string, registry *skills.SkillRegistry) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("plugins: stat skill path %s: %w", path, err)
	}
	if info.IsDir() {
		if err := registry.LoadFromDirectory(path); err != nil {
			return fmt.Errorf("plugins: load skill directory %s: %w", path, err)
		}
		return nil
	}
	skill, err := skills.ParseSkillFile(path)
	if err != nil {
		return fmt.Errorf("plugins: parse skill file %s: %w", path, err)
	}
	registry.Register(skill)
	return nil
}

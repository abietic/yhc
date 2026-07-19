package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/mcp"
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
	FilePath    string `json:"filePath,omitempty"`
}

// PluginHook is a hook contributed by a plugin.
type PluginHook struct {
	Event         string `json:"event"`
	Type          string `json:"type"` // "command", "http", "prompt"
	Command       string `json:"command,omitempty"`
	Matcher       string `json:"matcher,omitempty"`
	Timeout       int    `json:"timeout,omitempty"` // seconds
	Async         bool   `json:"async,omitempty"`
	AsyncRewake   bool   `json:"asyncRewake,omitempty"`
	StatusMessage string `json:"statusMessage,omitempty"`
}

// PluginMCPServer is an MCP server contributed by a plugin.
type PluginMCPServer struct {
	Name    string            `json:"name"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	CWD     string            `json:"cwd,omitempty"`
	Enabled *bool             `json:"enabled,omitempty"`
	Type    string            `json:"type,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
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
	Options     []PluginOption    `json:"options,omitempty"`
}

// Loader discovers and loads plugins from configured directories.
type Loader struct {
	dirs    []string
	mu      sync.RWMutex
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
	next := make(map[string]*Plugin)
	for _, dir := range l.dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("plugins: read directory %s: %w", dir, err)
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			pluginDir := filepath.Join(dir, entry.Name())
			plugin, err := l.loadPlugin(pluginDir)
			if err != nil {
				return fmt.Errorf("plugins: load %s: %w", pluginDir, err)
			}
			next[pluginKey(plugin.Name)] = plugin
		}
	}
	l.mu.Lock()
	l.plugins = next
	l.mu.Unlock()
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
	l.mu.RLock()
	defer l.mu.RUnlock()
	p, ok := l.plugins[pluginKey(name)]
	return p, ok
}

// List returns all loaded plugins.
func (l *Loader) List() []*Plugin {
	l.mu.RLock()
	defer l.mu.RUnlock()
	result := make([]*Plugin, 0, len(l.plugins))
	for _, p := range l.plugins {
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool {
		return pluginKey(result[i].Name) < pluginKey(result[j].Name)
	})
	return result
}

// Enable enables a plugin by name.
func (l *Loader) Enable(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if p, ok := l.plugins[pluginKey(name)]; ok {
		p.Enabled = true
		return true
	}
	return false
}

// Disable disables a plugin by name.
func (l *Loader) Disable(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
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
	for _, plugin := range l.List() {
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

// RegisterShellHooks appends enabled plugin command hooks into a shell hook
// configuration. Only runtime-facing shell hook phases supported by the Go
// shell hook runner are wired here.
func (l *Loader) RegisterShellHooks(config *hooks.ShellHookConfig) error {
	if l == nil || config == nil {
		return nil
	}
	for _, plugin := range l.List() {
		if plugin == nil || !plugin.Enabled {
			continue
		}
		for _, pluginHook := range plugin.Hooks {
			shellHook, err := pluginHookToShellHook(plugin, pluginHook)
			if err != nil {
				return err
			}
			if shellHook == nil {
				continue
			}
			switch hooks.HookEvent(pluginHook.Event) {
			case hooks.HookEventPreToolUse:
				config.PreToolHooks = append(config.PreToolHooks, *shellHook)
			case hooks.HookEventPostToolUse:
				config.PostToolHooks = append(config.PostToolHooks, *shellHook)
			case hooks.HookEventUserPromptSubmit:
				config.UserPromptHooks = append(config.UserPromptHooks, *shellHook)
			}
		}
	}
	return nil
}

func pluginHookToShellHook(plugin *Plugin, pluginHook PluginHook) (*hooks.ShellHook, error) {
	if pluginHook.Type != "" && pluginHook.Type != string(hooks.HookCommandTypeCommand) {
		return nil, nil
	}
	event := hooks.HookEvent(pluginHook.Event)
	switch event {
	case hooks.HookEventPreToolUse, hooks.HookEventPostToolUse, hooks.HookEventUserPromptSubmit:
	default:
		return nil, nil
	}
	if pluginHook.Command == "" {
		return nil, fmt.Errorf("plugins: hook for plugin %s event %s is missing command", plugin.Name, pluginHook.Event)
	}
	timeout := hooks.DefaultShellHookTimeout
	if pluginHook.Timeout > 0 {
		timeout = time.Duration(pluginHook.Timeout) * time.Second
	}
	var phase string
	switch event {
	case hooks.HookEventPostToolUse:
		phase = "post"
	case hooks.HookEventUserPromptSubmit:
		phase = "user_prompt"
	default:
		phase = "pre"
	}
	return &hooks.ShellHook{
		Command:       pluginHook.Command,
		Timeout:       timeout,
		Phase:         phase,
		ToolPattern:   pluginHook.Matcher,
		Async:         pluginHook.Async || pluginHook.AsyncRewake,
		AsyncRewake:   pluginHook.AsyncRewake,
		StatusMessage: pluginHook.StatusMessage,
	}, nil
}

// RegisterMCPServers merges enabled plugin-contributed MCP server declarations
// into cfg. This covers inline plugin.json MCP server declarations only; MCPB
// files, marketplace config, and user option substitution remain higher-level
// plugin workflows.
func (l *Loader) RegisterMCPServers(cfg *mcp.MCPConfig) error {
	if l == nil || cfg == nil {
		return nil
	}
	if cfg.Servers == nil {
		cfg.Servers = make(map[string]*mcp.MCPServerConfig)
	}
	for _, plugin := range l.List() {
		if plugin == nil || !plugin.Enabled {
			continue
		}
		for _, server := range plugin.MCPServers {
			if strings.TrimSpace(server.Name) == "" {
				return fmt.Errorf("plugins: MCP server in plugin %s is missing name", plugin.Name)
			}
			cfg.Servers[server.Name] = pluginMCPServerToConfig(plugin, server)
		}
	}
	return nil
}

func pluginMCPServerToConfig(plugin *Plugin, server PluginMCPServer) *mcp.MCPServerConfig {
	enabled := true
	if server.Enabled != nil {
		enabled = *server.Enabled
	}
	cwd := server.CWD
	if cwd == "" {
		cwd = plugin.Directory
	} else if !filepath.IsAbs(cwd) {
		cwd = filepath.Join(plugin.Directory, cwd)
	}
	return &mcp.MCPServerConfig{
		Name:    server.Name,
		Command: server.Command,
		Args:    append([]string(nil), server.Args...),
		Env:     cloneStringMap(server.Env),
		CWD:     cwd,
		Enabled: enabled,
		Type:    server.Type,
		URL:     server.URL,
		Headers: cloneStringMap(server.Headers),
	}
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// RegisterCommands registers enabled plugin-contributed prompt commands into
// the command registry. The command action is ActionPrompt and the output
// contains either the declared command markdown file body or the command
// description as a bounded prompt payload.
func (l *Loader) RegisterCommands(registry *commands.Registry) error {
	if l == nil || registry == nil {
		return nil
	}
	pluginCommands, err := l.Commands()
	if err != nil {
		return err
	}
	return registry.ReplacePluginCommands(pluginCommands)
}

// Commands builds a deterministic snapshot of enabled plugin commands.
func (l *Loader) Commands() ([]*commands.Command, error) {
	if l == nil {
		return nil, nil
	}
	var result []*commands.Command
	for _, plugin := range l.List() {
		if plugin == nil || !plugin.Enabled {
			continue
		}
		pluginCommands := append([]PluginCommand(nil), plugin.Commands...)
		sort.SliceStable(pluginCommands, func(i, j int) bool {
			return strings.ToLower(pluginCommands[i].Name) < strings.ToLower(pluginCommands[j].Name)
		})
		for _, pluginCommand := range pluginCommands {
			cmd, err := pluginCommandToCommand(plugin, pluginCommand)
			if err != nil {
				return nil, err
			}
			if cmd != nil {
				result = append(result, cmd)
			}
		}
	}
	return result, nil
}

func pluginCommandToCommand(plugin *Plugin, pluginCommand PluginCommand) (*commands.Command, error) {
	name := strings.TrimSpace(pluginCommand.Name)
	if name == "" {
		return nil, fmt.Errorf("plugins: command in plugin %s is missing name", plugin.Name)
	}
	content := strings.TrimSpace(pluginCommand.Description)
	if pluginCommand.FilePath != "" {
		path := pluginCommand.FilePath
		if !filepath.IsAbs(path) {
			path = filepath.Join(plugin.Directory, path)
		}
		if !isPathWithin(path, plugin.Directory) {
			return nil, fmt.Errorf("plugins: command path %q escapes plugin directory", pluginCommand.FilePath)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("plugins: read command file %s: %w", path, err)
		}
		content = strings.TrimSpace(string(data))
	}
	if content == "" {
		content = fmt.Sprintf("Run plugin command %s from plugin %s.", name, plugin.Name)
	}
	description := pluginCommand.Description
	if description == "" {
		description = "Plugin command from " + plugin.Name
	}
	qualifiedName := pluginKey(plugin.Name) + ":" + strings.ToLower(name)
	return &commands.Command{
		Name:         qualifiedName,
		Description:  description,
		Usage:        "/" + qualifiedName + " [arguments]",
		Kind:         commands.CommandKindPromptWorkflow,
		Entrypoints:  commands.EntrypointsTUI | commands.EntrypointsPlain,
		Availability: commands.AvailabilitySupported,
		SideEffect:   commands.SideEffectNone,
		ResultKind:   commands.ResultKindPrompt,
		Execute: func(_ context.Context, ctx *commands.CommandContext) (*commands.CommandResult, error) {
			output := content
			args := strings.Join(ctx.Args, " ")
			if strings.TrimSpace(args) != "" {
				output += "\n\nArguments: " + strings.TrimSpace(args)
			}
			return &commands.CommandResult{
				Output: output,
				Action: commands.ActionPrompt,
				Data: map[string]any{
					"plugin":  plugin.Name,
					"command": name,
				},
			}, nil
		},
	}, nil
}

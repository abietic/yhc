package plugins

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/engine/skills"
)

// CommandProfile applies module selection and binds the settings file reread
// by command generations. Inspection never executes installed hooks or servers.
func (p *RuntimeProfile) CommandProfile(path string, selection Selection) (*RuntimeProfile, error) {
	var packages []*Plugin
	for _, id := range selection.Core.names() {
		if strings.HasPrefix(id, "package.") {
			var err error
			packages, err = loadInstalledPackages(selection)
			if err != nil {
				return nil, err
			}
			break
		}
	}
	return p.commandProfile(path, selection, packages)
}

func (p *RuntimeProfile) commandProfile(path string, selection Selection, packages []*Plugin) (*RuntimeProfile, error) {
	if p != nil && p.base != nil {
		p = p.base
	}
	// Settings are shared by binaries with different compiled modules. Keep
	// foreign selections on disk for the host that owns those module names.
	source, err := p.withPackageCore(packages, selection.Core.Persistence)
	if err != nil {
		return nil, err
	}
	selected, err := source.withSelection(source.localModuleFlags(selection), selection.Core)
	if err != nil {
		return nil, err
	}
	var next RuntimeProfile
	if selected != nil {
		next = *selected
	}
	next.base = p
	if next.base == nil {
		next.base = &RuntimeProfile{}
	}
	next.selection = cloneSelection(selection)
	next.settingsPath = path
	panels, err := composeWorkbenchPanels(next.modules, next.active, packages)
	if err != nil {
		return nil, err
	}
	next.panels = panels
	return &next, nil
}

func (p *RuntimeProfile) localModuleFlags(selection Selection) map[string]bool {
	local := make(map[string]bool)
	for _, module := range p.compiled().modules {
		if enabled, exists := selection.Modules[module.Name]; exists {
			local[module.Name] = enabled
		}
	}
	return local
}

// CommandSelection reads the current package selection for an explicit host.
// An embedded host with no settings binding retains its original discovery roots.
func (p *RuntimeProfile) CommandSelection() (Selection, error) {
	if p == nil {
		return Selection{}, nil
	}
	if p.settingsPath == "" {
		return cloneSelection(p.selection), nil
	}
	return ReadSelection(p.settingsPath)
}

// ConfigureInstalled builds an immutable startup snapshot from explicitly
// installed packages. Auto-discovered project packages contribute commands only.
func (p *RuntimeProfile) ConfigureInstalled(path string, selection Selection) (*RuntimeProfile, error) {
	packages, err := loadInstalledPackages(selection)
	if err != nil {
		return nil, err
	}
	next, err := p.commandProfile(path, selection, packages)
	if err != nil {
		return nil, err
	}
	if len(packages) == 0 {
		return next, nil
	}

	if len(next.modules) == 0 {
		base := next.compiled()
		next.factories, next.modules, next.enabled, next.active = base.factories, base.modules, base.enabled, base.active
		next.core, next.providers = base.core, base.providers
	}
	next.processDefaults = false
	factories := next.Factories()
	var contributed skills.Snapshot
	var shell hooks.ShellHookConfig
	servers := make(map[string]*mcp.MCPServerConfig)
	for _, pkg := range packages {
		if enabled, configured := next.enabled["yhc.skills"]; !configured || enabled {
			snapshot, err := collectPluginSkills(pkg)
			if err != nil {
				return nil, err
			}
			if len(snapshot.Diagnostics) != 0 {
				return nil, fmt.Errorf("plugin %q contains an invalid skill: %s", pkg.Name, snapshot.Diagnostics[0].Message)
			}
			seen := make(map[string]string)
			for _, skill := range snapshot.Skills {
				name := pluginKey(pkg.Name) + ":" + skill.Name
				if path, duplicate := seen[name]; duplicate && path != skill.FilePath {
					return nil, fmt.Errorf("plugin %q repeats skill %q", pkg.Name, skill.Name)
				}
				seen[name] = skill.FilePath
				skill.Name = name
				skill.Source = "plugin:" + pluginKey(pkg.Name)
			}
			appendSkillSnapshot(&contributed, snapshot)
		}
		for _, srv := range pkg.MCPServers {
			name := strings.TrimSpace(srv.Name)
			if name == "" {
				return nil, fmt.Errorf("plugin %q declares an unnamed MCP server", pkg.Name)
			}
			server := pluginMCPServerToConfig(pkg, srv)
			qualified := pluginKey(pkg.Name) + "-" + name
			server.Name = qualified
			if err := addInstalledServer(servers, server); err != nil {
				return nil, err
			}
		}
	}
	if enabled, configured := next.enabled["yhc.hooks"]; !configured || enabled {
		if err := registerPackageShellHooks(&shell, packages); err != nil {
			return nil, err
		}
	}
	if len(contributed.Skills) > 0 {
		load := factories.LoadSkills
		factories.LoadSkills = func(cwd string) (*skills.SkillRegistry, error) {
			registry, err := load(cwd)
			if err == nil && registry != nil {
				registry.MergeSnapshot(contributed)
			}
			return registry, err
		}
	}
	if shell.Count() > 0 {
		load := factories.LoadShellHooks
		factories.LoadShellHooks = func(cwd string) (*hooks.ShellHookConfig, error) {
			base, err := load(cwd)
			if err != nil {
				return nil, err
			}
			var cfg hooks.ShellHookConfig
			if base != nil {
				cfg = *base
			}
			cfg.PreToolHooks = slices.Concat(cfg.PreToolHooks, shell.PreToolHooks)
			cfg.PostToolHooks = slices.Concat(cfg.PostToolHooks, shell.PostToolHooks)
			cfg.PostToolFailureHooks = slices.Concat(cfg.PostToolFailureHooks, shell.PostToolFailureHooks)
			cfg.UserPromptHooks = slices.Concat(cfg.UserPromptHooks, shell.UserPromptHooks)
			return &cfg, nil
		}
	}
	next.factories = factories
	next.packageMCP = servers
	return next, nil
}

// ValidateInstalledMCP checks whether this project's configuration can accept
// the installed servers before starting a provider or changing a saved session.
func (p *RuntimeProfile) ValidateInstalledMCP(cwd string) error {
	if p == nil || len(p.packageMCP) == 0 {
		return nil
	}
	_, err := p.LoadMCPConfig(cwd)
	return err
}

// LoadMCPConfig combines project configuration with the host's admitted
// packages before the existing manager assigns execution bindings.
func (p *RuntimeProfile) LoadMCPConfig(cwd string) (*mcp.MCPConfig, error) {
	cfg, err := mcp.LoadMCPConfig(cwd)
	if err != nil || p == nil || len(p.packageMCP) == 0 {
		return cfg, err
	}
	if cfg == nil {
		cfg = &mcp.MCPConfig{}
	}
	if cfg.Servers == nil {
		cfg.Servers = make(map[string]*mcp.MCPServerConfig)
	}
	for _, name := range slices.Sorted(maps.Keys(p.packageMCP)) {
		server := *p.packageMCP[name]
		server.Args = slices.Clone(server.Args)
		server.Env = maps.Clone(server.Env)
		server.Headers = maps.Clone(server.Headers)
		if err := addInstalledServer(cfg.Servers, &server); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func addInstalledServer(servers map[string]*mcp.MCPServerConfig, server *mcp.MCPServerConfig) error {
	key := mcp.NormalizeNameForMCP(server.Name)
	for name := range servers {
		if mcp.NormalizeNameForMCP(name) == key {
			return fmt.Errorf("installed MCP server %q conflicts with %q", server.Name, name)
		}
	}
	servers[server.Name] = server
	return nil
}

// CheckPackageRemoval rejects a deactivation that breaks a working installed
// graph. If the graph was already invalid, removing a broken package remains
// available as a recovery operation. The next launch still validates the graph.
func CheckPackageRemoval(current, candidate Selection) error {
	_, issues := NewLoaderWithOptions(LoaderOptions{Selection: candidate}).selectedPackages(validatedLocalPackage)
	if !hasDiagnosticErrors(issues) {
		return nil
	}
	_, previous := NewLoaderWithOptions(LoaderOptions{Selection: current}).selectedPackages(validatedLocalPackage)
	if hasDiagnosticErrors(previous) {
		return nil
	}
	return &GenerationError{Diagnostics: issues}
}

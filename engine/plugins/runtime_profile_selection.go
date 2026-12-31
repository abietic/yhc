package plugins

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
)

const bundledWorkflowModule = "yhc.workflows"

// ModuleNames returns the compiled module names in dependency order.
func (p *RuntimeProfile) ModuleNames() []string {
	profile := p.compiled()
	names := make([]string, 0, len(profile.modules))
	for _, module := range profile.modules {
		names = append(names, module.Name)
	}
	return names
}

// WithModules applies an explicit module selection to this host profile.
// Missing names preserve their current state. The workflow-pack selection is
// consumed by the plugin loader and is intentionally ignored here.
func (p *RuntimeProfile) WithModules(selection map[string]bool) (*RuntimeProfile, error) {
	if p != nil && p.base != nil {
		if _, err := p.compiled().selectModules(selection); err != nil {
			return nil, err
		}
		next := cloneSelection(p.selection)
		if next.Modules == nil {
			next.Modules = map[string]bool{}
		}
		maps.Copy(next.Modules, selection)
		return p.base.ConfigureInstalled(p.settingsPath, next)
	}
	return p.withSelection(selection, CoreSelection{})
}

func (p *RuntimeProfile) withSelection(flags map[string]bool, core CoreSelection) (*RuntimeProfile, error) {
	profile := p.compiled()
	enabled, err := profile.selectModules(flags)
	if err != nil {
		return nil, err
	}
	nextCore := profile.core.overlay(core)
	sameFlags := maps.Equal(enabled, profile.enabled)
	if sameFlags && nextCore == profile.core {
		return p, nil
	}
	next, err := profile.assemble(enabled, nextCore)
	if err != nil {
		return nil, err
	}
	next.processDefaults = sameFlags && p.UsesProcessDefaults()
	return next, nil
}

// ModuleEnabled reports the effective state of a compiled module.
func (p *RuntimeProfile) ModuleEnabled(name string) bool {
	return p.compiled().enabled[name]
}

// SessionModules returns the enabled per-session recipes. A recipe starts
// after its declared compiled and engine-owned dependencies. The returned
// modules are value snapshots and can be passed directly to OpenScope.
func (p *RuntimeProfile) SessionModules() []ScopeModule {
	return p.liveModules(false)
}

// ToolServerModules returns recipes for the non-conversational stdio host.
func (p *RuntimeProfile) ToolServerModules() []ScopeModule {
	return p.liveModules(true)
}

func (p *RuntimeProfile) liveModules(toolServer bool) []ScopeModule {
	profile := p.compiled()
	return selectedScopeModules(profile.modules, profile.active, toolServer)
}

func selectedScopeModules(recipes []RuntimeModule, enabled map[string]bool, toolServer bool) []ScopeModule {
	modules := make([]ScopeModule, 0, len(recipes))
	for _, recipe := range recipes {
		if !enabled[recipe.Name] {
			continue
		}
		start, dependencies := recipe.Session, recipe.SessionRequires
		if toolServer {
			start, dependencies = recipe.ToolServer, recipe.ToolServerRequires
		}
		if start == nil {
			start = func(*ModuleScope) error { return nil }
		}
		modules = append(modules, ScopeModule{
			Name:      recipe.Name,
			Requires:  slices.Concat(recipe.Requires, dependencies),
			Start:     start,
			Revocable: !toolServer && recipe.Session != nil && recipe.SessionRevocable,
		})
	}
	return modules
}

func (p *RuntimeProfile) selectModules(selection map[string]bool) (map[string]bool, error) {
	nextEnabled := maps.Clone(p.enabled)
	for name, enabled := range selection {
		if name == bundledWorkflowModule {
			continue
		}
		if _, known := nextEnabled[name]; !known {
			return nil, fmt.Errorf("runtime module %q is not compiled into this host", name)
		}
		nextEnabled[name] = enabled
	}
	return nextEnabled, nil
}

func (p *RuntimeProfile) assemble(nextEnabled map[string]bool, core CoreSelection) (*RuntimeProfile, error) {
	providers, err := resolveCore(p.modules, nextEnabled, core)
	if err != nil {
		return nil, err
	}
	active, err := activeRuntimeModules(p.modules, nextEnabled, core)
	if err != nil {
		return nil, err
	}
	panels, err := composeWorkbenchPanels(p.modules, active, nil)
	if err != nil {
		return nil, err
	}

	// Validate both host graphs before running even a factory decorator.
	for _, toolServer := range []bool{false, true} {
		declarations := selectedScopeModules(p.modules, active, toolServer)
		owners := []string{"engine.tools"}
		if !toolServer {
			owners = append(owners, "engine.session", "engine.commands", "engine.hooks", "engine.activities", "engine.agent-definitions")
		}
		for _, name := range owners {
			declarations = append(declarations, ScopeModule{Name: name})
		}
		if _, err := dependencyOrder(declarations, func(m ScopeModule) (string, []string) { return m.Name, m.Requires }); err != nil {
			return nil, err
		}
	}

	groups := builtinToolGroupSelection(p.modules, active)
	var factories RuntimeFactories
	// Configure decorators receive copies of RuntimeFactories. Seed the map
	// before their closures are created so every wrapper observes this host's
	// immutable group choice.
	factories.builtinToolGroups = groups
	for _, module := range p.modules {
		if !active[module.Name] {
			configureDisabledRuntimeModule(module.Name, &factories)
			continue
		}
		if module.Configure == nil {
			continue
		}
		draft := factories
		if err := module.Configure(&draft); err != nil {
			return nil, fmt.Errorf("configure runtime module %q: %w", module.Name, err)
		}
		factories = draft
	}
	if nextEnabled["yhc.tools"] {
		// Skill remains loadable for commands and project scope, but its model
		// tool is part of the workspace catalog and must not be reintroduced
		// during session construction or restore when that group is absent.
		if !groups[tools.BuiltinToolGroupWorkspace] {
			factories.SkillTool = nil
		}
	}
	skillsEnabled := true
	if enabled, ok := nextEnabled["yhc.skills"]; ok && !enabled {
		skillsEnabled = false
		newTools := factories.NewTools
		if newTools != nil {
			factories.NewTools = func() *tools.Registry {
				r := newTools()
				r.Unregister("Skill")
				return r
			}
		}
	}
	if enabled, ok := nextEnabled["yhc.tools"]; ok && !enabled {
		skillsEnabled = false
		factories.SkillTool = nil
	}
	if enabled, ok := active[builtinToolModuleName(tools.BuiltinToolGroupWorkspace)]; ok && !enabled {
		skillsEnabled = false
	}
	if err := validateRuntimeFactories(factories, skillsEnabled); err != nil {
		return nil, err
	}
	return &RuntimeProfile{
		factories: factories,
		modules:   cloneRuntimeModules(p.modules),
		enabled:   nextEnabled,
		active:    active, panels: panels, core: core, providers: providers,
	}, nil
}

func activeRuntimeModules(modules []RuntimeModule, enabled map[string]bool, core CoreSelection) (map[string]bool, error) {
	active := maps.Clone(enabled)
	// Keep each group's requested state in enabled. The master switch only
	// suppresses the group nodes in this assembled host, so turning it back on
	// restores an earlier group selection instead of rewriting configuration.
	if !active["yhc.tools"] {
		for _, group := range tools.BuiltinToolGroups() {
			active[builtinToolModuleName(group)] = false
		}
	}
	selected := core.names()
	for _, module := range modules {
		if module.core != nil && !slices.Contains(selected, module.Name) {
			active[module.Name] = false
		}
	}
	for _, module := range modules {
		if !active[module.Name] {
			continue
		}
		for _, required := range module.Requires {
			if !active[required] {
				return nil, fmt.Errorf("enabled runtime module %q requires disabled module %q", module.Name, required)
			}
		}
	}
	return active, nil
}

func builtinToolGroupSelection(modules []RuntimeModule, active map[string]bool) map[string]bool {
	available := make(map[string]bool, len(modules))
	for _, module := range modules {
		available[module.Name] = true
	}
	groups := make(map[string]bool, len(tools.BuiltinToolGroups()))
	for _, group := range tools.BuiltinToolGroups() {
		name := builtinToolModuleName(group)
		groups[group] = !available[name] || active[name]
	}
	return groups
}

func configureDisabledRuntimeModule(name string, factories *RuntimeFactories) {
	switch name {
	case "yhc.tools":
		factories.NewTools = tools.NewRegistry
	case "yhc.commands":
		factories.NewCommands = commands.NewControlRegistry
	case "yhc.skills":
		factories.LoadSkills = func(string) (*skills.SkillRegistry, error) {
			return skills.NewSkillRegistry(), nil
		}
		factories.WorktreeSkills = func(registry *skills.SkillRegistry, _ string) (*skills.SkillRegistry, error) {
			if registry == nil {
				return skills.NewSkillRegistry(), nil
			}
			return registry, nil
		}
		factories.SkillTool = nil
	case "yhc.hooks":
		factories.NewHooks = hooks.NewExecutor
		factories.LoadShellHooks = func(configDir string) (*hooks.ShellHookConfig, error) {
			return &hooks.ShellHookConfig{Source: filepath.Join(configDir, ".claude", "hooks.json")}, nil
		}
	case "yhc.models":
		factories.NewModelRuntime = func(context.Context, provider.ConfiguredRuntimeOptions) (*provider.Runtime, error) {
			return nil, fmt.Errorf("model runtime module is disabled by configuration")
		}
	}
}

func validateRuntimeFactories(factories RuntimeFactories, requireSkillTool bool) error {
	switch {
	case factories.NewTools == nil:
		return fmt.Errorf("runtime profile requires NewTools")
	case factories.NewCommands == nil:
		return fmt.Errorf("runtime profile requires NewCommands")
	case factories.NewHooks == nil:
		return fmt.Errorf("runtime profile requires NewHooks")
	case factories.LoadShellHooks == nil:
		return fmt.Errorf("runtime profile requires LoadShellHooks")
	case factories.LoadSkills == nil:
		return fmt.Errorf("runtime profile requires LoadSkills")
	case requireSkillTool && factories.SkillTool == nil:
		return fmt.Errorf("runtime profile requires SkillTool")
	case factories.WorktreeSkills == nil:
		return fmt.Errorf("runtime profile requires WorktreeSkills")
	case factories.NewModelRuntime == nil:
		return fmt.Errorf("runtime profile requires NewModelRuntime")
	}
	return nil
}

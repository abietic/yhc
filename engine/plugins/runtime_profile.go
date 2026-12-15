package plugins

import (
	"context"
	"fmt"
	"slices"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
)

// RuntimeFactories are the construction points for one trusted Go host.
// Registry and executor factories must return a fresh, non-nil owner on each
// call. Loaders obey the same error and project-scope contracts as the built-ins.
type RuntimeFactories struct {
	services          map[any]any
	builtinToolGroups map[string]bool
	NewTools          func() *tools.Registry
	NewCommands       func() *commands.Registry
	NewHooks          func() *hooks.Executor
	LoadShellHooks    func(string) (*hooks.ShellHookConfig, error)
	SkillTool         func(*skills.SkillRegistry) tools.ToolImpl
	LoadSkills        func(string) (*skills.SkillRegistry, error)
	WorktreeSkills    func(*skills.SkillRegistry, string) (*skills.SkillRegistry, error)
	NewModelRuntime   func(context.Context, provider.ConfiguredRuntimeOptions) (*provider.Runtime, error)
}

// RuntimeModule supplies or decorates factories during host construction.
// Configure runs once after Requires, before any sessions start.
// It must only configure factories; resource ownership begins when a factory runs.
type RuntimeModule struct {
	core *coreModule
	Name string
	// WorkbenchPanels contributes immutable descriptors to a host-owned
	// workbench projection. It has no executable callback or renderer asset.
	WorkbenchPanels []WorkbenchPanel
	// Requires selects and orders the compiled host factories that this module
	// decorates.
	Requires []string
	// SessionRequires names live owners supplied by the QueryEngine session
	// scope. They are deliberately not part of profile compilation because the
	// engine, rather than the profile, owns their lifetime.
	SessionRequires []string
	Configure       func(*RuntimeFactories) error
	// Tools constructs fresh implementations for one host registry. It must
	// be side-effect free: configuration validation can build a disposable
	// registry. Active modules contribute in dependency order.
	Tools func() []tools.ToolImpl
	// Session starts the per-session contribution after the engine has provided
	// its live resources. It may register cleanup through ModuleScope.
	Session func(*ModuleScope) error
	// SessionRevocable allows the host to revoke only Session contributions at an idle boundary.
	// Host factories, static tools, panels and standalone MCP remain unchanged.
	SessionRevocable bool
	// ToolServer runs only for the standalone MCP server.
	ToolServer         func(*ModuleScope) error
	ToolServerRequires []string
}

// RuntimeProfile holds the compiled factories shared by one host and its
// descendants. Its zero value and a nil pointer select the built-in profile.
type RuntimeProfile struct {
	core            CoreSelection
	providers       coreProviders
	processDefaults bool
	factories       RuntimeFactories
	modules         []RuntimeModule
	enabled         map[string]bool
	active          map[string]bool
	panels          []WorkbenchPanel

	// settingsPath and packageMCP are host-local configuration snapshots. They
	// are populated by the command composition boundary.
	base         *RuntimeProfile
	selection    Selection
	settingsPath string
	packageMCP   map[string]*mcp.MCPServerConfig
}

// BuiltinRuntimeModules returns the standard host composition in startup order.
// Each call returns a new slice that a Go host can use to assemble an explicit profile.
func BuiltinRuntimeModules() []RuntimeModule {
	modules := []RuntimeModule{
		{Name: "yhc.tools", Configure: func(f *RuntimeFactories) error {
			f.NewTools = func() *tools.Registry { return tools.NewBuiltinRegistryForGroups(f.builtinToolGroups) }
			return nil
		}},
		{Name: "yhc.commands", Configure: func(f *RuntimeFactories) error {
			f.NewCommands = func() *commands.Registry {
				r := commands.NewRegistry()
				commands.RegisterDefaults(r)
				return r
			}
			return nil
		}},
		{Name: "yhc.skills", Configure: func(f *RuntimeFactories) error {
			f.LoadSkills = skills.LoadDefaultSkills
			f.WorktreeSkills = (*skills.SkillRegistry).ForProjectDirectory
			f.SkillTool = tools.SkillToolForRegistry
			return nil
		}},
		{Name: "yhc.hooks", Configure: func(f *RuntimeFactories) error {
			f.NewHooks = hooks.NewExecutor
			f.LoadShellHooks = hooks.LoadShellHooks
			return nil
		}},
		{Name: "yhc.models", Configure: func(f *RuntimeFactories) error {
			f.NewModelRuntime = provider.NewConfiguredRuntime
			return nil
		}},
	}
	for _, group := range tools.BuiltinToolGroups() {
		modules = append(modules, RuntimeModule{
			Name:     builtinToolModuleName(group),
			Requires: []string{"yhc.tools"},
			Configure: func(*RuntimeFactories) error {
				return nil
			},
		})
	}
	return append(modules, slices.Concat(builtinSessionActivities(), builtinCoreModules())...)
}

const builtinToolModulePrefix = "yhc.tools."

func builtinToolModuleName(group string) string { return builtinToolModulePrefix + group }

var builtinProfile = func() *RuntimeProfile {
	p, err := ComposeRuntimeProfile(BuiltinRuntimeModules()...)
	if err != nil {
		panic(err)
	}
	return p
}()

// NewRuntimeProfile starts with the built-in factories. Each module receives
// a private draft of its predecessor's configuration. A rejected module never
// publishes a partial profile. No files, providers or sessions are opened here.
func NewRuntimeProfile(modules ...RuntimeModule) (*RuntimeProfile, error) {
	return ComposeRuntimeProfile(slices.Concat(BuiltinRuntimeModules(), modules)...)
}

// ComposeRuntimeProfile builds the named modules in dependency order. Use this
// when replacing a built-in module instead of extending the standard profile.
func ComposeRuntimeProfile(modules ...RuntimeModule) (*RuntimeProfile, error) {
	return ComposeSelectedRuntimeProfile(nil, modules...)
}

// ComposeSelectedRuntimeProfile assembles a host directly from recipes.
// Disabled modules never run Configure, even on the first assembly.
func ComposeSelectedRuntimeProfile(selection map[string]bool, modules ...RuntimeModule) (*RuntimeProfile, error) {
	return ComposeConfiguredRuntimeProfile(Selection{Modules: selection}, modules...)
}

// ComposeConfiguredRuntimeProfile selects providers and flags together before configuring any module.
// It also supports consumers that depend on a non-default core provider at startup.
func ComposeConfiguredRuntimeProfile(selection Selection, modules ...RuntimeModule) (*RuntimeProfile, error) {
	// Hosts with explicit pre-scope factory recipes used to receive these
	// services from the engine. Supply the standard recipes unless replaced.
	for _, activity := range slices.Concat(builtinSessionActivities(), builtinCoreModules()) {
		if !slices.ContainsFunc(modules, func(m RuntimeModule) bool { return m.Name == activity.Name }) {
			modules = append(slices.Clip(modules), activity)
		}
	}
	ordered, err := orderRuntimeModules(modules)
	if err != nil {
		return nil, err
	}
	profile := &RuntimeProfile{modules: cloneRuntimeModules(ordered), enabled: enabledRuntimeModules(ordered)}
	enabled, err := profile.selectModules(selection.Modules)
	if err != nil {
		return nil, err
	}
	return profile.assemble(enabled, defaultCore.overlay(selection.Core))
}

func cloneRuntimeModules(modules []RuntimeModule) []RuntimeModule {
	cloned := make([]RuntimeModule, len(modules))
	for i, module := range modules {
		cloned[i] = module
		cloned[i].WorkbenchPanels = cloneWorkbenchPanels(module.WorkbenchPanels)
		cloned[i].Requires = append([]string(nil), module.Requires...)
		cloned[i].ToolServerRequires = slices.Clone(module.ToolServerRequires)
		cloned[i].SessionRequires = append([]string(nil), module.SessionRequires...)
	}
	return cloned
}

func enabledRuntimeModules(modules []RuntimeModule) map[string]bool {
	enabled := make(map[string]bool, len(modules))
	for _, module := range modules {
		enabled[module.Name] = true
	}
	return enabled
}

// Prefer the first ready module in declaration order. Validate the entire
// graph before running any Configure function, including independent modules.
func orderRuntimeModules(modules []RuntimeModule) ([]RuntimeModule, error) {
	for _, m := range modules {
		if m.core != nil && (!m.core.valid() || validateSelectionName(m.Name) != nil) {
			return nil, fmt.Errorf("invalid core provider %q", m.Name)
		}
		if m.Name == bundledWorkflowModule || (m.core == nil && m.Configure == nil && m.Tools == nil && m.Session == nil && m.ToolServer == nil && len(m.WorkbenchPanels) == 0) {
			return nil, fmt.Errorf("invalid runtime module %q: expected a host contribution", m.Name)
		}
		if err := validateOwnerPanels(m.WorkbenchPanels); err != nil {
			return nil, fmt.Errorf("invalid runtime module %q workbench panels: %w", m.Name, err)
		}
	}
	return dependencyOrder(modules, func(m RuntimeModule) (string, []string) { return m.Name, m.Requires })
}

// Factories returns a value copy. Mutating it does not modify the profile.
func (p *RuntimeProfile) Factories() RuntimeFactories {
	if p.UsesProcessDefaults() {
		factories := p.compiled().factories
		factories.NewTools = tools.NewDefaultRegistry
		return factories
	}
	return p.factories
}

// UsesProcessDefaults reports whether this host uses the original process-level
// compatibility bindings. An explicitly composed profile owns its own registries.
func (p *RuntimeProfile) UsesProcessDefaults() bool {
	return p == nil || p.factories.NewTools == nil || p.processDefaults
}

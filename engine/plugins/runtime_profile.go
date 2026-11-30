package plugins

import (
	"context"
	"fmt"
	"slices"
	"strings"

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
	services        map[any]any
	NewTools        func() *tools.Registry
	NewCommands     func() *commands.Registry
	NewHooks        func() *hooks.Executor
	LoadShellHooks  func(string) (*hooks.ShellHookConfig, error)
	SkillTool       func(*skills.SkillRegistry) tools.ToolImpl
	LoadSkills      func(string) (*skills.SkillRegistry, error)
	WorktreeSkills  func(*skills.SkillRegistry, string) (*skills.SkillRegistry, error)
	NewModelRuntime func(context.Context, provider.ConfiguredRuntimeOptions) (*provider.Runtime, error)
}

// RuntimeModule supplies or decorates factories during host construction.
// Configure runs once after Requires, before any sessions start.
// It must only configure factories; resource ownership begins when a factory runs.
type RuntimeModule struct {
	Name      string
	Requires  []string
	Configure func(*RuntimeFactories) error
}

// RuntimeProfile holds the compiled factories shared by one host and its
// descendants. Its zero value and a nil pointer select the built-in profile.
type RuntimeProfile struct {
	factories RuntimeFactories
	modules   []RuntimeModule
	enabled   map[string]bool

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
	return []RuntimeModule{
		{Name: "yhc.tools", Configure: func(f *RuntimeFactories) error {
			f.NewTools = tools.NewBuiltinRegistry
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
}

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
	ordered, err := orderRuntimeModules(modules)
	if err != nil {
		return nil, err
	}
	profile := &RuntimeProfile{modules: cloneRuntimeModules(ordered), enabled: enabledRuntimeModules(ordered)}
	enabled, err := profile.selectModules(selection)
	if err != nil {
		return nil, err
	}
	return profile.assemble(enabled)
}

func cloneRuntimeModules(modules []RuntimeModule) []RuntimeModule {
	cloned := make([]RuntimeModule, len(modules))
	for i, module := range modules {
		cloned[i] = module
		cloned[i].Requires = append([]string(nil), module.Requires...)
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
	byName := make(map[string]bool, len(modules))
	for _, m := range modules {
		if validateSelectionName(m.Name) != nil || m.Name == bundledWorkflowModule || m.Configure == nil {
			return nil, fmt.Errorf("runtime module requires a canonical name and configure function")
		}
		if _, ok := byName[m.Name]; ok {
			return nil, fmt.Errorf("duplicate runtime module %q", m.Name)
		}
		byName[m.Name] = false
	}
	for _, m := range modules {
		for _, dep := range m.Requires {
			if _, ok := byName[dep]; !ok {
				return nil, fmt.Errorf("runtime module %q requires unknown module %q", m.Name, dep)
			}
		}
	}
	ordered := make([]RuntimeModule, 0, len(modules))
	for len(ordered) < len(modules) {
		next := slices.IndexFunc(modules, func(m RuntimeModule) bool {
			return !byName[m.Name] && !slices.ContainsFunc(m.Requires, func(dep string) bool { return !byName[dep] })
		})
		if next < 0 {
			var pending []string
			for _, m := range modules {
				if !byName[m.Name] {
					pending = append(pending, m.Name)
				}
			}
			return nil, fmt.Errorf("runtime module dependency cycle blocks %s", strings.Join(pending, ", "))
		}
		m := modules[next]
		byName[m.Name] = true
		ordered = append(ordered, m)
	}
	return ordered, nil
}

// Factories returns a value copy. Mutating it does not modify the profile.
func (p *RuntimeProfile) Factories() RuntimeFactories {
	if p.UsesProcessDefaults() {
		factories := builtinProfile.factories
		factories.NewTools = tools.NewDefaultRegistry
		return factories
	}
	return p.factories
}

// UsesProcessDefaults reports whether this host uses the original process-level
// compatibility bindings. An explicitly composed profile owns its own registries.
func (p *RuntimeProfile) UsesProcessDefaults() bool {
	return p == nil || p.factories.NewTools == nil
}

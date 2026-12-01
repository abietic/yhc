package plugins

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/compose"

	"github.com/abietic/yhc/engine/transcript"
)

// TraversalInput identifies an invocation in the durable project graph.
type TraversalInput struct {
	RunID         string
	InputRevision uint64
}

// Traversal runs the project graph with the host's checkpoint and resume options.
type Traversal func(context.Context, TraversalInput, ...compose.Option) error

// CompileTraversal builds the host graph with a step limit. Zero requests the standard graph.
type CompileTraversal func(maxSteps int) (Traversal, error)

// TraversalProvider binds a traversal to the host compiler.
type TraversalProvider func(CompileTraversal) (Traversal, error)

// PermissionAction describes the registered implementation selected for execution.
type PermissionAction struct {
	Tool     string
	ReadOnly bool
}

// PermissionProvider may veto an action. A nil result continues native adjudication.
type PermissionProvider func(context.Context, PermissionAction) error

// PersistenceProvider constructs a compatible session transcript recorder.
type PersistenceProvider = transcript.RecorderFactory

// CoreSelection contains host module IDs. Omitted roles inherit their current selection.
type CoreSelection struct {
	Query       string `json:"query,omitempty"`
	Permission  string `json:"permission,omitempty"`
	Persistence string `json:"persistence,omitempty"`
}

// Set selects one role by its configuration name.
func (s *CoreSelection) Set(role, name string) error {
	if err := validateSelectionName(name); err != nil {
		return fmt.Errorf("invalid core provider %q: %w", name, err)
	}
	switch role {
	case "query":
		s.Query = name
	case "permission":
		s.Permission = name
	case "persistence":
		s.Persistence = name
	default:
		return fmt.Errorf("unknown core role %q", role)
	}
	return nil
}

func (s CoreSelection) overlay(next CoreSelection) CoreSelection {
	if next.Query != "" {
		s.Query = next.Query
	}
	if next.Permission != "" {
		s.Permission = next.Permission
	}
	if next.Persistence != "" {
		s.Persistence = next.Persistence
	}
	return s
}

var defaultCore = CoreSelection{Query: "yhc.project-graph", Permission: "yhc.permission", Persistence: "yhc.jsonl"}

type coreProviders struct {
	query       TraversalProvider
	permission  PermissionProvider
	persistence PersistenceProvider
}

type coreModule struct {
	role string
	coreProviders
	nativePermission bool
}

// NewTraversalModule registers a traversal implementation for configuration selection.
func NewTraversalModule(name string, provide TraversalProvider) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "query", coreProviders: coreProviders{query: provide}}}
}

// NewPermissionModule registers an additional permission gate for a trusted host.
func NewPermissionModule(name string, provide PermissionProvider) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "permission", coreProviders: coreProviders{permission: provide}}}
}

// NewPersistenceModule registers a per-session recorder factory.
func NewPersistenceModule(name string, provide PersistenceProvider) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "persistence", coreProviders: coreProviders{persistence: provide}}}
}

func builtinCoreModules() []RuntimeModule {
	native := NewPermissionModule(defaultCore.Permission, nil)
	native.core.nativePermission = true
	return []RuntimeModule{
		NewTraversalModule(defaultCore.Query, func(compile CompileTraversal) (Traversal, error) { return compile(0) }),
		native,
		NewPersistenceModule(defaultCore.Persistence, transcript.NewRecorder),
		NewTraversalModule("yhc.bounded-graph", func(compile CompileTraversal) (Traversal, error) { return compile(256) }),
		NewPermissionModule("yhc.read-only", func(_ context.Context, a PermissionAction) error {
			if !a.ReadOnly {
				return fmt.Errorf("read-only permission module denied %s", a.Tool)
			}
			return nil
		}),
		NewPersistenceModule("yhc.jsonl-sync", transcript.NewSyncRecorder),
	}
}

func (c *coreModule) valid() bool {
	return c.query != nil || c.permission != nil || c.persistence != nil || c.nativePermission
}

// resolveCore validates every selected role before any module callback runs.
func resolveCore(modules []RuntimeModule, enabled map[string]bool, selection CoreSelection) (coreProviders, error) {
	catalog := make(map[string]*coreModule, len(modules))
	for _, module := range modules {
		catalog[module.Name] = module.core
	}
	lookup := func(role, name string) (*coreModule, error) {
		if !enabled[name] {
			return nil, fmt.Errorf("core %s provider %q is missing or disabled", role, name)
		}
		module := catalog[name]
		if module == nil || module.role != role {
			return nil, fmt.Errorf("module %q does not provide core %s", name, role)
		}
		return module, nil
	}
	query, err := lookup("query", selection.Query)
	if err != nil {
		return coreProviders{}, err
	}
	permission, err := lookup("permission", selection.Permission)
	if err != nil {
		return coreProviders{}, err
	}
	persistence, err := lookup("persistence", selection.Persistence)
	if err != nil {
		return coreProviders{}, err
	}
	return coreProviders{query: query.query, permission: permission.permission, persistence: persistence.persistence}, nil
}

func (p *RuntimeProfile) compiled() *RuntimeProfile {
	if p == nil || len(p.modules) == 0 {
		return builtinProfile
	}
	return p
}

func (p *RuntimeProfile) CoreSelection() CoreSelection         { return p.compiled().core }
func (p *RuntimeProfile) TraversalProvider() TraversalProvider { return p.compiled().providers.query }
func (p *RuntimeProfile) PermissionProvider() PermissionProvider {
	return p.compiled().providers.permission
}

func (p *RuntimeProfile) PersistenceProvider() PersistenceProvider {
	return p.compiled().providers.persistence
}

// CoreOptions lists the enabled implementations that each role can select.
func (p *RuntimeProfile) CoreOptions() map[string][]string {
	profile := p.compiled()
	options := map[string][]string{}
	for _, module := range profile.modules {
		if module.core != nil && profile.enabled[module.Name] {
			role := module.core.role
			options[role] = append(options[role], module.Name)
		}
	}
	return options
}

// WithCore returns an independent profile with the supplied roles overlaid.
func (p *RuntimeProfile) WithCore(core CoreSelection) (*RuntimeProfile, error) {
	if p != nil && p.base != nil {
		selection := p.selection
		selection.Core = selection.Core.overlay(core)
		return p.base.ConfigureInstalled(p.settingsPath, selection)
	}
	return p.withSelection(nil, core)
}

package engine

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

var agentDefinitionDirs = plugins.NewRuntimeService[func(string) []string]("project agent definition directories")

// NewAgentDefinitionDirsModule supplies project directories in increasing
// precedence. Built-ins, user definitions and Markdown validation stay native.
func NewAgentDefinitionDirsModule(name string, dirs func(cwd string) []string) plugins.RuntimeModule {
	return plugins.RuntimeModule{Name: name, Configure: func(f *plugins.RuntimeFactories) error {
		if dirs == nil {
			return fmt.Errorf("agent definition module %q requires a directory selector", name)
		}
		return agentDefinitionDirs.Provide(f, dirs)
	}}
}

// Published catalogs are immutable. Executors keep a private map for mutable
// pending memory-snapshot decisions. Inspection and model schemas use this view.
type sessionAgentCatalog struct {
	definitions map[string]BuiltInAgentDef
	source      *sessionAgentCatalog // Non-nil only for a constructor-decorated catalog.
	types       []tools.AgentTypeInfo
	description string
	diagnostic  error
}

func loadSessionAgentCatalog(profile *plugins.RuntimeProfile, cwd string) *sessionAgentCatalog {
	selectDirs, ok := agentDefinitionDirs.Lookup(profile.Factories())
	if !ok {
		selectDirs = projectAgentDirs
	}
	definitions, errs := loadAgentDefinitionDirs(selectDirs(cwd))
	return newSessionAgentCatalog(definitions, errors.Join(errs...))
}

func newSessionAgentCatalog(definitions map[string]BuiltInAgentDef, diagnostic error) *sessionAgentCatalog {
	types := make([]tools.AgentTypeInfo, 0, len(definitions))
	for _, def := range definitions {
		types = append(types, tools.AgentTypeInfo{Name: def.Name, WhenToUse: def.WhenToUse, Tools: def.Tools})
	}
	return &sessionAgentCatalog{definitions: definitions, types: types, description: tools.AgentTypeDescription(types), diagnostic: diagnostic}
}

func cloneAgentDefinition(def BuiltInAgentDef) BuiltInAgentDef {
	def.Tools = slices.Clone(def.Tools)
	def.DisallowedTools = slices.Clone(def.DisallowedTools)
	if def.PendingSnapshotUpdate != nil {
		pending := *def.PendingSnapshotUpdate
		def.PendingSnapshotUpdate = &pending
	}
	return def
}

func cloneAgentDefinitions(defs map[string]BuiltInAgentDef) map[string]BuiltInAgentDef {
	out := make(map[string]BuiltInAgentDef, len(defs))
	for name, def := range defs {
		out[name] = cloneAgentDefinition(def)
	}
	return out
}

// Linked constructors can edit the standalone executor's initial definitions.
// Retain just those explicit edits when project discovery is refreshed.
func (e *SubAgentExecutor) captureAgentDefinitionOverrides() {
	if e.initialAgentDefinitions == nil && len(e.AgentDefinitions) == 0 {
		return
	}
	edits := make(map[string]*BuiltInAgentDef)
	for key, def := range e.AgentDefinitions {
		if original, ok := e.initialAgentDefinitions[key]; ok && reflect.DeepEqual(original, def) {
			continue
		}
		value := cloneAgentDefinition(def)
		edits[key] = &value
	}
	for key := range e.initialAgentDefinitions {
		if _, ok := e.AgentDefinitions[key]; ok {
			continue
		}
		edits[key] = nil
	}
	e.definitionOverrides = edits
	e.initialAgentDefinitions = nil
}

func (c *sessionAgentCatalog) forExecutor(child *SubAgentExecutor) *sessionAgentCatalog {
	if c != nil && c.source != nil {
		c = c.source
	}
	if c == nil || child == nil || len(child.definitionOverrides) == 0 {
		return c
	}
	defs := maps.Clone(c.definitions)
	for key, value := range child.definitionOverrides {
		if value == nil {
			delete(defs, key)
		} else {
			defs[key] = *value
		}
	}
	if len(defs) == 0 {
		defs = GetBuiltInAgentDefs()
	}
	decorated := newSessionAgentCatalog(defs, c.diagnostic)
	decorated.source = c
	return decorated
}

// Called with the engine lock at an admitted project or executor switch.
func (e *QueryEngine) bindAgentCatalogLocked(c *sessionAgentCatalog, child *SubAgentExecutor) {
	e.agentCatalog = c
	if child == nil || c == nil {
		return
	}
	child.agentDefinitionsMu.Lock()
	child.AgentDefinitions = cloneAgentDefinitions(c.definitions)
	child.agentDefinitionsMu.Unlock()
	// Keep the legacy registry inspection surface on the root. Children
	// borrow it, and each engine projects its own catalog for model calls.
	if e.config.toolScope == nil {
		tools.SetAgentTypeDescriptionsForRegistry(e.toolRegistry, c.types)
	}
}

// ReloadAgentDefinitions replaces the active generation only after every
// definition validates. A concurrent restore or reload retires the candidate.
func (e *QueryEngine) ReloadAgentDefinitions() error {
	e.mu.Lock()
	previous, cwd, profile := e.agentCatalog, e.config.CWD, e.config.RuntimeProfile
	closed := e.promptRouteClosed
	e.mu.Unlock()
	if closed || previous == nil {
		return errors.New("no active project agent catalog")
	}
	candidate := loadSessionAgentCatalog(profile, cwd)
	if candidate.diagnostic != nil {
		return fmt.Errorf("reload agent definitions: %w", candidate.diagnostic)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.promptRouteClosed || e.agentCatalog != previous {
		return errors.New("project agent catalog changed during reload")
	}
	e.bindAgentCatalogLocked(candidate.forExecutor(e.subagentExecutor), e.subagentExecutor)
	_ = e.subagentExecutor.InitializeAgentMemorySnapshots()
	return nil
}

// AgentDefinition returns a copy of the active definition for an editor.
func (e *QueryEngine) AgentDefinition(name string) (BuiltInAgentDef, bool) {
	e.mu.Lock()
	c := e.agentCatalog
	e.mu.Unlock()
	if c == nil {
		return BuiltInAgentDef{}, false
	}
	def, ok := findAgentDefinition(c.definitions, name)
	return cloneAgentDefinition(def), ok
}

func findAgentDefinition(defs map[string]BuiltInAgentDef, name string) (BuiltInAgentDef, bool) {
	if def, ok := defs[name]; ok {
		return def, true
	}
	for key, def := range defs {
		if strings.EqualFold(key, name) {
			return def, true
		}
	}
	return BuiltInAgentDef{}, false
}

func (c *sessionAgentCatalog) inspection() plugins.SessionAgentDefinitionsSnapshot {
	view := plugins.SessionAgentDefinitionsSnapshot{Definitions: make(map[string]commands.AgentInfo)}
	if c == nil {
		return view
	}
	if c.diagnostic != nil {
		view.Diagnostic = c.diagnostic.Error()
	}
	for key, def := range c.definitions {
		view.Definitions[key] = commands.AgentInfo{
			Name: def.Name, WhenToUse: def.WhenToUse,
			Tools: slices.Clone(def.Tools), DisallowedTools: slices.Clone(def.DisallowedTools),
			MaxTurns: def.MaxTurns, ReadOnly: def.ReadOnly,
			Source: def.Source, FilePath: def.FilePath,
		}
	}
	return view
}

// sessionAgentDefinitions returns an immutable plugin projection of the live
// catalog. The catalog generation itself is replaced atomically under e.mu;
// inspection creates fresh maps and slices for every extension read.
func (e *QueryEngine) sessionAgentDefinitions() plugins.SessionAgentDefinitionsSnapshot {
	e.mu.Lock()
	c := e.agentCatalog
	e.mu.Unlock()
	return c.inspection()
}

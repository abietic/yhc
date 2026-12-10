package plugins

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/cloudwego/eino/compose"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/recovery"
	"github.com/abietic/yhc/engine/scheduling"
	"github.com/abietic/yhc/engine/services"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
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

const (
	TerminalDriverBubbleTea  = "bubble-tea"
	TerminalDriverPlain      = "plain"
	DesktopRendererWorkbench = "workbench"
	DesktopRendererSessions  = "sessions"
)

// TerminalApplication describes a trusted terminal presentation. The host owns
// program startup, shutdown and terminal restoration. A linked module may wrap
// the Bubble Tea model before the host starts the program.
type TerminalApplication struct {
	Driver    string
	WrapModel func(tea.Model) tea.Model
}

// CoreSelection contains host module IDs. Omitted roles inherit their current selection.
type CoreSelection struct {
	TUI               string `json:"tui,omitempty"`
	DesktopRenderer   string `json:"desktopRenderer,omitempty"`
	Scheduling        string `json:"scheduling,omitempty"`
	ModelRecovery     string `json:"modelRecovery,omitempty"`
	ToolVisibility    string `json:"toolVisibility,omitempty"`
	Context           string `json:"context,omitempty"`
	Compaction        string `json:"compaction,omitempty"`
	Query             string `json:"query,omitempty"`
	Permission        string `json:"permission,omitempty"`
	Persistence       string `json:"persistence,omitempty"`
	PromptSuggestions string `json:"promptSuggestions,omitempty"`
	Background        string `json:"background,omitempty"`
}

func (s CoreSelection) names() []string {
	return []string{s.TUI, s.DesktopRenderer, s.Query, s.Permission, s.Persistence, s.Context, s.Compaction, s.ToolVisibility, s.ModelRecovery, s.Scheduling, s.PromptSuggestions, s.Background}
}

// Set selects one role by its configuration name.
func (s *CoreSelection) Set(role, name string) error {
	if err := validateSelectionName(name); err != nil {
		return fmt.Errorf("invalid core provider %q: %w", name, err)
	}
	switch role {
	case "tui":
		s.TUI = name
	case "desktopRenderer":
		s.DesktopRenderer = name
	case "scheduling":
		s.Scheduling = name
	case "modelRecovery":
		s.ModelRecovery = name
	case "toolVisibility":
		s.ToolVisibility = name
	case "context":
		s.Context = name
	case "compaction":
		s.Compaction = name
	case "query":
		s.Query = name
	case "permission":
		s.Permission = name
	case "persistence":
		s.Persistence = name
	case "promptSuggestions":
		s.PromptSuggestions = name
	case "background":
		s.Background = name
	default:
		return fmt.Errorf("unknown core role %q", role)
	}
	return nil
}

func (s CoreSelection) overlay(next CoreSelection) CoreSelection {
	if next.TUI != "" {
		s.TUI = next.TUI
	}
	if next.DesktopRenderer != "" {
		s.DesktopRenderer = next.DesktopRenderer
	}
	if next.Scheduling != "" {
		s.Scheduling = next.Scheduling
	}
	if next.ModelRecovery != "" {
		s.ModelRecovery = next.ModelRecovery
	}
	if next.ToolVisibility != "" {
		s.ToolVisibility = next.ToolVisibility
	}
	if next.Context != "" {
		s.Context = next.Context
	}
	if next.Compaction != "" {
		s.Compaction = next.Compaction
	}
	if next.Query != "" {
		s.Query = next.Query
	}
	if next.Permission != "" {
		s.Permission = next.Permission
	}
	if next.Persistence != "" {
		s.Persistence = next.Persistence
	}
	if next.PromptSuggestions != "" {
		s.PromptSuggestions = next.PromptSuggestions
	}
	if next.Background != "" {
		s.Background = next.Background
	}
	return s
}

var defaultCore = CoreSelection{
	TUI: "yhc.bubble-tea", DesktopRenderer: "yhc.workbench",
	Scheduling:     "yhc.scheduling",
	ModelRecovery:  "yhc.model-recovery",
	ToolVisibility: "yhc.tool-visibility", Context: "yhc.context", Compaction: "yhc.compaction",
	Query: "yhc.project-graph", Permission: "yhc.permission", Persistence: "yhc.jsonl",
	PromptSuggestions: "yhc.model-suggestions", Background: "yhc.session-memory",
}

type coreProviders struct {
	externalStorage   *storageProcess
	tui               TerminalApplication
	desktopRenderer   string
	scheduling        *scheduling.Policy
	modelRecovery     recovery.Policy
	visibility        func(string) bool
	preparation       compact.ContextPreparation
	compaction        compact.CompactionPolicy
	query             TraversalProvider
	permission        PermissionProvider
	persistence       PersistenceProvider
	storage           session.Storage
	promptSuggestions PromptSuggestionsFactory
	background        BackgroundFactory
}

type coreModule struct {
	role string
	coreProviders
	nativePermission bool
	nativeVisibility bool
}

// NewToolVisibilityModule narrows the model's tool list by canonical schema name.
// The predicate must be pure and safe for concurrent use across sessions.
func NewToolVisibilityModule(name string, visible func(string) bool) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "toolVisibility", coreProviders: coreProviders{visibility: visible}}}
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
	if provide == nil {
		return NewSessionStorageModule(name, nil)
	}
	module := NewSessionStorageModule(name, session.NewJSONLStorage(provide))
	module.core.persistence = provide
	return module
}

// NewSessionStorageModule binds reads, writes and fork publication to one backend.
func NewSessionStorageModule(name string, store session.Storage) RuntimeModule {
	if store != nil {
		store = &boundStorage{Storage: store}
	}
	return RuntimeModule{Name: name, core: &coreModule{role: "persistence", coreProviders: coreProviders{storage: store}}}
}

type boundStorage struct {
	session.Storage
}

func (s boundStorage) OpenRecorder(id, dir string) (*transcript.Recorder, error) {
	recorder, err := s.Storage.OpenRecorder(id, dir)
	if err != nil {
		return nil, err
	}
	return transcript.ValidateRecorder(recorder, id, dir)
}

// NewContextModule registers preparation of model-visible history.
func NewContextModule(name string, prepare compact.ContextPreparation) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "context", coreProviders: coreProviders{preparation: prepare}}}
}

// NewCompactionModule registers automatic, manual and overflow transformations.
func NewCompactionModule(name string, policy compact.CompactionPolicy) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "compaction", coreProviders: coreProviders{compaction: policy}}}
}

// NewModelRecoveryModule registers a pure, concurrency-safe filter on optional
// actions. The engine retains admission, attempt budgets and settlement.
func NewModelRecoveryModule(name string, policy recovery.Policy) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "modelRecovery", coreProviders: coreProviders{modelRecovery: policy}}}
}

// NewSchedulingModule binds optional activities and the root agent pool's cap.
func NewSchedulingModule(name string, policy scheduling.Policy) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "scheduling", coreProviders: coreProviders{scheduling: &policy}}}
}

// NewPromptSuggestionsModule registers a session-local prompt-suggestion factory.
// The session module retains request admission and cancellation at the engine boundary.
func NewPromptSuggestionsModule(name string, factory PromptSuggestionsFactory) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "promptSuggestions", coreProviders: coreProviders{promptSuggestions: factory}}}
}

// NewBackgroundModule registers a session-local background-service factory.
// The session module starts, joins, and releases each returned instance.
func NewBackgroundModule(name string, factory BackgroundFactory) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "background", coreProviders: coreProviders{background: factory}}}
}

// NewTUIModule registers a linked terminal descriptor. It cannot own the
// terminal because the CLI host owns recovery and cleanup.
func NewTUIModule(name string, app TerminalApplication) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "tui", coreProviders: coreProviders{tui: app}}}
}

// NewDesktopRendererModule registers a packaged renderer identifier. Renderers
// are restricted to files bundled by the Desktop host.
func NewDesktopRendererModule(name, renderer string) RuntimeModule {
	return RuntimeModule{Name: name, core: &coreModule{role: "desktopRenderer", coreProviders: coreProviders{desktopRenderer: renderer}}}
}

func validTerminalApplication(app TerminalApplication) bool {
	return (app.Driver == TerminalDriverBubbleTea || app.Driver == TerminalDriverPlain) &&
		(app.Driver != TerminalDriverPlain || app.WrapModel == nil)
}

func validDesktopRenderer(renderer string) bool {
	return renderer == DesktopRendererWorkbench || renderer == DesktopRendererSessions
}

var (
	builtinJSONLStorageModule = NewPersistenceModule(defaultCore.Persistence, transcript.NewRecorder)
	builtinSyncStorageModule  = NewPersistenceModule("yhc.jsonl-sync", transcript.NewSyncRecorder)
)

func builtinCoreModules() []RuntimeModule {
	native := NewPermissionModule(defaultCore.Permission, nil)
	native.core.nativePermission = true
	visibility := NewToolVisibilityModule(defaultCore.ToolVisibility, nil)
	visibility.core.nativeVisibility = true
	return []RuntimeModule{
		NewTUIModule(defaultCore.TUI, TerminalApplication{Driver: TerminalDriverBubbleTea}),
		NewTUIModule("yhc.plain", TerminalApplication{Driver: TerminalDriverPlain}),
		NewDesktopRendererModule(defaultCore.DesktopRenderer, DesktopRendererWorkbench),
		NewDesktopRendererModule("yhc.sessions", DesktopRendererSessions),
		NewSchedulingModule(defaultCore.Scheduling, scheduling.Policy{}),
		NewSchedulingModule("yhc.serial-agents", scheduling.Policy{MaxConcurrentAgents: 1}),
		NewPromptSuggestionsModule(defaultCore.PromptSuggestions, func(modelFn services.PromptSuggestionModelFn) PromptSuggestions {
			return services.NewPromptSuggestionService(modelFn)
		}),
		NewBackgroundModule(defaultCore.Background, func(config services.BackgroundServicesConfig) BackgroundWorker {
			return memoryWorker{services.NewBackgroundServices(config)}
		}),
		NewModelRecoveryModule(defaultCore.ModelRecovery, func(recovery.Action) bool { return true }),
		NewModelRecoveryModule("yhc.fail-fast", func(recovery.Action) bool { return false }),
		NewTraversalModule(defaultCore.Query, func(compile CompileTraversal) (Traversal, error) { return compile(0) }),
		native,
		builtinJSONLStorageModule,
		NewTraversalModule("yhc.bounded-graph", func(compile CompileTraversal) (Traversal, error) { return compile(256) }),
		NewPermissionModule("yhc.read-only", func(_ context.Context, a PermissionAction) error {
			if !a.ReadOnly {
				return fmt.Errorf("read-only permission module denied %s", a.Tool)
			}
			return nil
		}),
		builtinSyncStorageModule,
		NewContextModule(defaultCore.Context, compact.StandardContext{}),
		NewContextModule("yhc.preview-oldest-first", compact.OldestPreviewFirstContext{}),
		NewCompactionModule(defaultCore.Compaction, compact.StandardCompaction{}),
		NewContextModule("yhc.budget-only", compact.BudgetOnlyContext{}),
		NewCompactionModule("yhc.partial-compact", compact.PartialCompaction{}),
		visibility,
		NewToolVisibilityModule("yhc.no-mcp-tools", func(name string) bool { return !tools.IsMCPToolName(name) }),
	}
}

func (c *coreModule) valid() bool {
	if c.role == "tui" {
		return validTerminalApplication(c.tui)
	}
	if c.role == "desktopRenderer" {
		return validDesktopRenderer(c.desktopRenderer)
	}
	if c.scheduling != nil {
		return c.scheduling.MaxConcurrentAgents >= 0 && c.scheduling.MaxConcurrentAgents <= scheduling.DefaultAgentLimit &&
			c.scheduling.ReserveResumeSlots >= 0 && c.scheduling.ReserveResumeSlots < c.scheduling.AgentLimit() &&
			(c.scheduling.QueueOrder == "" || c.scheduling.QueueOrder == scheduling.QueueOrderFIFO || c.scheduling.QueueOrder == scheduling.QueueOrderUserFirst)
	}
	return c.modelRecovery != nil || c.preparation != nil || c.compaction != nil || c.query != nil || c.permission != nil || c.storage != nil || c.promptSuggestions != nil || c.background != nil || c.nativePermission || c.visibility != nil || c.nativeVisibility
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
	tui, err := lookup("tui", selection.TUI)
	if err != nil {
		return coreProviders{}, err
	}
	desktop, err := lookup("desktopRenderer", selection.DesktopRenderer)
	if err != nil {
		return coreProviders{}, err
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
	preparation, err := lookup("context", selection.Context)
	if err != nil {
		return coreProviders{}, err
	}
	compaction, err := lookup("compaction", selection.Compaction)
	if err != nil {
		return coreProviders{}, err
	}
	visibility, err := lookup("toolVisibility", selection.ToolVisibility)
	if err != nil {
		return coreProviders{}, err
	}
	retry, err := lookup("modelRecovery", selection.ModelRecovery)
	if err != nil {
		return coreProviders{}, err
	}
	scheduler, err := lookup("scheduling", selection.Scheduling)
	if err != nil {
		return coreProviders{}, err
	}
	promptSuggestions, err := lookup("promptSuggestions", selection.PromptSuggestions)
	if err != nil {
		return coreProviders{}, err
	}
	background, err := lookup("background", selection.Background)
	if err != nil {
		return coreProviders{}, err
	}
	return coreProviders{
		scheduling:    scheduler.scheduling,
		modelRecovery: retry.modelRecovery,
		visibility:    visibility.visibility,
		query:         query.query, permission: permission.permission,
		persistence: persistence.persistence, storage: persistence.storage, externalStorage: persistence.externalStorage,
		preparation: preparation.preparation, compaction: compaction.compaction,
		tui: tui.tui, desktopRenderer: desktop.desktopRenderer,
		promptSuggestions: promptSuggestions.promptSuggestions,
		background:        background.background,
	}, nil
}

func (p *RuntimeProfile) compiled() *RuntimeProfile {
	if p == nil || len(p.modules) == 0 {
		return builtinProfile
	}
	return p
}

func (p *RuntimeProfile) ContextProvider() compact.ContextPreparation {
	return p.compiled().providers.preparation
}

// ToolVisibilityProvider returns nil when the host uses native discovery and projection.
func (p *RuntimeProfile) ToolVisibilityProvider() func(string) bool {
	return p.compiled().providers.visibility
}

func (p *RuntimeProfile) CompactionProvider() compact.CompactionPolicy {
	return p.compiled().providers.compaction
}

func (p *RuntimeProfile) ModelRecoveryProvider() recovery.Policy {
	return p.compiled().providers.modelRecovery
}

func (p *RuntimeProfile) SchedulingProvider() scheduling.Policy {
	return *p.compiled().providers.scheduling
}

func (p *RuntimeProfile) PromptSuggestionsProvider() PromptSuggestionsFactory {
	return p.compiled().providers.promptSuggestions
}

func (p *RuntimeProfile) BackgroundProvider() BackgroundFactory {
	return p.compiled().providers.background
}

// TUIApplication returns the selected terminal descriptor for a host-owned run.
func (p *RuntimeProfile) TUIApplication() TerminalApplication {
	return p.compiled().providers.tui
}

// DesktopRenderer returns the selected trusted renderer identifier.
func (p *RuntimeProfile) DesktopRenderer() string {
	return p.compiled().providers.desktopRenderer
}
func (p *RuntimeProfile) CoreSelection() CoreSelection         { return p.compiled().core }
func (p *RuntimeProfile) TraversalProvider() TraversalProvider { return p.compiled().providers.query }
func (p *RuntimeProfile) PermissionProvider() PermissionProvider {
	return p.compiled().providers.permission
}

func (p *RuntimeProfile) PersistenceProvider() PersistenceProvider {
	providers := p.compiled().providers
	if providers.persistence != nil {
		return providers.persistence
	}
	// RecorderFactory predates error-returning opens. Legacy callers observe a
	// failed open as a rejected nil recorder. Runtime entrypoints use StorageProvider.
	return func(id, dir string) *transcript.Recorder {
		recorder, err := providers.storage.OpenRecorder(id, dir)
		if err != nil {
			return nil
		}
		return recorder
	}
}

// StorageProvider returns the single backend bound to this host profile.
func (p *RuntimeProfile) StorageProvider() session.Storage { return p.compiled().providers.storage }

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

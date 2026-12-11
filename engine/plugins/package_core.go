package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/abietic/yhc/engine/compact"
	"github.com/abietic/yhc/engine/recovery"
	"github.com/abietic/yhc/engine/scheduling"
	"github.com/abietic/yhc/engine/transcript"
)

// A present renderer selector must name a driver. Null is distinct from an
// omitted selector when a package contributes several roles.
type presentationSelector string

// packagePrefetchContext is deliberately private to manifest composition. It
// only wraps the package-supported StandardContext and BudgetOnlyContext, so a
// trusted Go module can expose both PrefetchPolicy and another optional context
// capability such as ToolResultPreviewPolicy without losing either interface.
type packagePrefetchContext struct {
	compact.ContextPreparation
	skipMemory bool
	skipSkill  bool
}

func (c packagePrefetchContext) AllowsPrefetch(kind compact.PrefetchKind) bool {
	switch kind {
	case compact.PrefetchMemory:
		return !c.skipMemory
	case compact.PrefetchSkill:
		return !c.skipSkill
	default:
		return false
	}
}

func (s *presentationSelector) UnmarshalJSON(raw []byte) error {
	var name string
	if err := json.Unmarshal(raw, &name); err != nil {
		return err
	}
	if name == "" {
		return fmt.Errorf("presentation selector must be a nonempty string")
	}
	*s = presentationSelector(name)
	return nil
}

// Installed packages can contribute bounded policies using data alone. Only the
// installed-package composition root turns these declarations into Go recipes.
func (pkg *Plugin) coreModules(captureStorage bool) ([]RuntimeModule, error) {
	if len(pkg.coreProviders) == 0 {
		return nil, nil
	}
	var spec struct {
		TUI             presentationSelector `json:"tui"`
		DesktopRenderer presentationSelector `json:"desktopRenderer"`
		Scheduling      *struct {
			MaxConcurrentAgents *int                  `json:"maxConcurrentAgents"`
			ReserveResumeSlots  json.RawMessage       `json:"reserveResumeSlots"`
			QueueOrder          json.RawMessage       `json:"queueOrder"`
			SkipActivities      []scheduling.Activity `json:"skipActivities"`
		} `json:"scheduling"`
		SkipRecovery   []recovery.Action      `json:"skipRecovery"`
		SkipPrefetch   []compact.PrefetchKind `json:"skipPrefetch"`
		Context        string                 `json:"context"`
		Compaction     string                 `json:"compaction"`
		MaxGraphSteps  *int                   `json:"maxGraphSteps"`
		DenyTools      []string               `json:"denyTools"`
		HideTools      []string               `json:"hideTools"`
		SessionStorage *storageDeclaration    `json:"sessionStorage"`
		Transcript     string                 `json:"transcript"`
	}
	decoder := json.NewDecoder(bytes.NewReader(pkg.coreProviders))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return nil, fmt.Errorf("package %q coreProviders: %w", pkg.Name, err)
	}
	prefix := "package." + pluginKey(pkg.Name) + "."
	var modules []RuntimeModule
	if spec.TUI != "" {
		app := TerminalApplication{Driver: string(spec.TUI)}
		if !validTerminalApplication(app) {
			return nil, fmt.Errorf("package %q: unknown tui application %q", pkg.Name, spec.TUI)
		}
		modules = append(modules, NewTUIModule(prefix+"tui", app))
	}
	if spec.DesktopRenderer != "" {
		if !validDesktopRenderer(string(spec.DesktopRenderer)) {
			return nil, fmt.Errorf("package %q: unknown desktop renderer %q", pkg.Name, spec.DesktopRenderer)
		}
		modules = append(modules, NewDesktopRendererModule(prefix+"desktopRenderer", string(spec.DesktopRenderer)))
	}
	if opts := spec.Scheduling; opts != nil {
		var policy scheduling.Policy
		if opts.MaxConcurrentAgents == nil && opts.ReserveResumeSlots == nil && opts.QueueOrder == nil && opts.SkipActivities == nil {
			return nil, fmt.Errorf("package %q has an empty scheduling policy", pkg.Name)
		}
		if cap := opts.MaxConcurrentAgents; cap != nil {
			if *cap < 1 || *cap > scheduling.DefaultAgentLimit {
				return nil, fmt.Errorf("package %q: maxConcurrentAgents must be between 1 and %d", pkg.Name, scheduling.DefaultAgentLimit)
			}
			policy.MaxConcurrentAgents = *cap
		}
		if opts.ReserveResumeSlots != nil {
			var slots *int
			if err := json.Unmarshal(opts.ReserveResumeSlots, &slots); err != nil || slots == nil || *slots < 0 || *slots >= policy.AgentLimit() {
				return nil, fmt.Errorf("package %q: reserveResumeSlots must be an integer between 0 and %d", pkg.Name, policy.AgentLimit()-1)
			}
			policy.ReserveResumeSlots = *slots
		}
		if opts.QueueOrder != nil {
			if err := json.Unmarshal(opts.QueueOrder, &policy.QueueOrder); err != nil ||
				(policy.QueueOrder != scheduling.QueueOrderFIFO && policy.QueueOrder != scheduling.QueueOrderUserFirst) {
				return nil, fmt.Errorf("package %q: queueOrder must be fifo or user-first", pkg.Name)
			}
		}
		if opts.SkipActivities != nil {
			allowed, err := exceptActions(pkg.Name, "skipActivities", opts.SkipActivities,
				scheduling.MemoryUpdate, scheduling.Extraction, scheduling.Dream, scheduling.Cron, scheduling.Wakeup)
			if err != nil {
				return nil, err
			}
			policy.Allow = allowed
		}
		modules = append(modules, NewSchedulingModule(prefix+"scheduling", policy))
	}
	if spec.SkipRecovery != nil {
		allowed, err := exceptActions(pkg.Name, "skipRecovery", spec.SkipRecovery,
			recovery.RetrySameRoute, recovery.SwitchRoute, recovery.RecoverPrompt, recovery.RecoverMedia, recovery.RecoverOutput)
		if err != nil {
			return nil, err
		}
		modules = append(modules, NewModelRecoveryModule(prefix+"modelRecovery", allowed))
	}
	if spec.MaxGraphSteps != nil {
		steps := *spec.MaxGraphSteps
		if steps < 1 {
			return nil, fmt.Errorf("package %q requires a positive maxGraphSteps", pkg.Name)
		}
		modules = append(modules, NewTraversalModule(prefix+"query", func(compile CompileTraversal) (Traversal, error) { return compile(steps) }))
	}
	if spec.DenyTools != nil {
		denied, err := packageToolNames(pkg.Name, "denyTools", spec.DenyTools)
		if err != nil {
			return nil, err
		}
		modules = append(modules, NewPermissionModule(prefix+"permission", func(_ context.Context, a PermissionAction) error {
			if denied[strings.ToLower(a.Tool)] {
				return fmt.Errorf("package %s denied %s", pkg.Name, a.Tool)
			}
			return nil
		}))
	}
	if spec.HideTools != nil {
		hidden, err := packageToolNames(pkg.Name, "hideTools", spec.HideTools)
		if err != nil {
			return nil, err
		}
		modules = append(modules, NewToolVisibilityModule(prefix+"toolVisibility", func(name string) bool {
			return !hidden[strings.ToLower(name)]
		}))
	}
	if spec.SessionStorage != nil {
		if spec.Transcript != "" {
			return nil, fmt.Errorf("package %q declares two persistence providers", pkg.Name)
		}
		module, err := pkg.storageModule(prefix+"persistence", *spec.SessionStorage, captureStorage)
		if err != nil {
			return nil, err
		}
		modules = append(modules, module)
	}
	if spec.Transcript != "" {
		if spec.Transcript != "sync" {
			return nil, fmt.Errorf("package %q: unknown transcript policy %q", pkg.Name, spec.Transcript)
		}
		modules = append(modules, NewPersistenceModule(prefix+"persistence", transcript.NewSyncRecorder))
	}
	var preparation compact.ContextPreparation
	if spec.Context != "" {
		if spec.Context != "budget-only" {
			return nil, fmt.Errorf("package %q: unknown context policy %q", pkg.Name, spec.Context)
		}
		preparation = compact.BudgetOnlyContext{}
	}
	if spec.SkipPrefetch != nil {
		allowed, err := exceptActions(pkg.Name, "skipPrefetch", spec.SkipPrefetch,
			compact.PrefetchMemory, compact.PrefetchSkill)
		if err != nil {
			return nil, err
		}
		if preparation == nil {
			preparation = compact.StandardContext{}
		}
		preparation = packagePrefetchContext{
			ContextPreparation: preparation,
			skipMemory:         !allowed(compact.PrefetchMemory),
			skipSkill:          !allowed(compact.PrefetchSkill),
		}
	}
	if preparation != nil {
		modules = append(modules, NewContextModule(prefix+"context", preparation))
	}
	if spec.Compaction != "" {
		if spec.Compaction != "partial" {
			return nil, fmt.Errorf("package %q: unknown compaction policy %q", pkg.Name, spec.Compaction)
		}
		modules = append(modules, NewCompactionModule(prefix+"compaction", compact.PartialCompaction{}))
	}
	if len(modules) == 0 {
		return nil, fmt.Errorf("package %q declares no core provider", pkg.Name)
	}
	return modules, nil
}

// Package manifests can only remove named actions from the host policy.
func exceptActions[T ~string](pkg, field string, skip []T, known ...T) (func(T) bool, error) {
	if len(skip) == 0 {
		return nil, fmt.Errorf("package %q requires at least one action in %s", pkg, field)
	}
	excluded := make(map[T]bool, len(skip))
	for _, action := range skip {
		if !slices.Contains(known, action) || excluded[action] {
			return nil, fmt.Errorf("package %q: unknown or repeated %s action %q", pkg, field, action)
		}
		excluded[action] = true
	}
	return func(action T) bool { return !excluded[action] }, nil
}

func packageToolNames(pkg, field string, names []string) (map[string]bool, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("package %q requires at least one tool in %s", pkg, field)
	}
	set := make(map[string]bool, len(names))
	for _, name := range names {
		if name == "" || name != strings.TrimSpace(name) {
			return nil, fmt.Errorf("package %q has an invalid %s entry", pkg, field)
		}
		set[strings.ToLower(name)] = true
	}
	return set, nil
}

func loadInstalledPackages(selection Selection) ([]*Plugin, error) {
	return readInstalledPackages(selection, validatedLocalPackage)
}

func readInstalledPackages(selection Selection, read func(string) (*Plugin, error)) ([]*Plugin, error) {
	packages, issues := NewLoaderWithOptions(LoaderOptions{Selection: selection}).selectedPackages(read)
	if hasDiagnosticErrors(issues) {
		return nil, &GenerationError{Diagnostics: issues}
	}
	return packages, nil
}

func (p *RuntimeProfile) withPackageCore(packages []*Plugin, persistence string) (*RuntimeProfile, error) {
	var additions []RuntimeModule
	for _, pkg := range packages {
		modules, err := pkg.coreModules(persistence == "package."+pluginKey(pkg.Name)+".persistence")
		if err != nil {
			return nil, err
		}
		additions = append(additions, modules...)
	}
	if len(additions) == 0 {
		return p, nil
	}
	base := p.compiled()
	next := *base
	next.processDefaults = p.UsesProcessDefaults()
	next.modules = slices.Concat(base.modules, additions)
	next.enabled = maps.Clone(base.enabled)
	for _, m := range additions {
		if _, exists := next.enabled[m.Name]; exists {
			return nil, fmt.Errorf("installed core provider %q conflicts with a host module", m.Name)
		}
		next.enabled[m.Name] = true
	}
	// Contributions are pure role recipes. Their callbacks activate only when
	// withSelection assembles a profile that selects the corresponding role.
	return &next, nil
}

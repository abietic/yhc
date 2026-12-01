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
	"github.com/abietic/yhc/engine/transcript"
)

// Installed packages can contribute bounded policies using data alone. Only the
// installed-package composition root turns these declarations into Go recipes.
func (pkg *Plugin) coreModules() ([]RuntimeModule, error) {
	if len(pkg.coreProviders) == 0 {
		return nil, nil
	}
	var spec struct {
		Context       string   `json:"context"`
		Compaction    string   `json:"compaction"`
		MaxGraphSteps *int     `json:"maxGraphSteps"`
		DenyTools     []string `json:"denyTools"`
		Transcript    string   `json:"transcript"`
	}
	decoder := json.NewDecoder(bytes.NewReader(pkg.coreProviders))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return nil, fmt.Errorf("package %q coreProviders: %w", pkg.Name, err)
	}
	prefix := "package." + pluginKey(pkg.Name) + "."
	var modules []RuntimeModule
	if spec.MaxGraphSteps != nil {
		steps := *spec.MaxGraphSteps
		if steps < 1 {
			return nil, fmt.Errorf("package %q requires a positive maxGraphSteps", pkg.Name)
		}
		modules = append(modules, NewTraversalModule(prefix+"query", func(compile CompileTraversal) (Traversal, error) { return compile(steps) }))
	}
	if spec.DenyTools != nil {
		denied := make(map[string]bool, len(spec.DenyTools))
		for _, tool := range spec.DenyTools {
			if strings.TrimSpace(tool) == "" || tool != strings.TrimSpace(tool) {
				return nil, fmt.Errorf("package %q has an invalid denyTools entry", pkg.Name)
			}
			denied[strings.ToLower(tool)] = true
		}
		if len(denied) == 0 {
			return nil, fmt.Errorf("package %q requires at least one denied tool", pkg.Name)
		}
		modules = append(modules, NewPermissionModule(prefix+"permission", func(_ context.Context, a PermissionAction) error {
			if denied[strings.ToLower(a.Tool)] {
				return fmt.Errorf("package %s denied %s", pkg.Name, a.Tool)
			}
			return nil
		}))
	}
	if spec.Transcript != "" {
		if spec.Transcript != "sync" {
			return nil, fmt.Errorf("package %q: unknown transcript policy %q", pkg.Name, spec.Transcript)
		}
		modules = append(modules, NewPersistenceModule(prefix+"persistence", transcript.NewSyncRecorder))
	}
	if spec.Context != "" {
		if spec.Context != "budget-only" {
			return nil, fmt.Errorf("package %q: unknown context policy %q", pkg.Name, spec.Context)
		}
		modules = append(modules, NewContextModule(prefix+"context", compact.BudgetOnlyContext{}))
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

func loadInstalledPackages(selection Selection) ([]*Plugin, error) {
	packages, issues := NewLoaderWithOptions(LoaderOptions{Selection: selection}).selectedPackages()
	if hasDiagnosticErrors(issues) {
		return nil, &GenerationError{Diagnostics: issues}
	}
	return packages, nil
}

func (p *RuntimeProfile) withPackageCore(packages []*Plugin) (*RuntimeProfile, error) {
	var additions []RuntimeModule
	for _, pkg := range packages {
		modules, err := pkg.coreModules()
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

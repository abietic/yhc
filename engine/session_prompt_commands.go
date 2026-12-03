package engine

import (
	"fmt"
	"slices"
	"sync"

	"github.com/abietic/yhc/engine/commands"
	enginecfg "github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/plugins"
)

// Reload and restore serialize publication into the same registry. Disk reads
// for a new target happen before the engine commits its restored identity.
type sessionPromptCommands struct {
	mu    sync.Mutex
	dirs  []string
	bound bool
}

type preparedPromptCommands struct {
	dirs      []string
	candidate commands.PromptCommandGenerationCandidate
	err       error
}

func buildPromptCommands(profile *plugins.RuntimeProfile, dirs []string, disableBundled bool) (commands.PromptCommandGenerationCandidate, error) {
	selection, err := profile.CommandSelection()
	if err != nil {
		return commands.PromptCommandGenerationCandidate{Diagnostics: []commands.PluginDiagnostic{{Severity: "error", Code: "plugin_selection", Message: err.Error()}}}, err
	}
	return plugins.NewLoaderWithOptions(plugins.LoaderOptions{
		Selection: selection, Dirs: dirs, DisableBundledWorkflows: disableBundled,
	}).BuildCommandGeneration()
}

func (b *sessionPromptCommands) currentCandidate(profile *plugins.RuntimeProfile, disableBundled bool) (commands.PromptCommandGenerationCandidate, error) {
	if !b.bound {
		return commands.PromptCommandGenerationCandidate{}, fmt.Errorf("prompt command project has not been bound")
	}
	return buildPromptCommands(profile, b.dirs, disableBundled)
}

func (e *QueryEngine) prepareProjectCommands(cwd string) *preparedPromptCommands {
	cfg := &e.config
	dirs := cfg.RuntimeProfile.PromptCommandDirs(enginecfg.UserConfigDir(), cwd, cfg.PluginDirs)
	b := &e.promptCommands
	b.mu.Lock()
	same := b.bound && slices.Equal(b.dirs, dirs)
	b.mu.Unlock()
	if same {
		return nil
	}
	candidate, err := buildPromptCommands(cfg.RuntimeProfile, dirs, cfg.DisableBundledWorkflows)
	return &preparedPromptCommands{dirs: dirs, candidate: candidate, err: err}
}

func (b *sessionPromptCommands) bind(registry *commands.Registry, target *preparedPromptCommands) error {
	if target == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	result, err := publishPromptCommands(registry, target.candidate, target.err)
	if err != nil && b.bound {
		// A failed manual reload keeps this project's live generation. On a
		// project switch, retire the previous project's dynamic commands.
		_, _ = registry.ReplacePromptCommandGeneration(commands.PromptCommandGenerationCandidate{Diagnostics: result.Diagnostics})
	}
	b.dirs, b.bound = target.dirs, true
	return err
}

func promptCommandSourceCounts(sources []commands.PromptCommandSourceSnapshot) (
	enabledPlugins int,
	bundledPacks int,
) {
	for _, source := range sources {
		switch source.Kind {
		case commands.CommandSourceBundled:
			bundledPacks++
		case commands.CommandSourcePlugin:
			enabledPlugins++
		}
	}
	return enabledPlugins, bundledPacks
}

// ValidatePromptCommands builds and collision-checks the complete bundled and
// configured-plugin candidate without changing the live registry generation.
func (e *QueryEngine) ValidatePromptCommands() (
	commands.PromptCommandValidationResult,
	error,
) {
	registry := e.GetCommandRegistry()
	if registry == nil {
		return commands.PromptCommandValidationResult{}, fmt.Errorf("query engine is nil")
	}
	b := &e.promptCommands
	b.mu.Lock()
	defer b.mu.Unlock()
	candidate, err := b.currentCandidate(e.config.RuntimeProfile, e.config.DisableBundledWorkflows)
	result := commands.PromptCommandValidationResult{
		Commands:    len(candidate.Commands),
		Digest:      candidate.Digest,
		Sources:     append([]commands.PromptCommandSourceSnapshot(nil), candidate.Sources...),
		Diagnostics: append([]commands.PromptCommandDiagnostic(nil), candidate.Diagnostics...),
	}
	result.EnabledPlugins, result.BundledPacks = promptCommandSourceCounts(candidate.Sources)
	if err != nil {
		result.LiveGeneration = registry.PromptCommandGeneration()
		return result, err
	}
	liveGeneration, err := registry.ValidatePromptCommandGeneration(candidate)
	result.LiveGeneration = liveGeneration
	if err != nil {
		result.Diagnostics = append(result.Diagnostics, commands.PromptCommandDiagnostic{
			Severity: "error",
			Code:     "registry_collision",
			Message:  err.Error(),
		})
		return result, err
	}
	return result, nil
}

// ReloadPromptCommands rebuilds bundled and configured-plugin prompt commands
// and atomically swaps them into the engine-owned registry. A failed reload
// leaves the previous complete snapshot live.
func (e *QueryEngine) ReloadPromptCommands() (commands.PromptCommandReloadResult, error) {
	if e == nil {
		return commands.PromptCommandReloadResult{}, fmt.Errorf("query engine is nil")
	}
	registry := e.GetCommandRegistry()
	b := &e.promptCommands
	b.mu.Lock()
	defer b.mu.Unlock()
	candidate, err := b.currentCandidate(e.config.RuntimeProfile, e.config.DisableBundledWorkflows)
	return publishPromptCommands(registry, candidate, err)
}

func publishPromptCommands(registry *commands.Registry, candidate commands.PromptCommandGenerationCandidate, err error) (commands.PromptCommandReloadResult, error) {
	if err != nil {
		result := commands.PromptCommandReloadResult{
			Diagnostics: append(
				[]commands.PromptCommandDiagnostic(nil),
				candidate.Diagnostics...,
			),
		}
		result.Generation = registry.PromptCommandGeneration()
		return result, err
	}
	generation, err := registry.ReplacePromptCommandGeneration(candidate)
	if err != nil {
		diagnostics := append(
			[]commands.PromptCommandDiagnostic(nil),
			candidate.Diagnostics...,
		)
		diagnostics = append(diagnostics, commands.PromptCommandDiagnostic{
			Severity: "error",
			Code:     "registry_collision",
			Message:  err.Error(),
		})
		return commands.PromptCommandReloadResult{
			Generation:  registry.PromptCommandGeneration(),
			Diagnostics: diagnostics,
		}, err
	}
	result := commands.PromptCommandReloadResult{
		Commands:   generation.Commands,
		Generation: generation,
		Diagnostics: append(
			[]commands.PromptCommandDiagnostic(nil),
			generation.Diagnostics...,
		),
	}
	result.EnabledPlugins, result.BundledPacks = promptCommandSourceCounts(generation.Sources)
	return result, nil
}

// ReloadPluginCommands preserves the previous embedding API while delegating
// to the single prompt-command generation owner.
func (e *QueryEngine) ReloadPluginCommands() (commands.PluginReloadResult, error) {
	return e.ReloadPromptCommands()
}

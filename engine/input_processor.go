package engine

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/abietic/yhc/engine/budget"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/skills"
)

// ProcessedInput is the result of processing raw user input through the
// input pipeline. It detects slash commands, model overrides, token budget
// continuations, and extracts the cleaned prompt for the model.
// Mirrors the reference's processUserInput in query.ts.
type ProcessedInput struct {
	// Prompt is the cleaned user prompt (after extracting overrides).
	Prompt string
	// ModelOverride is set when the user used @model: syntax.
	ModelOverride string
	// IsTokenBudgetContinuation is true when the input is a pure budget request.
	IsTokenBudgetContinuation bool
	// TokenBudgetDelta is the parsed token budget amount (0 if not a budget input).
	TokenBudgetDelta int
}

// modelOverrideRe matches @model:name at the start of input.
var modelOverrideRe = regexp.MustCompile(`^@model:(\S+)\s*`)

// processUserInput runs the input processing pipeline on raw user text.
// It handles: slash commands, @model: overrides, token budget continuations.
// Plain text without special syntax passes through unchanged.
func (e *QueryEngine) processUserInput(input string) ProcessedInput {
	input = strings.TrimSpace(input)
	result := ProcessedInput{Prompt: input}

	if input == "" {
		return result
	}

	// 1. @model: override extraction.
	if loc := modelOverrideRe.FindStringSubmatchIndex(input); loc != nil {
		result.ModelOverride = input[loc[2]:loc[3]]
		result.Prompt = strings.TrimSpace(input[loc[1]:])
		if result.Prompt == "" {
			result.Prompt = input // keep original if only override with no prompt
		}
	}

	// 2. Token budget continuation detection.
	if budget.IsTokenBudgetContinuation(result.Prompt) {
		result.IsTokenBudgetContinuation = true
		result.TokenBudgetDelta = budget.ParseTokenBudgetFromText(result.Prompt)
	}

	return result
}

// commandRegistry returns the engine's command registry, creating one if needed.
func (e *QueryEngine) ensureCommandRegistry() *commands.Registry {
	if e.commandRegistry == nil {
		e.commandRegistry = commands.NewRegistry()
		commands.RegisterDefaults(e.commandRegistry)
	}
	return e.commandRegistry
}

// GetCommandRegistry returns the engine-owned command registry shared by all
// entrypoint projections for this session.
func (e *QueryEngine) GetCommandRegistry() *commands.Registry {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ensureCommandRegistry()
}

// ReloadPluginCommands rebuilds plugin commands and atomically swaps them into
// the engine-owned registry. A failed reload leaves the previous snapshot live.
func (e *QueryEngine) ReloadPluginCommands() (commands.PluginReloadResult, error) {
	if e == nil {
		return commands.PluginReloadResult{}, fmt.Errorf("query engine is nil")
	}

	e.mu.Lock()
	dirs := append([]string(nil), e.pluginDirs...)
	registry := e.ensureCommandRegistry()
	e.mu.Unlock()

	loader := plugins.NewLoader(dirs...)
	candidate, err := loader.BuildCommandGeneration()
	if err != nil {
		return commands.PluginReloadResult{
			Generation:  registry.PluginGeneration(),
			Diagnostics: append([]commands.PluginDiagnostic(nil), candidate.Diagnostics...),
		}, err
	}
	generation, err := registry.ReplacePluginGeneration(candidate)
	if err != nil {
		diagnostics := append(
			[]commands.PluginDiagnostic(nil),
			candidate.Diagnostics...,
		)
		diagnostics = append(diagnostics, commands.PluginDiagnostic{
			Severity: "error",
			Code:     "registry_collision",
			Message:  err.Error(),
		})
		return commands.PluginReloadResult{
			Generation:  registry.PluginGeneration(),
			Diagnostics: diagnostics,
		}, err
	}
	return commands.PluginReloadResult{
		EnabledPlugins: len(generation.Sources),
		Commands:       generation.Commands,
		Generation:     generation,
		Diagnostics:    append([]commands.PluginDiagnostic(nil), generation.Diagnostics...),
	}, nil
}

// GetSkillRegistry returns the skills loaded for this engine.
func (e *QueryEngine) GetSkillRegistry() *skills.SkillRegistry {
	return e.skillRegistry
}

// RuntimeInspectionSnapshot returns the engine-owned read model used by
// orchestration and extension inspection commands.
func (e *QueryEngine) RuntimeInspectionSnapshot() commands.RuntimeInspectionSnapshot {
	if e == nil {
		return commands.RuntimeInspectionSnapshot{}
	}
	e.mu.Lock()
	cwd := e.config.CWD
	skillRegistry := e.skillRegistry
	mcpManager := e.mcpManager
	hookExecutor := e.config.HookExecutor
	commandRegistry := e.ensureCommandRegistry()
	e.mu.Unlock()

	definitions, definitionErr := LoadAgentDefinitions(cwd)
	agentDefinitions := make(map[string]commands.AgentInfo, len(definitions))
	for key, definition := range definitions {
		agentDefinitions[key] = commands.AgentInfo{
			Name:            definition.Name,
			WhenToUse:       definition.WhenToUse,
			Tools:           append([]string(nil), definition.Tools...),
			DisallowedTools: append([]string(nil), definition.DisallowedTools...),
			MaxTurns:        definition.MaxTurns,
			ReadOnly:        definition.ReadOnly,
			Source:          definition.Source,
			FilePath:        definition.FilePath,
		}
	}

	snapshot := commands.RuntimeInspectionSnapshot{
		Tasks:            e.RuntimeTaskSnapshot(),
		AgentDefinitions: agentDefinitions,
		Plugins:          commandRegistry.PluginGeneration(),
	}
	if len(definitionErr) > 0 {
		snapshot.AgentDiagnostic = errors.Join(definitionErr...).Error()
	}
	if skillRegistry != nil {
		snapshot.Skills = skillRegistry.Snapshot()
	}
	if mcpManager != nil {
		snapshot.MCP = mcpManager.InventorySnapshot()
	}
	if hookExecutor != nil {
		snapshot.Hooks = hookExecutor.ShellHookSnapshot()
	}
	return snapshot
}

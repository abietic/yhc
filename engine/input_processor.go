package engine

import (
	"regexp"
	"strings"

	"github.com/abietic/yhc/engine/budget"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/skills"
)

func init() {
	// Wire the agent defs provider to break the import cycle between
	// engine (which owns agent discovery) and commands (which displays the result).
	commands.AgentDefsProvider = func(cwd string) map[string]commands.AgentInfo {
		defs, _ := LoadAgentDefinitions(cwd)
		result := make(map[string]commands.AgentInfo, len(defs))
		for k, v := range defs {
			result[k] = commands.AgentInfo{
				Name:            v.Name,
				WhenToUse:       v.WhenToUse,
				Tools:           v.Tools,
				DisallowedTools: v.DisallowedTools,
				MaxTurns:        v.MaxTurns,
				ReadOnly:        v.ReadOnly,
				Source:          v.Source,
				FilePath:        v.FilePath,
			}
		}
		return result
	}
}

// ProcessedInput is the result of processing raw user input through the
// input pipeline. It detects slash commands, model overrides, token budget
// continuations, and extracts the cleaned prompt for the model.
// Mirrors the reference's processUserInput in query.ts.
type ProcessedInput struct {
	// IsCommand indicates the input was a slash command.
	IsCommand bool
	// CommandResult holds the command output when IsCommand is true.
	CommandResult *commands.CommandResult
	// CommandError holds the command error when IsCommand is true.
	CommandError error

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

	// 1. Slash command detection.
	if commands.IsCommand(input) {
		cmdCtx := &commands.CommandContext{
			SessionID: e.config.SessionID,
			CWD:       e.config.CWD,
			Model:     e.config.Model,
			Messages:  e.messages,
			Engine:    e,
		}
		if e.commandRegistry != nil {
			cmdResult, cmdErr := e.commandRegistry.Dispatch(cmdCtx, input)
			result.IsCommand = true
			result.CommandResult = cmdResult
			result.CommandError = cmdErr
			return result
		}
	}

	// 2. @model: override extraction.
	if loc := modelOverrideRe.FindStringSubmatchIndex(input); loc != nil {
		result.ModelOverride = input[loc[2]:loc[3]]
		result.Prompt = strings.TrimSpace(input[loc[1]:])
		if result.Prompt == "" {
			result.Prompt = input // keep original if only override with no prompt
		}
	}

	// 3. Token budget continuation detection.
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

// GetSkillRegistry returns the skills loaded for this engine.
func (e *QueryEngine) GetSkillRegistry() *skills.SkillRegistry {
	return e.skillRegistry
}

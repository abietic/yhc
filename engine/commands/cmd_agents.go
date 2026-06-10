package commands

import (
	"fmt"
	"sort"
	"strings"
)

// AgentInfo is a local representation of an active agent definition,
// used to avoid importing the engine package (which would cause a cycle).
type AgentInfo struct {
	Name            string
	WhenToUse       string
	Tools           []string
	DisallowedTools []string
	MaxTurns        int
	ReadOnly        bool
	Source          string
	FilePath        string
}

// AgentDefsProvider is a package-level function that returns agent definitions.
// Set by the engine at initialization to avoid import cycles.
var AgentDefsProvider func(cwd string) map[string]AgentInfo

// executeAgents implements /agents — list active built-in and custom agent types.
// Mirrors reference commands/agents.tsx.
//
// Usage:
//
//	/agents            → list all agent types with descriptions
//	/agents <name>     → show details for a specific agent type
func executeAgents(ctx *CommandContext, args string) (*CommandResult, error) {
	defs := getAgentDefs(ctx)
	if defs == nil {
		return &CommandResult{Output: "No agent definitions available."}, nil
	}

	if args != "" {
		// Show specific agent.
		name := strings.TrimSpace(args)
		def, ok := defs[name]
		if !ok {
			// Case-insensitive lookup.
			for k, v := range defs {
				if strings.EqualFold(k, name) {
					def = v
					ok = true
					break
				}
			}
		}
		if !ok {
			names := sortedAgentKeys(defs)
			return &CommandResult{
				Output: fmt.Sprintf("Unknown agent type %q.\n\nAvailable: %s", name, strings.Join(names, ", ")),
			}, nil
		}

		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Agent: %s\n\n", def.Name))
		sb.WriteString(fmt.Sprintf("When to use:\n  %s\n\n", def.WhenToUse))
		if len(def.Tools) > 0 {
			sb.WriteString(fmt.Sprintf("Tools: %s\n", strings.Join(def.Tools, ", ")))
		} else {
			sb.WriteString("Tools: all (minus disallowed)\n")
		}
		if len(def.DisallowedTools) > 0 {
			sb.WriteString(fmt.Sprintf("Disallowed: %s\n", strings.Join(def.DisallowedTools, ", ")))
		}
		sb.WriteString(fmt.Sprintf("Max turns: %d\n", def.MaxTurns))
		if def.Source != "" {
			sb.WriteString(fmt.Sprintf("Source: %s\n", def.Source))
		}
		if def.FilePath != "" {
			sb.WriteString(fmt.Sprintf("File: %s\n", def.FilePath))
		}
		if def.ReadOnly {
			sb.WriteString("Access: read-only\n")
		}
		return &CommandResult{Output: sb.String()}, nil
	}

	// List all agents.
	names := sortedAgentKeys(defs)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Available agent types (%d):\n\n", len(names)))
	for _, name := range names {
		def := defs[name]
		desc := def.WhenToUse
		// Truncate long descriptions for listing.
		if len(desc) > 100 {
			desc = desc[:97] + "..."
		}
		readOnly := ""
		if def.ReadOnly {
			readOnly = " [read-only]"
		}
		source := ""
		if def.Source != "" && def.Source != "built-in" {
			source = " [" + def.Source + "]"
		}
		sb.WriteString(fmt.Sprintf("  %-20s %s%s%s\n", name, desc, readOnly, source))
	}
	sb.WriteString("\nDetails: /agents <name>")
	return &CommandResult{Output: sb.String()}, nil
}

// getAgentDefs retrieves agent definitions via the package-level provider.
func getAgentDefs(ctx *CommandContext) map[string]AgentInfo {
	if AgentDefsProvider != nil {
		return AgentDefsProvider(ctx.CWD)
	}
	return nil
}

func sortedAgentKeys(m map[string]AgentInfo) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

package commands

import (
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/budget"
)

// ActionSetEffort signals the caller to update the thinking budget level.
const ActionSetEffort CommandAction = "set_effort"

// executeEffort implements /effort — show or change the reasoning effort level.
// Mirrors reference commands/effort.tsx.
//
// Usage:
//
//	/effort           → show current level
//	/effort low       → set to low (1000 thinking tokens)
//	/effort medium    → set to medium (4000 thinking tokens)
//	/effort high      → set to high (16000 thinking tokens)
//	/effort max       → set to max (64000 thinking tokens)
func executeEffort(ctx *CommandContext, args string) (*CommandResult, error) {
	levels := []string{"low", "medium", "high", "max"}
	levelTokens := map[string]int{
		"low":    1000,
		"medium": 4000,
		"high":   16000,
		"max":    64000,
	}

	if args == "" {
		// Show current level.
		current := "unknown"
		if tb := getTokenBudget(ctx); tb != nil {
			current = describeBudgetLevel(tb)
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Current effort level: %s\n\n", current))
		sb.WriteString("Available levels:\n")
		for _, lvl := range levels {
			sb.WriteString(fmt.Sprintf("  %-8s %d thinking tokens\n", lvl, levelTokens[lvl]))
		}
		sb.WriteString("\nUsage: /effort <level>")
		return &CommandResult{Output: sb.String()}, nil
	}

	level := strings.ToLower(strings.TrimSpace(args))
	if _, ok := levelTokens[level]; !ok {
		return &CommandResult{
			Output: fmt.Sprintf("Unknown effort level %q. Valid levels: %s", level, strings.Join(levels, ", ")),
		}, nil
	}

	return &CommandResult{
		Output: fmt.Sprintf("Effort level set to %s (%d thinking tokens).", level, levelTokens[level]),
		Action: ActionSetEffort,
		Data:   map[string]any{"level": level},
	}, nil
}

// getTokenBudget tries to extract a *budget.TokenBudget from the engine via interface assertion.
func getTokenBudget(ctx *CommandContext) *budget.TokenBudget {
	if ctx.Engine == nil {
		return nil
	}
	if eng, ok := ctx.Engine.(interface{ GetTokenBudget() *budget.TokenBudget }); ok {
		return eng.GetTokenBudget()
	}
	return nil
}

// describeBudgetLevel returns a human-readable label for the current thinking budget.
func describeBudgetLevel(tb *budget.TokenBudget) string {
	tokens := tb.TurnBudget
	switch {
	case tokens <= 1000:
		return "low"
	case tokens <= 4000:
		return "medium"
	case tokens <= 16000:
		return "high"
	default:
		return "max"
	}
}

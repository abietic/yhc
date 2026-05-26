package engine

import (
	"context"
)

// Query runs the agent loop. Events are yielded via the callback.
// Returns a Terminal when the loop ends.
// Mirrors query.ts:219-239.
func Query(ctx context.Context, params QueryParams, yieldFn func(QueryEvent)) Terminal {
	deps := params.Deps
	if deps == nil {
		deps = defaultDeps()
	}

	consumedCommandUUIDs := make([]string, 0)
	terminal := queryLoop(ctx, params, deps, &consumedCommandUUIDs, yieldFn)
	return terminal
}

func defaultDeps() *QueryDeps {
	return &QueryDeps{
		UUID: func() string {
			return "" // placeholder
		},
	}
}

// queryLoop is the main agent loop — mirrors query.ts:241-1729.
// Uses a for loop with mutable state, exactly matching the reference's while(true).
func queryLoop(
	ctx context.Context,
	params QueryParams,
	deps *QueryDeps,
	consumedCommandUUIDs *[]string,
	yield func(QueryEvent),
) Terminal {
	// Unpack immutable params
	_ = params.SystemPrompt
	_ = params.UserContext
	_ = params.SystemContext
	_ = params.CanUseTool
	_ = params.FallbackModel
	_ = params.QuerySource
	_ = params.MaxTurns
	_ = params.SkipCacheWrite

	// Initialize state (mirrors query.ts:268-279)
	state := &QueryState{
		Messages:       params.Messages,
		ToolUseContext: params.ToolUseContext,
		TurnCount:      1,
	}

	// Task budget remaining (loop-local, mirrors query.ts:291)
	var taskBudgetRemaining *int
	_ = taskBudgetRemaining

	// Main loop
	for {
		_ = state

		yield(QueryEvent{Type: EventStreamRequestStart})

		// For now, just return completed after first iteration
		return Terminal{Reason: TerminalCompleted}
	}
}

package commands

import (
	"fmt"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/tasks"
)

// executeTasks implements the /tasks command.
// Lists all background tasks with their status, type, and description.
// Mirrors src/commands/tasks/ — text-based listing instead of interactive dialog.
func executeTasks(ctx *CommandContext, args string) (*CommandResult, error) {
	// Get TaskManager from engine.
	mgr := getTaskManager(ctx)
	if mgr == nil {
		return &CommandResult{Output: "No task manager available."}, nil
	}

	allTasks := mgr.List()
	if len(allTasks) == 0 {
		return &CommandResult{Output: "No background tasks."}, nil
	}

	// Handle /tasks kill <id>.
	if strings.HasPrefix(args, "kill ") || strings.HasPrefix(args, "stop ") {
		taskID := strings.TrimSpace(args[5:])
		result, err := mgr.StopTask(taskID, 5*time.Second)
		if err != nil {
			return &CommandResult{Output: fmt.Sprintf("Error stopping task: %v", err)}, nil
		}
		if result == nil {
			return &CommandResult{Output: fmt.Sprintf("Task %s already completed.", taskID)}, nil
		}
		return &CommandResult{
			Output: fmt.Sprintf("Stopped task %s (%s)", result.TaskID, result.TaskType),
		}, nil
	}

	// Group tasks by status.
	var running, completed, other []tasks.Task
	for _, t := range allTasks {
		switch t.Status() {
		case tasks.TaskStatusRunning, tasks.TaskStatusPending:
			running = append(running, t)
		case tasks.TaskStatusCompleted:
			completed = append(completed, t)
		default:
			other = append(other, t)
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Background Tasks (%d total)\n", len(allTasks)))
	sb.WriteString(strings.Repeat("─", 40) + "\n")

	if len(running) > 0 {
		sb.WriteString(fmt.Sprintf("\nRunning (%d):\n", len(running)))
		for _, t := range running {
			writeTaskLine(&sb, t)
		}
	}

	if len(completed) > 0 {
		sb.WriteString(fmt.Sprintf("\nCompleted (%d):\n", len(completed)))
		for _, t := range completed {
			writeTaskLine(&sb, t)
		}
	}

	if len(other) > 0 {
		sb.WriteString(fmt.Sprintf("\nOther (%d):\n", len(other)))
		for _, t := range other {
			writeTaskLine(&sb, t)
		}
	}

	if len(running) > 0 {
		sb.WriteString("\nUse /tasks kill <id> to stop a running task.")
	}

	return &CommandResult{Output: sb.String()}, nil
}

func writeTaskLine(sb *strings.Builder, t tasks.Task) {
	desc := ""
	switch tt := t.(type) {
	case *tasks.ShellTask:
		desc = tt.Command
		if len(desc) > 60 {
			desc = desc[:57] + "..."
		}
	case *tasks.AgentTask:
		desc = tt.Description()
		if desc == "" {
			desc = tt.AgentPrompt
		}
		if len(desc) > 60 {
			desc = desc[:57] + "..."
		}
	case *tasks.DreamTask:
		desc = tt.Description()
		if desc == "" {
			desc = "dream"
		}
	}

	statusIcon := "○"
	switch t.Status() {
	case tasks.TaskStatusRunning:
		statusIcon = "●"
	case tasks.TaskStatusCompleted:
		statusIcon = "✓"
	case tasks.TaskStatusFailed:
		statusIcon = "✗"
	case tasks.TaskStatusCancelled, tasks.TaskStatusKilled:
		statusIcon = "⊘"
	}

	sb.WriteString(fmt.Sprintf("  %s [%s] %s %s\n", statusIcon, t.ID(), t.Type(), desc))
}

// getTaskManager extracts the TaskManager from the engine via interface assertion.
func getTaskManager(ctx *CommandContext) *tasks.TaskManager {
	if ctx.Engine == nil {
		return nil
	}
	if eng, ok := ctx.Engine.(interface{ GetTaskManager() *tasks.TaskManager }); ok {
		return eng.GetTaskManager()
	}
	return nil
}

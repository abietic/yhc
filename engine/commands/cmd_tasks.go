package commands

import (
	"fmt"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/tasks"
	"github.com/abietic/yhc/tools"
)

// executeTasks implements the /tasks command.
// Lists all background tasks with their status, type, and description.
// Mirrors src/commands/tasks/ — text-based listing instead of interactive dialog.
func executeTasks(ctx *CommandContext, args string) (*CommandResult, error) {
	snapshot, hasSnapshot := getRuntimeTaskSnapshot(ctx)
	if strings.TrimSpace(args) == "" && hasSnapshot {
		return &CommandResult{Output: formatRuntimeTaskSnapshot(snapshot)}, nil
	}

	// Get TaskManager from engine.
	mgr := getTaskManager(ctx)
	if mgr == nil && strings.TrimSpace(args) == "" {
		return &CommandResult{Output: formatRuntimeTaskSnapshot(tools.RuntimeTaskSnapshotCurrent())}, nil
	}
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

func getRuntimeTaskSnapshot(ctx *CommandContext) (tools.RuntimeTaskSnapshot, bool) {
	if ctx == nil || ctx.Engine == nil {
		return tools.RuntimeTaskSnapshot{}, false
	}
	if eng, ok := ctx.Engine.(interface {
		RuntimeTaskSnapshot() tools.RuntimeTaskSnapshot
	}); ok {
		return eng.RuntimeTaskSnapshot(), true
	}
	return tools.RuntimeTaskSnapshot{}, false
}

func formatRuntimeTaskSnapshot(snapshot tools.RuntimeTaskSnapshot) string {
	if len(snapshot.Agents) == 0 && len(snapshot.LocalTasks) == 0 {
		return "No runtime-visible tasks."
	}

	var sb strings.Builder
	sb.WriteString("Runtime Tasks Snapshot\n")
	sb.WriteString(strings.Repeat("─", 40) + "\n")

	if len(snapshot.Agents) > 0 {
		sb.WriteString(fmt.Sprintf("\nBackground agents (%d):\n", len(snapshot.Agents)))
		for _, agent := range snapshot.Agents {
			writeRuntimeAgentLine(&sb, agent)
		}
	}

	if len(snapshot.LocalTasks) > 0 {
		sb.WriteString(fmt.Sprintf("\nLocal task records (%d):\n", len(snapshot.LocalTasks)))
		for _, task := range snapshot.LocalTasks {
			writeLocalTaskLine(&sb, task)
		}
	}

	return strings.TrimRight(sb.String(), "\n")
}

func writeRuntimeAgentLine(sb *strings.Builder, agent tools.RuntimeAgentSnapshot) {
	label := firstNonEmpty(agent.Description, agent.Task, agent.Name, "agent")
	nameSuffix := ""
	if agent.Name != "" {
		nameSuffix = fmt.Sprintf(" (@%s)", agent.Name)
	}
	sb.WriteString(fmt.Sprintf("  %s [%s] %s %s %s%s\n", runtimeStatusIcon(agent.Status), agent.ID, firstNonEmpty(agent.Type, "local_agent"), agent.Status, label, nameSuffix))

	details := make([]string, 0, 5)
	if agent.LastToolName != "" {
		details = append(details, fmt.Sprintf("tool=%s", agent.LastToolName))
	}
	if agent.ToolUseCount > 0 {
		details = append(details, fmt.Sprintf("tools=%d", agent.ToolUseCount))
	}
	if agent.TokenCount > 0 {
		details = append(details, fmt.Sprintf("tokens=%d", agent.TokenCount))
	}
	if agent.PendingMessageCount > 0 {
		details = append(details, fmt.Sprintf("pending=%d", agent.PendingMessageCount))
	}
	if agent.Summary != "" {
		details = append(details, fmt.Sprintf("summary=%s", truncateTaskText(agent.Summary, 80)))
	}
	if len(details) > 0 {
		sb.WriteString(fmt.Sprintf("      %s\n", strings.Join(details, " ")))
	}
}

func writeLocalTaskLine(sb *strings.Builder, task tools.LocalTaskSnapshot) {
	label := firstNonEmpty(task.Subject, task.Description, "task")
	if task.ActiveForm != "" {
		label = fmt.Sprintf("%s — %s", label, task.ActiveForm)
	}
	ownerSuffix := ""
	if task.Owner != "" {
		ownerSuffix = fmt.Sprintf(" (owner: %s)", task.Owner)
	}
	sb.WriteString(fmt.Sprintf("  %s [%s] %s %s%s\n", localTaskStatusIcon(task.Status), task.ID, task.Status, truncateTaskText(label, 100), ownerSuffix))
}

func runtimeStatusIcon(status string) string {
	switch status {
	case "running":
		return "●"
	case "completed":
		return "✓"
	case "failed":
		return "✗"
	case "aborted", "killed":
		return "⊘"
	default:
		return "○"
	}
}

func localTaskStatusIcon(status tools.TaskStatus) string {
	switch status {
	case tools.TaskStatusInProgress, tools.TaskStatusRunning:
		return "◐"
	case tools.TaskStatusCompleted:
		return "✓"
	case tools.TaskStatusFailed:
		return "✗"
	case tools.TaskStatusKilled:
		return "⊘"
	default:
		return "○"
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func truncateTaskText(text string, maxLen int) string {
	if maxLen <= 0 || len(text) <= maxLen {
		return text
	}
	if maxLen <= 3 {
		return text[:maxLen]
	}
	return text[:maxLen-3] + "..."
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

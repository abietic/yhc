package commands

import (
	"fmt"
	"strings"

	"github.com/abietic/yhc/tools"
)

// executeTasks implements the /tasks command.
// Lists all background tasks with their status, type, and description.
// Mirrors src/commands/tasks/ — text-based listing instead of interactive dialog.
func executeTasks(ctx *CommandContext, args string) (*CommandResult, error) {
	if strings.TrimSpace(args) != "" {
		return &CommandResult{
			Output: "Task inspection is read-only. Use TaskStop through the canonical tool/runtime owner to stop a task.",
		}, nil
	}
	snapshot, ok := runtimeInspectionSnapshot(ctx)
	if !ok {
		return &CommandResult{
			Output: "Task inspection is unavailable for this runtime.",
		}, nil
	}
	return &CommandResult{Output: formatRuntimeTaskSnapshot(snapshot.Tasks)}, nil
}

func formatRuntimeTaskSnapshot(snapshot tools.RuntimeTaskSnapshot) string {
	if len(snapshot.Agents) == 0 && len(snapshot.LocalTasks) == 0 {
		return "No runtime-visible tasks."
	}

	var sb strings.Builder
	sb.WriteString("Runtime Tasks Snapshot\n")
	sb.WriteString(strings.Repeat("─", 40) + "\n")

	if len(snapshot.Agents) > 0 {
		fmt.Fprintf(&sb, "\nBackground agents (%d):\n", len(snapshot.Agents))
		for _, agent := range snapshot.Agents {
			writeRuntimeAgentLine(&sb, agent)
		}
	}

	if len(snapshot.LocalTasks) > 0 {
		fmt.Fprintf(&sb, "\nLocal task records (%d):\n", len(snapshot.LocalTasks))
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
	fmt.Fprintf(sb, "  %s [%s] %s %s %s%s\n", runtimeStatusIcon(agent.Status), agent.ID, firstNonEmpty(agent.Type, "local_agent"), agent.Status, label, nameSuffix)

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
		fmt.Fprintf(sb, "      %s\n", strings.Join(details, " "))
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
	fmt.Fprintf(sb, "  %s [%s] %s %s%s\n", localTaskStatusIcon(task.Status), task.ID, task.Status, truncateTaskText(label, 100), ownerSuffix)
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

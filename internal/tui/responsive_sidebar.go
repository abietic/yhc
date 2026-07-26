package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/internal/tui/keybindings"
)

func (a *App) wideSidebarVisible() bool {
	return a != nil && a.engine != nil && len(a.taskAgentSnapshot().Tasks) > 0
}

func (a *App) renderWideSidebar() string {
	if a == nil || a.layout.sidebarRect.Width <= 0 || a.layout.sidebarRect.Height <= 0 {
		return ""
	}
	snapshot := a.taskAgentSnapshot()
	rows := make([]engine.AppStateTask, 0, len(snapshot.Tasks))
	for _, task := range snapshot.Tasks {
		rows = append(rows, task)
	}
	sort.Slice(rows, func(i, j int) bool {
		leftActive := isActiveTaskPanelStatus(rows[i].Status)
		rightActive := isActiveTaskPanelStatus(rows[j].Status)
		if leftActive != rightActive {
			return leftActive
		}
		if rows[i].Kind != rows[j].Kind {
			return rows[i].Kind == engine.AppStateTaskLocalAgent
		}
		if !rows[i].UpdatedAt.Equal(rows[j].UpdatedAt) {
			return rows[i].UpdatedAt.After(rows[j].UpdatedAt)
		}
		return rows[i].ID < rows[j].ID
	})

	agentCount, taskCount := 0, 0
	for _, row := range rows {
		if row.Kind == engine.AppStateTaskLocalAgent {
			agentCount++
		} else {
			taskCount++
		}
	}
	contentWidth := max(1, a.layout.sidebarRect.Width-3)
	contentOrigin := a.layout.sidebarRect.X + 2
	lines := []string{fmt.Sprintf("WORK  %d agents · %d tasks", agentCount, taskCount), ""}
	for _, row := range rows {
		label := firstNonEmptyString(row.Name, row.Subject, row.Description, row.SourceID, row.ID)
		lines = append(lines, fmt.Sprintf("%-5s %s", responsiveTaskStatus(row.Status), label))
		detail := responsiveTaskDetail(row)
		if detail != "" {
			lines = append(lines, "      "+detail)
		}
	}
	footer := joinKeyHints(
		keyHint(a.shortcut(keybindings.ContextChat, keybindings.ActionTaskBackground, "ctrl+b"), "details"),
		keyHint("/agent", "switch"),
	)
	if footer == "" {
		footer = "/agent · /tasks"
	}
	available := max(0, a.layout.sidebarRect.Height-1)
	if len(lines) > available {
		lines = append(lines[:max(0, available-1)], "...")
	}
	for len(lines) < available {
		lines = append(lines, "")
	}
	lines = append(lines, footer)
	for index, line := range lines {
		line = a.renderEnvironment.profile.truncateAt(line, contentWidth, contentOrigin)
		if index == 0 {
			line = a.styles.Bold.Render(line)
		} else if index == len(lines)-1 {
			line = a.styles.Subtle.Render(line)
		}
		lines[index] = a.styles.Subtle.Render("│") + " " + line
	}
	return strings.Join(lines, "\n")
}

func responsiveTaskStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "running", "in_progress":
		return "RUN"
	case "paused":
		return "PAUSE"
	case "completed":
		return "DONE"
	case "failed", "aborted", "killed":
		return "FAIL"
	default:
		return "WAIT"
	}
}

func responsiveTaskDetail(task engine.AppStateTask) string {
	detail := firstNonEmptyString(task.Progress.LastToolName, task.Progress.Summary, task.ActiveForm, task.Owner)
	if task.Progress.ToolUses > 0 {
		uses := fmt.Sprintf("%d tools", task.Progress.ToolUses)
		if detail == "" {
			return uses
		}
		return detail + " · " + uses
	}
	if detail == "" && strings.TrimSpace(task.Error) != "" {
		return task.Error
	}
	return detail
}

package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/abietic/yhc/engine"
)

type agentDetailTab int

const (
	agentDetailOverview agentDetailTab = iota
	agentDetailActivity
	agentDetailTranscript
	agentDetailOutput
	agentDetailLineage
	agentDetailTabCount
)

type agentDetailControl struct {
	input       textinput.Model
	active      bool
	notice      string
	noticeError bool
	send        func(string, string) (engine.AgentMessageResult, error)
	abort       func(string) error
	pause       func(string) error
	resume      func(string) error
}

func newAgentDetailControl() agentDetailControl {
	input := textinput.New()
	input.Prompt = "> "
	input.CharLimit = 4096
	return agentDetailControl{input: input}
}

func (c *agentDetailControl) setProviders(
	send func(string, string) (engine.AgentMessageResult, error),
	abort func(string) error,
) {
	c.send = send
	c.abort = abort
}

func (c *agentDetailControl) setSteeringProviders(
	pause func(string) error,
	resume func(string) error,
) {
	c.pause = pause
	c.resume = resume
}

func (c *agentDetailControl) reset() {
	c.active = false
	c.notice = ""
	c.noticeError = false
	c.input.Blur()
	c.input.SetValue("")
}

func (c *agentDetailControl) handleKey(agentID, status, steeringState string, writable bool, msg tea.KeyMsg) (handled, changed bool, cmd tea.Cmd) {
	if !writable {
		c.reset()
		switch msg.String() {
		case "i", "x", "p":
			c.notice = "Replay and evicted Agent views are read-only"
			c.noticeError = true
			return true, false, nil
		default:
			return false, false, nil
		}
	}
	if c.active {
		switch msg.String() {
		case "esc":
			c.active = false
			c.input.Blur()
			c.input.SetValue("")
			return true, false, nil
		case "enter":
			content := c.input.Value()
			if strings.TrimSpace(content) == "" {
				c.notice = "Message cannot be empty"
				c.noticeError = true
				return true, false, nil
			}
			if c.send == nil {
				c.notice = "Agent messaging is unavailable"
				c.noticeError = true
				return true, false, nil
			}
			result, err := c.send(agentID, content)
			if err != nil {
				c.notice = err.Error()
				c.noticeError = true
				return true, false, nil
			}
			c.active = false
			c.input.Blur()
			c.input.SetValue("")
			c.noticeError = false
			switch result.Disposition {
			case "resumed":
				c.notice = "Agent resumed"
			default:
				c.notice = "Message queued"
			}
			return true, true, nil
		default:
			var updated textinput.Model
			updated, cmd = c.input.Update(msg)
			c.input = updated
			return true, false, cmd
		}
	}

	switch msg.String() {
	case "i":
		if strings.TrimSpace(agentID) == "" {
			return false, false, nil
		}
		c.notice = ""
		c.noticeError = false
		c.active = true
		return true, false, c.input.Focus()
	case "x":
		if status != "running" && status != "waiting_input" && status != "paused" {
			return false, false, nil
		}
		if c.abort == nil {
			c.notice = "Agent abort is unavailable"
			c.noticeError = true
			return true, false, nil
		}
		if err := c.abort(agentID); err != nil {
			c.notice = err.Error()
			c.noticeError = true
			return true, false, nil
		}
		c.notice = "Abort requested"
		c.noticeError = false
		return true, true, nil
	case "p":
		paused := steeringState == "paused" || status == "paused"
		if !paused && status != "running" && status != "waiting_input" {
			return false, false, nil
		}
		if paused {
			if c.resume == nil {
				c.notice = "Agent resume is unavailable"
				c.noticeError = true
				return true, false, nil
			}
			if err := c.resume(agentID); err != nil {
				c.notice = err.Error()
				c.noticeError = true
				return true, false, nil
			}
			c.notice = "Agent resumed"
		} else {
			if c.pause == nil {
				c.notice = "Agent pause is unavailable"
				c.noticeError = true
				return true, false, nil
			}
			if err := c.pause(agentID); err != nil {
				c.notice = err.Error()
				c.noticeError = true
				return true, false, nil
			}
			c.notice = "Pause requested"
		}
		c.noticeError = false
		return true, true, nil
	default:
		return false, false, nil
	}
}

func (c *agentDetailControl) view(styles Styles, width int) string {
	width = max(8, width)
	if c.active {
		c.input.Width = max(4, width-2)
		return xansi.Truncate(c.input.View(), width, "")
	}
	if c.notice == "" {
		return ""
	}
	if c.noticeError {
		return styles.Error.Render(xansi.Truncate(c.notice, width, "..."))
	}
	return styles.ToolSuccess.Render(xansi.Truncate(c.notice, width, "..."))
}

func (c *agentDetailControl) visible() bool {
	return c.active || c.notice != ""
}

func (t agentDetailTab) next() agentDetailTab {
	return (t + 1) % agentDetailTabCount
}

func (t agentDetailTab) previous() agentDetailTab {
	return (t + agentDetailTabCount - 1) % agentDetailTabCount
}

func renderAgentDetailTabs(styles Styles, selected agentDetailTab, width int) string {
	labels := []string{"Overview", "Activity", "Transcript", "Output", "Lineage"}
	if width < 52 {
		labels = []string{"Info", "Activity", "Chat", "Output", "Lineage"}
	}
	if width < 38 {
		labels = []string{"Info", "Act", "Chat", "Out", "Link"}
	}
	parts := make([]string, 0, len(labels))
	for i, label := range labels {
		if agentDetailTab(i) == selected {
			parts = append(parts, styles.Selected.Render(" "+label+" "))
		} else {
			parts = append(parts, styles.Subtle.Render(" "+label+" "))
		}
	}
	line := strings.Join(parts, " ")
	if xansi.StringWidth(line) > width {
		line = xansi.Truncate(line, width, "")
	}
	return line
}

func buildAgentDetailLines(detail engine.AgentDetailSnapshot, tab agentDetailTab, width int, now time.Time) []string {
	width = max(12, width)
	switch tab {
	case agentDetailActivity:
		return buildAgentActivityLines(detail, width)
	case agentDetailTranscript:
		return buildAgentTranscriptLines(detail, width)
	case agentDetailOutput:
		return buildAgentOutputLines(detail, width)
	case agentDetailLineage:
		return buildAgentLineageLines(detail, width)
	default:
		return buildAgentOverviewLines(detail, width, now)
	}
}

func buildAgentOverviewLines(detail engine.AgentDetailSnapshot, width int, now time.Time) []string {
	agent := detail.Agent
	lines := make([]string, 0, 20)
	lines = appendAgentDetailField(lines, width, "Status", firstNonEmptyTUIText(agent.Status, string(detail.Thread.Status)))
	lines = appendAgentDetailField(lines, width, "Steering", detail.SteeringState)
	if detail.TotalPausedMS > 0 {
		lines = appendAgentDetailField(lines, width, "Paused total", formatDurationShort(time.Duration(detail.TotalPausedMS)*time.Millisecond))
	}
	lines = appendAgentDetailField(lines, width, "Name", agent.Name)
	lines = appendAgentDetailField(lines, width, "Agent", agent.AgentID)
	lines = appendAgentDetailField(lines, width, "Type", agent.AgentType)
	lines = appendAgentDetailField(lines, width, "Model", agent.Model)
	lines = appendAgentDetailField(lines, width, "Permission", agent.PermissionMode)
	lines = appendAgentDetailField(lines, width, "Isolation", agent.Isolation)
	if agent.Generation > 0 {
		lines = appendAgentDetailField(lines, width, "Generation", fmt.Sprintf("%d", agent.Generation))
	}
	if !agent.StartedAt.IsZero() {
		end := now
		if !agent.CompletedAt.IsZero() {
			end = agent.CompletedAt
		}
		lines = appendAgentDetailField(lines, width, "Elapsed", formatDurationShort(maxDuration(0, end.Sub(agent.StartedAt))))
	}
	if detail.PendingMessageCount > 0 {
		lines = appendAgentDetailField(lines, width, "Pending input", fmt.Sprintf("%d", detail.PendingMessageCount))
	}
	if detail.UnresolvedCount > 0 {
		lines = appendAgentDetailField(lines, width, "Attention", fmt.Sprintf("%d unresolved request(s)", detail.UnresolvedCount))
	}
	if detail.Thread.LastTerminal != nil {
		terminal := string(detail.Thread.LastTerminal.Reason)
		if detail.Thread.LastTerminal.Error != "" {
			terminal += ": " + detail.Thread.LastTerminal.Error
		}
		lines = appendAgentDetailField(lines, width, "Terminal", terminal)
	} else if agent.Error != "" {
		lines = appendAgentDetailField(lines, width, "Error", agent.Error)
	}
	lines = appendAgentDetailField(lines, width, "Storage", detail.Storage)
	if detail.LoadError != "" {
		lines = appendAgentDetailField(lines, width, "Read warning", detail.LoadError)
	}
	if len(lines) == 0 {
		return []string{"(no overview available)"}
	}
	return lines
}

func agentDetailControlHelp(detail engine.AgentDetailSnapshot, mode engine.ThreadAttachmentMode, width int) string {
	if mode == engine.ThreadModeReplayOnly || mode == engine.ThreadModeEvictedTranscript {
		return xansi.Truncate("  read-only replay · ←/→ view · ↑/↓ scroll · Esc back", max(8, width), "")
	}
	status := detail.Agent.Status
	active := status == "running" || status == "waiting_input" || status == "paused"
	parts := []string{"i message"}
	if active {
		if detail.SteeringState == "paused" || status == "paused" {
			parts = append(parts, "p resume")
		} else {
			parts = append(parts, "p pause")
		}
		parts = append(parts, "x abort")
	}
	parts = append(parts, "\u2190/\u2192 view", "\u2191/\u2193 scroll", "Esc back")
	if width < 48 {
		parts = []string{"i msg"}
		if active {
			if detail.SteeringState == "paused" || status == "paused" {
				parts = append(parts, "p go")
			} else {
				parts = append(parts, "p pause")
			}
			parts = append(parts, "x stop")
		}
		parts = append(parts, "\u2190/\u2192", "Esc")
	}
	return xansi.Truncate("  "+strings.Join(parts, " \u00b7 "), max(8, width), "")
}

func buildAgentActivityLines(detail engine.AgentDetailSnapshot, width int) []string {
	agent := detail.Agent
	lines := make([]string, 0, 20)
	lines = appendAgentDetailField(lines, width, "Task", agent.Task)
	if agent.Description != "" && agent.Description != agent.Task {
		lines = appendAgentDetailField(lines, width, "Description", agent.Description)
	}
	lines = appendAgentDetailField(lines, width, "Summary", agent.Progress.Summary)
	if agent.Progress.ToolUses > 0 {
		lines = appendAgentDetailField(lines, width, "Tool uses", fmt.Sprintf("%d", agent.Progress.ToolUses))
	}
	if agent.Progress.TotalTokens > 0 {
		lines = appendAgentDetailField(lines, width, "Tokens", fmt.Sprintf("%d", agent.Progress.TotalTokens))
	}
	if agent.Progress.DurationMS > 0 {
		lines = appendAgentDetailField(lines, width, "Runtime", formatDurationShort(time.Duration(agent.Progress.DurationMS)*time.Millisecond))
	}
	lines = appendAgentDetailField(lines, width, "Last tool", agent.Progress.LastToolName)
	if len(agent.Progress.RecentActivities) > 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "Recent activity")
		for _, activity := range agent.Progress.RecentActivities {
			value := firstNonEmptyTUIText(activity.Description, activity.ToolName)
			if activity.ToolName != "" && activity.Description != "" {
				value = activity.ToolName + ": " + activity.Description
			}
			lines = appendAgentDetailWrapped(lines, width, "  "+value)
		}
	}
	if len(lines) == 0 {
		return []string{"(no activity yet)"}
	}
	return lines
}

func buildAgentTranscriptLines(detail engine.AgentDetailSnapshot, width int) []string {
	lines := make([]string, 0, len(detail.Messages)*3)
	if detail.Thread.DroppedMessages > 0 {
		lines = append(lines, fmt.Sprintf("[%d older live message(s) omitted]", detail.Thread.DroppedMessages), "")
	}
	for i, message := range detail.Messages {
		label := strings.ToUpper(firstNonEmptyTUIText(message.Role, "message"))
		if message.ToolName != "" {
			label += " " + message.ToolName
		}
		if !message.Completed {
			label += " (live)"
		}
		lines = append(lines, label)
		if message.ReasoningContent != "" {
			lines = appendAgentDetailWrapped(lines, width, "Thinking: "+message.ReasoningContent)
		}
		if message.Content != "" {
			lines = appendAgentDetailWrapped(lines, width, message.Content)
		}
		for _, call := range message.ToolCalls {
			callText := "Tool: " + firstNonEmptyTUIText(call.Name, call.ID)
			if call.InputPreview != "" {
				callText += " " + call.InputPreview
			}
			lines = appendAgentDetailWrapped(lines, width, callText)
		}
		if i < len(detail.Messages)-1 {
			lines = append(lines, "")
		}
	}
	if len(lines) == 0 {
		return []string{"(no messages yet)"}
	}
	return lines
}

func buildAgentOutputLines(detail engine.AgentDetailSnapshot, width int) []string {
	lines := make([]string, 0)
	if detail.OutputTruncated {
		lines = appendAgentDetailWrapped(lines, width, "[showing the bounded output tail]")
		lines = append(lines, "")
	}
	if detail.Output == "" {
		lines = append(lines, "(no output yet)")
	} else {
		lines = appendAgentDetailWrapped(lines, width, detail.Output)
	}
	if detail.Agent.OutputFile != "" {
		lines = append(lines, "")
		lines = appendAgentDetailField(lines, width, "File", detail.Agent.OutputFile)
	}
	return lines
}

func buildAgentLineageLines(detail engine.AgentDetailSnapshot, width int) []string {
	agent := detail.Agent
	lines := make([]string, 0, 16)
	lines = appendAgentDetailField(lines, width, "Session", agent.SessionID)
	lines = appendAgentDetailField(lines, width, "Thread", agent.ThreadID)
	lines = appendAgentDetailField(lines, width, "Parent session", agent.ParentSessionID)
	lines = appendAgentDetailField(lines, width, "Parent thread", agent.ParentThreadID)
	lines = appendAgentDetailField(lines, width, "Parent Agent", agent.ParentAgentID)
	lines = appendAgentDetailField(lines, width, "Spawn tool", agent.ParentToolUseID)
	lines = appendAgentDetailField(lines, width, "CWD", agent.CWD)
	lines = appendAgentDetailField(lines, width, "Worktree", agent.WorktreePath)
	lines = appendAgentDetailField(lines, width, "Branch", agent.WorktreeBranch)
	lines = appendAgentDetailField(lines, width, "Transcript", agent.TranscriptPath)
	lines = appendAgentDetailField(lines, width, "Output", agent.OutputFile)
	if len(lines) == 0 {
		return []string{"(no lineage available)"}
	}
	return lines
}

func appendAgentDetailField(lines []string, width int, label, value string) []string {
	if strings.TrimSpace(value) == "" {
		return lines
	}
	return appendAgentDetailWrapped(lines, width, label+": "+value)
}

func appendAgentDetailWrapped(lines []string, width int, text string) []string {
	for _, paragraph := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if paragraph == "" {
			lines = append(lines, "")
			continue
		}
		wrapped := xansi.Wrap(paragraph, max(1, width), "")
		lines = append(lines, strings.Split(wrapped, "\n")...)
	}
	return lines
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

func agentPanelDialogWidth(terminalWidth int) int {
	return max(18, min(80, terminalWidth-6))
}

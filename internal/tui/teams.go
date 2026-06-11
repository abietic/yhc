package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/abietic/yhc/tools"
)

// teamsSubView tracks whether the user is on the member list or viewing detail.
type teamsSubView int

const (
	teamsViewList   teamsSubView = iota
	teamsViewDetail              // expanded detail for a selected member
)

// TeamsPanel is a modal overlay that shows active team members (sub-agents)
// with their status, current task, and management controls.
// Triggered by /team command. Presents agents as "team members" in a team-oriented lens.
type TeamsPanel struct {
	visible bool
	styles  Styles

	subView teamsSubView

	// List view state
	items  []teamMemberItem // flat list of team members
	cursor int              // currently highlighted item index
	offset int              // scroll offset for list view

	// Detail view state (expanded)
	detailLines  []string
	detailOffset int
	detailTitle  string // title for the detail view (member name)
}

// teamMemberItem represents a single team member entry in the panel list.
type teamMemberItem struct {
	id          string
	name        string
	description string // role/description
	status      string // "active", "idle", "completed", "failed"
	startedAt   time.Time
	completedAt time.Time

	// Activity info
	lastToolName string
	toolUseCount int
	tokenCount   int
	summary      string
	task         string // current task or last completed task
}

// NewTeamsPanel creates a new teams panel.
func NewTeamsPanel(styles Styles) *TeamsPanel {
	return &TeamsPanel{styles: styles}
}

// Show makes the panel visible and refreshes team member data.
func (p *TeamsPanel) Show() {
	p.visible = true
	p.subView = teamsViewList
	p.cursor = 0
	p.offset = 0
	p.detailLines = nil
	p.detailOffset = 0
	p.Refresh()
}

// Close hides the panel.
func (p *TeamsPanel) Close() {
	p.visible = false
}

// Visible returns whether the panel is currently shown.
func (p *TeamsPanel) Visible() bool {
	return p.visible
}

// Refresh reloads team member data from the runtime snapshot.
func (p *TeamsPanel) Refresh() {
	snapshot := tools.RuntimeTaskSnapshotCurrent()
	p.items = p.buildItems(snapshot)

	// Clamp cursor
	if p.cursor >= len(p.items) {
		p.cursor = len(p.items) - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
}

// HandleKey processes key events for the teams panel.
// Returns true if the panel was dismissed (should return to StateChat).
func (p *TeamsPanel) HandleKey(msg tea.KeyMsg, viewHeight int) (dismissed bool) {
	if p.subView == teamsViewDetail {
		return p.handleDetailKey(msg, viewHeight)
	}
	return p.handleListKey(msg, viewHeight)
}

func (p *TeamsPanel) handleListKey(msg tea.KeyMsg, viewHeight int) bool {
	maxVisible := viewHeight - 10 // room for chrome
	if maxVisible < 3 {
		maxVisible = 3
	}

	switch msg.String() {
	case "esc", "q":
		p.Close()
		return true

	case "up", "k":
		if p.cursor > 0 {
			p.cursor--
			p.adjustListScroll(maxVisible)
		}
		return false

	case "down", "j":
		if p.cursor < len(p.items)-1 {
			p.cursor++
			p.adjustListScroll(maxVisible)
		}
		return false

	case "enter":
		if len(p.items) > 0 && p.cursor < len(p.items) {
			p.enterDetailView()
		}
		return false

	case "s":
		if len(p.items) > 0 && p.cursor < len(p.items) {
			p.stopSelectedMember()
		}
		return false

	case "r":
		p.Refresh()
		return false

	case "pgup":
		p.cursor -= maxVisible
		if p.cursor < 0 {
			p.cursor = 0
		}
		p.adjustListScroll(maxVisible)
		return false

	case "pgdown":
		p.cursor += maxVisible
		if p.cursor >= len(p.items) {
			p.cursor = len(p.items) - 1
		}
		if p.cursor < 0 {
			p.cursor = 0
		}
		p.adjustListScroll(maxVisible)
		return false

	case "home", "g":
		p.cursor = 0
		p.offset = 0
		return false

	case "end", "G":
		p.cursor = len(p.items) - 1
		if p.cursor < 0 {
			p.cursor = 0
		}
		p.adjustListScroll(maxVisible)
		return false
	}

	return false
}

func (p *TeamsPanel) handleDetailKey(msg tea.KeyMsg, viewHeight int) bool {
	maxLines := viewHeight - 8
	if maxLines < 3 {
		maxLines = 3
	}
	maxOffset := len(p.detailLines) - maxLines
	if maxOffset < 0 {
		maxOffset = 0
	}

	switch msg.String() {
	case "esc", "q":
		p.subView = teamsViewList
		p.detailLines = nil
		p.detailOffset = 0
		return false

	case "up", "k":
		p.detailOffset--
		if p.detailOffset < 0 {
			p.detailOffset = 0
		}
		return false

	case "down", "j":
		p.detailOffset++
		if p.detailOffset > maxOffset {
			p.detailOffset = maxOffset
		}
		return false

	case "pgup":
		p.detailOffset -= maxLines
		if p.detailOffset < 0 {
			p.detailOffset = 0
		}
		return false

	case "pgdown":
		p.detailOffset += maxLines
		if p.detailOffset > maxOffset {
			p.detailOffset = maxOffset
		}
		return false

	case "home", "g":
		p.detailOffset = 0
		return false

	case "end", "G":
		p.detailOffset = maxOffset
		return false
	}

	return false
}

func (p *TeamsPanel) adjustListScroll(maxVisible int) {
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+maxVisible {
		p.offset = p.cursor - maxVisible + 1
	}
}

func (p *TeamsPanel) enterDetailView() {
	item := p.items[p.cursor]
	p.subView = teamsViewDetail
	p.detailOffset = 0
	p.detailTitle = item.name
	if p.detailTitle == "" {
		p.detailTitle = fmt.Sprintf("Member %s", item.id)
	}

	// Build detail content
	var lines []string

	// Header info
	lines = append(lines, fmt.Sprintf("Name: @%s", item.name))
	if item.description != "" {
		lines = append(lines, fmt.Sprintf("Role: %s", item.description))
	}
	lines = append(lines, fmt.Sprintf("Status: %s", item.status))
	lines = append(lines, "")

	// Timing
	if !item.startedAt.IsZero() {
		elapsed := time.Since(item.startedAt)
		lines = append(lines, fmt.Sprintf("Running for: %s", formatDurationShort(elapsed)))
	}
	if !item.completedAt.IsZero() && item.status != "active" {
		lines = append(lines, fmt.Sprintf("Completed: %s", formatRelativeTime(item.completedAt, time.Now())))
	}
	lines = append(lines, "")

	// Activity
	if item.task != "" {
		lines = append(lines, fmt.Sprintf("Task: %s", item.task))
	}
	if item.lastToolName != "" {
		lines = append(lines, fmt.Sprintf("Last tool: %s", item.lastToolName))
	}
	if item.toolUseCount > 0 {
		lines = append(lines, fmt.Sprintf("Tool uses: %d", item.toolUseCount))
	}
	if item.tokenCount > 0 {
		lines = append(lines, fmt.Sprintf("Tokens: %d", item.tokenCount))
	}
	lines = append(lines, "")

	// Summary / output
	if item.summary != "" {
		lines = append(lines, "Output:")
		for _, sl := range strings.Split(item.summary, "\n") {
			lines = append(lines, "  "+sl)
		}
	}

	// Try to get richer output from the agent runner
	if tools.DefaultAgentRunner != nil {
		snapshot, ok := tools.DefaultAgentRunner.GetAgentSnapshot(item.id)
		if ok && snapshot.Progress.Summary != "" && snapshot.Progress.Summary != item.summary {
			lines = append(lines, "")
			lines = append(lines, "Progress:")
			for _, sl := range strings.Split(snapshot.Progress.Summary, "\n") {
				lines = append(lines, "  "+sl)
			}
		}
	}

	if len(lines) == 0 {
		lines = append(lines, "(no detail available)")
	}

	p.detailLines = lines
}

func (p *TeamsPanel) stopSelectedMember() {
	if p.cursor >= len(p.items) {
		return
	}
	item := p.items[p.cursor]

	// Only stop active members
	if item.status != "active" {
		return
	}

	if tools.DefaultAgentRunner != nil {
		_ = tools.DefaultAgentRunner.AbortAgent(item.id)
	}

	// Refresh to show updated state
	p.Refresh()
}

// Overlay renders the teams panel on top of the base view.
func (p *TeamsPanel) Overlay(base string, width, height int) string {
	if !p.visible {
		return base
	}

	// Refresh items on every render for live updates
	p.Refresh()

	dialogWidth := width - 6
	if dialogWidth > 80 {
		dialogWidth = 80
	}
	if dialogWidth < 44 {
		dialogWidth = 44
	}

	var dialog string
	if p.subView == teamsViewDetail {
		dialog = p.renderDetailView(dialogWidth, height)
	} else {
		dialog = p.renderListView(dialogWidth, height)
	}

	return overlayCentered(base, dialog, width, height)
}

func (p *TeamsPanel) renderListView(dialogWidth, height int) string {
	maxContentHeight := height - 8
	if maxContentHeight < 5 {
		maxContentHeight = 5
	}

	var parts []string

	// Title
	title := p.styles.DialogTitle.Render("  Team Members")
	if len(p.items) > 0 {
		title += p.styles.Subtle.Render(fmt.Sprintf(" (%d)", len(p.items)))
	}
	parts = append(parts, title)
	parts = append(parts, "")

	// Content
	if len(p.items) == 0 {
		parts = append(parts, p.styles.Subtle.Render("  No active team members"))
		parts = append(parts, "")
	} else {
		// Build all item lines
		allLines := p.renderListItems(dialogWidth)

		// Compute scroll window
		p.adjustListScroll(maxContentHeight)

		end := p.offset + maxContentHeight
		if end > len(allLines) {
			end = len(allLines)
		}
		start := p.offset
		if start > len(allLines) {
			start = len(allLines)
		}

		visible := allLines[start:end]
		parts = append(parts, visible...)

		// Scroll indicator
		if len(allLines) > maxContentHeight {
			pct := 0
			denom := len(allLines) - maxContentHeight
			if denom > 0 {
				pct = (p.offset * 100) / denom
			}
			parts = append(parts, p.styles.Subtle.Render(fmt.Sprintf("  (%d%%)", pct)))
		}
	}

	// Footer
	parts = append(parts, "")
	parts = append(parts, strings.Repeat("\u2500", dialogWidth-4))
	helpText := p.styles.DialogHelp.Render(
		"  \u2191\u2193 navigate \u00b7 Enter details \u00b7 s stop \u00b7 r refresh \u00b7 Esc close",
	)
	parts = append(parts, helpText)

	return p.styles.DialogBorder.Width(dialogWidth).Render(strings.Join(parts, "\n"))
}

func (p *TeamsPanel) renderDetailView(dialogWidth, height int) string {
	maxContentHeight := height - 8
	if maxContentHeight < 5 {
		maxContentHeight = 5
	}

	var parts []string

	// Title
	title := p.styles.DialogTitle.Render("  @" + truncateTeamsText(p.detailTitle, dialogWidth-8))
	parts = append(parts, title)
	parts = append(parts, "")

	// Detail content
	if len(p.detailLines) == 0 {
		parts = append(parts, p.styles.Subtle.Render("  (no detail)"))
	} else {
		end := p.detailOffset + maxContentHeight
		if end > len(p.detailLines) {
			end = len(p.detailLines)
		}
		start := p.detailOffset
		if start < 0 {
			start = 0
		}

		for _, line := range p.detailLines[start:end] {
			// Truncate long lines to fit dialog
			if len(line) > dialogWidth-6 {
				line = line[:dialogWidth-9] + "..."
			}
			parts = append(parts, "  "+line)
		}

		// Scroll indicator
		if len(p.detailLines) > maxContentHeight {
			pct := 0
			denom := len(p.detailLines) - maxContentHeight
			if denom > 0 {
				pct = (p.detailOffset * 100) / denom
			}
			parts = append(parts, p.styles.Subtle.Render(fmt.Sprintf("  (%d%%)", pct)))
		}
	}

	// Footer
	parts = append(parts, "")
	parts = append(parts, strings.Repeat("\u2500", dialogWidth-4))
	helpText := p.styles.DialogHelp.Render(
		"  \u2191\u2193 scroll \u00b7 Esc back to list",
	)
	parts = append(parts, helpText)

	return p.styles.DialogBorder.Width(dialogWidth).Render(strings.Join(parts, "\n"))
}

func (p *TeamsPanel) renderListItems(dialogWidth int) []string {
	var lines []string
	now := time.Now()

	for i, item := range p.items {
		isCursor := i == p.cursor

		// Status icon
		icon := p.statusIcon(item.status)

		// Name with @ prefix (team member framing)
		name := "@" + item.name
		if name == "@" {
			name = fmt.Sprintf("@%s", item.id)
		}

		// Time info
		timeInfo := p.formatTimeInfo(item, now)

		// First line: icon + name + time
		firstLine := fmt.Sprintf("  %s %s", icon, truncateTeamsText(name, dialogWidth-16))
		if timeInfo != "" {
			firstLine += " " + p.styles.Subtle.Render(timeInfo)
		}

		// Apply cursor highlight
		if isCursor {
			firstLine = p.styles.Selected.Render(firstLine)
		}
		lines = append(lines, firstLine)

		// Second line: description/role or current activity
		detail := p.formatMemberDetail(item)
		if detail != "" {
			detailLine := "    " + p.styles.Subtle.Render(truncateTeamsText(detail, dialogWidth-8))
			lines = append(lines, detailLine)
		}

		// Blank line between entries
		lines = append(lines, "")
	}

	return lines
}

func (p *TeamsPanel) statusIcon(status string) string {
	switch status {
	case "active":
		return p.styles.ToolRunning.Render("\u25cf") // filled circle (green)
	case "completed":
		return p.styles.ToolSuccess.Render("\u2713") // checkmark
	case "failed":
		return p.styles.ToolError.Render("\u2717") // X mark
	case "idle":
		return p.styles.Subtle.Render("\u25cb") // open circle
	default:
		return p.styles.Subtle.Render("\u25cb")
	}
}

func (p *TeamsPanel) formatTimeInfo(item teamMemberItem, now time.Time) string {
	if item.status == "active" {
		if !item.startedAt.IsZero() {
			elapsed := now.Sub(item.startedAt)
			return fmt.Sprintf("(%s)", formatDurationShort(elapsed))
		}
		return ""
	}

	// Terminal state -- show relative completion time
	if !item.completedAt.IsZero() {
		return fmt.Sprintf("(%s)", formatRelativeTime(item.completedAt, now))
	}
	if !item.startedAt.IsZero() {
		return fmt.Sprintf("(%s)", formatRelativeTime(item.startedAt, now))
	}
	return ""
}

func (p *TeamsPanel) formatMemberDetail(item teamMemberItem) string {
	// Prefer showing the task/current activity
	if item.task != "" {
		return item.task
	}
	if item.description != "" {
		return item.description
	}
	switch {
	case item.status == "active" && item.lastToolName != "":
		return fmt.Sprintf("Using: %s", item.lastToolName)
	case item.status == "completed" && item.summary != "":
		return item.summary
	case item.status == "failed" && item.summary != "":
		return fmt.Sprintf("Error: %s", item.summary)
	}
	return ""
}

func (p *TeamsPanel) buildItems(snapshot tools.RuntimeTaskSnapshot) []teamMemberItem {
	var items []teamMemberItem

	// Only include agents (sub-agents are "team members")
	for _, agent := range snapshot.Agents {
		name := agent.Name
		if name == "" {
			name = agent.ID
		}

		desc := agent.Description
		task := agent.Task
		if task == "" && desc != "" {
			task = desc
		}

		// Map agent status to team member status
		status := mapAgentToTeamStatus(agent.Status)

		items = append(items, teamMemberItem{
			id:           agent.ID,
			name:         name,
			description:  desc,
			status:       status,
			startedAt:    agent.StartedAt,
			completedAt:  agent.CompletedAt,
			lastToolName: agent.LastToolName,
			toolUseCount: agent.ToolUseCount,
			tokenCount:   agent.TokenCount,
			summary:      agent.Summary,
			task:         task,
		})
	}

	return items
}

// mapAgentToTeamStatus converts the agent's raw status to team-oriented display status.
func mapAgentToTeamStatus(status string) string {
	switch status {
	case "running":
		return "active"
	case "completed":
		return "completed"
	case "failed":
		return "failed"
	case "aborted", "killed":
		return "failed"
	case "pending", "idle":
		return "idle"
	default:
		return "idle"
	}
}

// truncateTeamsText truncates text to maxLen with ellipsis.
func truncateTeamsText(text string, maxLen int) string {
	if maxLen <= 0 || len(text) <= maxLen {
		return text
	}
	if maxLen <= 3 {
		return text[:maxLen]
	}
	return text[:maxLen-3] + "..."
}

// teamsTickMsg is sent periodically to refresh the panel while visible.
type teamsTickMsg struct{}

func teamsTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(_ time.Time) tea.Msg {
		return teamsTickMsg{}
	})
}

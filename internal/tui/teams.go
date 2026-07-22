package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/abietic/yhc/engine"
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
	detail       engine.AgentDetailSnapshot
	detailAgent  string
	detailTab    agentDetailTab
	detailLoaded bool
	detailWidth  int
	control      agentDetailControl
	transcript   agentTranscriptPager

	snapshotProvider            func() engine.AppStateSnapshot
	detailProvider              func(string) (engine.AgentDetailSnapshot, bool)
	transcriptProvider          agentTranscriptPageProvider
	transcriptSelectionProvider func(string) (agentTranscriptSelection, bool)
	snapshotRevision            uint64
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
	agentTask    engine.AppStateTask
}

// NewTeamsPanel creates a new teams panel.
func NewTeamsPanel(styles Styles) *TeamsPanel {
	return &TeamsPanel{styles: styles, control: newAgentDetailControl()}
}

// SetSnapshotProvider installs the canonical engine task/Agent selector.
func (p *TeamsPanel) SetSnapshotProvider(provider func() engine.AppStateSnapshot) {
	p.snapshotProvider = provider
}

// SetDetailProvider installs the same engine-owned detail reader as Ctrl+B.
func (p *TeamsPanel) SetDetailProvider(provider func(string) (engine.AgentDetailSnapshot, bool)) {
	p.detailProvider = provider
}

func (p *TeamsPanel) SetTranscriptProvider(provider agentTranscriptPageProvider) {
	p.transcriptProvider = provider
}

func (p *TeamsPanel) SetTranscriptSelectionProvider(provider func(string) (agentTranscriptSelection, bool)) {
	p.transcriptSelectionProvider = provider
}

// SetControlProviders installs engine-scoped send/resume and abort actions.
func (p *TeamsPanel) SetControlProviders(
	send func(string, string) (engine.AgentMessageResult, error),
	abort func(string) error,
) {
	p.control.setProviders(send, abort)
}

// SetSteeringProviders installs safe-boundary pause and resume actions.
func (p *TeamsPanel) SetSteeringProviders(
	pause func(string) error,
	resume func(string) error,
) {
	p.control.setSteeringProviders(pause, resume)
}

// Show makes the panel visible and refreshes team member data.
func (p *TeamsPanel) Show() {
	p.visible = true
	p.subView = teamsViewList
	p.cursor = 0
	p.offset = 0
	p.detailLines = nil
	p.detailOffset = 0
	p.detail = engine.AgentDetailSnapshot{}
	p.detailAgent = ""
	p.detailTab = agentDetailOverview
	p.detailLoaded = false
	p.transcript = agentTranscriptPager{}
	p.control.reset()
	p.Refresh()
}

// Close hides the panel.
func (p *TeamsPanel) Close() {
	p.visible = false
	p.control.reset()
}

// Visible returns whether the panel is currently shown.
func (p *TeamsPanel) Visible() bool {
	return p.visible
}

// Refresh reloads team member data from the runtime snapshot.
func (p *TeamsPanel) Refresh() {
	var snapshot engine.AppStateSnapshot
	if p.snapshotProvider != nil {
		snapshot = p.snapshotProvider()
	} else {
		snapshot = engine.SelectTaskAgentSnapshot(engine.RuntimeSnapshot{}, engine.AppStateSnapshot{}, tools.RuntimeTaskSnapshotCurrent())
	}
	p.snapshotRevision = snapshot.Revision
	p.items = p.buildItems(snapshot)

	// Clamp cursor
	if p.cursor >= len(p.items) {
		p.cursor = len(p.items) - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
	if p.subView == teamsViewDetail && p.detailAgent != "" {
		if p.transcriptProvider == nil {
			p.refreshAgentDetail(false)
		} else {
			p.refreshAgentSummary()
		}
	}
}

// HandleKey processes key events for the teams panel.
// Returns true if the panel was dismissed (should return to StateChat).
func (p *TeamsPanel) HandleKey(msg tea.KeyMsg, viewHeight int) (dismissed bool) {
	dismissed, _ = p.HandleKeyWithCmd(msg, viewHeight)
	return dismissed
}

// HandleKeyWithCmd preserves text-input cursor commands for the App event loop.
func (p *TeamsPanel) HandleKeyWithCmd(msg tea.KeyMsg, viewHeight int) (dismissed bool, cmd tea.Cmd) {
	if p.subView == teamsViewDetail && p.detailAgent != "" {
		handled, changed, controlCmd := p.control.handleKey(
			p.detailAgent, p.detail.Agent.Status, p.detail.SteeringState, p.transcript.selection.writable(), msg,
		)
		if handled {
			if changed {
				if p.transcriptProvider == nil {
					p.refreshAgentDetail(true)
				} else {
					p.refreshAgentSummary()
				}
			}
			return false, controlCmd
		}
	}
	if p.subView == teamsViewDetail {
		return false, p.handleDetailKey(msg, viewHeight)
	}
	dismissed, cmd = p.handleListKey(msg, viewHeight)
	return dismissed, cmd
}

func (p *TeamsPanel) handleListKey(msg tea.KeyMsg, viewHeight int) (bool, tea.Cmd) {
	maxVisible := viewHeight - 10 // room for chrome
	if maxVisible < 3 {
		maxVisible = 3
	}

	switch msg.String() {
	case "esc", "q":
		p.Close()
		return true, nil

	case "up", "k":
		if p.cursor > 0 {
			p.cursor--
			p.adjustListScroll(maxVisible)
		}
		return false, nil

	case "down", "j":
		if p.cursor < len(p.items)-1 {
			p.cursor++
			p.adjustListScroll(maxVisible)
		}
		return false, nil

	case "enter":
		if len(p.items) > 0 && p.cursor < len(p.items) {
			return false, p.enterDetailView()
		}
		return false, nil

	case "s":
		if len(p.items) > 0 && p.cursor < len(p.items) {
			p.stopSelectedMember()
		}
		return false, nil

	case "r":
		p.Refresh()
		return false, nil

	case "pgup":
		p.cursor -= maxVisible
		if p.cursor < 0 {
			p.cursor = 0
		}
		p.adjustListScroll(maxVisible)
		return false, nil

	case "pgdown":
		p.cursor += maxVisible
		if p.cursor >= len(p.items) {
			p.cursor = len(p.items) - 1
		}
		if p.cursor < 0 {
			p.cursor = 0
		}
		p.adjustListScroll(maxVisible)
		return false, nil

	case "home", "g":
		p.cursor = 0
		p.offset = 0
		return false, nil

	case "end", "G":
		p.cursor = len(p.items) - 1
		if p.cursor < 0 {
			p.cursor = 0
		}
		p.adjustListScroll(maxVisible)
		return false, nil
	}

	return false, nil
}

func (p *TeamsPanel) handleDetailKey(msg tea.KeyMsg, viewHeight int) tea.Cmd {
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
		p.detailAgent = ""
		p.detailLoaded = false
		p.transcript = agentTranscriptPager{}
		p.control.reset()
		return nil

	case "left", "h", "shift+tab":
		p.detailTab = p.detailTab.previous()
		p.detailOffset = 0
		if p.transcriptProvider != nil && (p.detailTab == agentDetailOutput || p.detailTab == agentDetailLineage) {
			p.refreshAgentDetail(true)
		}
		p.rebuildAgentDetailLines()
		return nil

	case "right", "l", "tab":
		p.detailTab = p.detailTab.next()
		p.detailOffset = 0
		if p.transcriptProvider != nil && (p.detailTab == agentDetailOutput || p.detailTab == agentDetailLineage) {
			p.refreshAgentDetail(true)
		}
		p.rebuildAgentDetailLines()
		return nil

	case "r":
		if p.transcriptProvider == nil || p.detailTab == agentDetailOutput || p.detailTab == agentDetailLineage {
			p.refreshAgentDetail(true)
		} else {
			p.refreshAgentSummary()
		}
		return p.requestTranscript(true)

	case "up", "k":
		p.detailOffset--
		if p.detailOffset < 0 {
			p.detailOffset = 0
		}
		if p.detailOffset == 0 && p.detailTab == agentDetailTranscript {
			return p.requestOlderTranscript()
		}
		return nil

	case "down", "j":
		p.detailOffset++
		if p.detailOffset > maxOffset {
			p.detailOffset = maxOffset
		}
		return nil

	case "pgup":
		p.detailOffset -= maxLines
		if p.detailOffset < 0 {
			p.detailOffset = 0
		}
		if p.detailOffset == 0 && p.detailTab == agentDetailTranscript {
			return p.requestOlderTranscript()
		}
		return nil

	case "pgdown":
		p.detailOffset += maxLines
		if p.detailOffset > maxOffset {
			p.detailOffset = maxOffset
		}
		return nil

	case "home", "g":
		p.detailOffset = 0
		if p.detailTab == agentDetailTranscript {
			return p.requestOlderTranscript()
		}
		return nil

	case "end", "G":
		p.detailOffset = maxOffset
		return nil
	}
	return nil
}

func (p *TeamsPanel) adjustListScroll(maxVisible int) {
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+maxVisible {
		p.offset = p.cursor - maxVisible + 1
	}
}

func (p *TeamsPanel) enterDetailView() tea.Cmd {
	item := p.items[p.cursor]
	p.control.reset()
	p.subView = teamsViewDetail
	p.detailOffset = 0
	p.detailTitle = item.name
	if p.detailTitle == "" {
		p.detailTitle = fmt.Sprintf("Member %s", item.id)
	}

	p.detailAgent = item.id
	p.detailTab = agentDetailOverview
	p.detailLoaded = false
	if p.transcriptProvider == nil && p.detailProvider != nil {
		p.transcript.bind(agentTranscriptSelectionFromTask(item.agentTask, engine.ThreadModeLiveAttach))
		p.refreshAgentDetail(true)
		return nil
	}
	selection, ok := p.transcriptSelection(item.id)
	if !ok {
		selection = agentTranscriptSelectionFromTask(item.agentTask, engine.ThreadModeReplayOnly)
	}
	p.transcript.bind(selection)
	p.detail = agentDetailSnapshotFromTask(item.agentTask, p.snapshotRevision, selection.Mode)
	if !ok {
		p.detail.LoadError = "Agent transcript selection is unavailable"
	}
	p.detailLoaded = true
	p.rebuildAgentDetailLines()
	return p.requestTranscript(false)
}

func (p *TeamsPanel) transcriptSelection(agentID string) (agentTranscriptSelection, bool) {
	if p.transcriptSelectionProvider == nil {
		return agentTranscriptSelection{}, false
	}
	return p.transcriptSelectionProvider(agentID)
}

func (p *TeamsPanel) requestTranscript(force bool) tea.Cmd {
	request, started := p.transcript.begin(agentTranscriptSurfaceTeams, force)
	if !started {
		return nil
	}
	return agentTranscriptPageCmd(p.transcriptProvider, request)
}

func (p *TeamsPanel) ensureTranscriptPage() tea.Cmd {
	if !p.visible || p.subView != teamsViewDetail || p.detailAgent == "" {
		return nil
	}
	return p.requestTranscript(false)
}

func (p *TeamsPanel) requestOlderTranscript() tea.Cmd {
	request, started := p.transcript.older(agentTranscriptSurfaceTeams)
	if !started {
		return nil
	}
	return agentTranscriptPageCmd(p.transcriptProvider, request)
}

func (p *TeamsPanel) applyTranscriptPage(msg agentTranscriptPageLoadedMsg) bool {
	if !p.visible || p.subView != teamsViewDetail || p.detailAgent != msg.request.selection.AgentID {
		p.transcript.discard(msg)
		return false
	}
	current, ok := p.transcriptSelection(p.detailAgent)
	if !ok || current != msg.request.selection {
		p.transcript.bind(current)
		p.rebuildAgentDetailLines()
		return false
	}
	if !p.transcript.apply(msg) {
		return false
	}
	p.detail.Storage = p.transcript.storage
	p.rebuildAgentDetailLines()
	return true
}

func (p *TeamsPanel) refreshAgentSummary() {
	if p.detailAgent == "" || p.cursor < 0 || p.cursor >= len(p.items) {
		return
	}
	item := p.items[p.cursor]
	if item.id != p.detailAgent {
		return
	}
	if selection, ok := p.transcriptSelection(item.id); ok {
		p.transcript.bind(selection)
	}
	summary := agentDetailSnapshotFromTask(item.agentTask, p.snapshotRevision, p.transcript.selection.Mode)
	p.detail = mergeAgentDetailProjection(p.detail, summary)
	p.detailLoaded = true
	p.rebuildAgentDetailLines()
}

func (p *TeamsPanel) refreshAgentDetail(force bool) {
	if p.detailAgent == "" || p.detailProvider == nil {
		return
	}
	if !force && p.detailLoaded && p.detail.Revision == p.snapshotRevision {
		return
	}
	detail, ok := p.detailProvider(p.detailAgent)
	if !ok {
		p.detail = engine.AgentDetailSnapshot{Revision: p.snapshotRevision, LoadError: "Agent detail is no longer available"}
	} else {
		p.detail = detail
	}
	p.detailLoaded = true
	p.rebuildAgentDetailLines()
}

func (p *TeamsPanel) rebuildAgentDetailLines() {
	if p.detailAgent == "" {
		return
	}
	width := p.detailWidth
	if width <= 0 {
		width = 68
	}
	if p.detailTab == agentDetailTranscript && p.transcriptProvider != nil {
		p.detailLines = buildAgentTranscriptPageLines(p.transcript, width)
	} else {
		p.detailLines = buildAgentDetailLines(p.detail, p.detailTab, width, time.Now())
	}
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

	if p.control.abort != nil {
		_ = p.control.abort(item.id)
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

	dialogWidth := agentPanelDialogWidth(width)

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
	maxContentHeight := height - 10
	if p.control.visible() {
		maxContentHeight -= 2
	}
	if maxContentHeight < 5 {
		maxContentHeight = 5
	}
	p.detailWidth = max(12, dialogWidth-6)
	p.rebuildAgentDetailLines()

	var parts []string

	// Title
	title := p.styles.DialogTitle.Render("  @" + truncateTeamsText(p.detailTitle, dialogWidth-8))
	parts = append(parts, title)
	parts = append(parts, renderAgentDetailTabs(p.styles, p.detailTab, dialogWidth-4))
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
			line = truncateTeamsText(line, dialogWidth-6)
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

	if controlView := p.control.view(p.styles, dialogWidth-6); controlView != "" {
		parts = append(parts, "", "  "+controlView)
	}

	// Footer
	parts = append(parts, "")
	parts = append(parts, strings.Repeat("\u2500", dialogWidth-4))
	help := agentDetailControlHelp(p.detail, p.transcript.selection.Mode, dialogWidth-4)
	helpText := p.styles.DialogHelp.Render(help)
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
	case "paused":
		return p.styles.Subtle.Render("\u2016") // pause mark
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
	if item.status == "active" || item.status == "paused" {
		if !item.startedAt.IsZero() {
			elapsed := now.Sub(item.startedAt)
			if item.status == "paused" {
				return fmt.Sprintf("(paused \u00b7 %s)", formatDurationShort(elapsed))
			}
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

func (p *TeamsPanel) buildItems(snapshot engine.AppStateSnapshot) []teamMemberItem {
	var items []teamMemberItem

	// Only include agents (sub-agents are "team members")
	for _, id := range sortedTaskIDs(snapshot.Tasks) {
		agent := snapshot.Tasks[id]
		if agent.Kind != engine.AppStateTaskLocalAgent {
			continue
		}
		name := agent.Name
		if name == "" {
			name = agent.SourceID
		}

		desc := agent.Description
		task := agent.Task
		if task == "" && desc != "" {
			task = desc
		}

		// Map agent status to team member status
		status := mapAgentToTeamStatus(agent.Status)

		items = append(items, teamMemberItem{
			id:           agent.SourceID,
			name:         name,
			description:  desc,
			status:       status,
			startedAt:    agent.StartedAt,
			completedAt:  agent.CompletedAt,
			lastToolName: agent.Progress.LastToolName,
			toolUseCount: agent.Progress.ToolUses,
			tokenCount:   agent.Progress.TotalTokens,
			summary:      agent.Progress.Summary,
			task:         task,
			agentTask:    agent,
		})
	}

	return items
}

// mapAgentToTeamStatus converts the agent's raw status to team-oriented display status.
func mapAgentToTeamStatus(status string) string {
	switch status {
	case "running":
		return "active"
	case "paused":
		return "paused"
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
	if maxLen <= 0 || xansi.StringWidth(text) <= maxLen {
		return text
	}
	return xansi.Truncate(text, maxLen, "...")
}

// teamsTickMsg is sent periodically to refresh the panel while visible.
type teamsTickMsg struct{}

func teamsTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(_ time.Time) tea.Msg {
		return teamsTickMsg{}
	})
}

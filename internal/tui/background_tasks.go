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

// bgTaskSubView tracks whether the user is on the list or viewing expanded output.
type bgTaskSubView int

const (
	bgTaskViewList   bgTaskSubView = iota
	bgTaskViewOutput               // expanded output for a selected task
)

// BackgroundTasksPanel is a modal overlay that shows all background tasks
// (running, completed, failed, stopped) with management controls.
// Triggered by Ctrl+B. Distinct from the Ctrl+T inline AppState task panel.
type BackgroundTasksPanel struct {
	visible bool
	styles  Styles

	subView bgTaskSubView

	// List view state
	items  []bgTaskItem // flat list of tasks
	cursor int          // currently highlighted item index
	offset int          // scroll offset for list view

	// Output view state (expanded)
	outputLines  []string
	outputOffset int
	outputTitle  string // title for the output view (task description)
	detail       engine.AgentDetailSnapshot
	detailAgent  string
	detailTab    agentDetailTab
	detailLoaded bool
	detailWidth  int
	control      agentDetailControl

	snapshotProvider func() engine.AppStateSnapshot
	detailProvider   func(string) (engine.AgentDetailSnapshot, bool)
	snapshotRevision uint64
	taskManager      *tools.TaskManager
}

// bgTaskItem represents a single task entry in the panel list.
type bgTaskItem struct {
	// Common fields
	id          string
	kind        string // "agent" or "task"
	description string
	status      string // "running", "completed", "failed", "aborted", "killed", etc.
	startedAt   time.Time
	completedAt time.Time

	// Agent-specific
	lastToolName string
	toolUseCount int
	tokenCount   int
	summary      string

	// Local task-specific
	activeForm string
	output     string
	owner      string
}

// NewBackgroundTasksPanel creates a new background tasks panel.
func NewBackgroundTasksPanel(styles Styles) *BackgroundTasksPanel {
	return &BackgroundTasksPanel{styles: styles, control: newAgentDetailControl()}
}

// SetSnapshotProvider installs the canonical engine task/Agent selector.
// A nil provider retains the bounded legacy fallback for standalone use.
func (p *BackgroundTasksPanel) SetSnapshotProvider(provider func() engine.AppStateSnapshot) {
	p.snapshotProvider = provider
}

// SetTaskManager installs the root QueryEngine task store used for local task
// output and stop actions.
func (p *BackgroundTasksPanel) SetTaskManager(manager *tools.TaskManager) {
	p.taskManager = manager
}

// SetDetailProvider installs the engine-owned Agent detail reader.
func (p *BackgroundTasksPanel) SetDetailProvider(provider func(string) (engine.AgentDetailSnapshot, bool)) {
	p.detailProvider = provider
}

// SetControlProviders installs engine-scoped send/resume and abort actions.
func (p *BackgroundTasksPanel) SetControlProviders(
	send func(string, string) (engine.AgentMessageResult, error),
	abort func(string) error,
) {
	p.control.setProviders(send, abort)
}

// SetSteeringProviders installs safe-boundary pause and resume actions.
func (p *BackgroundTasksPanel) SetSteeringProviders(
	pause func(string) error,
	resume func(string) error,
) {
	p.control.setSteeringProviders(pause, resume)
}

// Show makes the panel visible and refreshes task data.
func (p *BackgroundTasksPanel) Show() {
	p.visible = true
	p.subView = bgTaskViewList
	p.cursor = 0
	p.offset = 0
	p.outputLines = nil
	p.outputOffset = 0
	p.detail = engine.AgentDetailSnapshot{}
	p.detailAgent = ""
	p.detailTab = agentDetailOverview
	p.detailLoaded = false
	p.control.reset()
	p.Refresh()
}

// ShowAgent opens one canonical Agent detail directly. Esc returns to the
// background list, preserving Ctrl+B as the broader task entrypoint.
func (p *BackgroundTasksPanel) ShowAgent(agentID string) bool {
	p.Show()
	for i, item := range p.items {
		if item.kind == "agent" && item.id == agentID {
			p.cursor = i
			p.enterOutputView()
			return true
		}
	}
	p.Close()
	return false
}

// Close hides the panel.
func (p *BackgroundTasksPanel) Close() {
	p.visible = false
	p.control.reset()
}

// Visible returns whether the panel is currently shown.
func (p *BackgroundTasksPanel) Visible() bool {
	return p.visible
}

// Refresh reloads task data from the runtime snapshot.
func (p *BackgroundTasksPanel) Refresh() {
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
	if p.subView == bgTaskViewOutput && p.detailAgent != "" {
		p.refreshAgentDetail(false)
	}
}

// HandleKey processes key events for the background tasks panel.
// Returns true if the panel was dismissed (should return to StateChat).
func (p *BackgroundTasksPanel) HandleKey(msg tea.KeyMsg, viewHeight int) (dismissed bool) {
	dismissed, _ = p.HandleKeyWithCmd(msg, viewHeight)
	return dismissed
}

// HandleKeyWithCmd preserves text-input cursor commands for the App event loop.
func (p *BackgroundTasksPanel) HandleKeyWithCmd(msg tea.KeyMsg, viewHeight int) (dismissed bool, cmd tea.Cmd) {
	if p.subView == bgTaskViewOutput && p.detailAgent != "" {
		handled, changed, controlCmd := p.control.handleKey(p.detailAgent, p.detail.Agent.Status, p.detail.SteeringState, msg)
		if handled {
			if changed {
				p.refreshAgentDetail(true)
			}
			return false, controlCmd
		}
	}
	if p.subView == bgTaskViewOutput {
		p.handleOutputKey(msg, viewHeight)
		return false, nil
	}
	return p.handleListKey(msg, viewHeight), nil
}

func (p *BackgroundTasksPanel) handleListKey(msg tea.KeyMsg, viewHeight int) bool {
	maxVisible := viewHeight - 10 // room for chrome
	if maxVisible < 3 {
		maxVisible = 3
	}

	switch msg.String() {
	case "esc", "q", "ctrl+b":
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
			p.enterOutputView()
		}
		return false

	case "s":
		if len(p.items) > 0 && p.cursor < len(p.items) {
			p.stopSelectedTask()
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

func (p *BackgroundTasksPanel) handleOutputKey(msg tea.KeyMsg, viewHeight int) {
	maxLines := viewHeight - 8
	if maxLines < 3 {
		maxLines = 3
	}
	maxOffset := len(p.outputLines) - maxLines
	if maxOffset < 0 {
		maxOffset = 0
	}

	switch msg.String() {
	case "esc", "q":
		p.subView = bgTaskViewList
		p.outputLines = nil
		p.outputOffset = 0
		p.detailAgent = ""
		p.detailLoaded = false
		p.control.reset()
		return

	case "left", "h", "shift+tab":
		if p.detailAgent != "" {
			p.detailTab = p.detailTab.previous()
			p.outputOffset = 0
			p.rebuildAgentDetailLines()
		}
		return

	case "right", "l", "tab":
		if p.detailAgent != "" {
			p.detailTab = p.detailTab.next()
			p.outputOffset = 0
			p.rebuildAgentDetailLines()
		}
		return

	case "r":
		if p.detailAgent != "" {
			p.refreshAgentDetail(true)
		}
		return

	case "up", "k":
		p.outputOffset--
		if p.outputOffset < 0 {
			p.outputOffset = 0
		}
		return

	case "down", "j":
		p.outputOffset++
		if p.outputOffset > maxOffset {
			p.outputOffset = maxOffset
		}
		return

	case "pgup":
		p.outputOffset -= maxLines
		if p.outputOffset < 0 {
			p.outputOffset = 0
		}
		return

	case "pgdown":
		p.outputOffset += maxLines
		if p.outputOffset > maxOffset {
			p.outputOffset = maxOffset
		}
		return

	case "home", "g":
		p.outputOffset = 0
		return

	case "end", "G":
		p.outputOffset = maxOffset
		return
	}
}

func (p *BackgroundTasksPanel) adjustListScroll(maxVisible int) {
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+maxVisible {
		p.offset = p.cursor - maxVisible + 1
	}
}

func (p *BackgroundTasksPanel) enterOutputView() {
	item := p.items[p.cursor]
	p.control.reset()
	p.subView = bgTaskViewOutput
	p.outputOffset = 0
	p.outputTitle = item.description
	if p.outputTitle == "" {
		p.outputTitle = fmt.Sprintf("Task %s", item.id)
	}

	p.detailAgent = ""
	p.detailLoaded = false
	p.detailTab = agentDetailOverview
	// Get output based on task kind
	var output string
	if item.kind == "agent" {
		p.detailAgent = item.id
		if p.detailProvider != nil {
			p.refreshAgentDetail(true)
		} else {
			p.detail = engine.AgentDetailSnapshot{
				Revision: p.snapshotRevision,
				Storage:  "compatibility",
				Agent: engine.RuntimeAgentSnapshot{
					AgentID:     item.id,
					Task:        item.description,
					Description: item.description,
					Status:      item.status,
					StartedAt:   item.startedAt,
					CompletedAt: item.completedAt,
					Progress: engine.RuntimeAgentProgressSnapshot{
						ToolUses:     item.toolUseCount,
						TotalTokens:  item.tokenCount,
						LastToolName: item.lastToolName,
						Summary:      item.summary,
					},
				},
			}
			p.detailLoaded = true
			p.rebuildAgentDetailLines()
		}
		return
	}
	// Local task — use Output field.
	if item.output != "" {
		output = item.output
	} else {
		output = fmt.Sprintf("Task %s — Status: %s\nNo output available.", item.id, item.status)
	}

	p.outputLines = strings.Split(output, "\n")
}

func (p *BackgroundTasksPanel) refreshAgentDetail(force bool) {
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

func (p *BackgroundTasksPanel) rebuildAgentDetailLines() {
	if p.detailAgent == "" {
		return
	}
	width := p.detailWidth
	if width <= 0 {
		width = 68
	}
	p.outputLines = buildAgentDetailLines(p.detail, p.detailTab, width, time.Now())
}

func (p *BackgroundTasksPanel) stopSelectedTask() {
	if p.cursor >= len(p.items) {
		return
	}
	item := p.items[p.cursor]

	// Only stop running tasks
	if item.status != "running" {
		return
	}

	if item.kind == "agent" {
		if p.control.abort != nil {
			_ = p.control.abort(item.id)
		}
	} else {
		// Local task — use Stop on the TaskManager
		mgr := p.taskManager
		if mgr == nil {
			mgr = tools.DefaultTaskManager()
		}
		if mgr != nil {
			_, _ = mgr.Stop(item.id)
		}
	}

	// Refresh to show updated state
	p.Refresh()
}

// Overlay renders the background tasks panel on top of the base view.
func (p *BackgroundTasksPanel) Overlay(base string, width, height int) string {
	if !p.visible {
		return base
	}

	// Refresh items on every render for live updates
	p.Refresh()

	dialogWidth := agentPanelDialogWidth(width)

	var dialog string
	if p.subView == bgTaskViewOutput {
		dialog = p.renderOutputView(dialogWidth, height)
	} else {
		dialog = p.renderListView(dialogWidth, height)
	}

	return overlayCentered(base, dialog, width, height)
}

func (p *BackgroundTasksPanel) renderListView(dialogWidth, height int) string {
	maxContentHeight := height - 8
	if maxContentHeight < 5 {
		maxContentHeight = 5
	}

	var parts []string

	// Title
	title := p.styles.DialogTitle.Render("  Background Tasks")
	if len(p.items) > 0 {
		title += p.styles.Subtle.Render(fmt.Sprintf(" (%d)", len(p.items)))
	}
	parts = append(parts, title)
	parts = append(parts, "")

	// Content
	if len(p.items) == 0 {
		parts = append(parts, p.styles.Subtle.Render("  No background tasks"))
		parts = append(parts, "")
	} else {
		// Build all item lines
		allLines := p.renderListItems(dialogWidth)

		// Compute scroll window (each item is ~3 lines)
		// Adjust offset based on cursor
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
		"  \u2191\u2193 navigate \u00b7 Enter view \u00b7 s stop \u00b7 r refresh \u00b7 Esc close",
	)
	parts = append(parts, helpText)

	return p.styles.DialogBorder.Width(dialogWidth).Render(strings.Join(parts, "\n"))
}

func (p *BackgroundTasksPanel) renderOutputView(dialogWidth, height int) string {
	maxContentHeight := height - 8
	if p.detailAgent != "" {
		maxContentHeight -= 2
		if p.control.visible() {
			maxContentHeight -= 2
		}
		p.detailWidth = max(12, dialogWidth-6)
		p.rebuildAgentDetailLines()
	}
	if maxContentHeight < 5 {
		maxContentHeight = 5
	}

	var parts []string

	// Title
	title := p.styles.DialogTitle.Render("  " + truncateBgTaskText(p.outputTitle, dialogWidth-8))
	parts = append(parts, title)
	if p.detailAgent != "" {
		parts = append(parts, renderAgentDetailTabs(p.styles, p.detailTab, dialogWidth-4))
	}
	parts = append(parts, "")

	// Output content
	if len(p.outputLines) == 0 {
		parts = append(parts, p.styles.Subtle.Render("  (no output)"))
	} else {
		end := p.outputOffset + maxContentHeight
		if end > len(p.outputLines) {
			end = len(p.outputLines)
		}
		start := p.outputOffset
		if start < 0 {
			start = 0
		}

		for _, line := range p.outputLines[start:end] {
			line = truncateBgTaskText(line, dialogWidth-6)
			parts = append(parts, "  "+line)
		}

		// Scroll indicator
		if len(p.outputLines) > maxContentHeight {
			pct := 0
			denom := len(p.outputLines) - maxContentHeight
			if denom > 0 {
				pct = (p.outputOffset * 100) / denom
			}
			parts = append(parts, p.styles.Subtle.Render(fmt.Sprintf("  (%d%%)", pct)))
		}
	}

	if p.detailAgent != "" {
		if controlView := p.control.view(p.styles, dialogWidth-6); controlView != "" {
			parts = append(parts, "", "  "+controlView)
		}
	}

	// Footer
	parts = append(parts, "")
	parts = append(parts, strings.Repeat("\u2500", dialogWidth-4))
	help := "  \u2191\u2193 scroll \u00b7 Esc back to list"
	if p.detailAgent != "" {
		help = agentDetailControlHelp(p.detail, dialogWidth-4)
	}
	helpText := p.styles.DialogHelp.Render(help)
	parts = append(parts, helpText)

	return p.styles.DialogBorder.Width(dialogWidth).Render(strings.Join(parts, "\n"))
}

func (p *BackgroundTasksPanel) renderListItems(dialogWidth int) []string {
	var lines []string
	now := time.Now()

	for i, item := range p.items {
		isCursor := i == p.cursor

		// Status icon
		icon := p.statusIcon(item.status)

		// Description
		desc := item.description
		if desc == "" {
			desc = fmt.Sprintf("%s %s", item.kind, item.id)
		}

		// Time info
		timeInfo := p.formatTimeInfo(item, now)

		// First line: icon + description + time
		firstLine := fmt.Sprintf("  %s %s", icon, truncateBgTaskText(desc, dialogWidth-12))
		if timeInfo != "" {
			firstLine += " " + p.styles.Subtle.Render(timeInfo)
		}

		// Apply cursor highlight
		if isCursor {
			firstLine = p.styles.Selected.Render(firstLine)
		}
		lines = append(lines, firstLine)

		// Second line: detail/preview
		detail := p.formatDetail(item)
		if detail != "" {
			detailLine := "    " + p.styles.Subtle.Render(truncateBgTaskText(detail, dialogWidth-8))
			lines = append(lines, detailLine)
		}

		// Blank line between entries
		lines = append(lines, "")
	}

	return lines
}

func (p *BackgroundTasksPanel) statusIcon(status string) string {
	switch status {
	case "running":
		return p.styles.ToolRunning.Render("\u2847") // braille spinner char
	case "paused":
		return p.styles.Subtle.Render("\u2016") // pause mark
	case "completed":
		return p.styles.ToolSuccess.Render("\u2713") // checkmark
	case "failed":
		return p.styles.ToolError.Render("\u2717") // X mark
	case "aborted", "killed":
		return p.styles.Subtle.Render("\u25a0") // filled square (stopped)
	case "pending", "in_progress":
		return p.styles.ToolRunning.Render("\u25cb") // open circle
	default:
		return p.styles.Subtle.Render("\u25cb")
	}
}

func (p *BackgroundTasksPanel) formatTimeInfo(item bgTaskItem, now time.Time) string {
	if item.status == "running" || item.status == "paused" {
		if !item.startedAt.IsZero() {
			elapsed := now.Sub(item.startedAt)
			if item.status == "paused" {
				return fmt.Sprintf("(paused \u00b7 %s)", formatDurationShort(elapsed))
			}
			return fmt.Sprintf("(%s)", formatDurationShort(elapsed))
		}
		return ""
	}

	// Terminal state — show relative completion time
	if !item.completedAt.IsZero() {
		return fmt.Sprintf("(%s)", formatRelativeTime(item.completedAt, now))
	}
	if !item.startedAt.IsZero() {
		return fmt.Sprintf("(%s)", formatRelativeTime(item.startedAt, now))
	}
	return ""
}

func (p *BackgroundTasksPanel) formatDetail(item bgTaskItem) string {
	switch {
	case item.status == "paused":
		return "Paused at safe boundary"
	case item.status == "running" && item.lastToolName != "":
		return fmt.Sprintf("Last: %s", item.lastToolName)
	case item.status == "running" && item.activeForm != "":
		return item.activeForm
	case item.status == "completed" && item.summary != "":
		return item.summary
	case item.status == "failed" && item.summary != "":
		return fmt.Sprintf("Error: %s", item.summary)
	case item.output != "":
		// Show last line of output as preview
		lines := strings.Split(strings.TrimSpace(item.output), "\n")
		if len(lines) > 0 {
			return lines[len(lines)-1]
		}
	}
	return ""
}

func (p *BackgroundTasksPanel) buildItems(snapshot engine.AppStateSnapshot) []bgTaskItem {
	var items []bgTaskItem

	// Background agents first (typically more interesting)
	for _, id := range sortedTaskIDs(snapshot.Tasks) {
		agent := snapshot.Tasks[id]
		if agent.Kind != engine.AppStateTaskLocalAgent {
			continue
		}
		desc := agent.Description
		if desc == "" {
			desc = agent.Task
		}
		if desc == "" {
			desc = agent.Name
		}
		if desc == "" {
			desc = fmt.Sprintf("agent %s", agent.SourceID)
		}

		items = append(items, bgTaskItem{
			id:           agent.SourceID,
			kind:         "agent",
			description:  desc,
			status:       agent.Status,
			startedAt:    agent.StartedAt,
			completedAt:  agent.CompletedAt,
			lastToolName: agent.Progress.LastToolName,
			toolUseCount: agent.Progress.ToolUses,
			tokenCount:   agent.Progress.TotalTokens,
			summary:      agent.Progress.Summary,
		})
	}

	// Local tasks
	for _, id := range sortedTaskIDs(snapshot.Tasks) {
		task := snapshot.Tasks[id]
		if task.Kind != engine.AppStateTaskLocalTask {
			continue
		}
		desc := task.Subject
		if desc == "" {
			desc = task.Description
		}
		if desc == "" {
			desc = fmt.Sprintf("task %s", task.SourceID)
		}

		// Get output from TaskManager
		var output string
		mgr := p.taskManager
		if mgr == nil {
			mgr = tools.DefaultTaskManager()
		}
		if mgr != nil {
			record, ok := mgr.Get(task.SourceID)
			if ok && record != nil {
				output = record.Output
			}
		}

		items = append(items, bgTaskItem{
			id:          task.SourceID,
			kind:        "task",
			description: desc,
			status:      task.Status,
			startedAt:   task.CreatedAt,
			completedAt: task.UpdatedAt,
			activeForm:  task.ActiveForm,
			owner:       task.Owner,
			output:      output,
		})
	}

	return items
}

// truncateBgTaskText truncates text to maxLen with ellipsis.
func truncateBgTaskText(text string, maxLen int) string {
	if maxLen <= 0 || xansi.StringWidth(text) <= maxLen {
		return text
	}
	return xansi.Truncate(text, maxLen, "...")
}

// bgTaskTickMsg is sent periodically to refresh the panel while visible.
type bgTaskTickMsg struct{}

func bgTaskTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(_ time.Time) tea.Msg {
		return bgTaskTickMsg{}
	})
}

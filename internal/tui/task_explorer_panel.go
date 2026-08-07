package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/abietic/yhc/engine"
)

type taskExplorerSection int

const (
	taskExplorerLogical taskExplorerSection = iota
	taskExplorerExecutions
	taskExplorerMixed
)

type taskExplorerSelection struct {
	boardID    string
	workID     string
	agentID    string
	generation int64
}

type taskExplorerActionPrompt uint8

const (
	taskExplorerActionPromptNone taskExplorerActionPrompt = iota
	taskExplorerActionPromptInput
	taskExplorerActionPromptConfirm
)

type taskExplorerActionIntent struct {
	RequestID       string
	BoardID         string
	BoardRevision   uint64
	RuntimeRevision uint64
	AgentID         string
	Generation      int64
	MessageID       string
	Action          engine.TaskExplorerAction
	DisplayLabel    string
}

type taskExplorerNavigationIntent struct {
	Target          engine.TaskExplorerNavigationTarget
	RuntimeRevision uint64
}

func (s taskExplorerSelection) valid() bool {
	workItem := s.boardID != "" && s.workID != "" &&
		s.agentID == "" && s.generation == 0
	execution := s.boardID == "" && s.workID == "" &&
		s.agentID != "" && s.generation > 0
	return workItem || execution
}

type taskExplorerRow struct {
	selection  taskExplorerSelection
	searchText string
	work       *engine.TaskExplorerWorkItem
	execution  *engine.TaskExplorerExecution
}

type taskExplorerSummary struct {
	done        int
	total       int
	live        int
	attention   int
	hidden      int
	activity    string
	unavailable string
}

func summarizeTaskExplorer(snapshot engine.TaskExplorerSnapshot) taskExplorerSummary {
	if !snapshot.Available {
		return taskExplorerSummary{unavailable: snapshot.UnavailableReason}
	}
	summary := taskExplorerSummary{
		total:     len(snapshot.WorkItems),
		attention: len(snapshot.Attention),
	}
	for _, item := range snapshot.WorkItems {
		switch strings.TrimSpace(item.Status) {
		case "completed", "cancelled":
			summary.done++
		}
	}
	for _, execution := range snapshot.Executions {
		switch execution.Phase {
		case engine.TaskExplorerExecutionRunning,
			engine.TaskExplorerExecutionWaitingInput,
			engine.TaskExplorerExecutionPaused:
			summary.live++
			if summary.activity == "" {
				summary.activity = firstNonEmptyTUIText(
					execution.Activity,
					execution.Task,
					execution.Description,
					execution.Name,
					execution.Key.AgentID,
				)
			}
		}
	}
	for status, count := range snapshot.Hidden.WorkItems {
		summary.hidden += count
		summary.total += count
		switch strings.TrimSpace(status) {
		case "completed", "cancelled":
			summary.done += count
		}
	}
	for _, count := range snapshot.Hidden.Executions {
		summary.hidden += count
	}
	for _, count := range snapshot.Hidden.Attention {
		summary.hidden += count
	}
	summary.hidden += snapshot.Hidden.Links +
		snapshot.Hidden.WorkBoardOutsidePrimary +
		int(snapshot.Hidden.RuntimeEventsDropped) +
		int(snapshot.Hidden.ExecutionGenerationsEvicted) +
		int(snapshot.Hidden.HiddenLiveExecutions)
	return summary
}

// TaskExplorerPanel owns only presentation-local state. Runtime ordering,
// bounded facts, identity, and action vocabulary remain engine-owned.
type TaskExplorerPanel struct {
	styles      Styles
	environment RenderEnvironment
	provider    func() engine.TaskExplorerSnapshot

	section      taskExplorerSection
	teamOnly     bool
	search       string
	searchFocus  bool
	detail       bool
	cursor       int
	offset       int
	selection    taskExplorerSelection
	snapshot     engine.TaskExplorerSnapshot
	rows         []taskExplorerRow
	action       func(engine.TaskExplorerActionRequest) engine.TaskExplorerActionResult
	actionIntent *taskExplorerActionIntent
	actionPrompt taskExplorerActionPrompt
	actionText   string
	notice       string
	switchTarget *taskExplorerNavigationIntent
}

func NewTaskExplorerPanel(styles Styles) *TaskExplorerPanel {
	panel := &TaskExplorerPanel{styles: styles, cursor: -1}
	panel.SetRenderEnvironment(defaultRenderEnvironment(styles))
	return panel
}

func (a *App) taskExplorerSnapshot() engine.TaskExplorerSnapshot {
	if a == nil || a.taskExplorer == nil || a.taskExplorer.provider == nil {
		return engine.TaskExplorerSnapshot{
			UnavailableReason: "selector_unavailable",
		}
	}
	return a.taskExplorer.provider()
}

func (p *TaskExplorerPanel) SetRenderEnvironment(env RenderEnvironment) {
	p.environment = env.normalized()
	p.styles = p.environment.styles
}

func (p *TaskExplorerPanel) SetSnapshotProvider(
	provider func() engine.TaskExplorerSnapshot,
) {
	p.provider = provider
}

func (p *TaskExplorerPanel) SetActionProvider(
	action func(
		engine.TaskExplorerActionRequest,
	) engine.TaskExplorerActionResult,
) {
	p.action = action
}

func (p *TaskExplorerPanel) Show(section taskExplorerSection, teamOnly bool) {
	p.section = section
	p.teamOnly = teamOnly
	p.searchFocus = false
	p.detail = false
	p.clearActionIntent()
	p.notice = ""
	p.switchTarget = nil
	p.offset = 0
	p.Refresh()
}

func (p *TaskExplorerPanel) Refresh() {
	previous := p.selection
	previousIndex := p.cursor
	if p.provider == nil {
		p.snapshot = engine.TaskExplorerSnapshot{
			UnavailableReason: "selector_unavailable",
		}
	} else {
		p.snapshot = p.provider()
	}
	p.rows = p.filteredRows()
	p.restoreSelection(previous, previousIndex)
}

func (p *TaskExplorerPanel) restoreSelection(
	previous taskExplorerSelection,
	previousIndex int,
) {
	p.cursor = -1
	if previous.valid() {
		for index := range p.rows {
			if p.rows[index].selection == previous {
				p.cursor = index
				break
			}
		}
	}
	if p.cursor < 0 && len(p.rows) > 0 {
		p.cursor = min(max(previousIndex, 0), len(p.rows)-1)
	}
	if p.cursor >= 0 {
		p.selection = p.rows[p.cursor].selection
	} else {
		p.selection = taskExplorerSelection{}
		p.offset = 0
		p.detail = false
	}
}

func (p *TaskExplorerPanel) filteredRows() []taskExplorerRow {
	needle := strings.ToLower(strings.TrimSpace(p.search))
	capacity := len(p.snapshot.WorkItems) + len(p.snapshot.Executions)
	if p.section == taskExplorerLogical {
		capacity = len(p.snapshot.WorkItems)
	} else if p.section == taskExplorerExecutions {
		capacity = len(p.snapshot.Executions)
	}
	rows := make([]taskExplorerRow, 0, capacity)
	if p.section != taskExplorerExecutions {
		for index := range p.snapshot.WorkItems {
			item := &p.snapshot.WorkItems[index]
			searchText := strings.Join([]string{
				"WorkItem",
				item.BoardID,
				item.WorkItemID,
				item.Title,
				item.ActiveForm,
				item.Description,
				item.Owner,
				item.Status,
			}, "\n")
			if needle != "" &&
				!strings.Contains(strings.ToLower(searchText), needle) {
				continue
			}
			rows = append(rows, taskExplorerRow{
				selection: taskExplorerSelection{
					boardID: item.BoardID,
					workID:  item.WorkItemID,
				},
				searchText: searchText,
				work:       item,
			})
		}
	}
	if p.section != taskExplorerLogical {
		for index := range p.snapshot.Executions {
			execution := &p.snapshot.Executions[index]
			searchText := strings.Join([]string{
				"Execution",
				execution.Key.AgentID,
				fmt.Sprintf("%d", execution.Key.Generation),
				execution.Name,
				execution.Task,
				execution.Description,
				execution.Activity,
				execution.Status,
				string(execution.Phase),
			}, "\n")
			if needle != "" &&
				!strings.Contains(strings.ToLower(searchText), needle) {
				continue
			}
			rows = append(rows, taskExplorerRow{
				selection: taskExplorerSelection{
					agentID:    execution.Key.AgentID,
					generation: execution.Key.Generation,
				},
				searchText: searchText,
				execution:  execution,
			})
		}
	}
	return rows
}

func (p *TaskExplorerPanel) refilter() {
	previous := p.selection
	previousIndex := p.cursor
	p.rows = p.filteredRows()
	p.restoreSelection(previous, previousIndex)
}

func (p *TaskExplorerPanel) selectedRow() (taskExplorerRow, bool) {
	if p.cursor < 0 || p.cursor >= len(p.rows) {
		return taskExplorerRow{}, false
	}
	return p.rows[p.cursor], true
}

func (p *TaskExplorerPanel) move(delta, height int) {
	if len(p.rows) == 0 {
		return
	}
	p.cursor = min(max(p.cursor+delta, 0), len(p.rows)-1)
	p.selection = p.rows[p.cursor].selection
	p.ensureVisible(max(1, height-7))
}

func (p *TaskExplorerPanel) ensureVisible(visible int) {
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+visible {
		p.offset = p.cursor - visible + 1
	}
	maxOffset := max(0, len(p.rows)-visible)
	p.offset = min(max(p.offset, 0), maxOffset)
}

func (p *TaskExplorerPanel) selectedExecution() (
	*engine.TaskExplorerExecution,
	bool,
) {
	row, ok := p.selectedRow()
	if !ok || row.execution == nil {
		return nil, false
	}
	return row.execution, true
}

func (p *TaskExplorerPanel) actionAllowed(
	action engine.TaskExplorerAction,
) bool {
	execution, ok := p.selectedExecution()
	if !ok {
		return false
	}
	for _, candidate := range execution.AllowedActions {
		if candidate == action {
			return true
		}
	}
	return false
}

func (p *TaskExplorerPanel) captureActionIntent(
	action engine.TaskExplorerAction,
) (*taskExplorerActionIntent, bool) {
	execution, ok := p.selectedExecution()
	if !ok || !p.actionAllowed(action) {
		p.notice = "Action unavailable for this exact generation"
		return nil, false
	}
	return &taskExplorerActionIntent{
		RequestID:       uuid.NewString(),
		BoardID:         p.snapshot.BoardID,
		BoardRevision:   p.snapshot.Revision.Board,
		RuntimeRevision: p.snapshot.Revision.Runtime,
		AgentID:         execution.Key.AgentID,
		Generation:      execution.Key.Generation,
		Action:          action,
		DisplayLabel: fmt.Sprintf(
			"%s@g%d",
			execution.Key.AgentID,
			execution.Key.Generation,
		),
	}, true
}

func (p *TaskExplorerPanel) clearActionIntent() {
	p.actionIntent = nil
	p.actionPrompt = taskExplorerActionPromptNone
	p.actionText = ""
}

func (p *TaskExplorerPanel) submitActionIntent(
	intent *taskExplorerActionIntent,
	payload string,
) {
	if intent != nil && intent.Action == engine.TaskExplorerActionSwitch {
		p.switchTarget = nil
	}
	if intent == nil || p.action == nil {
		p.notice = "Action unavailable for this exact generation"
		return
	}
	result := p.action(engine.TaskExplorerActionRequest{
		RequestID:       intent.RequestID,
		BoardID:         intent.BoardID,
		BoardRevision:   intent.BoardRevision,
		RuntimeRevision: intent.RuntimeRevision,
		AgentID:         intent.AgentID,
		Generation:      intent.Generation,
		MessageID:       intent.MessageID,
		Action:          intent.Action,
		Payload:         payload,
	})
	p.notice = firstNonEmptyTUIText(
		result.Message,
		result.Outcome,
		result.Conflict,
	)
	expectedMessageID := intent.MessageID
	if intent.Action == engine.TaskExplorerActionSend {
		expectedMessageID = intent.RequestID
	}
	if result.RequestID != intent.RequestID ||
		result.BoardID != intent.BoardID ||
		result.BoardRevision != intent.BoardRevision ||
		result.AgentID != intent.AgentID ||
		result.Generation != intent.Generation ||
		result.MessageID != expectedMessageID ||
		result.Action != intent.Action ||
		result.Conflict != "" {
		return
	}
	if intent.Action == engine.TaskExplorerActionSwitch {
		target := result.NavigationTarget
		if result.Outcome != "switched" || target == nil ||
			!p.navigationTargetMatches(intent, result, *target) {
			p.notice = "Exact navigation target changed before activation"
			return
		}
		p.switchTarget = &taskExplorerNavigationIntent{
			Target:          *target,
			RuntimeRevision: result.RuntimeRevision,
		}
	}
	p.Refresh()
}

func (p *TaskExplorerPanel) navigationTargetMatches(
	intent *taskExplorerActionIntent,
	result engine.TaskExplorerActionResult,
	target engine.TaskExplorerNavigationTarget,
) bool {
	if intent == nil || target.AgentID != intent.AgentID ||
		target.Generation != intent.Generation ||
		strings.TrimSpace(target.SessionID) == "" ||
		strings.TrimSpace(target.ThreadID) == "" ||
		target.Mode != engine.ThreadModeLiveAttach ||
		result.SessionID != target.SessionID ||
		result.ThreadID != target.ThreadID {
		return false
	}
	matches := 0
	for _, row := range p.snapshot.Executions {
		if row.Key.AgentID != target.AgentID ||
			row.Key.Generation != target.Generation {
			continue
		}
		matches++
		if strings.TrimSpace(row.SessionID) != target.SessionID ||
			strings.TrimSpace(row.ThreadID) != target.ThreadID ||
			strings.TrimSpace(row.TranscriptPath) == "" ||
			row.Predispatch || row.ReplayOnly ||
			row.Phase == engine.TaskExplorerExecutionReplayOnly {
			return false
		}
	}
	return matches == 1
}

func (p *TaskExplorerPanel) submitAction(
	action engine.TaskExplorerAction,
) {
	intent, ok := p.captureActionIntent(action)
	if !ok {
		return
	}
	p.submitActionIntent(intent, "")
}

func (p *TaskExplorerPanel) takeSwitchTarget() (
	taskExplorerNavigationIntent,
	bool,
) {
	if p.switchTarget == nil {
		return taskExplorerNavigationIntent{}, false
	}
	intent := *p.switchTarget
	p.switchTarget = nil
	return intent, true
}

func (p *TaskExplorerPanel) HandleKey(
	msg tea.KeyPressMsg,
	height int,
) (dismissed bool) {
	if p.actionPrompt == taskExplorerActionPromptInput &&
		p.actionIntent != nil {
		switch msg.String() {
		case "esc":
			p.clearActionIntent()
		case "enter":
			intent := p.actionIntent
			payload := p.actionText
			p.clearActionIntent()
			p.submitActionIntent(intent, payload)
		case "backspace":
			runes := []rune(p.actionText)
			if len(runes) > 0 {
				p.actionText = string(runes[:len(runes)-1])
			}
		case "ctrl+u":
			p.actionText = ""
		default:
			if msg.Text != "" {
				p.actionText += msg.Text
			}
		}
		return false
	}
	if p.actionPrompt == taskExplorerActionPromptConfirm &&
		p.actionIntent != nil {
		switch msg.String() {
		case "y", "enter":
			intent := p.actionIntent
			p.clearActionIntent()
			p.submitActionIntent(intent, "")
		case "n", "esc":
			p.clearActionIntent()
			p.notice = "Action cancelled"
		}
		return false
	}
	if p.searchFocus {
		switch msg.String() {
		case "esc", "enter":
			p.searchFocus = false
		case "backspace":
			runes := []rune(p.search)
			if len(runes) > 0 {
				p.search = string(runes[:len(runes)-1])
				p.refilter()
			}
		case "ctrl+u":
			p.search = ""
			p.refilter()
		default:
			if msg.Text != "" {
				p.search += msg.Text
				p.refilter()
			}
		}
		return false
	}

	switch msg.String() {
	case "esc":
		if p.detail {
			p.detail = false
			return false
		}
		return true
	case "q", "ctrl+t":
		return true
	case "/":
		p.searchFocus = true
	case "up", "k":
		p.move(-1, height)
	case "down", "j":
		p.move(1, height)
	case "pgup":
		p.move(-max(1, height-7), height)
	case "pgdown":
		p.move(max(1, height-7), height)
	case "home", "g":
		p.move(-len(p.rows), height)
	case "end", "G":
		p.move(len(p.rows), height)
	case "enter", "tab", "ctrl+o":
		if p.selection.valid() {
			if p.actionAllowed(engine.TaskExplorerActionInspect) {
				p.submitAction(engine.TaskExplorerActionInspect)
			}
			p.detail = !p.detail
		}
	case "x":
		p.submitAction(engine.TaskExplorerActionSwitch)
	case "s":
		if intent, ok := p.captureActionIntent(
			engine.TaskExplorerActionSend,
		); ok {
			p.actionIntent = intent
			p.actionPrompt = taskExplorerActionPromptInput
		}
	case "p":
		switch {
		case p.actionAllowed(engine.TaskExplorerActionPause):
			p.submitAction(engine.TaskExplorerActionPause)
		case p.actionAllowed(engine.TaskExplorerActionResume):
			p.submitAction(engine.TaskExplorerActionResume)
		}
	case "c":
		if intent, ok := p.captureActionIntent(
			engine.TaskExplorerActionCancel,
		); ok {
			p.actionIntent = intent
			p.actionPrompt = taskExplorerActionPromptConfirm
		}
	case "n":
		if intent, ok := p.captureActionIntent(
			engine.TaskExplorerActionContinue,
		); ok {
			p.actionIntent = intent
			p.actionPrompt = taskExplorerActionPromptInput
		}
	case "r":
		p.Refresh()
	}
	return false
}

func (p *TaskExplorerPanel) Render(width, height int) string {
	width = max(width, 1)
	height = max(height, 1)
	profile := p.environment.profile
	lines := []string{
		profile.truncateAt(p.title(), width, 0),
		profile.truncateAt(p.summaryLine(), width, 0),
	}
	switch {
	case p.actionPrompt == taskExplorerActionPromptInput &&
		p.actionIntent != nil:
		lines = append(
			lines,
			profile.truncateAt(
				fmt.Sprintf(
					"%s %s> %s",
					p.actionIntent.Action,
					p.actionIntent.DisplayLabel,
					p.actionText,
				),
				width,
				0,
			),
		)
	case p.actionPrompt == taskExplorerActionPromptConfirm &&
		p.actionIntent != nil:
		lines = append(
			lines,
			profile.truncateAt(
				fmt.Sprintf(
					"Confirm %s %s? y/N",
					p.actionIntent.Action,
					p.actionIntent.DisplayLabel,
				),
				width,
				0,
			),
		)
	case p.notice != "":
		lines = append(lines, profile.truncateAt(p.notice, width, 0))
	}
	if !p.snapshot.Available {
		lines = append(lines, profile.truncateAt(
			"Explorer unavailable: "+p.snapshot.UnavailableReason,
			width,
			0,
		))
		return boundedExplorerLines(profile, lines, width, height)
	}

	wide := width >= 150 && height >= 24
	compact := width < 80 || height < 24
	if wide {
		lines = append(lines, p.renderSplit(width, height)...)
	} else if p.detail && compact {
		lines = append(lines, p.renderDetail(width, max(1, height-4))...)
	} else {
		lines = append(lines, p.renderList(width, max(1, height-7))...)
		if !compact {
			lines = append(lines, p.renderInlineDetail(width)...)
		}
	}
	lines = append(lines, p.helpLine())
	return boundedExplorerLines(profile, lines, width, height)
}

func (p *TaskExplorerPanel) title() string {
	label := "Logical work"
	switch p.section {
	case taskExplorerExecutions:
		label = "Executions"
	case taskExplorerMixed:
		label = "WorkItems and executions"
	}
	if p.teamOnly {
		label = "Team executions"
	}
	search := ""
	if p.searchFocus {
		search = " /" + p.search + "█"
	} else if p.search != "" {
		search = " /" + p.search
	}
	return p.styles.Bold.Render("Task Explorer · "+label) + search
}

func (p *TaskExplorerPanel) summaryLine() string {
	summary := summarizeTaskExplorer(p.snapshot)
	if summary.unavailable != "" {
		return "read-only · unavailable"
	}
	parts := []string{
		fmt.Sprintf("work %d/%d", summary.done, summary.total),
		fmt.Sprintf("live %d", summary.live),
		fmt.Sprintf("attention %d", summary.attention),
	}
	if summary.hidden > 0 {
		parts = append(parts, fmt.Sprintf("hidden %d", summary.hidden))
	}
	if len(p.snapshot.Links) > 0 {
		parts = append(parts, fmt.Sprintf("links %d", len(p.snapshot.Links)))
	}
	if len(p.snapshot.Diagnostics) > 0 {
		parts = append(
			parts,
			fmt.Sprintf("diagnostics %d", len(p.snapshot.Diagnostics)),
		)
	}
	if summary.activity != "" {
		parts = append(parts, summary.activity)
	}
	return strings.Join(parts, " · ")
}

func (p *TaskExplorerPanel) renderList(width, visible int) []string {
	if len(p.rows) == 0 {
		if p.section == taskExplorerMixed {
			return []string{"No matching WorkItems or executions"}
		}
		return []string{"No matching work"}
	}
	p.ensureVisible(visible)
	end := min(len(p.rows), p.offset+visible)
	lines := make([]string, 0, end-p.offset+1)
	for index := p.offset; index < end; index++ {
		prefix := "  "
		if index == p.cursor {
			prefix = "> "
		}
		lines = append(lines, prefix+p.rowLabel(p.rows[index], max(1, width-2)))
	}
	if len(p.rows) > visible {
		lines = append(lines, fmt.Sprintf(
			"%d-%d of %d",
			p.offset+1,
			end,
			len(p.rows),
		))
	}
	return lines
}

func (p *TaskExplorerPanel) rowLabel(row taskExplorerRow, width int) string {
	text := ""
	if row.work != nil {
		kind := ""
		if p.section == taskExplorerMixed {
			kind = "WorkItem "
		}
		text = fmt.Sprintf(
			"%s%-11s %s",
			kind,
			firstNonEmptyTUIText(row.work.Status, "unknown"),
			firstNonEmptyTUIText(
				row.work.Title,
				row.work.ActiveForm,
				row.work.WorkItemID,
			),
		)
		if len(row.work.Attention) > 0 {
			text += fmt.Sprintf(" !%d", len(row.work.Attention))
		}
	} else if row.execution != nil {
		kind := ""
		if p.section == taskExplorerMixed {
			kind = "Execution "
		}
		text = fmt.Sprintf(
			"%s%-13s %s@g%d %s",
			kind,
			firstNonEmptyTUIText(
				string(row.execution.Phase),
				row.execution.Status,
				"unknown",
			),
			row.execution.Key.AgentID,
			row.execution.Key.Generation,
			firstNonEmptyTUIText(
				row.execution.Name,
				row.execution.Task,
				row.execution.Activity,
			),
		)
		if len(row.execution.Attention) > 0 {
			text += fmt.Sprintf(" !%d", len(row.execution.Attention))
		}
	}
	return modalEllipsize(p.environment.profile, text, width, 0, "...")
}

func (p *TaskExplorerPanel) renderInlineDetail(width int) []string {
	detail := p.renderDetail(width, 6)
	if len(detail) == 0 {
		return nil
	}
	return append([]string{"", "Selected"}, detail...)
}

func (p *TaskExplorerPanel) renderDetail(width, visible int) []string {
	row, ok := p.selectedRow()
	if !ok {
		return []string{"No selection"}
	}
	var lines []string
	if row.work != nil {
		item := row.work
		lines = []string{
			fmt.Sprintf("Work %s/%s", item.BoardID, item.WorkItemID),
			fmt.Sprintf(
				"status %s · owner %s · revision %d",
				firstNonEmptyTUIText(item.Status, "unknown"),
				firstNonEmptyTUIText(item.Owner, "unassigned"),
				item.Revision,
			),
		}
		if value := firstNonEmptyTUIText(
			item.ActiveForm,
			item.Description,
			item.Title,
		); value != "" {
			lines = append(lines, value)
		}
		if len(item.BlockedBy) > 0 {
			lines = append(lines, "blocked by "+strings.Join(item.BlockedBy, ", "))
		}
		if len(item.Blocks) > 0 {
			lines = append(lines, "blocks "+strings.Join(item.Blocks, ", "))
		}
		if len(item.Attention) > 0 {
			lines = append(lines, "attention "+strings.Join(item.Attention, ", "))
		}
		if item.TerminalReason != "" {
			lines = append(lines, "terminal "+item.TerminalReason)
		}
		if item.ResultSummary != "" {
			lines = append(lines, "result "+item.ResultSummary)
		}
		for _, link := range p.snapshot.Links {
			if link.WorkItemID != item.WorkItemID {
				continue
			}
			lines = append(lines, fmt.Sprintf(
				"link %s@g%d %s %s",
				link.AgentID,
				link.Generation,
				link.State,
				link.UnavailableReason,
			))
		}
		for _, diagnostic := range p.snapshot.Diagnostics {
			if diagnostic.ItemID != "" &&
				diagnostic.ItemID != item.WorkItemID {
				continue
			}
			lines = append(lines, fmt.Sprintf(
				"diagnostic %s %s",
				diagnostic.Kind,
				diagnostic.Message,
			))
		}
	} else if row.execution != nil {
		execution := row.execution
		lines = []string{
			fmt.Sprintf(
				"Execution %s@g%d",
				execution.Key.AgentID,
				execution.Key.Generation,
			),
			fmt.Sprintf(
				"phase %s · status %s",
				execution.Phase,
				firstNonEmptyTUIText(execution.Status, "unknown"),
			),
		}
		if value := firstNonEmptyTUIText(
			execution.Task,
			execution.Description,
			execution.Name,
		); value != "" {
			lines = append(lines, value)
		}
		if execution.Activity != "" {
			lines = append(lines, "activity "+execution.Activity)
		}
		if execution.ThreadID != "" {
			lines = append(lines, "thread "+execution.ThreadID)
		}
		if execution.ParentAgentID != "" {
			lines = append(lines, "parent "+execution.ParentAgentID)
		}
		if execution.ReplayOnly {
			lines = append(lines, "read-only replay")
		}
		if len(execution.Attention) > 0 {
			lines = append(
				lines,
				"attention "+strings.Join(execution.Attention, ", "),
			)
		}
		for _, link := range p.snapshot.Links {
			if link.AgentID != execution.Key.AgentID ||
				link.Generation != execution.Key.Generation {
				continue
			}
			lines = append(lines, fmt.Sprintf(
				"link %s %s",
				link.WorkItemID,
				link.State,
			))
		}
	}
	if len(lines) > visible {
		lines = append(lines[:max(1, visible-1)], "...")
	}
	for index := range lines {
		lines[index] = modalEllipsize(
			p.environment.profile,
			lines[index],
			max(1, width),
			0,
			"...",
		)
	}
	return lines
}

func (p *TaskExplorerPanel) renderSplit(width, height int) []string {
	leftWidth := min(72, max(40, width/2))
	rightWidth := max(1, width-leftWidth-3)
	visible := max(1, height-4)
	left := p.renderList(leftWidth, visible)
	right := p.renderDetail(rightWidth, visible)
	count := max(len(left), len(right))
	lines := make([]string, 0, count)
	profile := p.environment.profile
	for index := 0; index < count; index++ {
		leftLine := ""
		if index < len(left) {
			leftLine = left[index]
		}
		rightLine := ""
		if index < len(right) {
			rightLine = right[index]
		}
		lines = append(
			lines,
			profile.padAligned(leftLine, leftWidth, "left", 0)+
				" │ "+
				profile.truncateAt(rightLine, rightWidth, leftWidth+3),
		)
	}
	return lines
}

func (p *TaskExplorerPanel) helpLine() string {
	if p.actionPrompt == taskExplorerActionPromptInput &&
		p.actionIntent != nil {
		return "Type payload · Enter submit · Esc cancel · Ctrl+U clear"
	}
	if p.actionPrompt == taskExplorerActionPromptConfirm &&
		p.actionIntent != nil {
		return "y/Enter confirm · n/Esc cancel"
	}
	if p.searchFocus {
		return "Search · Enter apply · Esc leave search · Ctrl+U clear"
	}
	if p.detail {
		return "Tab list · x switch · s send · p pause/resume · c cancel · n continue"
	}
	return "Enter inspect · x switch · s send · p pause/resume · c cancel · n continue"
}

func boundedExplorerLines(
	profile DisplayCellProfile,
	lines []string,
	width, height int,
) string {
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	for index := range lines {
		lines[index] = profile.truncateAt(lines[index], width, 0)
	}
	return strings.Join(lines, "\n")
}

type taskExplorerTickMsg struct{}

func taskExplorerTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return taskExplorerTickMsg{}
	})
}

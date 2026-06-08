package tui

import (
	contextPkg "context"
	jsonPkg "encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/abietic/yhc/engine"
)

// Focus determines which panel receives keyboard input.
type Focus int

const (
	FocusEditor Focus = iota
	FocusChat
)

// AppState tracks the top-level UI state.
type AppState int

const (
	StateChat AppState = iota
	StatePermission
)

// App is the main Bubble Tea model for the TUI.
type App struct {
	// Dimensions
	width, height int
	layout        layout

	// State
	focus  Focus
	state  AppState
	keyMap KeyMap
	styles Styles

	// Components
	textarea textarea.Model
	chat     *ChatView
	dialog   *PermissionDialog

	// Engine
	engine    *engine.QueryEngine
	model     string
	program   *tea.Program
	eventChan <-chan engine.QueryEvent
	running   bool // whether a query is in progress
	cancelFn  contextPkg.CancelFunc
	queryID   uint64 // monotonically increasing query identifier

	// Spinner
	spinnerCount int

	// Cached render fragments (avoid per-frame allocations)
	cachedSeparator      string
	cachedSeparatorWidth int

	// History
	history    []string
	historyIdx int
	draft      string

	// Quit
	quitting bool
}

// Config holds initialization parameters for the App.
type Config struct {
	Engine *engine.QueryEngine // optional; can be set later via SetEngine
	Model  string
}

// New creates a new App with the given configuration.
func New(cfg Config) *App {
	styles := defaultStyles()
	km := defaultKeyMap()

	ta := textarea.New()
	ta.Placeholder = "Type a message... (enter to send, shift+enter for newline)"
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetWidth(80)
	ta.SetHeight(1)
	ta.Focus()
	ta.Prompt = ""
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.BlurredStyle.CursorLine = lipgloss.NewStyle()

	app := &App{
		focus:    FocusEditor,
		state:    StateChat,
		keyMap:   km,
		styles:   styles,
		textarea: ta,
		chat:     NewChatView(),
		dialog:   NewPermissionDialog(styles),
		engine:   cfg.Engine,
		model:    cfg.Model,
	}

	// Load persisted history
	if hist := loadHistory(); len(hist) > 0 {
		app.history = hist
		app.historyIdx = len(hist)
	}

	return app
}

// SetProgram sets the tea.Program reference for async message sending.
func (a *App) SetProgram(p *tea.Program) {
	a.program = p
}

// SetEngine sets the query engine after creation.
func (a *App) SetEngine(eng *engine.QueryEngine) {
	a.engine = eng
}

// MakeCanUseToolFn returns a CanUseToolFn that prompts the user via the TUI.
// It blocks the calling goroutine until the user responds.
// A channel-based semaphore serializes concurrent permission requests so only
// one dialog is shown at a time — preventing response channel overwrites when
// multiple tools run in parallel.
func (a *App) MakeCanUseToolFn() func(ctx contextPkg.Context, toolName string, input map[string]any, toolCtx *engine.ToolUseContext) (bool, string) {
	// Semaphore ensures only one permission dialog is active at any time.
	// Without this, concurrent tool goroutines would each send permissionRequestMsg,
	// and the dialog would overwrite responseCh — deadlocking earlier requesters.
	permSem := make(chan struct{}, 1)

	return func(ctx contextPkg.Context, toolName string, input map[string]any, toolCtx *engine.ToolUseContext) (bool, string) {
		if a.program == nil {
			return true, ""
		}

		// Acquire the permission semaphore (or bail on context cancel).
		select {
		case permSem <- struct{}{}:
			// acquired
		case <-ctx.Done():
			return false, "context canceled"
		}
		defer func() { <-permSem }()

		inputJSON := "{}"
		if input != nil {
			if b, err := jsonPkg.Marshal(input); err == nil {
				inputJSON = string(b)
			}
		}
		sessionScope := "this exact tool input"
		if a.engine != nil {
			sessionScope = a.engine.SessionApprovalDescription(toolName, input)
		}

		responseCh := make(chan PermissionResponse, 1)
		a.program.Send(permissionRequestMsg{
			tool:         toolName,
			input:        inputJSON,
			sessionScope: sessionScope,
			responseCh:   responseCh,
		})

		select {
		case resp := <-responseCh:
			switch resp {
			case PermissionAllow:
				return true, ""
			case PermissionAllowSession:
				if a.engine == nil {
					return false, "session approval unavailable"
				}
				if err := a.engine.ApproveForSession(toolName, input); err != nil {
					return false, err.Error()
				}
				return true, ""
			case PermissionAllowAlways:
				if a.engine == nil {
					return false, "always-allow unavailable"
				}
				if err := a.engine.PersistPermissionRule(toolName, input); err != nil {
					return false, err.Error()
				}
				return true, ""
			default:
				return false, "user denied permission"
			}
		case <-ctx.Done():
			return false, "context canceled"
		}
	}
}

// Init implements tea.Model.
func (a *App) Init() tea.Cmd {
	return textarea.Blink
}

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.updateLayout()
		return a, nil

	case tea.KeyMsg:
		cmd := a.handleKey(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		if a.quitting {
			return a, tea.Quit
		}
		if a.focus == FocusEditor {
			a.updateLayout() // recalc after editor keys may change content
		}
		return a, tea.Batch(cmds...)

	case engineEventMsg:
		if msg.queryID != a.queryID {
			return a, nil // stale event from old query
		}
		cmd := a.handleEngineEvent(msg.event)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		// If handleEngineEvent didn't terminate the run, continue consuming
		if a.running {
			cmds = append(cmds, a.waitForEvent())
		}
		return a, tea.Batch(cmds...)

	case engineBatchMsg:
		if msg.queryID != a.queryID {
			return a, nil
		}
		for _, evt := range msg.events {
			cmd := a.handleEngineEvent(evt)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		if msg.done {
			a.running = false
			a.eventChan = nil
			a.cancelFn = nil
			a.chat.FinishAssistant()
			return a, tea.Batch(cmds...)
		}
		cmds = append(cmds, a.waitForEvent())
		return a, tea.Batch(cmds...)

	case engineStartMsg:
		if msg.queryID != a.queryID {
			return a, nil // stale
		}
		a.eventChan = msg.events
		return a, tea.Batch(a.waitForEvent(), spinnerTick())

	case eventsDoneMsg:
		if msg.queryID != a.queryID {
			return a, nil // stale done from old query
		}
		a.running = false
		a.eventChan = nil
		a.cancelFn = nil
		a.chat.FinishAssistant()
		return a, nil

	case permissionRequestMsg:
		a.state = StatePermission
		a.dialog.Show(msg.tool, msg.input, msg.sessionScope, msg.responseCh)
		return a, nil

	case spinnerTickMsg:
		if a.running {
			a.spinnerCount++
			a.chat.SetSpinnerCount(a.spinnerCount)
			return a, spinnerTick()
		}
		return a, nil
	}

	// Update textarea
	if a.focus == FocusEditor {
		var cmd tea.Cmd
		a.textarea, cmd = a.textarea.Update(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		a.updateLayout() // recalc if textarea height changed
	}

	return a, tea.Batch(cmds...)
}

// View implements tea.Model. Side-effect-free.
func (a *App) View() string {
	if a.quitting {
		return "Goodbye.\n"
	}
	if a.width == 0 {
		return "Initializing..."
	}

	var sections []string

	// Header
	sections = append(sections, a.renderHeader())

	// Chat area
	sections = append(sections, a.chat.Render(a.layout.width, a.layout.chatHeight))

	// Editor
	sections = append(sections, a.renderEditor())

	// Status bar
	sections = append(sections, a.renderStatus())

	view := strings.Join(sections, "\n")

	// Overlay dialog if in permission state
	if a.state == StatePermission {
		view = a.dialog.Overlay(view, a.width, a.height)
	}

	return view
}

func (a *App) handleKey(msg tea.KeyMsg) tea.Cmd {
	// Always allow ctrl+c to interrupt, even during permission dialog
	if key.Matches(msg, a.keyMap.ForceQuit) {
		if a.state == StatePermission {
			a.dialog.ForceClose()
			a.state = StateChat
		}
		if a.running {
			if a.cancelFn != nil {
				a.cancelFn()
				a.cancelFn = nil
			}
			a.running = false
			a.eventChan = nil
			a.chat.FinishAssistant()
			a.chat.AppendSystem("Request interrupted.")
			return nil
		}
		a.quitting = true
		return nil
	}

	// Permission dialog handles other keys when active
	if a.state == StatePermission {
		done, cmd := a.dialog.HandleKey(msg)
		if done {
			a.state = StateChat
		}
		return cmd
	}

	switch {
	case key.Matches(msg, a.keyMap.Quit):
		a.quitting = true
		return nil

	case key.Matches(msg, a.keyMap.ToggleFocus):
		if a.focus == FocusEditor {
			a.focus = FocusChat
			a.textarea.Blur()
		} else {
			a.focus = FocusEditor
			a.textarea.Focus()
			// When returning to editor, snap chat to bottom so user sees latest
			a.chat.ResetFollow()
		}
		return nil
	}

	// Route by focus
	if a.focus == FocusEditor {
		return a.handleEditorKey(msg)
	}
	return a.handleChatKey(msg)
}

func (a *App) handleEditorKey(msg tea.KeyMsg) tea.Cmd {
	switch {
	case key.Matches(msg, a.keyMap.Newline):
		a.textarea.InsertRune('\n')
		return nil

	case key.Matches(msg, a.keyMap.Send):
		return a.sendMessage()

	case key.Matches(msg, a.keyMap.HistoryUp):
		a.navigateHistory(-1)
		return nil

	case key.Matches(msg, a.keyMap.HistoryDown):
		a.navigateHistory(1)
		return nil

	case msg.String() == "up":
		// Up arrow in input: navigate history if empty or already navigating,
		// otherwise pass to textarea for cursor movement.
		if a.textarea.Value() == "" || a.historyIdx < len(a.history) {
			a.navigateHistory(-1)
		} else {
			var cmd tea.Cmd
			a.textarea, cmd = a.textarea.Update(msg)
			return cmd
		}
		return nil

	case msg.String() == "down":
		// Down arrow in input: navigate history if currently browsing,
		// otherwise pass to textarea for cursor movement.
		if a.historyIdx < len(a.history) {
			a.navigateHistory(1)
		} else {
			var cmd tea.Cmd
			a.textarea, cmd = a.textarea.Update(msg)
			return cmd
		}
		return nil

	case key.Matches(msg, a.keyMap.PageUp):
		a.chat.ScrollUp(a.layout.chatHeight)
		return nil

	case key.Matches(msg, a.keyMap.PageDown):
		a.chat.ScrollDown(a.layout.chatHeight)
		return nil
	}

	// Default: let textarea handle it
	var cmd tea.Cmd
	a.textarea, cmd = a.textarea.Update(msg)
	return cmd
}

func (a *App) handleChatKey(msg tea.KeyMsg) tea.Cmd {
	switch {
	case key.Matches(msg, a.keyMap.ScrollUp):
		a.chat.ScrollUp(1)
	case key.Matches(msg, a.keyMap.ScrollDown):
		a.chat.ScrollDown(1)
	case key.Matches(msg, a.keyMap.PageUp):
		a.chat.ScrollUp(a.layout.chatHeight)
	case key.Matches(msg, a.keyMap.PageDown):
		a.chat.ScrollDown(a.layout.chatHeight)
	case key.Matches(msg, a.keyMap.Home):
		a.chat.ScrollToTop()
	case key.Matches(msg, a.keyMap.End):
		a.chat.ScrollToBottom()
	case key.Matches(msg, a.keyMap.Expand):
		a.chat.ToggleExpand()
	}
	return nil
}

func (a *App) sendMessage() tea.Cmd {
	value := strings.TrimSpace(a.textarea.Value())
	if value == "" {
		return nil
	}
	if value == "/exit" || value == "/quit" || value == "exit" || value == "quit" {
		a.quitting = true
		return nil
	}

	// If a query is already running, interrupt it first
	if a.running {
		if a.cancelFn != nil {
			a.cancelFn()
			a.cancelFn = nil
		}
		a.running = false
		a.eventChan = nil
		a.chat.FinishAssistant()
		a.chat.AppendSystem("Request interrupted.")
	}

	// Save to history
	a.history = append(a.history, value)
	a.historyIdx = len(a.history)
	a.draft = ""
	_ = saveHistoryEntry(value)

	// Clear textarea
	a.textarea.Reset()

	// Snap chat to bottom and add user message
	a.chat.ResetFollow()
	a.chat.AppendUser(value)

	// Submit to engine
	a.running = true
	a.queryID++
	return a.submitToEngine(value)
}

func (a *App) submitToEngine(prompt string) tea.Cmd {
	eng := a.engine
	if eng == nil {
		a.chat.AppendSystem("Error: no engine configured")
		a.running = false
		return nil
	}
	qid := a.queryID
	ctx, cancel := contextPkg.WithCancel(contextPkg.Background())
	a.cancelFn = cancel
	return func() tea.Msg {
		events, _ := eng.SubmitMessage(ctx, prompt)
		return engineStartMsg{events: events, queryID: qid}
	}
}

func (a *App) handleEngineEvent(evt engine.QueryEvent) tea.Cmd {
	switch evt.Type {
	case engine.EventAssistant:
		if evt.AssistantMessage != nil {
			// Complete assistant message (non-streaming path)
			a.chat.AppendOrUpdateAssistant(evt.AssistantMessage.Content)
			if len(evt.AssistantMessage.ToolCalls) > 0 {
				for _, tc := range evt.AssistantMessage.ToolCalls {
					a.chat.AppendOrUpdateTool(tc.ID, tc.Function.Name, tc.Function.Arguments)
				}
			}
		} else if evt.Message != nil {
			// Streaming delta — accumulate, don't replace
			if evt.Message.Content != "" {
				a.chat.StreamAssistantDelta(evt.Message.Content)
			}
			if len(evt.Message.ToolCalls) > 0 {
				for _, tc := range evt.Message.ToolCalls {
					a.chat.AppendOrUpdateTool(tc.ID, tc.Function.Name, tc.Function.Arguments)
				}
			}
		}

	case engine.EventStream:
		if evt.StreamEvent != nil {
			a.chat.StreamAssistantDelta(evt.StreamEvent.Content)
		}

	case engine.EventToolResult:
		toolCallID := ""
		name := "tool"
		content := ""
		isError := false
		if evt.ToolResultMessage != nil {
			toolCallID = evt.ToolResultMessage.ToolCallID
			if evt.ToolResultMessage.ToolName != "" {
				name = evt.ToolResultMessage.ToolName
			}
			content = evt.ToolResultMessage.Content
			if evt.ToolResultMessage.Extra != nil {
				if _, ok := evt.ToolResultMessage.Extra["is_error"]; ok {
					isError = true
				}
			}
		} else if evt.Message != nil {
			toolCallID = evt.Message.ToolCallID
			content = evt.Message.Content
			if evt.Message.ToolName != "" {
				name = evt.Message.ToolName
			}
		}
		if isError {
			a.chat.UpdateToolError(toolCallID, name, content)
		} else {
			a.chat.UpdateToolResult(toolCallID, name, content)
		}

	case engine.EventCompactBoundary:
		a.chat.AppendSystem("context compacted")

	case engine.EventUserInterruption:
		a.chat.FinishAssistant()
		a.chat.AppendSystem("user interruption acknowledged")
		a.running = false
		a.cancelFn = nil
		return nil

	case engine.EventTerminal:
		a.chat.FinishAssistant()
		a.running = false
		a.cancelFn = nil
		if evt.TerminalInfo != nil && evt.TerminalInfo.Err != nil {
			a.chat.AppendSystem("Error: " + evt.TerminalInfo.Err.Error())
		}
		return nil

	case engine.EventMaxTurnsReached:
		a.chat.FinishAssistant()
		info := "max turns reached"
		if evt.MaxTurnsInfo != nil {
			info = fmt.Sprintf("max turns reached (%d/%d)", evt.MaxTurnsInfo.TurnCount, evt.MaxTurnsInfo.MaxTurns)
		}
		a.chat.AppendSystem(info)
		a.running = false
		a.cancelFn = nil
		return nil

	case engine.EventToolUseSummary:
		// Informational - no-op

	case engine.EventCommandLifecycle:
		// Informational - no-op

	case engine.EventStreamRequestStart:
		// Model call starting - no-op

	case engine.EventAttachment:
		// Attachment - no-op

	case engine.EventTombstone:
		// Message removal - no-op

	default:
		// Unknown event type - continue consuming
	}

	return nil
}

func (a *App) waitForEvent() tea.Cmd {
	if a.eventChan == nil {
		return nil
	}
	qid := a.queryID
	ch := a.eventChan
	return func() tea.Msg {
		// Block for the first event
		evt, ok := <-ch
		if !ok {
			return eventsDoneMsg{queryID: qid}
		}
		// Batch: wait up to 33ms (30fps cap) to accumulate more events.
		// This prevents >30 Update→View cycles per second during fast streaming.
		batch := []engine.QueryEvent{evt}
		timer := time.NewTimer(33 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case e, ok := <-ch:
				if !ok {
					return engineBatchMsg{events: batch, queryID: qid, done: true}
				}
				batch = append(batch, e)
				if len(batch) >= 64 {
					return engineBatchMsg{events: batch, queryID: qid}
				}
			case <-timer.C:
				// Timer expired — deliver what we have
				if len(batch) == 1 {
					return engineEventMsg{event: batch[0], queryID: qid}
				}
				return engineBatchMsg{events: batch, queryID: qid}
			}
		}
	}
}

func (a *App) navigateHistory(direction int) {
	if len(a.history) == 0 {
		return
	}
	if a.historyIdx == len(a.history) {
		a.draft = a.textarea.Value()
	}

	a.historyIdx += direction
	if a.historyIdx < 0 {
		a.historyIdx = 0
	}
	if a.historyIdx > len(a.history) {
		a.historyIdx = len(a.history)
	}

	if a.historyIdx == len(a.history) {
		a.textarea.SetValue(a.draft)
	} else {
		a.textarea.SetValue(a.history[a.historyIdx])
	}
}

func (a *App) updateLayout() {
	lines := strings.Count(a.textarea.Value(), "\n") + 1
	a.layout = calculateLayout(a.width, a.height, lines)

	// Resize components
	// Border Width(w-2) means content+padding = w-2, minus padding(2) = actual content w-4
	editorWidth := a.layout.width - 4
	if editorWidth < 20 {
		editorWidth = 20
	}
	a.textarea.SetWidth(editorWidth)
	a.textarea.SetHeight(a.layout.editorHeight - 2) // -2 for border top/bottom
	a.chat.SetSize(a.layout.width, a.layout.chatHeight)
}

func (a *App) renderHeader() string {
	title := a.styles.Header.Render(fmt.Sprintf(" eino-agent [%s]", a.model))
	status := ""
	if a.running {
		frame := spinnerFrame(a.spinnerCount)
		status = a.styles.ToolRunning.Render(" " + frame + " running")
	}
	line := title + status
	// Cache the separator string — only changes on width resize
	if a.cachedSeparatorWidth != a.layout.width {
		a.cachedSeparator = a.styles.Subtle.Render(strings.Repeat("─", a.layout.width))
		a.cachedSeparatorWidth = a.layout.width
	}
	return line + "\n" + a.cachedSeparator
}

func (a *App) renderEditor() string {
	contentHeight := a.layout.editorHeight - 2 // -2 for border top/bottom
	borderStyle := a.styles.EditorBorder
	if a.focus == FocusEditor {
		borderStyle = borderStyle.BorderForeground(lipgloss.Color("#7C3AED"))
	}
	return borderStyle.
		Width(a.layout.width - 2).
		Height(contentHeight).
		Render(a.textarea.View())
}

func (a *App) renderStatus() string {
	var help string
	if a.focus == FocusEditor {
		help = "enter: send │ shift+enter: newline │ tab: scroll mode │ ctrl+c: interrupt │ ctrl+d: quit"
	} else {
		help = "j/k: scroll │ pgup/pgdn: page │ e: expand │ tab: edit mode │ ctrl+d: quit"
	}
	return a.styles.StatusBar.Render(help)
}

// Message types for tea.Cmd communication
type engineEventMsg struct {
	event   engine.QueryEvent
	queryID uint64
}

type engineStartMsg struct {
	events  <-chan engine.QueryEvent
	queryID uint64
}

type eventsDoneMsg struct {
	queryID uint64
}

type permissionRequestMsg struct {
	tool         string
	input        string
	sessionScope string
	responseCh   chan<- PermissionResponse
}

// engineBatchMsg carries multiple events drained from the channel in one go.
type engineBatchMsg struct {
	events  []engine.QueryEvent
	queryID uint64
	done    bool
}

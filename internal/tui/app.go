package tui

import (
	contextPkg "context"
	jsonPkg "encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/onboarding"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/internal/tui/keybindings"
	"github.com/abietic/yhc/internal/tui/vim"
	"github.com/abietic/yhc/tools"
)

// Focus is retained for API compatibility but always FocusEditor in the
// reference layout (no split focus — scroll via hotkeys while typing).
type Focus int

const (
	FocusEditor Focus = iota
)

// AppState tracks the top-level UI state.
type AppState int

const (
	StateWelcome AppState = iota // initial welcome/logo screen (fresh sessions only)
	StateChat
	StatePermission
	StateResume
	StateExpand          // dedicated scrollable expand view
	StateTaskPanel       // scrollable task panel (all tasks from AppState)
	StateCostWarning     // cost threshold warning dialog
	StateHelp            // help overlay showing keybindings and commands
	StateSearch          // search overlay for finding text in conversation
	StateBypassConfirm   // bypass permissions confirmation dialog
	StateMCPApproval     // MCP server approval dialog
	StateMessageSelect   // message selection mode for rewrite/branch
	StateModelPicker     // model picker overlay for browsing/selecting models
	StateBackgroundTasks // background tasks management panel (Ctrl+B)
	StateMCPSettings     // MCP servers settings/browser panel (/mcp)
	StateAgentWizard     // agent creation/edit wizard overlay
	StateTeams           // team members panel (/team)
	StateCommandPalette  // command palette overlay (Ctrl+K)
	StatePlanApproval    // plan approval dialog (ExitPlanMode)
	StateAskUser         // question picker dialog (AskUserQuestion)
)

type InputMode int

const (
	InputNormal InputMode = iota
	InputCommand
	InputShell
)

// App is the main Bubble Tea model for the TUI.
type App struct {
	// Dimensions
	width, height int
	layout        layout

	// State
	focus           Focus
	state           AppState
	inputMode       InputMode
	permMode        permission.Mode
	sessionTag      string
	fastMode        bool
	vimModel        vim.Model
	commandHints    []*commands.Command
	commandHintIdx  int      // -1 = no selection, 0..len-1 = selected hint
	fileHints       []string // file path completions
	fileHintIdx     int      // -1 = no selection
	commandRegistry *commands.Registry
	keyMap          KeyMap
	styles          Styles

	// Components
	textarea        textarea.Model
	chat            *ChatView
	dialog          *PermissionDialog
	resume          *ResumeDialog
	help            *HelpOverlay
	search          *SearchOverlay
	msgSelector     *MessageSelector
	mcpApproval     *MCPApprovalDialog
	modelPicker     *ModelPicker
	backgroundTasks *BackgroundTasksPanel
	agentWizard     *AgentWizard
	mcpSettings     *MCPSettingsPanel
	teamsPanel      *TeamsPanel
	commandPalette  *CommandPalette
	planDialog      *PlanDialog
	questionDialog  *QuestionDialog

	// Streaming & Progress integration
	streamingCtx *ChatStreamingContext
	permQueue    *PermissionQueue
	thinkingInd  *ThinkingIndicator
	toolProgress *ToolProgressDisplay

	// Keybinding resolver for user-customizable shortcuts
	keybindResolver *keybindings.Resolver

	// Engine
	engine    *engine.QueryEngine
	model     string
	program   *tea.Program
	eventChan <-chan engine.QueryEvent
	running   bool // whether a query is in progress
	cancelFn  contextPkg.CancelFunc
	queryID   uint64 // monotonically increasing query identifier
	// pendingCommandAction tracks state-changing slash commands delegated to
	// QueryEngine so their completion can update the visible transcript.
	pendingCommandAction commands.CommandAction

	// Spinner
	spinnerCount       int
	spinnerState       SpinnerState
	hookStatus         string // non-empty when a hook is running (shown as spinner text)
	classifierChecking string // non-empty when auto-classifier is evaluating (tool name)

	// Task tree (sub-agent progress)
	activeTasks map[string]*taskEntry // taskID → entry

	// Inline tool call tree (active tool executions shown below spinner)
	activeTools      map[string]*inlineToolEntry // toolCallID → entry
	activeToolsOrder []string                    // insertion-order list of toolCallIDs

	// History
	history    []string
	historyIdx int
	draft      string

	// Quit
	quitting  bool
	lastCtrlC time.Time // for double-press exit

	// Status line hook
	statusLineHook StatusLineFunc

	// Notification stack (replaces simple toast)
	notifications *NotificationStack
	toastMsg      string    // legacy single-toast (delegation target for activeToast)
	toastTime     time.Time // when toast was shown; auto-clears after toastDuration

	// Idle tracking (welcome-back notification on return from idle)
	idle *idleTracker
	// Session start time (for elapsed display in status bar)
	sessionStart time.Time
	// Cost threshold dialog (one-shot per session)
	costDialogShown bool

	// Mascot animation
	mascotAnim      *MascotAnimator
	fullscreen      bool
	mouseEnabled    bool
	selection       *Selection
	dialogStack     DialogStack
	reducedMotion   bool
	welcomeGreeting string
	welcomeTip      string

	// Bypass permissions confirmation dialog
	bypassConfirmIdx int // 0 = "Yes, I accept", 1 = "No, go back"

	// Expand view state
	expandContent string               // full expanded content
	expandLines   []string             // pre-split lines
	expandOffset  int                  // scroll offset (line index)
	expandSearch  *ExpandSearchOverlay // search within expand view

	// Task panel state
	taskPanelLines  []string // pre-rendered task panel lines
	taskPanelOffset int      // scroll offset
}

// StatusLineFunc is a hook that can customize the status line content.
// It receives the default left and right segments and returns replacements.
// Return empty strings to use the defaults.
type StatusLineFunc func(defaultLeft, defaultRight string) (left, right string)

// Config holds initialization parameters for the App.
type Config struct {
	Engine         *engine.QueryEngine // optional; can be set later via SetEngine
	Model          string
	Theme          string         // theme name (dark, light, dark-ansi, etc.); empty = auto-detect
	StatusLineHook StatusLineFunc // optional hook to customize status bar content
	Resumed        bool           // true if resuming a session (skip welcome screen)
	Fullscreen     bool           // alternate-screen/fullscreen rendering is enabled
	MouseEnabled   bool           // Bubble Tea mouse tracking is enabled
	ReducedMotion  bool           // disable non-essential animation
	Chooser        ChoiceFunc     // optional stable chooser for session content/tests
}

// New creates a new App with the given configuration.
func New(cfg Config) *App {
	theme := ResolveTheme(cfg.Theme)
	styles := StylesForTheme(theme)
	km := defaultKeyMap()

	ta := textarea.New()
	ta.Placeholder = "Ask anything..."
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetWidth(80)
	ta.SetHeight(1)
	ta.Focus()
	ta.SetPromptFunc(2, func(lineIdx int) string {
		if lineIdx == 0 {
			return "❯ "
		}
		return "  "
	})
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.BlurredStyle.CursorLine = lipgloss.NewStyle()

	cmdReg := commands.NewRegistry()
	commands.RegisterDefaults(cmdReg)

	// Determine initial state: show welcome on fresh sessions only
	initialState := StateWelcome
	if cfg.Resumed {
		initialState = StateChat
	}

	chooser := cfg.Chooser
	if chooser == nil {
		chooser = randomChoice()
	}
	app := &App{
		focus:           FocusEditor,
		state:           initialState,
		inputMode:       InputNormal,
		permMode:        permission.ModeDefault,
		commandHintIdx:  -1,
		fileHintIdx:     -1,
		commandRegistry: cmdReg,
		keyMap:          km,
		styles:          styles,
		statusLineHook:  cfg.StatusLineHook,
		textarea:        ta,
		chat:            NewChatView(),
		dialog:          NewPermissionDialog(styles),
		resume:          NewResumeDialog(styles),
		help:            NewHelpOverlay(styles),
		search:          NewSearchOverlay(styles),
		msgSelector:     NewMessageSelector(styles),
		mcpApproval:     NewMCPApprovalDialog(styles),
		modelPicker:     NewModelPicker(styles),
		backgroundTasks: NewBackgroundTasksPanel(styles),
		mcpSettings:     NewMCPSettingsPanel(styles),
		agentWizard:     NewAgentWizard(styles),
		teamsPanel:      NewTeamsPanel(styles),
		commandPalette:  NewCommandPalette(styles),
		planDialog:      NewPlanDialog(styles),
		questionDialog:  NewQuestionDialog(styles),
		expandSearch:    NewExpandSearchOverlay(styles),
		engine:          cfg.Engine,
		model:           cfg.Model,
		activeTasks:     make(map[string]*taskEntry),
		activeTools:     make(map[string]*inlineToolEntry),
		idle:            newIdleTracker(),
		sessionStart:    time.Now(),
		notifications:   NewNotificationStack(),
		streamingCtx:    NewChatStreamingContext(),
		permQueue:       NewPermissionQueue(styles),
		thinkingInd:     NewThinkingIndicator(),
		toolProgress:    NewToolProgressDisplay(),
		keybindResolver: keybindings.NewResolver(),
		vimModel:        vim.New(),
		fullscreen:      cfg.Fullscreen,
		mouseEnabled:    cfg.MouseEnabled,
		selection:       &Selection{},
		reducedMotion:   cfg.ReducedMotion,
		welcomeGreeting: welcomeGreetings[chooseIndex(chooser, len(welcomeGreetings))],
		welcomeTip:      welcomeTips[chooseIndex(chooser, len(welcomeTips))],
	}

	app.mascotAnim = NewMascotAnimator(chooser)

	// Show first-run guidance if this is a new installation.
	if state := onboarding.CheckOnboardingNeeded(); state.IsFirstRun {
		app.welcomeTip = "First run! Key commands: /help, /model, /mode. Configure API key in env or config."
	}

	if cfg.Engine != nil {
		app.permMode = cfg.Engine.PermissionMode()
	}

	// Load user keybindings from config directory
	if home, err := os.UserHomeDir(); err == nil {
		_ = app.keybindResolver.LoadUserBindings(filepath.Join(home, ".eino-agent"))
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
	if eng != nil {
		a.permMode = eng.PermissionMode()
	}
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

		// Route ExitPlanMode and AskUserQuestion to specialized dialogs.
		switch toolName {
		case "ExitPlanMode":
			sessionID := ""
			agentID := ""
			if toolCtx != nil {
				agentID = toolCtx.AgentID
				sessionID = toolCtx.SessionID
			}
			a.program.Send(planApprovalMsg{sessionID: sessionID, agentID: agentID, responseCh: responseCh})
		case "AskUserQuestion":
			a.program.Send(askUserQuestionMsg{
				input:      inputJSON,
				responseCh: responseCh,
			})
		default:
			a.program.Send(permissionRequestMsg{
				tool:         toolName,
				input:        inputJSON,
				sessionScope: sessionScope,
				responseCh:   responseCh,
			})
		}

		select {
		case resp := <-responseCh:
			switch resp {
			case PermissionAllow:
				// For AskUserQuestion, inject user answers as UpdatedInput.
				if toolName == "AskUserQuestion" && a.questionDialog.AnswerJSON() != "" {
					var updatedInput map[string]any
					if err := jsonPkg.Unmarshal([]byte(a.questionDialog.AnswerJSON()), &updatedInput); err == nil {
						engine.SetUpdatedInput(ctx, updatedInput)
					}
				}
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
				// For ExitPlanMode, include feedback text so the model sees it.
				if toolName == "ExitPlanMode" {
					if fb := a.planDialog.Feedback(); fb != "" {
						return false, "User rejected the plan with feedback: " + fb
					}
					return false, "User rejected the plan."
				}
				return false, "user denied permission"
			}
		case <-ctx.Done():
			return false, "context canceled"
		case <-time.After(5 * time.Minute):
			return false, "permission request timed out"
		}
	}
}

// Init implements tea.Model.
func (a *App) Init() tea.Cmd {
	return tea.Batch(tea.EnterAltScreen, textarea.Blink)
}

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.updateLayout()
		if !a.mascotVisible() {
			a.mascotAnim.Stop()
		}
		return a, nil

	case tea.KeyMsg:
		cmd := a.handleKey(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		if a.quitting {
			return a, tea.Quit
		}
		a.updateLayout() // recalc after editor keys may change content
		return a, tea.Batch(cmds...)

	case tea.MouseMsg:
		if cmd := a.handleMascotMouse(msg); cmd != nil {
			return a, cmd
		}
		// Plan dialog scroll with mouse wheel
		if a.state == StatePlanApproval {
			a.planDialog.HandleMouse(msg)
			return a, nil
		}

		// Expand view: handle selection and scroll
		if a.state == StateExpand {
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				a.expandOffset -= 3
				if a.expandOffset < 0 {
					a.expandOffset = 0
				}
			case tea.MouseButtonWheelDown:
				a.expandOffset += 3
				max := len(a.expandLines) - a.height + 4
				if max < 0 {
					max = 0
				}
				if a.expandOffset > max {
					a.expandOffset = max
				}
			default:
				// Selection in expand view
				absY := msg.Y + a.expandOffset
				if a.selection.HandleExpandMouse(msg, msg.X, absY, a.expandLines) {
					if !a.selection.isDragging && a.selection.HasExpandSelection() {
						text := a.selection.ExtractExpandText(a.expandLines)
						if text != "" {
							CopyToClipboard(text)
							a.showToast("Copied to clipboard")
						}
					}
				}
			}
			return a, nil
		}

		// Compute the Y offset of the chat area from terminal top.
		chatTopOffset := a.layout.headerHeight
		if a.state == StateSearch {
			chatTopOffset++
		}
		if a.state == StateMessageSelect {
			chatTopOffset++
		}

		// Adjust mouse coordinates to be relative to chat viewport.
		chatX := msg.X
		chatY := msg.Y - chatTopOffset - 1

		// Edge-scroll during drag: auto-scroll when dragging near/beyond edges.
		if a.selection.IsDragging() && msg.Action == tea.MouseActionMotion {
			if chatY <= 0 {
				a.chat.ScrollUp(1)
				a.selection.UpdateFocusForEdgeScroll(chatX, 0, a.chat)
			} else if chatY >= a.layout.chatHeight-1 {
				a.chat.ScrollDown(1)
				a.selection.UpdateFocusForEdgeScroll(chatX, a.layout.chatHeight-1, a.chat)
			} else {
				a.selection.updateForChat(chatX, chatY, a.chat)
			}
			return a, nil
		}

		// Text selection: handle drag/multi-click events for copy-on-select.
		if a.selection.HandleMouseForChat(msg, chatX, chatY, a.chat) {
			// On drag finish or multi-click selection, copy selected text.
			if !a.selection.isDragging && a.selection.HasSelection() {
				text := a.selection.ExtractTextFromChat(a.chat)
				if text != "" {
					CopyToClipboard(text)
					a.showToast("Copied to clipboard")
				}
			}
			return a, nil
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			a.selection.Clear()
			a.chat.ScrollUp(3)
		case tea.MouseButtonWheelDown:
			a.selection.Clear()
			a.chat.ScrollDown(3)
		}
		return a, nil

	case mascotTickMsg:
		if !a.mascotVisible() {
			a.mascotAnim.Stop()
			return a, nil
		}
		return a, a.mascotAnim.Tick()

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
		a.checkCostThreshold()
		a.streamingCtx.EndStreaming()
		a.toolProgress.Reset()
		return a, nil

	case permissionRequestMsg:
		a.state = StatePermission
		// Show permission dialog (primary handler)
		a.dialog.Show(msg.tool, msg.input, msg.sessionScope, msg.responseCh)
		// Track in permission queue for pending count display
		// Note: the queue tracks state but dialog owns the responseCh
		return a, permissionTimeoutTick()

	case planApprovalMsg:
		a.state = StatePlanApproval
		a.planDialog.Show(msg.sessionID, msg.agentID, msg.responseCh)
		return a, nil

	case planEditorFinishedMsg:
		if a.state == StatePlanApproval {
			a.planDialog.ReloadPlan()
		}
		return a, nil

	case askUserQuestionMsg:
		a.state = StateAskUser
		a.questionDialog.Show(msg.input, msg.responseCh)
		return a, nil

	case mcpApprovalRequestMsg:
		a.state = StateMCPApproval
		a.mcpApproval.Show(msg.request, msg.responseCh)
		return a, nil

	case resumeSessionsLoadedMsg:
		if a.state == StateResume {
			a.resume.SetSessions(msg.sessions, msg.err)
		}
		return a, nil

	case spinnerTickMsg:
		if a.running {
			a.spinnerCount++
			a.chat.SetSpinnerCount(a.spinnerCount)
			// Advance streaming cursor and thinking indicator animations
			a.streamingCtx.Tick()
			a.thinkingInd.Tick()
			// Check permission prompt timeout
			// Advance scroll animation if active
			a.chat.AnimateStep()
			if a.permQueue.IsActive() {
				if a.permQueue.Prompt().Tick() {
					// Timeout expired — advance queue
					if !a.permQueue.AdvanceQueue() {
						a.state = StateChat
					}
				}
			}
			return a, spinnerTick()
		}
		return a, nil

	case scrollAnimTickMsg:
		if a.chat.AnimateStep() {
			return a, scrollAnimTick()
		}
		return a, nil

	case bgTaskTickMsg:
		if a.state == StateBackgroundTasks {
			a.backgroundTasks.Refresh()
			return a, bgTaskTickCmd()
		}
		return a, nil

	case teamsTickMsg:
		if a.state == StateTeams {
			a.teamsPanel.Refresh()
			return a, teamsTickCmd()
		}
		return a, nil
	case shellResultMsg:
		if msg.isError {
			a.chat.UpdateToolError(msg.toolID, "Bash", msg.result)
		} else {
			a.chat.UpdateToolResult(msg.toolID, "Bash", msg.result)
		}
		return a, nil

	case permissionTimeoutTickMsg:
		if a.state == StatePermission {
			return a, permissionTimeoutTick()
		}
		return a, nil
	}

	// Update textarea
	var cmd tea.Cmd
	a.textarea, cmd = a.textarea.Update(msg)
	if cmd != nil {
		cmds = append(cmds, cmd)
	}
	a.updateLayout() // recalc if textarea height changed

	return a, tea.Batch(cmds...)
}

// View implements tea.Model. Side-effect-free.
func (a *App) View() string {
	if a.quitting {
		return a.renderGoodbye()
	}
	if a.width == 0 {
		return "Initializing..."
	}

	// Terminal too small — show a styled message instead of the normal view.
	if a.width < minTermWidth || a.height < minTermHeight {
		return a.renderWindowTooSmall()
	}

	// Welcome screen: full-screen logo on fresh sessions
	if a.state == StateWelcome {
		return a.renderWelcomeView()
	}

	var sections []string

	if a.state == StateExpand { //nolint:staticcheck
		// Dedicated expand view — full screen scrollable content
		expandRendered := a.renderExpandView()
		if a.selection.HasExpandSelection() {
			expandRendered = a.applyExpandHighlight(expandRendered)
		}
		sections = append(sections, expandRendered)
	} else if a.state == StateTaskPanel {
		// Dedicated task panel — full screen scrollable task list
		sections = append(sections, a.renderTaskPanel())
	} else {
		// Search bar (when active, renders above chat)
		if a.state == StateSearch {
			sections = append(sections, a.search.Render(a.layout.width))
		}
		// Message selector hint bar
		if a.state == StateMessageSelect {
			sections = append(sections, a.msgSelector.RenderHintBar(a.layout.width))
		}
		// Chat area with selection highlight overlay.
		chatRendered := a.chat.Render(a.layout.width, a.layout.chatHeight)
		if a.selection.HasSelection() {
			chatRendered = a.applyViewportHighlight(chatRendered)
		}
		sections = append(sections, chatRendered)

		// Spinner line between chat and editor (reference: SpinnerWithVerb above input)
		if spinnerLine := a.renderSpinner(); spinnerLine != "" {
			sections = append(sections, spinnerLine)
		}

		// Task tree (sub-agent progress) below spinner
		if taskTree := a.renderTaskTree(); taskTree != "" {
			sections = append(sections, taskTree)
		}

		// When scrolled up into history, hide the editor to maximize
		// message viewing area (like popular agent TUIs).
		if a.chat.follow {
			// Command/file hints above editor
			if hints := a.renderHintSection(); hints != "" {
				sections = append(sections, hints)
			}
			// Editor (bordered input box)
			sections = append(sections, a.renderEditor())
		}

		// Status bar (always visible)
		sections = append(sections, a.renderStatus())
	}

	view := strings.Join(sections, "\n")

	// Overlay dialog if in permission state
	if a.state == StatePermission { //nolint:staticcheck
		view = a.dialog.Overlay(view, a.width, a.height)
	} else if a.state == StateResume {
		view = a.resume.Overlay(view, a.width, a.height)
	} else if a.state == StateCostWarning {
		view = a.costDialogOverlay(view)
	} else if a.state == StateHelp {
		view = a.help.Overlay(view, a.width, a.height)
	} else if a.state == StateBypassConfirm {
		view = a.bypassConfirmOverlay(view)
	} else if a.state == StateMCPApproval {
		view = a.mcpApproval.Overlay(view, a.width, a.height)
	} else if a.state == StateModelPicker {
		view = a.modelPicker.Overlay(view, a.width, a.height)
	} else if a.state == StateBackgroundTasks {
		view = a.backgroundTasks.Overlay(view, a.width, a.height)
	} else if a.state == StateAgentWizard {
		view = a.agentWizard.Overlay(view, a.width, a.height)
	} else if a.state == StateMCPSettings {
		view = a.mcpSettings.Overlay(view, a.width, a.height)
	} else if a.state == StateTeams {
		view = a.teamsPanel.Overlay(view, a.width, a.height)
	} else if a.state == StateCommandPalette {
		view = a.commandPalette.Overlay(view, a.width, a.height)
	} else if a.state == StatePlanApproval {
		view = a.planDialog.Overlay(view, a.width, a.height)
	} else if a.state == StateAskUser {
		view = a.questionDialog.Overlay(view, a.width, a.height)
	}

	return view
}

func (a *App) renderHintSection() string {
	var hints string
	if hints = a.renderCommandHints(); hints == "" {
		hints = a.renderFileHints()
	}
	if hints == "" {
		return ""
	}

	boxStyle := a.styles.HintBorder
	boxWidth := a.layout.width - 2
	if boxWidth < 20 {
		boxWidth = 20
	}
	return boxStyle.Width(boxWidth).Render(hints)
}

// renderWindowTooSmall renders a styled message when the terminal dimensions
// are below the minimum required for the normal layout.
func (a *App) renderWindowTooSmall() string {
	title := a.styles.Warning.Bold(true).Render("Terminal too small")
	current := fmt.Sprintf("Current: %d x %d", a.width, a.height)
	minimum := fmt.Sprintf("Minimum: %d x %d", minTermWidth, minTermHeight)
	hint := a.styles.Subtle.Render("Please resize your terminal window.")

	// Build the content block
	lines := []string{
		"",
		title,
		"",
		current,
		minimum,
		"",
		hint,
		"",
	}
	content := strings.Join(lines, "\n")

	// Center the content in the available terminal space
	return lipgloss.Place(a.width, a.height,
		lipgloss.Center, lipgloss.Center,
		content,
	)
}

func (a *App) handleKey(msg tea.KeyMsg) tea.Cmd {
	// Track idle state: show welcome-back toast when returning from idle
	if idleDur, wasIdle := a.idle.recordInput(); wasIdle {
		a.showToast(idleReturnMessage(idleDur))
	}

	// Always allow ctrl+c to interrupt, even during permission dialog
	if key.Matches(msg, a.keyMap.ForceQuit) {
		if a.state == StatePermission {
			a.dialog.ForceClose()
			a.state = StateChat
		}
		if a.state == StateMCPApproval {
			a.mcpApproval.ForceClose()
			a.state = StateChat
		}
		if a.state == StatePlanApproval {
			a.planDialog.ForceClose()
			a.state = StateChat
		}
		if a.state == StateAskUser {
			a.questionDialog.ForceClose()
			a.state = StateChat
		}
		if a.state == StateBypassConfirm {
			a.state = StateChat
			return nil
		}
		if a.state == StateResume {
			a.resume.Close()
			a.state = StateChat
			return nil
		}
		if a.state == StateModelPicker {
			a.modelPicker.Close()
			a.state = StateChat
			return nil
		}
		if a.state == StateAgentWizard {
			a.agentWizard.Close()
			a.state = StateChat
			return nil
		}
		if a.state == StateTeams {
			a.teamsPanel.Close()
			a.state = StateChat
			return nil
		}
		if a.state == StateCommandPalette {
			a.commandPalette.Close()
			a.state = StateChat
			return nil
		}
		if a.running {
			if a.cancelFn != nil {
				a.cancelFn()
				a.cancelFn = nil
			}
			a.running = false
			a.eventChan = nil
			a.chat.FinishAssistant()
			a.chat.AppendInterruption()
			return nil
		}
		// Double Ctrl+C to quit when idle (reference behavior)
		if time.Since(a.lastCtrlC) < 500*time.Millisecond {
			a.quitting = true
			return nil
		}
		a.lastCtrlC = time.Now()
		a.showToast("Press Ctrl+C again to exit")
		return nil
	}

	// Permission dialog handles other keys when active
	if a.state == StatePermission {
		done, cmd := a.dialog.HandleKey(msg)
		if done {
			a.state = StateChat
			// If user provided feedback text, queue it as instruction
			if fb := a.dialog.Feedback(); fb != "" {
				a.chat.AppendSystem("User feedback: " + fb)
			}
		}
		return cmd
	}

	// MCP approval dialog handles keys when active
	if a.state == StateMCPApproval {
		done, cmd := a.mcpApproval.HandleKey(msg)
		if done {
			a.state = StateChat
		}
		return cmd
	}

	// Plan approval dialog handles keys when active
	if a.state == StatePlanApproval {
		done, cmd := a.planDialog.HandleKey(msg)
		if done {
			a.state = StateChat
			if fb := a.planDialog.Feedback(); fb != "" {
				a.chat.AppendSystem("User feedback on plan: " + fb)
			}
		}
		return cmd
	}

	// Question picker dialog handles keys when active
	if a.state == StateAskUser {
		done, cmd := a.questionDialog.HandleKey(msg)
		if done {
			a.state = StateChat
		}
		return cmd
	}

	if a.state == StateResume {
		sessionID, done, cmd := a.resume.HandleKey(msg)
		if done {
			a.state = StateChat
			if sessionID != "" {
				a.pendingCommandAction = commands.ActionResume
				return a.startEngineRequest("/resume " + sessionID)
			}
		}
		return cmd
	}

	// Help overlay handles its own keys
	if a.state == StateHelp {
		if a.help.HandleKey(msg, a.height) {
			a.state = StateChat
		}
		return nil
	}

	// Model picker overlay handles its own keys
	if a.state == StateModelPicker {
		selectedModel, dismissed := a.modelPicker.HandleKey(msg)
		if dismissed {
			a.state = StateChat
			if selectedModel != "" {
				a.applyModelSelection(selectedModel)
			}
		}
		return nil
	}

	// Agent wizard overlay handles its own keys
	if a.state == StateAgentWizard {
		result, dismissed := a.agentWizard.HandleKey(msg)
		if dismissed {
			a.state = StateChat
			if result != nil {
				a.saveAgentFromWizard(result)
			}
		}
		return nil
	}

	// Search overlay handles its own keys
	if a.state == StateSearch {
		return a.handleSearchKey(msg)
	}

	// Message selector handles its own keys
	if a.state == StateMessageSelect {
		return a.handleMessageSelectKey(msg)
	}

	// Expand view handles its own keys
	if a.state == StateExpand {
		return a.handleExpandKey(msg)
	}

	// Task panel handles its own keys
	if a.state == StateTaskPanel {
		return a.handleTaskPanelKey(msg)
	}

	// Background tasks panel handles its own keys
	if a.state == StateBackgroundTasks {
		if dismissed := a.backgroundTasks.HandleKey(msg, a.height); dismissed {
			a.state = StateChat
		}
		return nil
	}

	// Teams panel handles its own keys
	if a.state == StateTeams {
		if dismissed := a.teamsPanel.HandleKey(msg, a.height); dismissed {
			a.state = StateChat
		}
		return nil
	}

	// MCP settings panel handles its own keys
	if a.state == StateMCPSettings {
		dismissed, _ := a.mcpSettings.HandleKey(msg, a.height)
		if dismissed {
			a.state = StateChat
		}
		return nil
	}

	// Command palette handles its own keys
	if a.state == StateCommandPalette {
		selected, dismissed := a.commandPalette.HandleKey(msg)
		if dismissed {
			a.state = StateChat
			if selected != "" {
				// Insert the command into the input and execute it
				a.textarea.SetValue("/" + selected)
				a.inputMode = InputCommand
				return a.sendMessage()
			}
		}
		return nil
	}

	// Cost warning dialog — dismiss with any key
	if a.state == StateCostWarning {
		a.state = StateChat
		return nil
	}

	// Bypass permissions confirmation dialog
	if a.state == StateBypassConfirm {
		return a.handleBypassConfirmKey(msg)
	}

	switch {
	case key.Matches(msg, a.keyMap.Quit):
		a.quitting = true
		return nil

	case key.Matches(msg, a.keyMap.CyclePlanMode):
		if a.running {
			return nil
		}
		a.togglePlanMode()
		return nil
	}

	// Always route to editor — no focus split (reference pattern)
	return a.handleEditorKey(msg)
}

func (a *App) handleEditorKey(msg tea.KeyMsg) tea.Cmd {
	if a.textarea.Value() == "" {
		switch msg.String() {
		case "/":
			a.inputMode = InputCommand
			a.textarea.SetValue("/")
			a.updateCommandHints()
			return nil
		case "!", "$":
			a.inputMode = InputShell
			a.textarea.SetValue("")
			a.setEditorPrompt("❯")
			a.updateCommandHints()
			return nil
		case "?":
			a.openHelpOverlay()
			return nil
		}
	}
	switch {
	case msg.String() == "esc" && (a.inputMode == InputCommand || a.inputMode == InputShell):
		a.textarea.Reset()
		a.setEditorPrompt("❯")
		a.inputMode = InputNormal
		a.commandHints = nil
		a.commandHintIdx = -1
		a.fileHints = nil
		a.fileHintIdx = -1
		return nil

	case msg.String() == "esc" && a.inputMode == InputNormal:
		// Clear selection first, then clear input.
		if a.selection.HasSelection() {
			a.selection.Clear()
			return nil
		}
		if a.textarea.Value() != "" {
			a.textarea.Reset()
			return nil
		}
		return nil

	case msg.String() == "backspace" && a.inputMode == InputShell && a.textarea.Value() == "":
		a.textarea.Reset()
		a.setEditorPrompt("❯")
		a.inputMode = InputNormal
		return nil

	default:
	}

	// Command hint navigation — intercept up/down/enter/tab when hints are visible
	if a.inputMode == InputCommand && len(a.commandHints) > 0 {
		switch msg.String() {
		case "up":
			if a.commandHintIdx <= 0 {
				a.commandHintIdx = len(a.commandHints) - 1
			} else {
				a.commandHintIdx--
			}
			return nil
		case "down":
			if a.commandHintIdx >= len(a.commandHints)-1 {
				a.commandHintIdx = 0
			} else {
				a.commandHintIdx++
			}
			return nil
		case "tab":
			if a.commandHintIdx >= 0 && a.commandHintIdx < len(a.commandHints) {
				a.acceptCommandHint()
				return nil
			}
		case "enter":
			if a.commandHintIdx >= 0 && a.commandHintIdx < len(a.commandHints) {
				a.acceptCommandHint()
				return nil
			}
			// No selection → fall through to sendMessage()
		}
	}

	// File hint navigation — intercept up/down/tab when file hints are visible
	if a.inputMode == InputCommand && len(a.fileHints) > 0 {
		switch msg.String() {
		case "up":
			if a.fileHintIdx <= 0 {
				a.fileHintIdx = len(a.fileHints) - 1
			} else {
				a.fileHintIdx--
			}
			return nil
		case "down":
			if a.fileHintIdx >= len(a.fileHints)-1 {
				a.fileHintIdx = 0
			} else {
				a.fileHintIdx++
			}
			return nil
		case "tab":
			if a.fileHintIdx >= 0 && a.fileHintIdx < len(a.fileHints) {
				a.acceptFileHint()
				return nil
			}
			// Tab with no selection: select first item
			if len(a.fileHints) > 0 {
				a.fileHintIdx = 0
				return nil
			}
		case "enter":
			if a.fileHintIdx >= 0 && a.fileHintIdx < len(a.fileHints) {
				a.acceptFileHint()
				return nil
			}
			// No selection → fall through to sendMessage()
		}
	}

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

	case msg.String() == "shift+up":
		if a.selection.HasSelection() {
			a.selection.ExtendUp(a.chat)
			return nil
		}

	case msg.String() == "shift+down":
		if a.selection.HasSelection() {
			a.selection.ExtendDown(a.chat)
			return nil
		}

	case msg.String() == "up":
		// Up arrow: first try to move within wrapped lines or between logical
		// lines. Only navigate history when the cursor is on the very first
		// display row (first logical line, first wrapped sub-line) or already
		// browsing history.
		li := a.textarea.LineInfo()
		atTopDisplay := a.textarea.Line() == 0 && li.RowOffset == 0
		if atTopDisplay || a.historyIdx < len(a.history) {
			a.navigateHistory(-1)
		} else {
			var cmd tea.Cmd
			a.textarea, cmd = a.textarea.Update(msg)
			return cmd
		}
		return nil

	case msg.String() == "down":
		// Down arrow: first try to move within wrapped lines or between
		// logical lines. Only navigate history when browsing, or do nothing
		// when the cursor is on the very last display row.
		if a.historyIdx < len(a.history) {
			a.navigateHistory(1)
		} else {
			li := a.textarea.LineInfo()
			atBottomDisplay := a.textarea.Line() == a.textarea.LineCount()-1 && li.RowOffset >= li.Height-1
			if !atBottomDisplay {
				var cmd tea.Cmd
				a.textarea, cmd = a.textarea.Update(msg)
				return cmd
			}
		}
		return nil

	case key.Matches(msg, a.keyMap.PageUp):
		a.chat.ScrollUp(a.layout.chatHeight)
		return nil

	case key.Matches(msg, a.keyMap.PageDown):
		a.chat.ScrollDown(a.layout.chatHeight)
		return nil

	case key.Matches(msg, a.keyMap.HalfPageUp):
		a.chat.ScrollUp(a.layout.chatHeight / 2)
		return nil

	case msg.String() == "y":
		// Keyboard copy: copy current selection to clipboard (only when selection exists).
		if a.selection.HasSelection() {
			selected := a.selection.ExtractTextFromChat(a.chat)
			if selected != "" {
				CopyToClipboard(selected)
				a.selection.Clear()
				a.showToast("Selection copied")
			}
			return nil
		}

	case key.Matches(msg, a.keyMap.Home):
		a.chat.ScrollToTop()
		return nil

	case key.Matches(msg, a.keyMap.End):
		a.chat.ResetFollow()
		return nil

	case msg.Type == tea.KeyCtrlO:
		a.enterExpandView()
		return nil

	case msg.Type == tea.KeyCtrlT:
		a.enterTaskPanel()
		return nil

	case key.Matches(msg, a.keyMap.BackgroundTasks):
		a.enterBackgroundTasks()
		return bgTaskTickCmd()

	case msg.Type == tea.KeyCtrlF:
		a.openSearch()
		return nil

	case msg.Type == tea.KeyCtrlR:
		a.openMessageSelector()
		return nil

	case msg.String() == "ctrl+m":
		a.openModelPicker()
		return nil

	case msg.String() == "ctrl+k":
		a.openCommandPalette()
		return nil
	}

	// Default: let textarea handle it
	prevLen := len(a.textarea.Value())
	var cmd tea.Cmd
	a.textarea, cmd = a.textarea.Update(msg)
	a.syncInputModeFromText()
	// Paste detection: if content grew significantly with newlines, notify user
	newVal := a.textarea.Value()
	if delta := len(newVal) - prevLen; delta > 100 && strings.Count(newVal, "\n") >= 3 {
		lines := strings.Count(newVal, "\n") + 1
		a.showToast(fmt.Sprintf("Pasted %d lines (%d chars)", lines, len(newVal)))
	}
	return cmd
}

func (a *App) sendMessage() tea.Cmd {
	value := strings.TrimSpace(a.textarea.Value())
	if value == "" {
		return nil
	}
	if a.inputMode == InputShell {
		return a.sendShellCommand(value)
	}
	if a.inputMode == InputCommand || commands.IsCommand(value) {
		return a.sendSlashCommand(value)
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
		a.chat.AppendInterruption()
	}

	// Snap chat to bottom and add user message
	if a.state == StateWelcome {
		a.state = StateChat
	}
	a.chat.ResetFollow()
	a.chat.AppendUser(value)
	a.clearInputAfterSubmit()
	return a.startEngineRequest(value)
}

func (a *App) handleEngineEvent(evt engine.QueryEvent) tea.Cmd { //nolint:unparam
	switch evt.Type {
	case engine.EventAssistant:
		if evt.AssistantMessage != nil {
			// Complete assistant message (non-streaming path)
			a.spinnerState.RecordEvent()
			if evt.AssistantMessage.ReasoningContent != "" {
				a.chat.StreamThinkingDelta(evt.AssistantMessage.ReasoningContent)
				if !a.thinkingInd.IsActive() {
					a.thinkingInd.Start()
				}
				a.chat.FinishThinking()
				a.thinkingInd.Stop()
			}
			if evt.AssistantMessage.Content != "" {
				a.spinnerState.Mode = SpinnerResponding
				a.chat.AppendOrUpdateAssistant(evt.AssistantMessage.Content)
			}
			if len(evt.AssistantMessage.ToolCalls) > 0 {
				a.chat.FinishThinking()
				a.thinkingInd.Stop()
				for _, tc := range evt.AssistantMessage.ToolCalls {
					a.spinnerState.Mode = SpinnerToolUse
					a.spinnerState.ToolName = tc.Function.Name
					a.chat.AppendOrUpdateTool(tc.ID, tc.Function.Name, tc.Function.Arguments)
					a.trackToolStart(tc.ID, tc.Function.Name, tc.Function.Arguments)
				}
			}
		} else if evt.Message != nil {
			// Streaming delta — accumulate, don't replace
			a.spinnerState.RecordEvent()
			if evt.Message.ReasoningContent != "" {
				a.chat.StreamThinkingDelta(evt.Message.ReasoningContent)
				if !a.thinkingInd.IsActive() {
					a.thinkingInd.Start()
				}
			}
			if evt.Message.Content != "" {
				a.spinnerState.Mode = SpinnerResponding
				// Wire streaming context
				if !a.streamingCtx.IsStreaming() {
					a.streamingCtx.BeginStreaming()
				}
				a.streamingCtx.OnStreamDelta(evt.Message.Content)
				a.chat.StreamAssistantDelta(evt.Message.Content)
			}
			if len(evt.Message.ToolCalls) > 0 {
				a.chat.FinishThinking()
				a.thinkingInd.Stop()
				for _, tc := range evt.Message.ToolCalls {
					a.spinnerState.Mode = SpinnerToolUse
					a.spinnerState.ToolName = tc.Function.Name
					a.chat.AppendOrUpdateTool(tc.ID, tc.Function.Name, tc.Function.Arguments)
					a.trackToolStart(tc.ID, tc.Function.Name, tc.Function.Arguments)
				}
			}
		}

	case engine.EventStream:
		if evt.StreamEvent != nil {
			a.spinnerState.RecordEvent()
			if evt.StreamEvent.ReasoningContent != "" {
				a.chat.StreamThinkingDelta(evt.StreamEvent.ReasoningContent)
				if !a.thinkingInd.IsActive() {
					a.thinkingInd.Start()
				}
			}
			if evt.StreamEvent.Content != "" {
				a.spinnerState.Mode = SpinnerResponding
				a.chat.StreamAssistantDelta(evt.StreamEvent.Content)
				if !a.streamingCtx.IsStreaming() {
					a.streamingCtx.BeginStreaming()
				}
				a.streamingCtx.OnStreamDelta(evt.StreamEvent.Content)
			}
		}

	case engine.EventToolResult:
		a.spinnerState.RecordEvent()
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
			a.trackToolComplete(toolCallID, ToolError)
		} else {
			a.chat.UpdateToolResult(toolCallID, name, content)
			a.trackToolComplete(toolCallID, ToolSuccess)
		}

	case engine.EventToolProgress:
		// Show streaming progress on running tools (e.g., Bash stdout)
		if evt.ToolProgress != nil && !evt.ToolProgress.IsFinal {
			a.chat.UpdateToolProgress(evt.ToolProgress.ToolUseID, evt.ToolProgress.ToolName, evt.ToolProgress.Content)
			a.toolProgress.UpdateProgress(evt.ToolProgress.ToolUseID, evt.ToolProgress.Content)
		}

	case engine.EventTaskProgress:
		if evt.TaskProgress != nil {
			tp := evt.TaskProgress
			if tp.Subtype == "done" || tp.Type == "done" {
				// Task completed — remove from active tree
				delete(a.activeTasks, tp.TaskID)
			} else {
				// Create or update entry
				entry, ok := a.activeTasks[tp.TaskID]
				if !ok {
					entry = &taskEntry{taskID: tp.TaskID}
					a.activeTasks[tp.TaskID] = entry
				}
				if tp.Description != "" {
					entry.description = tp.Description
				}
				if tp.ToolUseID != "" {
					entry.toolUseID = tp.ToolUseID
				}
				if tp.LastToolName != "" {
					entry.lastTool = tp.LastToolName
				}
				if tp.Summary != "" {
					entry.summary = tp.Summary
				}
				entry.toolUses = tp.Usage.ToolUses
				entry.totalTokens = tp.Usage.TotalTokens
				entry.durationMS = tp.Usage.DurationMS
			}
		}

	case engine.EventTaskLifecycle:
		if evt.TaskLifecycle != nil {
			task := evt.TaskLifecycle
			if task.TaskID == "" {
				return nil
			}
			entry, ok := a.activeTasks[task.TaskID]
			if !ok {
				entry = &taskEntry{taskID: task.TaskID, local: true}
				a.activeTasks[task.TaskID] = entry
			}
			entry.local = true
			entry.description = task.Subject
			entry.activeForm = task.ActiveForm
			entry.status = task.Status
			entry.phase = task.Phase
			entry.owner = task.Owner
		}

	case engine.EventHookStatus:
		if evt.HookStatus != nil {
			if evt.HookStatus.Phase == "completed" {
				a.hookStatus = ""
			} else {
				a.hookStatus = evt.HookStatus.StatusMessage
			}
		}

	case engine.EventClassifierStatus:
		if evt.ClassifierStatus != nil {
			switch evt.ClassifierStatus.Phase {
			case engine.ClassifierStatusChecking:
				a.classifierChecking = evt.ClassifierStatus.ToolName
			case engine.ClassifierStatusCompleted, engine.ClassifierStatusCleared:
				a.classifierChecking = ""
			}
		}

	case engine.EventCompactBoundary:
		// Only render the visual boundary for the first "compact_boundary" subtype
		// event. The engine emits multiple EventCompactBoundary events per compaction
		// batch (boundary marker, summary, preserved tail); we show a single rich
		// summary marker and suppress duplicates.
		msg := evt.CompactBoundaryMessage
		if msg == nil {
			break
		}
		subtype, _ := msg.Extra["subtype"].(string)
		if subtype != "compact_boundary" {
			// Skip summary and preserved-tail boundary events.
			break
		}

		// Gather pre-compact stats: count chat items as proxy for compacted messages.
		messagesCompacted := len(a.chat.items)

		// Token estimates: the engine's history observer has already processed
		// this event (reset messages to the compact batch), so GetContextUsage
		// now reflects post-compact state. We use the pre-event chat item count
		// as a heuristic for the old size and engine state for the new size.
		contextPercent, tokensAfter := 0, 0
		if a.engine != nil {
			contextPercent, tokensAfter = a.engine.GetContextUsage()
		}

		// Rough pre-compact token estimate: scale from message count ratio.
		// This is approximate since the TUI doesn't track tokens directly.
		tokensBefore := 0
		if tokensAfter > 0 && messagesCompacted > 0 {
			// The preserved tail is typically a small fraction of the original.
			// Use the engine's post-compact tokens + a proportional estimate.
			postMsgCount := len(a.engine.GetMessages())
			if postMsgCount > 0 && postMsgCount < messagesCompacted {
				tokensBefore = tokensAfter * messagesCompacted / postMsgCount
			}
		}

		a.chat.AppendCompactBoundaryWithStats(messagesCompacted, tokensBefore, tokensAfter, contextPercent)
		a.showNotification("Context compacted", NotifySuccess)

	case engine.EventUserInterruption:
		a.chat.FinishAssistant()
		a.chat.AppendInterruption()
		a.running = false
		a.cancelFn = nil
		a.activeTasks = make(map[string]*taskEntry)
		a.activeTools = make(map[string]*inlineToolEntry)
		a.activeToolsOrder = nil
		a.hookStatus = ""
		a.classifierChecking = ""
		return nil

	case engine.EventTerminal:
		a.chat.FinishAssistant()
		a.running = false
		a.cancelFn = nil
		a.activeTasks = make(map[string]*taskEntry)
		a.activeTools = make(map[string]*inlineToolEntry)
		a.activeToolsOrder = nil
		a.hookStatus = ""
		a.classifierChecking = ""
		if a.pendingCommandAction == commands.ActionClear {
			a.chat.Reset()
		}
		if evt.Message != nil && evt.Message.Content != "" {
			if a.pendingCommandAction == commands.ActionCompact {
				a.chat.AppendCompactBoundary(evt.Message.Content)
			} else {
				a.chat.AppendSystem(evt.Message.Content)
			}
		}
		if evt.TerminalInfo != nil && evt.TerminalInfo.Err != nil && !strings.HasPrefix(evt.TerminalInfo.Err.Error(), "command:") {
			errMsg := evt.TerminalInfo.Err.Error()
			entry := ClassifyError(errMsg)
			var displayMsg string
			if entry.Title != "" && entry.Title != errMsg {
				displayMsg = fmt.Sprintf("[%s] %s: %s", entry.Category, entry.Title, errMsg)
			} else {
				displayMsg = fmt.Sprintf("[%s] %s", entry.Category, errMsg)
			}
			if len(entry.Suggestions) > 0 {
				displayMsg += "\n  Suggestion: " + entry.Suggestions[0].Label
			}
			a.chat.AppendSystem(displayMsg)
		}
		a.pendingCommandAction = commands.ActionNone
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
		a.activeTasks = make(map[string]*taskEntry)
		a.activeTools = make(map[string]*inlineToolEntry)
		a.activeToolsOrder = nil
		return nil

	case engine.EventToolUseSummary:
		// Informational - no-op

	case engine.EventCommandLifecycle:
		if evt.CommandLifecycle != nil {
			if evt.CommandLifecycle.Phase == "started" {
				a.hookStatus = "Processing queued command..."
			} else if evt.CommandLifecycle.Phase == "completed" {
				a.hookStatus = ""
			}
		}

	case engine.EventStreamRequestStart:
		// Model call starting - no-op

	case engine.EventAttachment:
		if evt.AttachmentMessage != nil && evt.AttachmentMessage.Extra != nil {
			kind, _ := evt.AttachmentMessage.Extra["attachment_kind"].(string)
			switch kind {
			case "session_resumed":
				msgCount := len(a.engine.GetMessages())
				a.reloadChatFromEngine()
				a.chat.AppendCompactSummary(msgCount)
			case "image", "file", "pdf":
				name, _ := evt.AttachmentMessage.Extra["filename"].(string)
				if name == "" {
					name = kind
				}
				a.chat.AppendSystem(fmt.Sprintf("[Attached: %s]", name))
			case "skill_prefetch", "memory", "context":
				src, _ := evt.AttachmentMessage.Extra["source"].(string)
				if src == "" {
					src = kind
				}
				a.chat.AppendSystem(fmt.Sprintf("[Context loaded: %s]", src))
			default:
				if kind != "" {
					a.chat.AppendSystem(fmt.Sprintf("[Attached: %s]", kind))
				}
			}
		}

	case engine.EventTombstone:
		// Message removal - no-op

	case engine.EventPermissionRequest:
		// Event-based permission path: when EventPermissionRequest is emitted
		// (e.g. no CanUseTool callback installed), consume it in the TUI event
		// loop and show the same permission dialog. Resolution calls
		// engine.ResolvePermission().
		if evt.PermissionRequest != nil {
			req := evt.PermissionRequest
			inputJSON, _ := jsonPkg.Marshal(req.Input)
			respCh := make(chan PermissionResponse, 1)
			a.program.Send(permissionRequestMsg{
				tool:       req.ToolName,
				input:      string(inputJSON),
				responseCh: respCh,
			})
			// Resolve asynchronously when the user responds.
			go func() {
				resp := <-respCh
				if a.engine != nil {
					decision := permission.DecisionDeny
					if resp == PermissionAllow || resp == PermissionAllowSession || resp == PermissionAllowAlways {
						decision = permission.DecisionAllow
					}
					a.engine.ResolvePermission(req.ToolUseID, decision, "")
				}
			}()
		}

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

// setEditorPrompt updates the textarea prompt character, showing it only
// on the first display line with blank indent on continuation lines.
func (a *App) setEditorPrompt(char string) {
	a.textarea.SetPromptFunc(2, func(lineIdx int) string {
		if lineIdx == 0 {
			return char + " "
		}
		return "  "
	})
}

func (a *App) updateLayout() {
	// Compute the editor width (border takes 2 chars on each side).
	editorWidth := a.layout.width - 4
	if editorWidth < 20 {
		editorWidth = 20
	}
	a.textarea.SetWidth(editorWidth)
	// Count visual lines using word-wrap simulation that matches the
	// textarea's internal wrapping. The effective content width is
	// editorWidth minus the prompt ("❯ " = 2 chars).
	contentWidth := editorWidth - 2
	if contentWidth < 10 {
		contentWidth = 10
	}
	lines := countVisualLines(a.textarea.Value(), contentWidth)
	hintLines := 0
	if a.inputMode == InputCommand && len(a.commandHints) > 0 {
		hintLines = len(a.commandHints)
		if hintLines > 10 {
			hintLines = 10
		}
		// Account for scroll indicators
		if len(a.commandHints) > 10 {
			hintLines += 2 // ↑ and ↓ indicators
		}
	}
	editorVisible := a.chat.follow
	a.layout = calculateLayout(a.width, a.height, lines, hintLines, a.running, editorVisible)

	// Resize components
	// Border takes 2 chars on each side (border + padding)
	editorWidth = a.layout.width - 4
	if editorWidth < 20 {
		editorWidth = 20
	}
	a.textarea.SetWidth(editorWidth)
	newHeight := a.layout.editorHeight - 2 // -2 for border top/bottom
	oldHeight := a.textarea.Height()
	a.textarea.SetHeight(newHeight)
	if newHeight > oldHeight {
		// Height increased. Reset viewport to show all content from top.
		// SetValue resets internal viewport offset to 0 and places cursor
		// at the end, then repositionView ensures cursor stays visible.
		val := a.textarea.Value()
		a.textarea.SetValue(val)
	}
	a.textarea, _ = a.textarea.Update(nil)
	a.chat.SetSize(a.layout.width, a.layout.chatHeight)
}

// renderHeader renders a condensed logo line: product name · model · cwd.
// Reference: CondensedLogo.tsx — shows product, model, billing, cwd.
// Version is set at build time via -ldflags. Falls back to "dev".
var Version = "dev"

// applyViewportHighlight applies visual reverse-video highlighting to the
// rendered chat output for the portion of the selection that is visible
// in the current viewport. Uses item-based coordinates from Selection.
func (a *App) applyViewportHighlight(rendered string) string {
	if !a.selection.HasSelection() {
		return rendered
	}
	startRow, _, endRow, _, ok := a.selection.GetViewportHighlightRange(a.chat)
	if !ok {
		return rendered
	}
	lines := strings.Split(rendered, "\n")
	for row := startRow; row <= endRow && row < len(lines); row++ {
		if row < 0 {
			continue
		}
		// Use \x1b[7m (reverse) and \x1b[27m (disable reverse only) to avoid
		// resetting all terminal attributes which causes white background bleed.
		lines[row] = "\x1b[7m" + lines[row] + "\x1b[27m"
	}
	return strings.Join(lines, "\n")
}

// applyExpandHighlight applies selection highlighting to the expand view.
func (a *App) applyExpandHighlight(rendered string) string {
	if !a.selection.HasExpandSelection() {
		return rendered
	}
	sr, _, er, _ := a.selection.GetExpandBounds()
	// Translate to viewport-relative.
	sr -= a.expandOffset
	er -= a.expandOffset
	viewH := a.height - 2
	if er < 0 || sr >= viewH {
		return rendered
	}
	if sr < 0 {
		sr = 0
	}
	if er >= viewH {
		er = viewH - 1
	}
	lines := strings.Split(rendered, "\n")
	for row := sr; row <= er && row < len(lines); row++ {
		if row < 0 {
			continue
		}
		lines[row] = "\x1b[7m" + lines[row] + "\x1b[27m"
	}
	return strings.Join(lines, "\n")
}

func (a *App) renderHeader() string {
	// Single-line condensed header: title · model · mode · cwd
	title := a.styles.Header.Render("Eino Agent")

	var parts []string
	parts = append(parts, title)

	if a.model != "" {
		modelStr := a.model
		effortSuffix := a.effortSuffix()
		if effortSuffix != "" {
			modelStr += " " + effortSuffix
		}
		parts = append(parts, a.styles.Dim.Render(modelStr))
	}

	// Mode indicator
	permMode := a.permissionMode()
	switch {
	case a.inputMode == InputShell:
		parts = append(parts, lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#E4B35C")).Render("[SHELL]"))
	case permMode == permission.ModePlan:
		parts = append(parts, lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#B1B9F9")).Render("[PLAN]"))
	case permMode == permission.ModeBypassPermissions:
		parts = append(parts, lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#ED6971")).Render("[YOLO]"))
	}

	// CWD
	if dir := a.cwd(); dir != "" {
		home, _ := os.UserHomeDir()
		if home != "" && strings.HasPrefix(dir, home) {
			dir = "~" + dir[len(home):]
		}
		maxW := a.layout.width / 3
		if len(dir) > maxW && maxW > 5 {
			dir = "..." + dir[len(dir)-maxW+3:]
		}
		parts = append(parts, a.styles.Dim.Render(dir))
	}

	return strings.Join(parts, " · ")
}

func (a *App) renderEditor() string {
	multiline := NewMultilineState()
	multiline.Update(a.textarea.Value())

	content := a.textarea.View()
	inner := content

	// Multiline indicator: show line count when input spans multiple lines
	if lineInd := multiline.RenderLineIndicator(a.styles); lineInd != "" {
		inner += " " + lineInd
	}

	// Apply border - width adjusted for border chars
	borderWidth := a.layout.width - 2 // -2 for left+right border chars
	if borderWidth < 20 {
		borderWidth = 20
	}
	editor := a.styles.EditorBorder.Width(borderWidth).Render(inner)

	return editor
}

func (a *App) renderStatus() string {
	var parts []string

	// Mode indicator (left side)
	if a.running {
		parts = append(parts, a.styles.ToolSuccess.Render("●")+" running")
	} else {
		switch a.permissionMode() {
		case permission.ModePlan:
			parts = append(parts, a.styles.ToolRunning.Render("⏸")+" plan")
		case permission.ModeBypassPermissions:
			parts = append(parts, a.styles.Error.Render("⏵⏵")+" yolo")
		default:
			// Show default mode indicator only when not running
			parts = append(parts, a.styles.Subtle.Render("●")+" default")
		}
	}

	// Scroll position indicator (when user has scrolled up)
	if !a.chat.follow && len(a.chat.items) > 0 {
		scrollInfo := a.chatScrollInfo()
		if scrollInfo != "" {
			parts = append(parts, a.styles.Subtle.Render(scrollInfo))
		}
	}

	// Key hints
	if a.running {
		parts = append(parts, "ctrl+c interrupt")
	} else {
		switch a.inputMode {
		case InputCommand:
			parts = append(parts, "↑↓ navigate · enter select · esc cancel")
		case InputShell:
			parts = append(parts, "enter run · esc cancel")
		default:
			if strings.Contains(a.textarea.Value(), "\n") {
				parts = append(parts, "enter send · ctrl+j newline · shift+tab mode")
			} else {
				parts = append(parts, "/ cmd · ! shell · ctrl+j newline · shift+tab mode")
			}
		}
	}

	left := "  " + strings.Join(parts, " · ")
	// Show toast notification if active (overrides left hints)
	if toast := a.activeToast(); toast != "" {
		left = "  " + toast
	}
	right := "⬡ " + a.model
	// Append CWD
	if dir := a.cwd(); dir != "" {
		home, _ := os.UserHomeDir()
		if home != "" && strings.HasPrefix(dir, home) {
			dir = "~" + dir[len(home):]
		}
		// Truncate long paths
		if len(dir) > 25 {
			dir = "..." + dir[len(dir)-22:]
		}
		right += " · " + a.styles.Dim.Render(dir)
	}
	// Append session elapsed time
	if elapsed := a.sessionElapsed(); elapsed != "" {
		right += " · " + a.styles.Dim.Render(elapsed)
	}
	// Append session cost estimate
	if cost := a.sessionCost(); cost != "" {
		right += " · " + a.styles.Subtle.Render(cost)
	}
	// Append tool count
	if toolCount := a.connectedToolCount(); toolCount > 0 {
		label := fmt.Sprintf("%d tools", toolCount)
		if toolCount == 1 {
			label = "1 tool"
		}
		right += " · " + a.styles.Subtle.Render(label)
	}
	// Append background task count
	if count := a.backgroundTaskCount(); count > 0 {
		label := fmt.Sprintf("%d tasks", count)
		if count == 1 {
			label = "1 task"
		}
		right += " · " + a.styles.Subtle.Render(label)
	}
	// Append context usage indicator
	if a.engine != nil {
		pct, tokens := a.engine.GetContextUsage()
		if tokens > 0 {
			label := humanTokens(tokens) + fmt.Sprintf(" (%d%%)", pct)
			switch {
			case pct >= 90:
				label = a.styles.Error.Render(label)
			case pct >= 75:
				label = a.styles.Warning.Render(label)
			}
			right += " · " + label
		}
	}
	// Allow external hook to customize the status line
	if a.statusLineHook != nil {
		if l, r := a.statusLineHook(left, right); l != "" || r != "" {
			if l != "" {
				left = l
			}
			if r != "" {
				right = r
			}
		}
	}
	// StatusBar contributes one column of left padding.
	return a.styles.StatusBar.Render(alignStatusLine(left, right, max(1, a.layout.width-1)))
}

// renderSpinner renders the contextual spinner line between chat and editor.
// Matches the reference SpinnerWithVerb component: shimmer + verb + elapsed time.
func (a *App) renderSpinner() string {
	if !a.running {
		return ""
	}
	frame := spinnerFrame(a.spinnerCount)

	verb := a.spinnerState.Text()
	if a.classifierChecking != "" {
		verb = "Auto classifier checking " + a.classifierChecking + "…"
	} else if a.hookStatus != "" {
		verb = a.hookStatus
	}
	dur := a.spinnerState.Duration()

	// Effort suffix: reference shows "[extended]" for high/max effort
	effortSuffix := a.effortSuffix()

	// Token count suffix: ↑Nk ↓Nk
	tokenSuffix := a.spinnerTokens()

	// Stall detection: ramp from normal color toward error red
	if intensity := a.spinnerState.StallIntensity(); intensity > 0 {
		var verbStyle lipgloss.Style
		if intensity > 0.5 {
			verbStyle = a.styles.SpinnerStalled
		} else {
			verbStyle = a.styles.Subtle
		}
		icon := verbStyle.Render(frame)
		line := icon + " " + verbStyle.Render(verb+" (waiting)")
		if effortSuffix != "" {
			line += " " + a.styles.Subtle.Render(effortSuffix)
		}
		if dur != "" {
			line += "  " + a.styles.Subtle.Render(dur)
		}
		if tokenSuffix != "" {
			line += " · " + a.styles.Subtle.Render(tokenSuffix)
		}
		return "  " + line
	}

	// Shimmer: per-character glimmer sweep matching reference ShimmerChar.tsx
	// The glimmer highlight sweeps from right to left across the verb text.
	shimmerColor := a.spinnerState.ShimmerColor()
	baseColor := lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", shimmerColorBase[0], shimmerColorBase[1], shimmerColorBase[2]))

	icon := lipgloss.NewStyle().Foreground(shimmerColor).Render(frame)
	verbRendered := RenderShimmerText(verb, a.spinnerCount, baseColor, shimmerColor)
	line := icon + " " + verbRendered
	if effortSuffix != "" {
		line += " " + a.styles.Subtle.Render(effortSuffix)
	}
	if dur != "" {
		line += "  " + a.styles.Subtle.Render(dur)
	}
	if tokenSuffix != "" {
		line += " · " + a.styles.Subtle.Render(tokenSuffix)
	}

	return "  " + line
}

// effortSuffix returns a bracket suffix like "[extended]" for high/max effort.
// Reference: SpinnerWithVerb shows effort level suffix when non-default.
func (a *App) effortSuffix() string {
	if a.engine == nil {
		return ""
	}
	tb := a.engine.GetTokenBudget()
	if tb == nil {
		return ""
	}
	level := tb.GetBudgetLevel()
	switch level {
	case "max":
		return "[extended]"
	case "high":
		return "[high]"
	case "low":
		return "[low]"
	default:
		return "" // medium is default — no suffix
	}
}

// spinnerTokens returns a "↑Nk ↓Nk" suffix showing token usage for the current session.
// Reference: SpinnerWithVerb shows "↑42k ↓1.2k tokens" next to duration.
func (a *App) spinnerTokens() string {
	if a.engine == nil {
		return ""
	}
	input, output := a.engine.GetTotalUsage()
	if input == 0 && output == 0 {
		// Fallback: estimate from context usage
		_, tokens := a.engine.GetContextUsage()
		if tokens == 0 {
			return ""
		}
		return "↑" + formatCompactTokens(tokens)
	}
	return "↑" + formatCompactTokens(input) + " ↓" + formatCompactTokens(output)
}

// formatCompactTokens formats a token count compactly (e.g. "42k", "1.2M").
func formatCompactTokens(n int) string {
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	}
	if n >= 10_000 {
		return fmt.Sprintf("%dk", n/1000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

// sessionCost returns a formatted cost string for the status bar.
// Uses same rough estimation as /cost command: $3/1M input, $15/1M output.
func (a *App) sessionCost() string {
	if a.engine == nil {
		return ""
	}
	input, output := a.engine.GetTotalUsage()
	if input == 0 && output == 0 {
		// Fallback: estimate from messages
		msgs := a.engine.GetMessages()
		var inputChars, outputChars int
		for _, msg := range msgs {
			if msg == nil {
				continue
			}
			switch msg.Role {
			case "user", "system", "tool":
				inputChars += len(msg.Content)
			case "assistant":
				outputChars += len(msg.Content)
				for _, tc := range msg.ToolCalls {
					outputChars += len(tc.Function.Arguments) + len(tc.Function.Name)
				}
			}
		}
		input = (inputChars + 3) / 4
		output = (outputChars + 3) / 4
	}
	if input == 0 && output == 0 {
		return ""
	}
	cost := float64(input)*3.0/1_000_000 + float64(output)*15.0/1_000_000
	if cost < 0.005 {
		return ""
	}
	return fmt.Sprintf("$%.2f", cost)
}

// costThresholdUSD is the session cost at which a warning dialog is shown.
const costThresholdUSD = 5.0

// checkCostThreshold shows the cost warning dialog if the session cost
// exceeds the threshold and the dialog hasn't been shown yet this session.
func (a *App) checkCostThreshold() {
	if a.costDialogShown || a.engine == nil {
		return
	}
	cost := a.sessionCostUSD()
	if cost >= costThresholdUSD {
		a.costDialogShown = true
		a.state = StateCostWarning
	}
}

// sessionCostUSD returns the estimated session cost in USD (same formula as sessionCost).
func (a *App) sessionCostUSD() float64 {
	if a.engine == nil {
		return 0
	}
	input, output := a.engine.GetTotalUsage()
	if input == 0 && output == 0 {
		msgs := a.engine.GetMessages()
		var inputChars, outputChars int
		for _, msg := range msgs {
			if msg == nil {
				continue
			}
			switch msg.Role {
			case "user", "system", "tool":
				inputChars += len(msg.Content)
			case "assistant":
				outputChars += len(msg.Content)
				for _, tc := range msg.ToolCalls {
					outputChars += len(tc.Function.Arguments) + len(tc.Function.Name)
				}
			}
		}
		input = (inputChars + 3) / 4
		output = (outputChars + 3) / 4
	}
	return float64(input)*3.0/1_000_000 + float64(output)*15.0/1_000_000
}

// costDialogOverlay renders the cost threshold warning as a centered overlay.
func (a *App) costDialogOverlay(base string) string {
	dialogWidth := a.width - 10
	if dialogWidth > 60 {
		dialogWidth = 60
	}
	if dialogWidth < 40 {
		dialogWidth = 40
	}

	cost := a.sessionCost()
	lines := []string{
		a.styles.DialogTitle.Render("Cost Warning"),
		"",
		fmt.Sprintf("You've spent %s on API calls this session.", cost),
		"",
		a.styles.Subtle.Render("Monitor your spending and set budget limits"),
		a.styles.Subtle.Render("with the /cost command."),
		"",
		strings.Repeat("─", dialogWidth-4),
		a.styles.DialogHelp.Render("Press any key to dismiss"),
	}

	dialog := a.styles.DialogBorder.Width(dialogWidth).Render(strings.Join(lines, "\n"))
	return overlayCentered(base, dialog, a.width, a.height)
}

// backgroundTaskCount returns the number of non-done active tasks (sub-agents).
func (a *App) backgroundTaskCount() int {
	count := 0
	for _, t := range a.activeTasks {
		if !t.done {
			count++
		}
	}
	return count
}

// connectedToolCount returns the number of registered tools in the engine.
func (a *App) connectedToolCount() int {
	if a.engine == nil {
		return 0
	}
	return len(a.engine.GetToolNames())
}

// sessionElapsed returns a formatted string of the elapsed session time.
func (a *App) sessionElapsed() string {
	if a.sessionStart.IsZero() {
		return ""
	}
	d := time.Since(a.sessionStart)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

// chatScrollInfo returns a scroll position description when the user has scrolled up.
// e.g. "viewing 3/12" indicating item 3 of 12 total messages.
func (a *App) chatScrollInfo() string {
	total := len(a.chat.items)
	if total == 0 {
		return ""
	}
	current := a.chat.offsetIdx + 1
	if current > total {
		current = total
	}
	return fmt.Sprintf("scroll %d/%d", current, total)
}

// taskEntry tracks the state of a running sub-agent/task for the task tree.
type taskEntry struct {
	taskID      string
	description string
	activeForm  string
	status      string
	phase       string
	owner       string
	toolUseID   string
	lastTool    string
	summary     string
	toolUses    int
	totalTokens int
	durationMS  int64
	done        bool
	local       bool
}

// inlineToolEntry tracks an active tool call for the inline spinner tree.
type inlineToolEntry struct {
	toolCallID  string
	name        string
	description string // short description parsed from input (e.g. file path, command)
	status      ToolStatus
	startTime   time.Time
}

// trackToolStart records a new tool call in the inline tool tracker.
func (a *App) trackToolStart(toolCallID, name, input string) {
	if toolCallID == "" {
		return // streaming deltas without ID are not tracked individually
	}
	// Avoid duplicates (streaming may emit tool call multiple times)
	if _, exists := a.activeTools[toolCallID]; exists {
		return
	}
	entry := &inlineToolEntry{
		toolCallID:  toolCallID,
		name:        name,
		description: getToolDescription(name, input, ToolRunning),
		status:      ToolRunning,
		startTime:   time.Now(),
	}
	a.activeTools[toolCallID] = entry
	a.activeToolsOrder = append(a.activeToolsOrder, toolCallID)
	// Also track in tool progress display
	a.toolProgress.StartTool(toolCallID, name, input)
	// End streaming when tools start (model output is done)
	if a.streamingCtx.IsStreaming() {
		a.streamingCtx.EndStreaming()
	}
}

// trackToolComplete marks a tool call as finished and removes it from the tree.
func (a *App) trackToolComplete(toolCallID string, status ToolStatus) {
	if toolCallID == "" {
		return
	}
	if entry, ok := a.activeTools[toolCallID]; ok {
		entry.status = status
	}
	// Remove from active tracking after completion
	delete(a.activeTools, toolCallID)
	for i, id := range a.activeToolsOrder {
		if id == toolCallID {
			a.activeToolsOrder = append(a.activeToolsOrder[:i], a.activeToolsOrder[i+1:]...)
			break
		}
	}
	// Also complete in tool progress display
	a.toolProgress.CompleteTool(toolCallID, status)
}

// maxInlineTreeItems is the maximum number of items shown in the inline tree
// before overflow is indicated with "+N more".
const maxInlineTreeItems = 5

// renderTaskTree renders the inline task/tool tree below the spinner.
// Shows active tool calls and sub-agent tasks in a compact tree format.
// Reference: TaskListV2 / TeammateSpinnerTree — compact inline tree.
func (a *App) renderTaskTree() string {
	// Collect inline tool entries (in insertion order)
	type treeItem struct {
		icon   string
		desc   string
		suffix string
	}
	var items []treeItem

	// Active tool calls first (in order they were dispatched)
	for _, id := range a.activeToolsOrder {
		entry, ok := a.activeTools[id]
		if !ok {
			continue
		}
		icon := a.styles.ToolRunning.Render(spinnerFrame(a.spinnerCount + len(items)))
		desc := entry.name
		if entry.description != "" {
			desc = entry.name + " " + a.styles.Subtle.Render(entry.description)
		}
		// Show elapsed time for running tools
		elapsed := time.Since(entry.startTime)
		if elapsed >= time.Second {
			desc += " " + a.styles.Dim.Render(fmt.Sprintf("%ds", int(elapsed.Seconds())))
		}
		items = append(items, treeItem{icon: icon, desc: desc})
	}

	// Sub-agent tasks (non-done)
	var tasks []*taskEntry
	for _, t := range a.activeTasks {
		if !t.done {
			tasks = append(tasks, t)
		}
	}
	if len(tasks) > 0 {
		sortTaskEntries(tasks)
		for i, t := range tasks {
			icon := a.renderTaskEntryIcon(t, len(items)+i)
			desc := t.description
			if t.local && t.status == "in_progress" && t.activeForm != "" {
				desc = t.activeForm
			}
			if desc == "" {
				desc = "Task " + t.taskID[:min(8, len(t.taskID))]
			}
			var suffix string
			if t.local {
				suffix = a.styles.Subtle.Render(" [" + renderTaskEntryStatus(t) + "]")
				if t.owner != "" {
					suffix += a.styles.Subtle.Render(" " + t.owner)
				}
			} else if t.lastTool != "" {
				suffix = a.styles.Subtle.Render(" " + t.lastTool)
			} else if t.toolUses > 0 {
				suffix = a.styles.Subtle.Render(fmt.Sprintf(" (%d tools)", t.toolUses))
			}
			items = append(items, treeItem{icon: icon, desc: desc, suffix: suffix})
		}
	}

	if len(items) == 0 {
		return ""
	}

	// Cap visible items and compute overflow
	overflow := 0
	visible := items
	if len(items) > maxInlineTreeItems {
		visible = items[:maxInlineTreeItems]
		overflow = len(items) - maxInlineTreeItems
	}

	var lines []string
	lastIdx := len(visible) - 1
	if overflow > 0 {
		// All visible items use tree connector since the overflow line will be last
		lastIdx = -1
	}
	for i, item := range visible {
		prefix := "  ├─ "
		if i == lastIdx {
			prefix = "  └─ "
		}
		line := prefix + item.icon + " " + item.desc
		if item.suffix != "" {
			line += item.suffix
		}
		lines = append(lines, line)
	}
	if overflow > 0 {
		overflowLine := fmt.Sprintf("  └─ %s", a.styles.Subtle.Render(fmt.Sprintf("+%d more", overflow)))
		lines = append(lines, overflowLine)
	}

	return strings.Join(lines, "\n")
}

func (a *App) renderTaskEntryIcon(t *taskEntry, offset int) string {
	if !t.local {
		return a.styles.ToolRunning.Render(spinnerFrame(a.spinnerCount + offset))
	}
	switch t.status {
	case "completed":
		return a.styles.ToolSuccess.Render("✓")
	case "failed":
		return a.styles.ToolError.Render("✗")
	case "killed":
		return a.styles.ToolError.Render("■")
	case "in_progress", "running":
		return a.styles.ToolRunning.Render(spinnerFrame(a.spinnerCount + offset))
	case "pending", "":
		return a.styles.Subtle.Render("○")
	default:
		return a.styles.Subtle.Render("○")
	}
}

func renderTaskEntryStatus(t *taskEntry) string {
	if t.status != "" {
		return t.status
	}
	if t.phase != "" {
		return t.phase
	}
	return "pending"
}

func sortTaskEntries(tasks []*taskEntry) {
	// Simple insertion sort — typically < 5 items
	for i := 1; i < len(tasks); i++ {
		for j := i; j > 0 && tasks[j].taskID < tasks[j-1].taskID; j-- {
			tasks[j], tasks[j-1] = tasks[j-1], tasks[j]
		}
	}
}

func alignStatusLine(left, right string, width int) string {
	if width <= 0 {
		return ""
	}
	if right == "" {
		return truncateDisplay(left, width)
	}
	leftWidth := lipgloss.Width(left)
	rightWidth := lipgloss.Width(right)
	gap := width - leftWidth - rightWidth
	if gap < 1 {
		return truncateDisplay(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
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

type planApprovalMsg struct {
	sessionID  string
	agentID    string
	responseCh chan<- PermissionResponse
}

type askUserQuestionMsg struct {
	input      string
	responseCh chan<- PermissionResponse
}

type resumeSessionsLoadedMsg struct {
	sessions []session.SessionInfo
	err      error
}

// engineBatchMsg carries multiple events drained from the channel in one go.
type engineBatchMsg struct {
	events  []engine.QueryEvent
	queryID uint64
	done    bool
}

func (a *App) syncInputModeFromText() {
	value := a.textarea.Value()
	if strings.TrimSpace(value) == "" {
		// Don't auto-exit shell mode — shell mode is exited explicitly
		// via esc or backspace-when-empty.
		if a.inputMode != InputShell {
			a.inputMode = InputNormal
			a.setEditorPrompt("❯")
		}
		a.commandHints = nil
		a.commandHintIdx = -1
		a.fileHints = nil
		a.fileHintIdx = -1
		return
	}
	if strings.HasPrefix(strings.TrimSpace(value), "/") {
		a.inputMode = InputCommand
		a.updateCommandHints()
		return
	}
	if a.inputMode == InputCommand {
		a.updateCommandHints()
	}
}

func (a *App) updateCommandHints() {
	if a.commandRegistry == nil || a.inputMode != InputCommand {
		a.commandHints = nil
		a.commandHintIdx = -1
		a.fileHints = nil
		a.fileHintIdx = -1
		return
	}
	value := strings.TrimSpace(a.textarea.Value())
	query := strings.TrimPrefix(value, "/")
	fields := strings.Fields(query)

	// If we have a full command name + space → switch to file path hints
	if (len(fields) >= 1 && strings.HasSuffix(value, " ")) || len(fields) >= 2 {
		cmdName := strings.ToLower(fields[0])
		// Check if this is a valid command that accepts file args
		if a.commandRegistry.Get(cmdName) != nil {
			// Extract the partial path (everything after command name)
			var partial string
			if len(fields) >= 2 {
				partial = fields[len(fields)-1]
			}
			a.commandHints = nil
			a.commandHintIdx = -1
			a.updateFileHints(partial)
			return
		}
	}

	// Standard command name matching
	var cmdQuery string
	if len(fields) > 0 {
		cmdQuery = strings.ToLower(fields[0])
	}
	var hints []*commands.Command
	for _, cmd := range a.commandRegistry.List() {
		if cmdQuery == "" || strings.HasPrefix(cmd.Name, cmdQuery) {
			hints = append(hints, cmd)
		}
	}
	a.commandHints = hints
	a.fileHints = nil
	a.fileHintIdx = -1
	// Clamp selection index
	if len(a.commandHints) == 0 {
		a.commandHintIdx = -1
	} else if a.commandHintIdx >= len(a.commandHints) {
		a.commandHintIdx = len(a.commandHints) - 1
	}
}

func (a *App) acceptCommandHint() {
	cmd := a.commandHints[a.commandHintIdx]
	a.textarea.SetValue("/" + cmd.Name + " ")
	a.textarea.CursorEnd()
	a.commandHintIdx = -1
	a.updateCommandHints()
}

// updateFileHints populates file path completions based on the partial path typed.
func (a *App) updateFileHints(partial string) {
	a.fileHints = nil
	a.fileHintIdx = -1

	// Determine directory to list and prefix to match
	dir := "."
	prefix := partial
	if partial != "" {
		if d := filepath.Dir(partial); d != "." && d != "" {
			dir = d
			prefix = filepath.Base(partial)
		}
	}

	// Resolve relative to CWD
	if !filepath.IsAbs(dir) {
		if cwd, err := os.Getwd(); err == nil {
			dir = filepath.Join(cwd, dir)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	lowerPrefix := strings.ToLower(prefix)
	var hints []string
	for _, e := range entries {
		name := e.Name()
		// Skip hidden files unless user typed a dot
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".") {
			continue
		}
		if lowerPrefix == "" || strings.HasPrefix(strings.ToLower(name), lowerPrefix) {
			if e.IsDir() {
				name += "/"
			}
			hints = append(hints, name)
		}
	}
	sort.Strings(hints)

	// Limit to reasonable count
	const maxFileHints = 50
	if len(hints) > maxFileHints {
		hints = hints[:maxFileHints]
	}
	a.fileHints = hints
}

// acceptFileHint fills the selected file path into the textarea.
func (a *App) acceptFileHint() {
	if a.fileHintIdx < 0 || a.fileHintIdx >= len(a.fileHints) {
		return
	}
	selected := a.fileHints[a.fileHintIdx]

	// Reconstruct: replace the partial path with the completed one
	value := a.textarea.Value()
	fields := strings.Fields(value)
	if len(fields) >= 2 {
		// Replace the last field (partial path) with completed path
		partial := fields[len(fields)-1]
		dir := filepath.Dir(partial)
		if dir != "." && dir != "" {
			selected = filepath.Join(dir, selected)
		}
		// Replace last occurrence of partial with selected
		idx := strings.LastIndex(value, partial)
		if idx >= 0 {
			value = value[:idx] + selected
		}
	} else {
		// No partial yet — just append
		value = strings.TrimRight(value, " ") + " " + selected
	}

	// If it's a directory, keep it for further navigation; otherwise add space
	if !strings.HasSuffix(selected, "/") {
		value += " "
	}
	a.textarea.SetValue(value)
	a.textarea.CursorEnd()
	a.fileHintIdx = -1
	a.updateCommandHints()
}

func (a *App) renderCommandHints() string {
	if a.inputMode != InputCommand || len(a.commandHints) == 0 || a.focus != FocusEditor {
		return ""
	}

	const maxVisible = 10

	// Compute visible window based on selection
	total := len(a.commandHints)
	winStart := 0
	winEnd := total
	if total > maxVisible {
		// Center the selection in the window
		sel := a.commandHintIdx
		if sel < 0 {
			sel = 0
		}
		winStart = sel - maxVisible/2
		if winStart < 0 {
			winStart = 0
		}
		winEnd = winStart + maxVisible
		if winEnd > total {
			winEnd = total
			winStart = winEnd - maxVisible
		}
	}

	// Find the longest command name in the visible window for alignment
	const nameCol = 20
	maxName := nameCol
	type entry struct {
		label string
		desc  string
		idx   int // index in full commandHints list
	}
	entries := make([]entry, 0, winEnd-winStart)
	for i := winStart; i < winEnd; i++ {
		cmd := a.commandHints[i]
		label := "/" + cmd.Name
		if len(cmd.Aliases) > 0 {
			label += " (" + strings.Join(cmd.Aliases, ", ") + ")"
		}
		if len(label) > maxName {
			maxName = len(label)
		}
		entries = append(entries, entry{label: label, desc: cmd.Description, idx: i})
	}

	var sb strings.Builder
	maxWidth := a.layout.width - 4 // account for border padding

	// Show scroll indicator at top if not at beginning
	if winStart > 0 {
		sb.WriteString(a.styles.Subtle.Render(fmt.Sprintf(" ↑ %d more", winStart)))
		sb.WriteString("\n")
	}

	for _, e := range entries {
		padding := maxName - len(e.label) + 2
		if padding < 2 {
			padding = 2
		}
		line := " " + e.label + strings.Repeat(" ", padding) + e.desc
		if len(line) > maxWidth && maxWidth > 3 {
			line = line[:maxWidth-3] + "..."
		}
		if e.idx == a.commandHintIdx {
			line = a.styles.Selected.Render(line)
		}
		sb.WriteString(line)
		sb.WriteString("\n")
	}

	// Show scroll indicator at bottom if not at end
	if winEnd < total {
		sb.WriteString(a.styles.Subtle.Render(fmt.Sprintf(" ↓ %d more", total-winEnd)))
		sb.WriteString("\n")
	}

	return strings.TrimRight(sb.String(), "\n")
}

// renderFileHints renders the file path completion overlay.
func (a *App) renderFileHints() string {
	if a.inputMode != InputCommand || len(a.fileHints) == 0 || a.focus != FocusEditor {
		return ""
	}

	const maxVisible = 10

	total := len(a.fileHints)
	winStart := 0
	winEnd := total
	if total > maxVisible {
		sel := a.fileHintIdx
		if sel < 0 {
			sel = 0
		}
		winStart = sel - maxVisible/2
		if winStart < 0 {
			winStart = 0
		}
		winEnd = winStart + maxVisible
		if winEnd > total {
			winEnd = total
			winStart = winEnd - maxVisible
		}
	}

	var sb strings.Builder
	maxWidth := a.layout.width - 4

	if winStart > 0 {
		sb.WriteString(a.styles.Subtle.Render(fmt.Sprintf(" ↑ %d more", winStart)))
		sb.WriteString("\n")
	}

	for i := winStart; i < winEnd; i++ {
		name := a.fileHints[i]
		line := " " + name
		if len(line) > maxWidth && maxWidth > 3 {
			line = line[:maxWidth-3] + "..."
		}
		if i == a.fileHintIdx {
			line = a.styles.Selected.Render(line)
		}
		sb.WriteString(line)
		sb.WriteString("\n")
	}

	if winEnd < total {
		sb.WriteString(a.styles.Subtle.Render(fmt.Sprintf(" ↓ %d more", total-winEnd)))
		sb.WriteString("\n")
	}

	return strings.TrimRight(sb.String(), "\n")
}

func (a *App) clearInputAfterSubmit() {
	a.history = append(a.history, strings.TrimSpace(a.textarea.Value()))
	a.historyIdx = len(a.history)
	a.draft = ""
	_ = saveHistoryEntry(strings.TrimSpace(a.textarea.Value()))
	a.textarea.Reset()
	a.setEditorPrompt("❯")
	a.inputMode = InputNormal
	a.commandHints = nil
	a.commandHintIdx = -1
	a.fileHints = nil
	a.fileHintIdx = -1
	a.updateLayout()
}

func (a *App) sendSlashCommand(value string) tea.Cmd {
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	if value == "/exit" || value == "/quit" {
		a.quitting = true
		return nil
	}
	if a.state == StateWelcome {
		a.state = StateChat
	}
	a.chat.AppendUser(value)
	a.clearInputAfterSubmit()
	if a.running {
		a.chat.AppendSystem("Cannot run command while a request is running.")
		return nil
	}
	if strings.HasPrefix(value, "/mode ") {
		fields := strings.Fields(value)
		if len(fields) >= 2 {
			a.applyModeString(fields[1])
		}
	}

	// Handle /search locally — opens the search overlay
	if value == "/search" || strings.HasPrefix(value, "/search ") {
		a.openSearch()
		return nil
	}
	// Handle /rewrite locally — opens message selector mode
	if value == "/rewrite" || value == "/retry" {
		a.openMessageSelector()
		return nil
	}
	// Try local command dispatch first
	if a.commandRegistry != nil {
		cmdCtx := &commands.CommandContext{
			CWD:      a.cwd(),
			Model:    a.model,
			Messages: a.engineMessages(),
			Engine:   a.engine,
		}
		result, err := a.commandRegistry.Dispatch(cmdCtx, value)
		if err == nil && result != nil {
			if result.Action == commands.ActionPrompt {
				// Inject as a prompt to the AI
				a.chat.AppendSystem("Analyzing codebase...")
				return a.startEngineRequest(result.Output)
			}
			if result.Action == commands.ActionQuit {
				a.quitting = true
				return nil
			}
			switch result.Action {
			case commands.ActionClear, commands.ActionCompact, commands.ActionResume:
				if result.Action == commands.ActionResume {
					sessionID, _ := result.Data["session_id"].(string)
					if strings.TrimSpace(sessionID) == "" {
						return a.openResumeSelector()
					}
				}
				a.pendingCommandAction = result.Action
				if result.Action != commands.ActionClear && result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				return a.startEngineRequest(value)
			}
			if result.Action == commands.ActionPlanMode {
				enable, _ := result.Data["enable"].(bool)
				if enable {
					a.setPermissionMode(permission.ModePlan)
				} else {
					a.setPermissionMode(permission.ModeDefault)
				}
				if result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				// If description provided, also send as prompt.
				if desc, ok := result.Data["description"].(string); ok && desc != "" {
					return a.startEngineRequest(desc)
				}
				return nil
			}
			if result.Action == commands.ActionBypassMode {
				enable, _ := result.Data["enable"].(bool)
				if enable {
					// Show confirmation dialog before activating bypass mode
					a.showBypassConfirm()
				} else {
					// Deactivate bypass mode
					a.deactivateBypassMode()
				}
				if result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				return nil
			}
			if result.Action == commands.ActionExport {
				filename, _ := result.Data["filename"].(string)
				outPath, err := a.exportConversation(filename)
				if err != nil {
					a.chat.AppendSystem(err.Error())
				} else {
					a.showNotification("Exported to: "+outPath, NotifySuccess)
					a.chat.AppendSystem("Conversation exported to: " + outPath)
				}
				return nil
			}
			if result.Action == commands.ActionChangeModel {
				if newModel, ok := result.Data["model"].(string); ok && newModel != "" {
					a.applyModelSelection(newModel)
				}
				return nil
			}
			if result.Action == commands.ActionAgentCreate {
				a.openAgentWizard()
				return nil
			}
			if result.Action == commands.ActionAgentEdit {
				if name, ok := result.Data["name"].(string); ok && name != "" {
					a.openAgentWizardEdit(name)
				}
				return nil
			}
			if result.Action == commands.ActionSetEffort {
				if level, ok := result.Data["level"].(string); ok && a.engine != nil {
					tb := a.engine.GetTokenBudget()
					if tb != nil {
						tb.SetBudgetLevel(level)
					}
				}
			}
			// Theme: apply new theme to the TUI.
			if result.Action == commands.ActionChangeTheme {
				if theme, ok := result.Data["theme"].(string); ok && theme != "" {
					a.applyTheme(theme)
					a.showNotification("Theme changed to: "+theme, NotifySuccess)
				}
				if result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				return nil
			}
			// Tag: store session tag metadata.
			if result.Action == commands.ActionTagSession {
				if tag, ok := result.Data["tag"].(string); ok && tag != "" {
					a.sessionTag = tag
					a.showNotification("Session tagged: "+tag, NotifySuccess)
				}
				if result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				return nil
			}
			// Logout: clear stored credentials.
			if result.Action == commands.ActionLogout {
				a.showNotification("Logged out successfully", NotifySuccess)
				if result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				return nil
			}
			// Fast mode: toggle fast inference.
			if result.Action == commands.ActionSetFastMode {
				if enabled, ok := result.Data["enabled"].(bool); ok {
					a.fastMode = enabled
					state := "disabled"
					if enabled {
						state = "enabled"
					}
					a.showNotification("Fast mode "+state, NotifySuccess)
				}
				return nil
			}
			// Vim toggle: switch input mode.
			if result.Action == commands.ActionToggleVim {
				if a.vimModel.IsEnabled() {
					a.vimModel.Disable()
					a.showNotification("Vim mode disabled", NotifyInfo)
				} else {
					a.vimModel.Enable()
					a.showNotification("Vim mode enabled (Normal mode)", NotifyInfo)
				}
				return nil
			}
			// Add directory: expand engine working scope.
			if result.Action == commands.ActionAddDir {
				if dirPath, ok := result.Data["path"].(string); ok && dirPath != "" && a.engine != nil {
					a.engine.AddWorkingDirectory(dirPath)
					a.showNotification("Added directory: "+dirPath, NotifySuccess)
				}
				if result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				return nil
			}
			// Branch: create a checkpoint branch of the current conversation.
			if result.Action == commands.ActionBranch {
				branchName, _ := result.Data["branch_name"].(string)
				a.showNotification("Branch created: "+branchName, NotifySuccess)
				if result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				return nil
			}
			// Fork: create a branch and switch to it (resume the new session).
			if result.Action == commands.ActionFork {
				newSessionID, _ := result.Data["new_session_id"].(string)
				branchName, _ := result.Data["branch_name"].(string)
				if newSessionID != "" && a.engine != nil {
					a.showNotification("Forked: "+branchName, NotifySuccess)
					a.pendingCommandAction = commands.ActionResume
					if result.Output != "" {
						a.chat.AppendSystem(result.Output)
					}
					return a.startEngineRequest("/resume " + newSessionID)
				}
				if result.Output != "" {
					a.chat.AppendSystem(result.Output)
				}
				return nil
			}
			// Undo: rewind conversation turns (truncation already happened in the command).
			if result.Action == commands.ActionUndo {
				a.showToast(result.Output)
				// Reset the chat view and show a system message about the undo.
				// The engine messages are already truncated; next query will use them.
				a.chat.Reset()
				a.chat.AppendSystem(result.Output)
				return nil
			}
			// Styled help overlay rendering
			if strings.TrimPrefix(value, "/") == "help" {
				a.openHelpOverlay()
				return nil
			}
			// Model picker overlay: /model without args opens the picker
			if strings.TrimPrefix(value, "/") == "model" {
				a.openModelPicker()
				return nil
			}
			// MCP settings panel: /mcp without args opens the browser
			if strings.TrimPrefix(value, "/") == "mcp" {
				a.openMCPSettings()
				return nil
			}
			// Teams panel: /team opens the team members view
			if strings.TrimPrefix(value, "/") == "team" || strings.TrimPrefix(value, "/") == "teams" {
				a.enterTeams()
				return teamsTickCmd()
			}
			if result.Output != "" {
				a.chat.AppendSystem(result.Output)
			}
			return nil
		}
		// If command not found locally, fall through to engine
	}

	return a.startEngineRequest(value)
}

func (a *App) sendShellCommand(command string) tea.Cmd {
	if a.state == StateWelcome {
		a.state = StateChat
	}
	a.chat.AppendUser("!" + command)
	a.clearInputAfterSubmit()
	toolID := fmt.Sprintf("shell_%d", time.Now().UnixNano())
	input := map[string]any{"command": command}
	inputJSON, _ := jsonPkg.Marshal(input)
	a.chat.AppendToolStart(toolID, "Bash", string(inputJSON))
	return func() tea.Msg {
		bash := tools.BashTool()
		ctx := contextPkg.Background()
		var result string
		var err error
		if bash.ExecuteCtx != nil {
			result, err = bash.ExecuteCtx(ctx, string(inputJSON))
		} else if bash.Execute != nil {
			result, err = bash.Execute(string(inputJSON))
		} else {
			err = fmt.Errorf("bash tool is unavailable")
		}
		if err != nil {
			return shellResultMsg{toolID: toolID, command: command, result: err.Error(), isError: true}
		}
		return shellResultMsg{toolID: toolID, command: command, result: result}
	}
}

func (a *App) startEngineRequest(prompt string) tea.Cmd {
	if a.engine == nil {
		a.chat.AppendSystem("No engine configured.")
		return nil
	}
	a.running = true
	a.spinnerCount = 0
	// Reset streaming and progress state for new query
	a.streamingCtx.Reset()
	a.thinkingInd.Stop()
	a.toolProgress.Reset()
	a.spinnerState = SpinnerState{
		Mode:      SpinnerThinking,
		StartTime: time.Now(),
	}
	a.queryID++
	qid := a.queryID
	ctx, cancel := contextPkg.WithCancel(contextPkg.Background())
	a.cancelFn = cancel
	return func() tea.Msg {
		events, _ := a.engine.SubmitMessage(ctx, prompt)
		return engineStartMsg{events: events, queryID: qid}
	}
}

func (a *App) openResumeSelector() tea.Cmd {
	if a.engine == nil {
		a.chat.AppendSystem("No engine configured.")
		return nil
	}
	a.state = StateResume
	a.resume.Show(a.engine.SessionID())
	eng := a.engine
	return func() tea.Msg {
		sessions, err := eng.ListResumableSessions(100)
		return resumeSessionsLoadedMsg{sessions: sessions, err: err}
	}
}

// openHelpOverlay opens the help modal overlay showing keybindings and commands.
func (a *App) openHelpOverlay() {
	a.help.Show(a.commandRegistry)
	a.state = StateHelp
}

// openCommandPalette opens the searchable command palette overlay (Ctrl+K).
func (a *App) openCommandPalette() {
	a.commandPalette.Show(a.commandRegistry)
	a.state = StateCommandPalette
}

// openMCPSettings opens the MCP servers settings/browser panel.
func (a *App) openMCPSettings() {
	a.mcpSettings.Show()
	a.state = StateMCPSettings
}

// openModelPicker opens the model picker overlay.
func (a *App) openModelPicker() {
	if a.engine == nil {
		a.showNotification("No engine configured", NotifyWarning)
		return
	}
	registry := a.engine.GetModelRegistry()
	currentModel := a.model
	if currentModel == "" && a.engine != nil {
		currentModel = a.engine.GetModelName()
	}
	a.modelPicker.Show(registry, currentModel)
	a.state = StateModelPicker
}

// applyModelSelection switches the active model after the user picks one from the overlay.
func (a *App) applyModelSelection(modelID string) {
	if a.engine != nil {
		a.engine.SetModel(modelID)
	}
	a.model = modelID
	a.showNotification("Model switched to: "+modelID, NotifySuccess)
	a.chat.AppendSystem("Model switched to: " + modelID)
}

// applyTheme changes the active theme and rebuilds styles.
func (a *App) applyTheme(name string) {
	theme := ResolveTheme(name)
	a.styles = StylesForTheme(theme)
}

// openAgentWizard opens the agent creation wizard.
func (a *App) openAgentWizard() {
	a.agentWizard.Show()
	a.state = StateAgentWizard
}

// openAgentWizardEdit opens the agent wizard pre-filled with an existing definition.
func (a *App) openAgentWizardEdit(name string) {
	defs, _ := engine.LoadAgentDefinitions(a.cwd())
	def, ok := defs[name]
	if !ok {
		// Case-insensitive lookup
		for k, v := range defs {
			if strings.EqualFold(k, name) {
				def = v
				ok = true
				break
			}
		}
	}
	if !ok {
		a.showNotification("Agent not found: "+name, NotifyWarning)
		return
	}
	tools := strings.Join(def.Tools, ", ")
	a.agentWizard.ShowEdit(def.Name, def.WhenToUse, def.Model, def.SystemPrompt, tools)
	a.state = StateAgentWizard
}

// saveAgentFromWizard persists the wizard result to disk.
func (a *App) saveAgentFromWizard(result *AgentWizardResult) {
	filePath, err := SaveAgentDefinition(result)
	if err != nil {
		a.showNotification("Error: "+err.Error(), NotifyError)
		return
	}
	mode := "Created"
	if a.agentWizard.mode == WizardModeEdit {
		mode = "Updated"
	}
	a.showNotification(fmt.Sprintf("%s agent %q (saved to %s)", mode, result.Name, filepath.Base(filePath)), NotifySuccess)
	a.chat.AppendSystem(fmt.Sprintf("%s agent definition: %s", mode, result.Name))
}

// openSearch opens the search overlay for finding text in conversation history.
func (a *App) openSearch() {
	a.search.Show()
	a.state = StateSearch
	// Run initial search with empty query (no results)
	a.search.UpdateMatches(a.chat.Items())
}

// handleSearchKey processes key events when the search overlay is active.
func (a *App) handleSearchKey(msg tea.KeyMsg) tea.Cmd {
	prevQuery := a.search.Query()
	scrollTo, dismissed, cmd := a.search.HandleKey(msg)

	if dismissed {
		a.state = StateChat
		return cmd
	}

	// If query changed, re-run search
	if a.search.Query() != prevQuery {
		a.search.UpdateMatches(a.chat.Items())
		// Auto-scroll to first match
		if m := a.search.CurrentMatch(); m != nil {
			a.chat.ScrollToItem(m.ItemIndex)
		}
	}

	// If navigation produced a scroll target, scroll to it
	if scrollTo >= 0 {
		a.chat.ScrollToItem(scrollTo)
	}

	return cmd
}

// openMessageSelector enters message selection mode for rewriting a prior message.
func (a *App) openMessageSelector() {
	if a.running {
		a.showNotification("Cannot rewrite while a request is running", NotifyWarning)
		return
	}
	items := a.chat.Items()
	// Check if there are any user messages to select
	hasUserMsg := false
	for _, item := range items {
		if _, ok := item.(*UserMessage); ok {
			hasUserMsg = true
			break
		}
	}
	if !hasUserMsg {
		a.showNotification("No messages to rewrite", NotifyWarning)
		return
	}
	a.msgSelector.Show(items)
	a.state = StateMessageSelect
	// Scroll to the selected message
	if idx := a.msgSelector.SelectedItemIndex(); idx >= 0 {
		a.chat.ScrollToItem(idx)
	}
}

// handleMessageSelectKey processes key events when in message selection mode.
func (a *App) handleMessageSelectKey(msg tea.KeyMsg) tea.Cmd {
	selected, dismissed, cmd := a.msgSelector.HandleKey(msg)

	if dismissed {
		a.state = StateChat
		a.chat.ResetFollow()
		return cmd
	}

	if selected {
		// Get the selected message content
		content := a.msgSelector.SelectedContent(a.chat.Items())
		selectedIdx := a.msgSelector.SelectedItemIndex()
		a.msgSelector.Close()
		a.state = StateChat

		if content != "" {
			// Truncate engine messages to the point before the selected message.
			// We need to find the corresponding engine message index.
			a.truncateAndLoadForRewrite(content, selectedIdx)
		}
		return cmd
	}

	// Navigation: scroll to keep selected item visible
	if idx := a.msgSelector.SelectedItemIndex(); idx >= 0 {
		a.chat.ScrollToItem(idx)
	}

	return cmd
}

// truncateAndLoadForRewrite truncates the conversation at the given chat item
// index and loads the selected message text into the editor for rewriting.
func (a *App) truncateAndLoadForRewrite(content string, chatItemIdx int) {
	// Find the engine message index corresponding to this chat item.
	// We count user messages in the engine's message list to find the match.
	if a.engine != nil {
		msgs := a.engine.GetMessages()
		// Count user messages in chat items up to and including chatItemIdx
		userMsgOrdinal := 0
		for i, item := range a.chat.Items() {
			if _, ok := item.(*UserMessage); ok {
				userMsgOrdinal++
				if i == chatItemIdx {
					break
				}
			}
		}

		// Find the Nth user message in engine messages
		engineIdx := -1
		count := 0
		for i, msg := range msgs {
			if msg.Role == schema.User && (msg.Extra == nil || msg.Extra["is_meta"] != true) {
				count++
				if count == userMsgOrdinal {
					engineIdx = i
					break
				}
			}
		}

		// Truncate engine messages to just before this message
		if engineIdx >= 0 {
			if err := a.engine.TruncateToMessage(engineIdx); err == nil {
				// Also truncate the chat view to match
				a.truncateChatView(chatItemIdx)
			}
		}
	}

	// Load the message content into the editor
	a.textarea.SetValue(content)
	a.textarea.CursorEnd()
	a.chat.ResetFollow()
}

// truncateChatView removes all chat items from the given index onward.
func (a *App) truncateChatView(fromIdx int) {
	items := a.chat.Items()
	if fromIdx < 0 || fromIdx >= len(items) {
		return
	}
	a.chat.TruncateFrom(fromIdx)
}

func (a *App) reloadChatFromEngine() {
	if a.engine == nil {
		return
	}
	a.chat.Reset()
	for _, msg := range a.engine.GetMessages() {
		if msg == nil {
			continue
		}
		switch msg.Role {
		case schema.User:
			if msg.Extra != nil && msg.Extra["is_meta"] == true {
				a.chat.AppendSystem(msg.Content)
			} else if msg.Content != "" {
				a.chat.AppendUser(msg.Content)
			}
		case schema.Assistant:
			if msg.ReasoningContent != "" {
				a.chat.StreamThinkingDelta(msg.ReasoningContent)
				a.chat.FinishThinking()
				a.thinkingInd.Stop()
			}
			if msg.Content != "" {
				a.chat.AppendOrUpdateAssistant(msg.Content)
				a.chat.FinishAssistant()
			}
			for _, tc := range msg.ToolCalls {
				a.chat.AppendOrUpdateTool(tc.ID, tc.Function.Name, tc.Function.Arguments)
			}
		case schema.Tool:
			isError := msg.Extra != nil && msg.Extra["is_error"] == true
			if isError {
				a.chat.UpdateToolError(msg.ToolCallID, msg.ToolName, msg.Content)
			} else {
				a.chat.UpdateToolResult(msg.ToolCallID, msg.ToolName, msg.Content)
			}
		case schema.System:
			if msg.Content != "" {
				a.chat.AppendSystem(msg.Content)
			}
		}
	}
	a.chat.ResetFollow()
}

func (a *App) togglePlanMode() {
	switch a.permissionMode() {
	case permission.ModePlan:
		// Transitioning to bypass mode requires confirmation
		a.showBypassConfirm()
		return
	case permission.ModeBypassPermissions:
		a.setPermissionMode(permission.ModeDefault)
	default:
		a.setPermissionMode(permission.ModePlan)
	}
	switch a.permissionMode() {
	case permission.ModePlan:
		a.chat.AppendSystem("plan mode on")
	case permission.ModeBypassPermissions:
		a.chat.AppendSystem("accept all tools on — bypassing permissions")
	default:
		a.chat.AppendSystem("default mode")
	}
}

func (a *App) applyModeString(mode string) {
	mode = strings.TrimSpace(mode)
	a.setPermissionMode(permission.Mode(mode))
}

func (a *App) permissionMode() permission.Mode {
	if a.engine != nil {
		return a.engine.PermissionMode()
	}
	return a.permMode
}

func (a *App) setPermissionMode(mode permission.Mode) {
	a.permMode = mode
	if a.engine != nil {
		a.engine.SetPermissionMode(mode)
	}
}

func (a *App) cwd() string {
	if a.engine != nil {
		if dir := a.engine.GetCWD(); dir != "" {
			return dir
		}
	}
	if dir, err := os.Getwd(); err == nil {
		return dir
	}
	return "."
}

// --- Expand View ---

func (a *App) enterExpandView() {
	content := a.chat.RenderAllExpanded(a.width)
	if strings.TrimSpace(content) == "" {
		return // nothing to expand
	}
	a.expandContent = content
	a.expandLines = strings.Split(a.expandContent, "\n")
	a.expandOffset = 0
	a.expandSearch.Close() // reset any previous search
	a.state = StateExpand
}

func (a *App) handleExpandKey(msg tea.KeyMsg) tea.Cmd {
	// If expand search is active, delegate to it first
	if a.expandSearch.Visible() {
		return a.handleExpandSearchKey(msg)
	}

	maxOffset := len(a.expandLines) - a.height + 2 // +2 for status bar
	if maxOffset < 0 {
		maxOffset = 0
	}
	switch {
	case msg.Type == tea.KeyCtrlF:
		// Open search within expand view
		a.expandSearch.Show()
		a.expandSearch.UpdateMatches(a.expandLines)
		return nil
	case msg.String() == "esc" || msg.Type == tea.KeyCtrlO:
		a.state = StateChat
		return nil
	case msg.String() == "q":
		a.state = StateChat
		return nil
	case msg.String() == "up" || msg.String() == "k":
		a.expandOffset--
		if a.expandOffset < 0 {
			a.expandOffset = 0
		}
		return nil
	case msg.String() == "down" || msg.String() == "j":
		a.expandOffset++
		if a.expandOffset > maxOffset {
			a.expandOffset = maxOffset
		}
		return nil
	case key.Matches(msg, a.keyMap.PageUp):
		a.expandOffset -= a.height - 2
		if a.expandOffset < 0 {
			a.expandOffset = 0
		}
		return nil
	case key.Matches(msg, a.keyMap.PageDown):
		a.expandOffset += a.height - 2
		if a.expandOffset > maxOffset {
			a.expandOffset = maxOffset
		}
		return nil
	case key.Matches(msg, a.keyMap.Home):
		a.expandOffset = 0
		return nil
	case key.Matches(msg, a.keyMap.End):
		a.expandOffset = maxOffset
		return nil
	}
	return nil
}

// handleExpandSearchKey processes key events when the search bar within the
// expand view is active.
func (a *App) handleExpandSearchKey(msg tea.KeyMsg) tea.Cmd {
	prevQuery := a.expandSearch.Query()
	scrollToLine, dismissed, cmd := a.expandSearch.HandleKey(msg)

	if dismissed {
		// Esc closes search bar, not the expand view
		return cmd
	}

	// If query changed, re-run search
	if a.expandSearch.Query() != prevQuery {
		a.expandSearch.UpdateMatches(a.expandLines)
		// Auto-scroll to first match
		if m := a.expandSearch.CurrentMatch(); m != nil {
			a.scrollExpandToLine(m.LineIndex)
		}
	}

	// If navigation produced a scroll target, scroll to it
	if scrollToLine >= 0 {
		a.scrollExpandToLine(scrollToLine)
	}

	return cmd
}

// scrollExpandToLine scrolls the expand view so that the given line is visible,
// preferably centered in the viewport.
func (a *App) scrollExpandToLine(lineIdx int) {
	viewHeight := a.height - 2 // account for status bar and search bar
	if viewHeight < 1 {
		viewHeight = 1
	}
	maxOffset := len(a.expandLines) - viewHeight
	if maxOffset < 0 {
		maxOffset = 0
	}

	// Center the target line in the viewport
	target := lineIdx - viewHeight/2
	if target < 0 {
		target = 0
	}
	if target > maxOffset {
		target = maxOffset
	}
	a.expandOffset = target
}

func (a *App) renderExpandView() string {
	// Reserve space for status bar (1 line) and search bar (1 line if visible)
	reservedLines := 1 // status bar
	searchBar := ""
	if a.expandSearch.Visible() {
		searchBar = a.expandSearch.Render(a.width)
		reservedLines++ // search bar takes 1 line
	}

	viewHeight := a.height - reservedLines
	if viewHeight < 1 {
		viewHeight = 1
	}

	// Slice visible lines
	end := a.expandOffset + viewHeight
	if end > len(a.expandLines) {
		end = len(a.expandLines)
	}
	start := a.expandOffset
	if start > len(a.expandLines) {
		start = len(a.expandLines)
	}

	visible := a.expandLines[start:end]

	// Apply search highlighting to visible lines
	highlighted := make([]string, viewHeight)
	for i, line := range visible {
		if a.expandSearch.Visible() && a.expandSearch.Query() != "" {
			highlighted[i] = a.expandSearch.HighlightLine(line, start+i)
		} else {
			highlighted[i] = line
		}
	}

	content := strings.Join(highlighted, "\n")

	// Status bar
	total := len(a.expandLines)
	pos := ""
	if total > viewHeight {
		maxOff := total - viewHeight
		if maxOff > 0 {
			pct := (a.expandOffset * 100) / maxOff
			pos = fmt.Sprintf(" %d%% ", pct)
		}
	}
	statusHint := "  ↑/↓ scroll • PgUp/PgDn page • Ctrl+F search • Esc exit"
	if a.expandSearch.Visible() {
		statusHint = "  ↑/↓ scroll • PgUp/PgDn page • Esc close search"
	}
	status := a.styles.Subtle.Render(statusHint + pos)

	// Compose: search bar (if visible) + content + status bar
	var parts []string
	if searchBar != "" {
		parts = append(parts, searchBar)
	}
	parts = append(parts, content)
	parts = append(parts, status)

	return strings.Join(parts, "\n")
}

// --- Task Panel ---

func (a *App) enterBackgroundTasks() {
	a.backgroundTasks.Show()
	a.state = StateBackgroundTasks
}

func (a *App) enterTeams() {
	a.teamsPanel.Show()
	a.state = StateTeams
}

func (a *App) enterTaskPanel() {
	a.taskPanelLines = a.buildTaskPanelLines()
	a.taskPanelOffset = 0
	a.state = StateTaskPanel
}

func (a *App) buildTaskPanelLines() []string {
	var lines []string

	lines = append(lines, a.styles.Bold.Render("  Task Panel")+" "+a.styles.Subtle.Render("(ctrl+t to close)"))
	lines = append(lines, "")

	// Pull tasks from engine AppState as the task panel's source of truth.
	// TUI-local activeTasks continue to drive the inline task tree only; the
	// dedicated Ctrl+T panel intentionally remains a read-only AppState view.
	tasks := make([]engine.AppStateTask, 0)
	if a.engine != nil {
		snap := a.engine.AppStateSnapshot()
		for _, id := range sortedTaskIDs(snap.Tasks) {
			tasks = append(tasks, snap.Tasks[id])
		}
	}

	if len(tasks) == 0 {
		lines = append(lines, a.styles.Subtle.Render("  No tasks"))
		return lines
	}

	visible, hidden := boundedTaskPanelTasks(tasks, taskPanelVisibleBudget(a.height), time.Now())
	sections := taskPanelSections(visible)

	if len(sections.active) > 0 {
		lines = append(lines, a.styles.ToolRunning.Render("  ● Active")+" "+a.styles.Subtle.Render(fmt.Sprintf("(%d)", len(sections.active))))
		lines = append(lines, "")
		for _, t := range sections.active {
			lines = append(lines, a.renderTaskPanelEntry(t)...)
		}
	}

	if len(sections.pending) > 0 {
		lines = append(lines, a.styles.Subtle.Render("  ○ Pending")+" "+a.styles.Subtle.Render(fmt.Sprintf("(%d)", len(sections.pending))))
		lines = append(lines, "")
		for _, t := range sections.pending {
			lines = append(lines, a.renderTaskPanelEntry(t)...)
		}
	}

	if len(sections.terminal) > 0 {
		lines = append(lines, a.styles.ToolSuccess.Render("  ✓ Terminal")+" "+a.styles.Subtle.Render(fmt.Sprintf("(%d)", len(sections.terminal))))
		lines = append(lines, "")
		for _, t := range sections.terminal {
			lines = append(lines, a.renderTaskPanelEntry(t)...)
		}
	}
	if summary := hiddenTaskPanelSummary(hidden); summary != "" {
		lines = append(lines, a.styles.Subtle.Render(truncateTaskPanelText("  "+summary, a.layout.width)))
	}

	return lines
}

func (a *App) renderTaskPanelEntry(t engine.AppStateTask) []string {
	var lines []string

	// Status icon
	var icon string
	switch t.Status {
	case "running", "in_progress":
		icon = a.styles.ToolRunning.Render("⠋")
	case "completed":
		icon = a.styles.ToolSuccess.Render("✓")
	case "failed", "aborted", "killed":
		icon = a.styles.ToolError.Render("✗")
	default:
		icon = a.styles.Subtle.Render("○")
	}

	// Subject line
	subject := t.Subject
	if subject == "" {
		subject = t.Description
	}
	if subject == "" {
		subject = t.SourceID
	}
	if t.ActiveForm != "" && (t.Status == "running" || t.Status == "in_progress") {
		subject = t.ActiveForm
	}

	kindLabel := ""
	if t.Kind == engine.AppStateTaskLocalAgent { //nolint:staticcheck
		kindLabel = a.styles.Subtle.Render("[agent] ")
	} else if t.Kind == engine.AppStateTaskLocalTask {
		kindLabel = a.styles.Subtle.Render("[task] ")
	}

	entryWidth := a.taskPanelContentWidth()
	lines = append(lines, truncateTaskPanelText(fmt.Sprintf("    %s %s%s", icon, kindLabel, subject), entryWidth))

	// Progress details
	var details []string
	if t.Owner != "" {
		details = append(details, "owner: "+t.Owner)
	}
	if t.Progress.ToolUses > 0 {
		details = append(details, fmt.Sprintf("%d tools", t.Progress.ToolUses))
	}
	if t.Progress.TotalTokens > 0 {
		details = append(details, humanTokens(t.Progress.TotalTokens))
	}
	if t.Progress.DurationMS > 0 {
		secs := t.Progress.DurationMS / 1000
		details = append(details, fmt.Sprintf("%ds", secs))
	}
	if t.Progress.LastToolName != "" {
		details = append(details, "last: "+t.Progress.LastToolName)
	}

	if len(details) > 0 {
		detail := truncateTaskPanelText("      "+strings.Join(details, " · "), entryWidth)
		lines = append(lines, a.styles.Subtle.Render(detail))
	}
	if t.Progress.Summary != "" {
		summary := truncateTaskPanelText("      "+t.Progress.Summary, entryWidth)
		lines = append(lines, a.styles.Subtle.Render(summary))
	}

	lines = append(lines, "") // blank line between entries
	return lines
}

const taskPanelRecentCompletedTTL = 30 * time.Second

type taskPanelSectionGroups struct {
	active   []engine.AppStateTask
	pending  []engine.AppStateTask
	terminal []engine.AppStateTask
}

func taskPanelVisibleBudget(height int) int {
	if height <= 10 {
		return 0
	}
	budget := height - 14
	if budget < 3 {
		budget = 3
	}
	if budget > 10 {
		budget = 10
	}
	return budget
}

func boundedTaskPanelTasks(tasks []engine.AppStateTask, visibleBudget int, now time.Time) ([]engine.AppStateTask, []engine.AppStateTask) {
	ordered := append([]engine.AppStateTask(nil), tasks...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return compareTaskPanelPriority(ordered[i], ordered[j], now) < 0
	})
	if visibleBudget <= 0 {
		return nil, ordered
	}
	if len(ordered) <= visibleBudget {
		return ordered, nil
	}
	return ordered[:visibleBudget], ordered[visibleBudget:]
}

func compareTaskPanelPriority(a, b engine.AppStateTask, now time.Time) int {
	if pa, pb := taskPanelPriority(a, now), taskPanelPriority(b, now); pa != pb {
		return pa - pb
	}
	return compareAppStateTaskID(a, b)
}

func taskPanelPriority(t engine.AppStateTask, now time.Time) int {
	switch {
	case isActiveTaskPanelStatus(t.Status):
		return 0
	case isPendingTaskPanelStatus(t.Status):
		return 1
	case isRecentCompletedTaskPanelTask(t, now):
		return 2
	case isTerminalTaskPanelStatus(t.Status):
		return 3
	default:
		return 4
	}
}

func taskPanelSections(tasks []engine.AppStateTask) taskPanelSectionGroups {
	var sections taskPanelSectionGroups
	for _, task := range tasks {
		switch {
		case isActiveTaskPanelStatus(task.Status):
			sections.active = append(sections.active, task)
		case isPendingTaskPanelStatus(task.Status):
			sections.pending = append(sections.pending, task)
		default:
			sections.terminal = append(sections.terminal, task)
		}
	}
	return sections
}

func hiddenTaskPanelSummary(tasks []engine.AppStateTask) string {
	if len(tasks) == 0 {
		return ""
	}
	var active, pending, terminal int
	for _, task := range tasks {
		switch {
		case isActiveTaskPanelStatus(task.Status):
			active++
		case isPendingTaskPanelStatus(task.Status):
			pending++
		default:
			terminal++
		}
	}
	parts := make([]string, 0, 3)
	if active > 0 {
		parts = append(parts, fmt.Sprintf("%d in progress", active))
	}
	if pending > 0 {
		parts = append(parts, fmt.Sprintf("%d pending", pending))
	}
	if terminal > 0 {
		parts = append(parts, fmt.Sprintf("%d completed", terminal))
	}
	return "… +" + strings.Join(parts, ", ")
}

func compareAppStateTaskID(a, b engine.AppStateTask) int {
	aID := firstTaskPanelNonEmpty(a.SourceID, a.ID)
	bID := firstTaskPanelNonEmpty(b.SourceID, b.ID)
	if ai, aOK := parseTaskPanelNumericID(aID); aOK {
		if bi, bOK := parseTaskPanelNumericID(bID); bOK {
			if ai < bi {
				return -1
			}
			if ai > bi {
				return 1
			}
		}
	}
	return strings.Compare(aID, bID)
}

func parseTaskPanelNumericID(id string) (int, bool) {
	var value int
	if id == "" {
		return 0, false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return 0, false
		}
		value = value*10 + int(r-'0')
	}
	return value, true
}

func isActiveTaskPanelStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "running", "in_progress":
		return true
	default:
		return false
	}
}

func isPendingTaskPanelStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "", "pending":
		return true
	default:
		return false
	}
}

func isTerminalTaskPanelStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "completed", "failed", "aborted", "killed":
		return true
	default:
		return false
	}
}

func isRecentCompletedTaskPanelTask(t engine.AppStateTask, now time.Time) bool {
	if strings.TrimSpace(t.Status) != "completed" {
		return false
	}
	completedAt := t.CompletedAt
	if completedAt.IsZero() {
		completedAt = t.UpdatedAt
	}
	if completedAt.IsZero() {
		return false
	}
	return now.Sub(completedAt) < taskPanelRecentCompletedTTL
}

func firstTaskPanelNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (a *App) taskPanelContentWidth() int {
	width := a.layout.width
	if width <= 0 {
		width = a.width
	}
	if width <= 0 {
		return 20
	}
	return width
}

func truncateTaskPanelText(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	if max <= 3 {
		return strings.Repeat(".", max)
	}
	runes := []rune(s)
	return string(runes[:max-3]) + "..."
}

func (a *App) handleTaskPanelKey(msg tea.KeyMsg) tea.Cmd {
	maxOffset := len(a.taskPanelLines) - a.height + 2
	if maxOffset < 0 {
		maxOffset = 0
	}
	switch {
	case msg.String() == "esc" || msg.Type == tea.KeyCtrlT || msg.String() == "q":
		a.state = StateChat
		return nil
	case msg.String() == "up" || msg.String() == "k":
		a.taskPanelOffset--
		if a.taskPanelOffset < 0 {
			a.taskPanelOffset = 0
		}
		return nil
	case msg.String() == "down" || msg.String() == "j":
		a.taskPanelOffset++
		if a.taskPanelOffset > maxOffset {
			a.taskPanelOffset = maxOffset
		}
		return nil
	case key.Matches(msg, a.keyMap.PageUp):
		a.taskPanelOffset -= a.height - 2
		if a.taskPanelOffset < 0 {
			a.taskPanelOffset = 0
		}
		return nil
	case key.Matches(msg, a.keyMap.PageDown):
		a.taskPanelOffset += a.height - 2
		if a.taskPanelOffset > maxOffset {
			a.taskPanelOffset = maxOffset
		}
		return nil
	case key.Matches(msg, a.keyMap.Home):
		a.taskPanelOffset = 0
		return nil
	case key.Matches(msg, a.keyMap.End):
		a.taskPanelOffset = maxOffset
		return nil
	case msg.String() == "r":
		// Refresh task panel content
		a.taskPanelLines = a.buildTaskPanelLines()
		return nil
	}
	return nil
}

func (a *App) renderTaskPanel() string {
	// Re-build lines on each render to reflect live progress
	a.taskPanelLines = a.buildTaskPanelLines()

	viewHeight := a.height - 1
	if viewHeight < 1 {
		viewHeight = 1
	}

	end := a.taskPanelOffset + viewHeight
	if end > len(a.taskPanelLines) {
		end = len(a.taskPanelLines)
	}
	start := a.taskPanelOffset
	if start > len(a.taskPanelLines) {
		start = len(a.taskPanelLines)
	}

	visible := a.taskPanelLines[start:end]
	padded := make([]string, viewHeight)
	copy(padded, visible)

	content := strings.Join(padded, "\n")

	// Status bar
	total := len(a.taskPanelLines)
	pos := ""
	if total > viewHeight {
		pct := (a.taskPanelOffset * 100) / (total - viewHeight)
		pos = fmt.Sprintf(" %d%% ", pct)
	}
	status := a.styles.Subtle.Render(
		"  ↑/↓ scroll • r refresh • Esc/ctrl+t/q close" + pos,
	)

	return content + "\n" + status
}

func sortedTaskIDs(tasks map[string]engine.AppStateTask) []string {
	ids := make([]string, 0, len(tasks))
	for id := range tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (a *App) engineMessages() []*schema.Message {
	if a.engine != nil {
		return a.engine.GetMessages()
	}
	return nil
}

type shellResultMsg struct {
	toolID  string
	command string
	result  string
	isError bool
}

// goodbyeMessages matches the reference exit flow.
var goodbyeMessages = []string{"Goodbye!", "See ya!", "Bye!", "Catch you later!"}

func (a *App) renderGoodbye() string {
	msg := goodbyeMessages[time.Now().UnixNano()%int64(len(goodbyeMessages))]
	var sb strings.Builder
	sb.WriteString(msg)
	sb.WriteByte('\n')
	if sid := a.engine.SessionID(); sid != "" {
		hint := fmt.Sprintf("\nResume this session with:\n  eino-agent resume %s\n", sid)
		sb.WriteString(a.styles.Dim.Render(hint))
	}
	return sb.String()
}

// toastDuration is how long a toast notification stays visible.
const toastDuration = 5 * time.Second

// showToast displays a transient notification that auto-clears.
// Uses the notification stack with Info severity.
func (a *App) showToast(msg string) {
	a.notifications.Push(msg, NotifyInfo)
	// Keep legacy fields in sync for any code that reads them directly
	a.toastMsg = msg
	a.toastTime = time.Now()
}

// showNotification adds a notification with a specific severity level.
func (a *App) showNotification(msg string, severity NotificationSeverity) {
	a.notifications.Push(msg, severity)
	a.toastMsg = msg
	a.toastTime = time.Now()
}

// activeToast returns the current toast message if still within duration, else "".
// Reads from the notification stack for compatibility.
func (a *App) activeToast() string {
	if ns := a.notifications.RenderSingleLine(a.styles, a.width-10); ns != "" {
		return ns
	}
	// Legacy fallback
	if a.toastMsg == "" {
		return ""
	}
	if time.Since(a.toastTime) > toastDuration {
		a.toastMsg = ""
		return ""
	}
	return a.toastMsg
}

// ShowNotification adds a notification to the TUI stack (exported for external wiring).
func (a *App) ShowNotification(msg string, severity NotificationSeverity) {
	a.notifications.Push(msg, severity)
}

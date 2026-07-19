package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/notify"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/engine/queue"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/internal/tui"
	"github.com/abietic/yhc/internal/tui/terminalcap"
	"github.com/abietic/yhc/tools"
)

var (
	providerFlag       string
	modelFlag          string
	apiKeyFlag         string
	baseURLFlag        string
	fallbackModelFlag  string
	providerPreflight  bool
	yoloFlag           bool
	permissionModeFlag string
	maxTurnsFlag       int
	maxTurnsFlagSet    bool
	toolsFlag          []string
	toolsFlagSet       bool
	printFlag          bool
	plainFlag          bool
	mouseFlag          bool
	resumeFlag         string
)

var rootCmd = &cobra.Command{
	Use:   "eino-agent [prompt]",
	Short: "Eino Agent — AI coding assistant",
	Long:  "An AI coding assistant with access to tools. Starts an interactive TUI by default, use -p for headless mode.",
	Args:  cobra.MaximumNArgs(1),
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		maxTurnsFlagSet = cmd.Flags().Changed("max-turns")
		toolsFlagSet = cmd.Flags().Changed("tools")
	},
	RunE: runRoot,
}

var resumeCmd = &cobra.Command{
	Use:   "resume <session-id>",
	Short: "Resume a previous session",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		resumeFlag = args[0]
		return runTUI(cmd.Context())
	},
}

func init() {
	// Persistent flags (inherited by subcommands like "serve acp")
	rootCmd.PersistentFlags().StringVar(&providerFlag, "provider", "", "Model provider (anthropic/claude, openai, google/gemini, deepseek, qwen, ark)")
	rootCmd.PersistentFlags().StringVar(&modelFlag, "model", "", "Model name")
	rootCmd.PersistentFlags().StringVar(&apiKeyFlag, "api-key", "", "API key")
	rootCmd.PersistentFlags().StringVar(&baseURLFlag, "base-url", "", "Model provider base URL")
	rootCmd.PersistentFlags().StringVar(&fallbackModelFlag, "fallback-model", "", "Fallback model used after bounded overload retries")
	rootCmd.PersistentFlags().BoolVar(&providerPreflight, "provider-preflight", false, "Check provider connectivity and credentials during startup")
	rootCmd.PersistentFlags().BoolVarP(&yoloFlag, "yolo", "y", false, "Bypass all permission checks")
	rootCmd.PersistentFlags().StringVar(&permissionModeFlag, "permission-mode", "", "Permission mode (default, plan, acceptEdits, bypassPermissions)")
	rootCmd.PersistentFlags().IntVar(&maxTurnsFlag, "max-turns", 0, "Max conversation turns (0 = unlimited)")
	rootCmd.PersistentFlags().StringSliceVar(&toolsFlag, "tools", nil, "Available built-in tools: empty disables all, default enables all, or provide a comma-separated list")

	// Root-only flags
	rootCmd.Flags().BoolVarP(&printFlag, "print", "p", false, "Headless mode: process prompt and exit")
	rootCmd.Flags().BoolVar(&plainFlag, "plain", false, "Plain text REPL (no TUI)")
	rootCmd.PersistentFlags().BoolVar(&mouseFlag, "mouse", true, "Enable mouse tracking for scroll (use Shift+drag for text selection, EINO_AGENT_DISABLE_MOUSE=1 to disable)")
	rootCmd.Flags().StringVar(&resumeFlag, "resume", "", "Resume a previous session by ID")

	rootCmd.AddCommand(serveCmd)
	rootCmd.AddCommand(resumeCmd)
}

// Execute runs the root command.
func Execute() error {
	return rootCmd.Execute()
}

func runRoot(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()

	if printFlag {
		prompt := ""
		if len(args) > 0 {
			prompt = args[0]
		}
		return runHeadless(ctx, prompt)
	}
	if plainFlag {
		return runPlainREPL(ctx)
	}
	return runTUI(ctx)
}

func runTUI(ctx context.Context) error {
	// Save terminal state for panic recovery
	termState := tui.SaveTerminalState()
	defer tui.PanicRecovery(termState)

	engineCfg, provCfg, appCfg, err := buildEngineConfig(ctx)
	if err != nil {
		return err
	}
	engineCfg.EnableLongSessionServices = true
	engineCfg.CommandEntrypoint = commands.EntrypointTUI
	terminalCaps := terminalcap.Current(mouseFlag)
	focusState := terminalcap.NewFocusState(terminalCaps.FocusReporting)
	if engineCfg.NotifyManager != nil {
		engineCfg.NotifyManager.SetExternalPolicy(focusState.ExternalNotificationsAllowed)
	}

	app := tui.New(tui.Config{
		Model:         string(provCfg.Provider) + ":" + provCfg.Model,
		Theme:         appCfg.Theme,
		Fullscreen:    true,
		MouseEnabled:  terminalCaps.Mouse,
		ReducedMotion: appCfg.ReducedMotion || envFlagEnabled("EINO_AGENT_REDUCED_MOTION") || envFlagEnabled("EINO_AGENT_ACCESSIBILITY"),
		TerminalCaps:  &terminalCaps,
		FocusState:    focusState,
	})

	engineCfg.PermissionPrompt = app.MakePermissionPromptFn()
	engineCfg.RepeatedToolCallPrompt = app.MakeRepeatedToolCallPromptFn()
	eng := engine.NewQueryEngine(engineCfg)
	defer eng.Close()
	defer printResumeHint(os.Stderr, eng)

	if err := resumeConfiguredSession(ctx, eng); err != nil {
		return err
	}

	app.SetEngine(eng)

	// Wire TUI notification handler into engine NotifyManager.
	if engineCfg.NotifyManager != nil {
		engineCfg.NotifyManager.AddHandler(&tuiNotifyAdapter{app: app})
	}

	terminalOutput, err := tui.NewTerminalOutput(os.Stdout)
	if err != nil {
		return err
	}
	defer terminalOutput.Close() //nolint:errcheck

	options := append(
		tuiProgramOptions(terminalCaps),
		tea.WithOutput(terminalOutput),
	)
	p := tea.NewProgram(app, options...)
	app.SetProgram(p)

	return runTUIProgram(p, terminalOutput, termState.Restore)
}

// tuiProgramOptions configures terminal ownership from one capability snapshot.
// Shift+drag remains available for native selection in most mouse-capable terminals.
func tuiProgramOptions(caps terminalcap.Capabilities) []tea.ProgramOption {
	options := []tea.ProgramOption{tea.WithAltScreen()}
	if caps.Mouse {
		options = append(options, tea.WithMouseCellMotion())
	}
	return options
}

func runTUIProgram(
	program *tea.Program,
	output *tui.TerminalOutput,
	restore func(),
) error {
	monitorDone := make(chan struct{})
	monitorExited := make(chan struct{})
	go func() {
		defer close(monitorExited)
		select {
		case <-output.Failed():
			program.Kill()
		case <-monitorDone:
		}
	}()

	_, runErr := program.Run()
	close(monitorDone)
	<-monitorExited

	outputErr := output.Close()
	if outputErr != nil {
		if output.Stopped() && restore != nil {
			restore()
		}
		terminalErr := fmt.Errorf("terminal output failed: %w", outputErr)
		if runErr != nil && !errors.Is(runErr, tea.ErrProgramKilled) {
			return errors.Join(fmt.Errorf("TUI error: %w", runErr), terminalErr)
		}
		return terminalErr
	}
	if runErr != nil {
		return fmt.Errorf("TUI error: %w", runErr)
	}
	return nil
}

func envFlagEnabled(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func runPlainREPL(ctx context.Context) error {
	engineCfg, provCfg, _, err := buildEngineConfig(ctx)
	if err != nil {
		return err
	}
	engineCfg.EnableLongSessionServices = true
	engineCfg.CommandEntrypoint = commands.EntrypointPlain

	stdinReader := bufio.NewReader(os.Stdin)
	engineCfg.PermissionPrompt = makePlainPermissionPrompt(stdinReader, os.Stdout)

	eng := engine.NewQueryEngine(engineCfg)
	defer eng.Close()
	defer printResumeHint(os.Stderr, eng)
	if err := resumeConfiguredSession(ctx, eng); err != nil {
		return err
	}

	cmdRegistry := eng.GetCommandRegistry()

	fmt.Printf("Model: %s:%s\n", provCfg.Provider, provCfg.Model)
	fmt.Println("Type a prompt or /exit")

	for {
		fmt.Print("> ")
		line, readErr := stdinReader.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return fmt.Errorf("read plain REPL input: %w", readErr)
		}
		if len(line) == 0 && readErr == io.EOF {
			break
		}
		input := strings.TrimSpace(line)
		if input == "/exit" || input == "/quit" || input == "exit" {
			fmt.Println("Goodbye.")
			break
		}
		if input == "" {
			continue
		}

		// Slash command dispatch
		if commands.IsCommand(input) {
			if plainCommandRunsThroughEngine(cmdRegistry, input) {
				output, err := runPlainEngineCommand(ctx, eng, input)
				if err != nil {
					fmt.Printf("Command error: %v\n", err)
				} else if output != "" {
					fmt.Println(output)
				}
				continue
			}
			cmdCtx := &commands.CommandContext{
				SessionID: eng.SessionID(),
				CWD:       mustCwd(),
				Model:     provCfg.Model,
				Messages:  eng.GetMessages(),
				Engine:    eng,
			}
			result, err := cmdRegistry.Dispatch(ctx, commands.EntrypointPlain, cmdCtx, input)
			if err != nil {
				fmt.Printf("Command error: %v\n", err)
				continue
			}
			if result == nil {
				continue
			}
			if result.Output != "" {
				fmt.Println(result.Output)
			}
			action := plainREPLHandleAction(ctx, eng, result)
			if action == "quit" {
				return nil
			}
			if action == "prompt" {
				input = result.Output
				// Fall through to engine submission below
			} else {
				continue
			}
		}

		events, _ := eng.SubmitMessage(ctx, input)
		for evt := range events {
			switch evt.Type {
			case engine.EventAssistant:
				if evt.AssistantMessage != nil {
					fmt.Print(evt.AssistantMessage.Content)
				} else if evt.Message != nil {
					fmt.Print(evt.Message.Content)
				}
			case engine.EventToolResult:
				if evt.ToolResultMessage != nil {
					name := evt.ToolResultMessage.ToolName
					if name == "" {
						name = "tool"
					}
					content := evt.ToolResultMessage.Content
					if len(content) > 200 {
						content = content[:200] + "..."
					}
					fmt.Printf("\n[%s] %s\n", name, content)
				} else if evt.Message != nil {
					content := evt.Message.Content
					if len(content) > 200 {
						content = content[:200] + "..."
					}
					fmt.Printf("\n[tool] %s\n", content)
				}
			case engine.EventCompactBoundary:
				fmt.Print("\n[compacting context...]\n")
			case engine.EventMaxTurnsReached:
				fmt.Fprintf(os.Stderr, "\n[max turns reached]\n")
			case engine.EventTerminal:
				if evt.TerminalInfo != nil && evt.TerminalInfo.Reason != "" {
					fmt.Fprintf(os.Stderr, "\n[session ended: %s]\n", evt.TerminalInfo.Reason)
				}
			default:
				// Skip other events
			}
		}
		fmt.Println()
	}
	return nil
}

func plainCommandRunsThroughEngine(registry *commands.Registry, input string) bool {
	if registry == nil {
		return false
	}
	name, _ := commands.ParseCommandInput(input)
	cmd := registry.Get(name)
	if cmd == nil {
		return false
	}
	return cmd.Name == "clear" || cmd.Name == "compact"
}

func runPlainEngineCommand(
	ctx context.Context,
	eng *engine.QueryEngine,
	input string,
) (string, error) {
	events, _ := eng.SubmitMessage(ctx, input)
	var output string
	for event := range events {
		if event.Type != engine.EventTerminal {
			continue
		}
		if event.Message != nil {
			output = event.Message.Content
		}
		if event.TerminalInfo != nil && event.TerminalInfo.Err != nil {
			return output, event.TerminalInfo.Err
		}
	}
	return output, nil
}

func makePlainPermissionPrompt(reader *bufio.Reader, writer io.Writer) engine.PermissionPromptFn {
	promptGate := make(chan struct{}, 1)
	promptGate <- struct{}{}
	return func(ctx context.Context, request engine.PermissionPromptRequest) engine.PermissionInteractionResult {
		if ctx == nil {
			ctx = context.Background()
		}
		select {
		case <-ctx.Done():
			return plainPermissionContextResult(ctx)
		case <-promptGate:
		}
		defer func() { promptGate <- struct{}{} }()
		if ctx.Err() != nil {
			return plainPermissionContextResult(ctx)
		}
		if request.PlanApproval != nil {
			return readPlainPlanApproval(reader, writer, request.PlanApproval)
		}

		desc := request.ToolName
		if command, ok := request.Input["command"].(string); ok && command != "" {
			desc += ": " + command
		}
		fmt.Fprintf(writer, "Allow %s? [y] once / [s] session / [a] always / [n] deny: ", desc)
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return engine.PermissionInteractionResult{Decision: engine.PermissionDeny, Message: err.Error()}
		}

		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes", "once":
			return engine.PermissionInteractionResult{Decision: engine.PermissionAllowOnce}
		case "s", "session":
			return engine.PermissionInteractionResult{Decision: engine.PermissionAllowSession}
		case "a", "always":
			return engine.PermissionInteractionResult{Decision: engine.PermissionAllowAlways}
		default:
			return engine.PermissionInteractionResult{Decision: engine.PermissionDeny, Message: "user denied permission"}
		}
	}
}

func readPlainPlanApproval(
	reader *bufio.Reader,
	writer io.Writer,
	request *engine.PlanApprovalRequest,
) engine.PermissionInteractionResult {
	fmt.Fprintf(
		writer,
		"Approve plan revision %d (%s)? [m] manual edits / [e] auto-accept edits / [b] bypass permissions / [n] keep planning: ",
		request.PlanRevision,
		request.PlanFileIdentity,
	)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return engine.PermissionInteractionResult{
			Decision: engine.PermissionDeny,
			Message:  err.Error(),
			PlanApproval: &engine.PlanApprovalDecision{
				RequestID:    request.RequestID,
				PlanRevision: request.PlanRevision,
				TargetMode:   permission.ModePlan,
			},
		}
	}

	decision := &engine.PlanApprovalDecision{
		RequestID:    request.RequestID,
		PlanRevision: request.PlanRevision,
		TargetMode:   permission.ModePlan,
	}
	result := engine.PermissionInteractionResult{
		Decision:     engine.PermissionDeny,
		Message:      "User rejected the plan.",
		PlanApproval: decision,
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "m", "manual":
		decision.Approved = true
		decision.Confirmed = true
		decision.TargetMode = permission.ModeDefault
		result.Decision = engine.PermissionAllowOnce
		result.Message = ""
	case "e", "edits", "acceptedits":
		decision.Approved = true
		decision.Confirmed = true
		decision.TargetMode = permission.ModeAcceptEdits
		result.Decision = engine.PermissionAllowOnce
		result.Message = ""
	case "b", "bypass":
		decision.Approved = true
		decision.Confirmed = true
		decision.TargetMode = permission.ModeBypassPermissions
		result.Decision = engine.PermissionAllowOnce
		result.Message = ""
	}
	return result
}

func plainPermissionContextResult(ctx context.Context) engine.PermissionInteractionResult {
	if ctx != nil && ctx.Err() == context.DeadlineExceeded {
		return engine.PermissionInteractionResult{
			Decision: engine.PermissionTimedOut,
			Message:  "permission request timed out",
		}
	}
	return engine.PermissionInteractionResult{
		Decision: engine.PermissionCancelled,
		Message:  "permission request cancelled",
	}
}

// plainREPLHandleAction processes a command action result in the plain REPL.
// Returns "quit" to exit, "prompt" to feed result.Output as a prompt, or "" to continue.
func plainREPLHandleAction(ctx context.Context, eng *engine.QueryEngine, result *commands.CommandResult) string {
	switch result.Action {
	case commands.ActionQuit:
		return "quit"
	case commands.ActionPrompt:
		return "prompt"
	case commands.ActionPlanMode:
		enable, _ := result.Data["enable"].(bool)
		targetMode := permission.ModeDefault
		if enable {
			targetMode = permission.ModePlan
		}
		if err := eng.SetPermissionMode(targetMode); err != nil {
			fmt.Printf("Mode change failed: %v\n", err)
			return ""
		}
		if desc, ok := result.Data["description"].(string); ok && desc != "" {
			result.Output = desc
			return "prompt"
		}
	case commands.ActionSetEffort:
		if level, ok := result.Data["level"].(string); ok {
			if tb := eng.GetTokenBudget(); tb != nil {
				tb.SetBudgetLevel(level)
			}
			fmt.Printf("Effort level set to: %s\n", level)
		}
	case commands.ActionChangeModel:
		if newModel, ok := result.Data["model"].(string); ok && newModel != "" {
			eng.SetModel(newModel)
			fmt.Printf("Model changed to: %s\n", newModel)
		}
	case commands.ActionChangeMode:
		if mode, ok := result.Data["mode"].(string); ok {
			if err := eng.SetPermissionMode(
				permission.Mode(mode),
			); err != nil {
				fmt.Printf("Mode change failed: %v\n", err)
				return ""
			}
			fmt.Printf("Permission mode: %s\n", mode)
		}
	case commands.ActionExport:
		fmt.Printf("Session ID: %s\n", eng.SessionID())
		fmt.Println("Export available via: eino-agent resume " + eng.SessionID())
	case commands.ActionSetFastMode:
		enabled, _ := result.Data["enabled"].(bool)
		if enabled {
			fmt.Println("Fast mode enabled.")
		} else {
			fmt.Println("Fast mode disabled.")
		}
	case commands.ActionResume:
		sessionID, _ := result.Data["session_id"].(string)
		if sessionID != "" {
			resumed, err := eng.ResumeSession(ctx, sessionID)
			if err != nil {
				fmt.Printf("Resume failed: %v\n", err)
			} else {
				fmt.Printf("Resumed session %s (%d messages)\n", resumed.SessionID, len(resumed.Messages))
			}
		} else {
			sessions, _ := eng.ListResumableSessions(10)
			if len(sessions) == 0 {
				fmt.Println("No sessions to resume.")
			} else {
				fmt.Println("Recent sessions:")
				for _, s := range sessions {
					fmt.Printf("  %s  %s\n", s.SessionID, s.Summary)
				}
				fmt.Println("Use: /resume <session-id>")
			}
		}
	case commands.ActionBranch:
		fmt.Println("Branch created.")
	case commands.ActionFork:
		sessionID := plainForkSessionID(result)
		if sessionID != "" {
			if _, err := eng.ResumeSession(ctx, sessionID); err != nil {
				fmt.Printf("Fork resume failed: %v\n", err)
			} else {
				fmt.Println("Forked and resumed new branch.")
			}
		}
	case commands.ActionAddDir:
		if dir, ok := result.Data["path"].(string); ok && dir != "" {
			eng.AddWorkingDirectory(dir)
			fmt.Printf("Added working directory: %s\n", dir)
		}
	case commands.ActionToggleVim, commands.ActionChangeTheme, commands.ActionTagSession,
		commands.ActionBypassMode, commands.ActionAgentCreate, commands.ActionAgentEdit:
		fmt.Println("This command requires the TUI. Run without --plain.")
	case commands.ActionLogout:
		fmt.Println("Logout: clear your API key from the environment or config file.")
	}
	return ""
}

func plainForkSessionID(result *commands.CommandResult) string {
	if result == nil || result.Data == nil {
		return ""
	}
	sessionID, _ := result.Data["new_session_id"].(string)
	return sessionID
}

// --- Helpers ---

func resolveProviderInput(appConfig *config.Config) provider.ResolveInput {
	input := provider.ResolveInput{
		Explicit: provider.Config{
			Provider: provider.Provider(providerFlag),
			Model:    modelFlag,
			APIKey:   apiKeyFlag,
			BaseURL:  baseURLFlag,
		},
	}
	if appConfig != nil {
		input.Configured = provider.Config{
			Provider:     provider.Provider(appConfig.Provider),
			Model:        appConfig.Model,
			BaseURL:      appConfig.APIBaseURL,
			ModelAliases: appConfig.ModelAliases,
		}
	}
	return input
}

func resolveFallbackModel(appConfig *config.Config) string {
	if value := strings.TrimSpace(fallbackModelFlag); value != "" {
		return value
	}
	if value := strings.TrimSpace(os.Getenv("PROV_FALLBACK_MODEL")); value != "" {
		return value
	}
	if appConfig != nil {
		return strings.TrimSpace(appConfig.FallbackModel)
	}
	return ""
}

func resolvePermissionMode(appConfig *config.Config) permission.Mode {
	if yoloFlag {
		return permission.ModeBypassPermissions
	}
	if permissionModeFlag != "" {
		return permission.Mode(permissionModeFlag)
	}
	if appConfig != nil && appConfig.PermissionMode != "" {
		return permission.Mode(appConfig.PermissionMode)
	}
	return permission.ModeDefault
}

func resolveMaxTurns(appConfig *config.Config) int {
	if maxTurnsFlag != 0 || maxTurnsFlagSet {
		return maxTurnsFlag
	}
	if value := os.Getenv("CLAUDE_MAX_TURNS"); value != "" {
		maxTurns, err := strconv.Atoi(value)
		if err != nil {
			return -1
		}
		return maxTurns
	}
	if appConfig != nil {
		return appConfig.MaxTurns
	}
	return 0
}

func buildEngineConfig(ctx context.Context) (engine.QueryEngineConfig, provider.ResolvedConfig, *config.Config, error) {
	cwd := mustCwd()

	appConfig, err := config.LoadEffectiveConfig(cwd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to load config: %v\n", err)
		appConfig = config.DefaultConfig()
	}
	maxTurns := resolveMaxTurns(appConfig)
	if maxTurns < 0 {
		return engine.QueryEngineConfig{}, provider.ResolvedConfig{}, appConfig, fmt.Errorf("max turns must be zero (unlimited) or positive")
	}

	runtime, err := provider.NewRuntime(ctx, provider.RuntimeOptions{
		Resolution: resolveProviderInput(appConfig),
		Preflight:  providerPreflight || envFlagEnabled("EINO_AGENT_PROVIDER_PREFLIGHT"),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Model init error: %v\n", err)
		fmt.Fprintf(os.Stderr, "\nSupported providers: anthropic/claude, openai, google/gemini, deepseek, qwen, ark\n")
		fmt.Fprintf(os.Stderr, "Set provider-specific variables or PROV, PROV_API_KEY, PROV_MODEL; flags have highest priority\n")
		return engine.QueryEngineConfig{}, provider.ResolvedConfig{}, appConfig, err
	}
	provCfg := runtime.Main
	chatModel := runtime.ChatModel
	fallbackModel := resolveFallbackModel(appConfig)
	if fallbackModel != "" {
		fallbackConfig, prepareErr := runtime.PrepareModel(ctx, fallbackModel)
		if prepareErr != nil {
			return engine.QueryEngineConfig{}, provCfg, appConfig, fmt.Errorf("fallback model %q: %w", fallbackModel, prepareErr)
		}
		if fallbackConfig.Provider == provCfg.Provider && fallbackConfig.Model == provCfg.Model {
			return engine.QueryEngineConfig{}, provCfg, appConfig, fmt.Errorf("fallback model cannot resolve to the same provider and model as the main model")
		}
	}

	reg := tools.NewRegistry()
	tools.RegisterDefaults(reg)
	var toolSelection *tools.ToolSelection
	if toolsFlagSet {
		parsed := tools.ParseToolSelection(toolsFlag)
		toolSelection = &parsed
	}

	permMode := resolvePermissionMode(appConfig)

	systemPrompt := "You are a helpful AI assistant with access to tools. Use the available tools to accomplish tasks. When a tool would help answer a question or complete a task, call it directly rather than describing what you would do."
	if appConfig.CustomSystemPrompt != "" {
		systemPrompt = appConfig.CustomSystemPrompt
	}

	hookExec := hooks.NewExecutor()
	queueMgr := queue.NewManager()

	// Create notification manager with default handlers.
	notifyMgr := notify.NewNotificationManager()
	notifyMgr.AddHandler(&notify.TerminalBellHandler{})
	notifyMgr.AddHandler(&notify.OSNotifyHandler{})

	engineCfg := engine.QueryEngineConfig{
		CWD:                    cwd,
		CustomSystemPrompt:     systemPrompt,
		MaxTurns:               maxTurns,
		ChatModel:              chatModel,
		ToolRegistry:           reg,
		ToolSelection:          toolSelection,
		SimpleTools:            envFlagEnabled("EINO_AGENT_SIMPLE"),
		MemoryProjectRoot:      cwd,
		EnablePersistentMemory: !envFlagEnabled("EINO_AGENT_SIMPLE"),
		Model:                  provCfg.Model,
		FallbackModel:          fallbackModel,
		PermissionMode:         permMode,
		HookExecutor:           hookExec,
		QueueManager:           queueMgr,
		NotifyManager:          notifyMgr,
		WebFetchModel:          chatModel,
		SessionCatalogPath:     session.DefaultCatalogPath(),
	}

	return engineCfg, provCfg, appConfig, nil
}

func resumeConfiguredSession(ctx context.Context, eng *engine.QueryEngine) error {
	if resumeFlag == "" {
		return nil
	}
	resumed, err := eng.ResumeSession(ctx, resumeFlag)
	if err != nil {
		return fmt.Errorf("resume session %s: %w", resumeFlag, err)
	}
	fmt.Fprintf(os.Stderr, "Resumed session %s (%d messages)\n", resumed.SessionID, len(resumed.Messages))
	return nil
}

func printResumeHint(w io.Writer, eng *engine.QueryEngine) {
	if w == nil || eng == nil || eng.SessionID() == "" {
		return
	}
	_, _ = fmt.Fprintf(w, "\nResume this session with:\n  eino-agent resume %s\n", eng.SessionID())
}

func mustCwd() string {
	d, err := os.Getwd()
	if err != nil {
		return "/tmp"
	}
	return d
}

// tuiNotifyAdapter bridges engine/notify.NotificationHandler to the TUI App.
type tuiNotifyAdapter struct {
	app *tui.App
}

func (a *tuiNotifyAdapter) IsSupported() bool { return true }

func (a *tuiNotifyAdapter) Notify(_ context.Context, n *notify.Notification) error {
	if a.app == nil || n == nil {
		return nil
	}
	var sev tui.NotificationSeverity
	switch {
	case n.Type == notify.NotificationError:
		sev = tui.NotifyError
	case n.Type == notify.NotificationCompletion:
		sev = tui.NotifySuccess
	case n.Urgent:
		sev = tui.NotifyWarning
	default:
		sev = tui.NotifyInfo
	}
	msg := n.Title
	if n.Body != "" {
		msg += ": " + n.Body
	}
	a.app.ShowNotification(msg, sev)
	return nil
}

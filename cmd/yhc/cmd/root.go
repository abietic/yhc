//go:build !desktop_slim

package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/notify"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/internal/identity"
	"github.com/abietic/yhc/internal/tui"
	"github.com/abietic/yhc/internal/tui/terminalcap"
)

type rootOptions struct {
	runtime      runtimeFlags
	print        bool
	plain        bool
	mouse        bool
	resume       string
	outputFormat string
}

func newRootCommand() *cobra.Command {
	options := &rootOptions{mouse: true, outputFormat: string(outputFormatText)}
	root := &cobra.Command{
		Use:               identity.CommandName,
		Short:             identity.ProductLongName + ", an AI coding assistant",
		Long:              "Starts an interactive coding assistant. To pass a prompt on the command line, use " + identity.CommandName + " exec [prompt] or " + identity.CommandName + " -p [prompt].",
		Args:              maximumNArgs(1),
		SilenceErrors:     true,
		PersistentPreRunE: bindPluginProfile,
		SilenceUsage:      true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRoot(cmd, args, options)
		},
	}
	bindRuntimeFlags(root.Flags(), &options.runtime)
	root.Flags().BoolVarP(&options.print, "print", "p", false, "Compatibility headless mode; prefer the exec subcommand")
	root.Flags().BoolVar(&options.plain, "plain", false, "Plain text REPL (no TUI)")
	root.Flags().BoolVar(&options.mouse, "mouse", true, "Enable mouse scroll and in-app selection (Shift+drag uses terminal selection; YHC_DISABLE_MOUSE=1 disables tracking, with EINO_AGENT_DISABLE_MOUSE kept as an alias)")
	root.Flags().StringVar(&options.resume, "resume", "", "Resume a previous session by ID")
	root.Flags().StringVar(&options.outputFormat, "output-format", string(outputFormatText), "Headless output format (text, json, or jsonl)")

	sessionsCommand := newSessionsCommand()
	configCommand := newConfigCommand()
	doctorCommand := newDoctorCommand()
	mcpCommand := newMCPInspectionCommand()
	pluginsCommand := newPluginsCommand()
	permissionReviewAuditCommand := newPermissionReviewAuditCommand()
	root.AddCommand(
		newExecCommand(),
		newUsageCommand(),
		newGoalCommand(),
		newMigrateStateCommand(),
		newServeCommand(),
		newResumeCommand(),
		sessionsCommand,
		configCommand,
		doctorCommand,
		mcpCommand,
		pluginsCommand,
		permissionReviewAuditCommand,
		newVersionCommand(),
		newCompletionCommand(root),
	)
	installFlagErrorHandlers(root)
	installSessionFlagErrorHandlers(sessionsCommand)
	installInspectionFlagErrorHandlers(configCommand, "config")
	installInspectionFlagErrorHandlers(doctorCommand, "doctor")
	installInspectionFlagErrorHandlers(mcpCommand, "mcp")
	installInspectionFlagErrorHandlers(pluginsCommand, "plugins")
	return root
}

func newResumeCommand() *cobra.Command {
	flags := &runtimeFlags{}
	mouse := true
	confirmLegacyStopped := false
	command := &cobra.Command{
		Use:   "resume <session-id>",
		Short: "Resume a previous session in the configured terminal interface",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			flags.captureExplicit(cmd)
			return runInteractiveTerminal(
				cmd.Context(),
				*flags,
				mouse,
				args[0],
				confirmLegacyStopped,
			)
		},
	}
	bindRuntimeFlags(command.Flags(), flags)
	command.Flags().BoolVar(&mouse, "mouse", true, "Enable mouse tracking for scroll")
	command.Flags().BoolVar(
		&confirmLegacyStopped,
		"confirm-legacy-stopped",
		false,
		"Attest that the archived legacy producer has stopped before importing its session bundle",
	)
	return command
}

func runRoot(cmd *cobra.Command, args []string, options *rootOptions) error {
	ctx := cmd.Context()
	options.runtime.captureExplicit(cmd)

	if options.print && options.plain {
		return usageErrorf("--print and --plain cannot be used together")
	}
	if len(args) > 0 && !options.print {
		return usageErrorf("a positional prompt requires --print or the exec subcommand")
	}
	if options.print {
		prompt := ""
		if len(args) > 0 {
			prompt = args[0]
		}
		return runHeadless(ctx, prompt, headlessOptions{
			Runtime:      options.runtime,
			Resume:       options.resume,
			OutputFormat: options.outputFormat,
			Stdin:        cmd.InOrStdin(),
			Stdout:       cmd.OutOrStdout(),
			Stderr:       cmd.ErrOrStderr(),
		})
	}
	if options.plain {
		if options.outputFormat != string(outputFormatText) {
			return usageErrorf("--output-format is available only with --print or exec")
		}
		return runPlainREPL(ctx, options.runtime, options.resume, false)
	}
	if options.outputFormat != string(outputFormatText) {
		return usageErrorf("--output-format is available only with --print or exec")
	}
	return runInteractiveTerminal(ctx, options.runtime, options.mouse, options.resume, false)
}

func runInteractiveTerminal(ctx context.Context, flags runtimeFlags, mouse bool, resumeID string, confirmLegacyStopped bool) error {
	app := flags.profile.TUIApplication()
	switch app.Driver {
	case plugins.TerminalDriverBubbleTea:
		return runTUI(ctx, flags, mouse, resumeID, confirmLegacyStopped, app.WrapModel)
	case plugins.TerminalDriverPlain:
		return runPlainREPL(ctx, flags, resumeID, confirmLegacyStopped)
	default:
		return fmt.Errorf("unsupported terminal application driver %q", app.Driver)
	}
}

func runTUI(
	ctx context.Context,
	flags runtimeFlags,
	mouse bool,
	resumeID string,
	confirmLegacyStopped bool,
	wrapModel func(tea.Model) tea.Model,
) error {
	resumeSource, err := prepareConfiguredSessionResume(
		ctx,
		flags.profile,
		resumeID,
		confirmLegacyStopped,
	)
	if err != nil {
		return err
	}
	// Save terminal state for panic recovery
	termState := tui.SaveTerminalState()
	defer tui.PanicRecovery(termState)

	engineCfg, provCfg, appCfg, err := buildEngineConfig(ctx, flags, os.Stderr)
	if err != nil {
		return err
	}
	engineCfg.EnableLongSessionServices = true
	engineCfg.EnablePromptSuggestions = appCfg.PromptSuggestions == nil ||
		*appCfg.PromptSuggestions
	engineCfg.CommandEntrypoint = commands.EntrypointTUI
	terminalCaps := terminalcap.Current(mouse)
	focusState := terminalcap.NewFocusState(terminalCaps.FocusReporting)
	if engineCfg.NotifyManager != nil {
		engineCfg.NotifyManager.SetExternalPolicy(focusState.ExternalNotificationsAllowed)
	}

	app := tui.New(tui.Config{
		Model:         string(provCfg.Provider) + ":" + provCfg.Model,
		Theme:         appCfg.Theme,
		Fullscreen:    true,
		MouseEnabled:  terminalCaps.Mouse,
		ReducedMotion: appCfg.ReducedMotion || envFlagEnabled(identity.RuntimeEnvReducedMotion) || envFlagEnabled(identity.RuntimeEnvAccessibility),
		TerminalCaps:  &terminalCaps,
		FocusState:    focusState,
	})
	defer app.CancelContextCapture()

	engineCfg.PermissionPrompt = app.MakePermissionPromptFn()
	engineCfg.RepeatedToolCallPrompt = app.MakeRepeatedToolCallPromptFn()
	eng, err := engine.OpenQueryEngine(engineCfg)
	if err != nil {
		return err
	}
	emitExecutionContainmentStartupDiagnostic(os.Stderr, eng)
	defer eng.Close()

	if err := resumeConfiguredSession(ctx, eng, resumeSource, os.Stderr); err != nil {
		return err
	}
	defer printResumeHint(os.Stderr, eng)

	app.SetEngine(eng)

	var model tea.Model = app
	if wrapModel != nil {
		model = wrapModel(app)
		if model == nil {
			return errors.New("configured terminal application returned a nil model")
		}
	}

	terminalOutput, err := tui.NewTerminalOutput(os.Stdout)
	if err != nil {
		return err
	}
	defer terminalOutput.Close() //nolint:errcheck
	app.SetClipboardService(tui.NewClipboardService(ctx, terminalOutput))

	options := []tea.ProgramOption{
		tea.WithContext(ctx),
		tea.WithOutput(tuiProgramOutput{Writer: terminalOutput, terminal: os.Stdout}),
	}
	p := tea.NewProgram(model, options...)
	app.SetProgram(p)

	var notificationAdapter *tuiNotifyAdapter
	stopNotifications := func() {}
	if engineCfg.NotifyManager != nil {
		notificationAdapter = newTUINotifyAdapter(p.Send)
		engineCfg.NotifyManager.AddHandler(notificationAdapter)
		notificationAdapter.start()
		stopNotifications = notificationAdapter.close
	}
	err = runTUIProgram(p, terminalOutput, termState.Restore, stopNotifications)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func runTUIProgram(
	program *tea.Program,
	output *tui.TerminalOutput,
	restore func(),
	programStopped func(),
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
	if programStopped != nil {
		programStopped()
	}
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

// tuiProgramOutput keeps renderer writes behind TerminalOutput while exposing
// the original terminal descriptor Bubble Tea needs for initial size detection
// and SIGWINCH-driven resize events.
type tuiProgramOutput struct {
	io.Writer
	terminal *os.File
}

func (o tuiProgramOutput) Read([]byte) (int, error) {
	return 0, os.ErrInvalid
}

func (o tuiProgramOutput) Close() error {
	return nil
}

func (o tuiProgramOutput) Fd() uintptr {
	return o.terminal.Fd()
}

func runPlainREPL(ctx context.Context, flags runtimeFlags, resumeID string, confirmLegacyStopped bool) error {
	resumeSource, err := prepareConfiguredSessionResume(ctx, flags.profile, resumeID, confirmLegacyStopped)
	if err != nil {
		return err
	}
	engineCfg, provCfg, _, err := buildEngineConfig(ctx, flags, os.Stderr)
	if err != nil {
		return err
	}
	engineCfg.EnableLongSessionServices = true
	engineCfg.CommandEntrypoint = commands.EntrypointPlain

	input := newPlainInputBroker(bufio.NewReader(os.Stdin))
	plainPrompt := makePlainPermissionPrompt(input, os.Stdout)
	engineCfg.PermissionPrompt = plainPrompt

	eng, err := engine.OpenQueryEngine(engineCfg)
	if err != nil {
		return err
	}
	emitExecutionContainmentStartupDiagnostic(os.Stderr, eng)
	defer eng.Close()
	if err := resumeConfiguredSession(ctx, eng, resumeSource, os.Stderr); err != nil {
		return err
	}
	defer printResumeHint(os.Stderr, eng)
	if err := drivePlainPendingProjectGraphPermission(
		ctx,
		eng,
		plainPrompt,
		os.Stdout,
		os.Stderr,
	); err != nil {
		return err
	}

	cmdRegistry := eng.GetCommandRegistry()

	fmt.Fprintf(os.Stdout, "Model: %s:%s\n", provCfg.Provider, provCfg.Model)
	fmt.Fprintln(os.Stdout, "Type a prompt or /exit")

	return drivePlainREPL(
		ctx,
		eng,
		cmdRegistry,
		input,
		plainPrompt,
		os.Stdout,
		os.Stderr,
	)
}

func drivePlainPendingProjectGraphPermission(
	ctx context.Context,
	eng *engine.QueryEngine,
	prompt engine.PermissionPromptFn,
	stdout io.Writer,
	stderr io.Writer,
) error {
	if eng == nil {
		return errors.New("plain ProjectGraph engine is unavailable")
	}
	request, ok := eng.PendingProjectGraphPermissionRequest()
	if !ok {
		return nil
	}
	if err := resolvePlainProjectGraphPermission(
		ctx,
		eng,
		prompt,
		request,
	); err != nil {
		return err
	}
	events, err := claimPlainProjectGraphResume(ctx, eng)
	if err != nil {
		return err
	}
	return drivePlainQueryEvents(
		ctx,
		eng,
		prompt,
		stdout,
		stderr,
		events,
	)
}

var errPlainTurnStopped = errors.New("turn stopped")

func plainTerminalError(terminal engine.Terminal) error {
	if terminal.Err != nil {
		return terminal.Err
	}
	if terminal.Reason == "" {
		return errors.New("engine stream closed without a terminal reason")
	}
	switch terminal.Reason.ThreadStatus() {
	case engine.RuntimeThreadCompleted:
		return nil
	case engine.RuntimeThreadAborted:
		return context.Canceled
	default:
		return fmt.Errorf("%w: %s", errPlainTurnStopped, terminal.Reason)
	}
}

func drivePlainQueryEvents(
	ctx context.Context,
	eng *engine.QueryEngine,
	prompt engine.PermissionPromptFn,
	stdout io.Writer,
	stderr io.Writer,
	events <-chan engine.QueryEvent,
) error {
	if eng == nil {
		return errors.New("plain ProjectGraph engine is unavailable")
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	for {
		var terminal engine.Terminal
		var interactionErr error
		for evt := range events {
			switch evt.Type {
			case engine.EventAssistant:
				if evt.AssistantMessage != nil {
					fmt.Fprint(stdout, evt.AssistantMessage.Content)
				} else if evt.Message != nil {
					fmt.Fprint(stdout, evt.Message.Content)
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
					fmt.Fprintf(stdout, "\n[%s] %s\n", name, content)
				} else if evt.Message != nil {
					content := evt.Message.Content
					if len(content) > 200 {
						content = content[:200] + "..."
					}
					fmt.Fprintf(stdout, "\n[tool] %s\n", content)
				}
			case engine.EventCompactBoundary:
				fmt.Fprint(stdout, "\n[compacting context...]\n")
			case engine.EventMaxTurnsReached:
				fmt.Fprint(stderr, "\n[max turns reached]\n")
			case engine.EventPermissionReview:
				if diagnostic := permissionReviewDiagnostic(evt.PermissionReview); diagnostic != "" {
					fmt.Fprintf(stderr, "\n[%s]\n", diagnostic)
				}
			case engine.EventModelAttempt:
				if notice := modelFallbackNotice(evt.ModelAttempt); notice != "" {
					fmt.Fprintf(stderr, "\n[%s]\n", notice)
				}
			case engine.EventGoalLifecycle:
				if evt.GoalLifecycle != nil {
					goal := evt.GoalLifecycle.Goal
					fmt.Fprintf(
						stdout,
						"\n[Goal %s] status=%s revision=%d tokens=%d continuation=%d\n",
						evt.GoalLifecycle.Phase,
						goal.Status,
						goal.Revision,
						goal.TokensUsed,
						goal.ContinuationOrdinal,
					)
				}
			case engine.EventPermissionRequest:
				if evt.PermissionRequest != nil &&
					evt.PermissionRequest.Source == "project_graph" {
					interactionErr = resolvePlainProjectGraphPermission(
						ctx,
						eng,
						prompt,
						*evt.PermissionRequest,
					)
				}
			case engine.EventTerminal:
				if evt.TerminalInfo == nil {
					continue
				}
				terminal = *evt.TerminalInfo
				if terminal.Reason != engine.TerminalWaitingInput && terminal.Reason != "" {
					fmt.Fprintf(
						stderr,
						"\n[session ended: %s]\n",
						evt.TerminalInfo.Reason,
					)
				}
			}
		}
		if terminal.Reason != engine.TerminalWaitingInput || terminal.Err != nil {
			return plainTerminalError(terminal)
		}
		if interactionErr != nil {
			return interactionErr
		}
		var err error
		events, err = claimPlainProjectGraphResume(ctx, eng)
		if err != nil {
			return err
		}
	}
}

func resolvePlainProjectGraphPermission(
	ctx context.Context,
	eng *engine.QueryEngine,
	prompt engine.PermissionPromptFn,
	request engine.PermissionRequestEvent,
) error {
	if prompt == nil {
		return errors.New("plain ProjectGraph interaction is unavailable")
	}
	result := prompt(ctx, engine.PermissionPromptRequest{
		Kind:               request.Kind,
		Attempt:            request.Attempt,
		Source:             request.Source,
		ToolName:           request.ToolName,
		CanonicalToolName:  request.CanonicalToolName,
		ToolUseID:          request.ToolUseID,
		Input:              request.Input,
		Message:            request.Message,
		SessionScope:       request.Message,
		SessionID:          eng.SessionID(),
		ThreadID:           eng.ThreadID(),
		AgentID:            eng.AgentID(),
		PlanApproval:       request.PlanApproval,
		DecisionConstraint: request.DecisionConstraint,
	})
	if !eng.ResolvePermissionInteraction(request.ToolUseID, result) {
		return fmt.Errorf(
			"plain ProjectGraph interaction %q is no longer active",
			request.ToolUseID,
		)
	}
	return nil
}

func claimPlainProjectGraphResume(
	ctx context.Context,
	eng *engine.QueryEngine,
) (<-chan engine.QueryEvent, error) {
	item, ok, err := eng.ClaimNextRuntimeItem()
	if err != nil {
		return nil, err
	}
	if !ok || item.Kind != engine.RuntimeItemPermissionDecision {
		return nil, errors.New(
			"plain ProjectGraph permission decision was not claimable",
		)
	}
	events, _ := eng.SubmitRuntimeItem(ctx, item)
	return events, nil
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
	return (cmd.Availability == commands.AvailabilitySupported ||
		cmd.Availability == commands.AvailabilityHidden) &&
		cmd.Entrypoints.Supports(commands.EntrypointPlain) &&
		cmd.ExecutionOwner == commands.ExecutionOwnerEngine
}

func runPlainEngineCommand(
	ctx context.Context,
	eng *engine.QueryEngine,
	input string,
) (*engine.CommandResultEvent, error) {
	events, _ := eng.SubmitMessage(ctx, input)
	var outcome *engine.CommandResultEvent
	var terminal engine.Terminal
	for event := range events {
		if event.Type == engine.EventCommandResult {
			outcome = event.CommandResult
		}
		if event.Type == engine.EventTerminal && event.TerminalInfo != nil {
			terminal = *event.TerminalInfo
		}
	}
	if err := plainTerminalError(terminal); err != nil {
		return outcome, err
	}
	if outcome == nil {
		return nil, fmt.Errorf("engine command returned no typed result")
	}
	return outcome, nil
}

func makePlainPermissionPrompt(input *plainInputBroker, writer io.Writer) engine.PermissionPromptFn {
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
			return readPlainPlanApproval(ctx, input, writer, request.PlanApproval)
		}

		desc := request.ToolName
		if command, ok := request.Input["command"].(string); ok && command != "" {
			desc += ": " + command
		}
		if request.DecisionConstraint == engine.PermissionAllowOnceOnly {
			fmt.Fprintf(writer, "Allow %s? [y] once / [n] deny: ", desc)
		} else {
			fmt.Fprintf(writer, "Allow %s? [y] once / [s] session / [a] always / [n] deny: ", desc)
		}
		result := input.next(ctx)
		line, err := result.line, result.err
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return plainPermissionContextResult(ctx)
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return engine.PermissionInteractionResult{Decision: engine.PermissionDeny, Message: err.Error()}
		}

		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes", "once":
			return engine.PermissionInteractionResult{Decision: engine.PermissionAllowOnce}
		case "s", "session":
			if request.DecisionConstraint == engine.PermissionAllowOnceOnly {
				return engine.PermissionInteractionResult{Decision: engine.PermissionDeny, Message: "user denied permission"}
			}
			return engine.PermissionInteractionResult{Decision: engine.PermissionAllowSession}
		case "a", "always":
			if request.DecisionConstraint == engine.PermissionAllowOnceOnly {
				return engine.PermissionInteractionResult{Decision: engine.PermissionDeny, Message: "user denied permission"}
			}
			return engine.PermissionInteractionResult{Decision: engine.PermissionAllowAlways}
		default:
			return engine.PermissionInteractionResult{Decision: engine.PermissionDeny, Message: "user denied permission"}
		}
	}
}

func readPlainPlanApproval(
	ctx context.Context,
	input *plainInputBroker,
	writer io.Writer,
	request *engine.PlanApprovalRequest,
) engine.PermissionInteractionResult {
	planBytes, reviewedDigest, readErr := engine.ReadPlanReviewSnapshot(request.PlanFileIdentity)
	if readErr != nil {
		return engine.PermissionInteractionResult{
			Decision: engine.PermissionDeny,
			Message:  readErr.Error(),
			PlanApproval: &engine.PlanApprovalDecision{
				RequestID:    request.RequestID,
				PlanRevision: request.PlanRevision,
				Outcome:      engine.PlanApprovalCancel,
				TargetMode:   permission.ModePlan,
			},
		}
	}
	returnMode := request.ReturnMode
	if returnMode == "" {
		returnMode = permission.ModeDefault
	}
	targets := engine.PlanApprovalTargetModes(returnMode)
	actionPrompt := plainPlanActionPrompt(returnMode, targets)
	decision := &engine.PlanApprovalDecision{
		RequestID:    request.RequestID,
		PlanRevision: request.PlanRevision,
		Outcome:      engine.PlanApprovalCancel,
		TargetMode:   permission.ModePlan,
	}
	result := engine.PermissionInteractionResult{
		Decision:     engine.PermissionDeny,
		Message:      "User rejected the plan.",
		PlanApproval: decision,
	}
	terminal := func(err error) engine.PermissionInteractionResult {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			result = plainPermissionContextResult(ctx)
			result.PlanApproval = decision
			return result
		}
		if err != nil {
			result.Message = err.Error()
		}
		return result
	}
	for {
		fmt.Fprintf(writer, "Plan revision %d (%s):\n%s\n--- end plan ---\nApprove? %s / [r <feedback>] revise / [n] cancel: ", request.PlanRevision, request.PlanFileIdentity, string(planBytes), actionPrompt)
		readResult := input.next(ctx)
		line, err := readResult.line, readResult.err
		if err != nil {
			return terminal(err)
		}
		normalized := strings.TrimSpace(line)
		lower := strings.ToLower(normalized)
		var target permission.Mode
		switch lower {
		case "p", "previous", "m", "manual":
			target = returnMode
		case "e", "edits", "acceptedits":
			target = permission.ModeAcceptEdits
		case "b", "bypass":
			target = permission.ModeBypassPermissions
		case "n", "no", "cancel":
			return result
		default:
			if feedback, ok := strings.CutPrefix(normalized, "r "); ok && strings.TrimSpace(feedback) != "" {
				decision.Outcome = engine.PlanApprovalRevise
				decision.Feedback = strings.TrimSpace(feedback)
				result.Message = "User requested further planning: " + decision.Feedback
				return result
			}
			continue
		}
		if !containsPlanTarget(targets, target) {
			continue
		}
		if target != permission.ModeBypassPermissions {
			decision.Outcome = engine.PlanApprovalApprove
			decision.TargetMode = target
			decision.ReviewedPlanDigest = reviewedDigest
			result.Decision = engine.PermissionAllowOnce
			result.Message = ""
			return result
		}
		confirmed, back, err := readPlainBypassConfirmation(ctx, input, writer)
		if err != nil {
			return terminal(err)
		}
		if back {
			continue
		}
		if confirmed {
			decision.Outcome = engine.PlanApprovalApprove
			decision.TargetMode = target
			decision.Confirmed = true
			decision.ReviewedPlanDigest = reviewedDigest
			result.Decision = engine.PermissionAllowOnce
			result.Message = ""
			return result
		}
	}
}

func plainPlanActionPrompt(returnMode permission.Mode, targets []permission.Mode) string {
	parts := make([]string, 0, len(targets))
	for _, target := range targets {
		switch target {
		case returnMode:
			parts = append(parts, fmt.Sprintf("[p] previous permissions (%s)", target))
		case permission.ModeAcceptEdits:
			parts = append(parts, "[e] auto-accept edits")
		case permission.ModeBypassPermissions:
			parts = append(parts, "[b] bypass permissions")
		}
	}
	return strings.Join(parts, " / ")
}

func containsPlanTarget(targets []permission.Mode, target permission.Mode) bool {
	for _, candidate := range targets {
		if candidate == target {
			return true
		}
	}
	return false
}

// readPlainBypassConfirmation is a separate round. Only the displayed token
// grants bypass; negative input returns to targets and other input repeats it.
func readPlainBypassConfirmation(ctx context.Context, input *plainInputBroker, writer io.Writer) (bool, bool, error) {
	const token = "BYPASS"
	for {
		fmt.Fprintf(writer, "Bypass permissions is risky. Type %s to confirm, or n to go back: ", token)
		readResult := input.next(ctx)
		line, err := readResult.line, readResult.err
		if err != nil {
			return false, false, err
		}
		if strings.TrimSpace(line) == token {
			return true, false, nil
		}
		if lower := strings.ToLower(strings.TrimSpace(line)); lower == "n" || lower == "no" || lower == "back" {
			return false, true, nil
		}
	}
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
func plainREPLHandleAction(result *commands.CommandResult, writer io.Writer) string {
	switch result.Action {
	case commands.ActionQuit:
		return "quit"
	case commands.ActionPrompt:
		return "prompt"
	case commands.ActionToggleVim, commands.ActionChangeTheme,
		commands.ActionAgentCreate, commands.ActionAgentEdit:
		fmt.Fprintln(writer, "This command requires the TUI. Run without --plain.")
	}
	return ""
}

const tuiNotifyPendingCapacity = 3

// tuiNotifyAdapter bridges engine notifications to one bounded Bubble Tea
// transport pump. It never reads or mutates App presentation state.
type tuiNotifyAdapter struct {
	mu      sync.Mutex
	ready   *sync.Cond
	pending []tui.NotificationDeliveryMsg
	send    func(tea.Msg)
	started bool
	closed  bool
	wg      sync.WaitGroup
}

func newTUINotifyAdapter(send func(tea.Msg)) *tuiNotifyAdapter {
	adapter := &tuiNotifyAdapter{send: send}
	adapter.ready = sync.NewCond(&adapter.mu)
	return adapter
}

func (a *tuiNotifyAdapter) start() {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.started || a.closed || a.send == nil {
		a.mu.Unlock()
		return
	}
	a.started = true
	a.wg.Add(1)
	a.mu.Unlock()
	go a.pump()
}

func (a *tuiNotifyAdapter) close() {
	if a == nil {
		return
	}
	a.mu.Lock()
	if !a.closed {
		a.closed = true
		clear(a.pending)
		a.pending = nil
		a.ready.Broadcast()
	}
	a.mu.Unlock()
	a.wg.Wait()
}

func (a *tuiNotifyAdapter) offer(message tui.NotificationDeliveryMsg) {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	if len(a.pending) == tuiNotifyPendingCapacity {
		copy(a.pending, a.pending[1:])
		a.pending[len(a.pending)-1] = message
	} else {
		a.pending = append(a.pending, message)
	}
	a.ready.Signal()
	a.mu.Unlock()
}

func (a *tuiNotifyAdapter) pump() {
	defer a.wg.Done()
	for {
		a.mu.Lock()
		for len(a.pending) == 0 && !a.closed {
			a.ready.Wait()
		}
		if a.closed {
			a.mu.Unlock()
			return
		}
		message := a.pending[0]
		copy(a.pending, a.pending[1:])
		a.pending[len(a.pending)-1] = tui.NotificationDeliveryMsg{}
		a.pending = a.pending[:len(a.pending)-1]
		a.mu.Unlock()

		a.send(message)
	}
}

func (a *tuiNotifyAdapter) IsSupported() bool { return true }

func (a *tuiNotifyAdapter) Notify(_ context.Context, n *notify.Notification) error {
	if a == nil || n == nil {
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
	a.offer(tui.NotificationDeliveryMsg{Message: msg, Severity: sev})
	return nil
}

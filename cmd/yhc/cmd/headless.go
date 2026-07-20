package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/permission"
)

var errMaxTurnsReached = errors.New("max turns reached")

func runHeadless(ctx context.Context, prompt string) error {
	// If no prompt arg, read from stdin
	if prompt == "" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("failed to read stdin: %w", err)
		}
		prompt = strings.TrimSpace(string(data))
	}
	if prompt == "" {
		return fmt.Errorf("no prompt provided (pass as argument or pipe to stdin)")
	}

	engineCfg, _, _, err := buildEngineConfig(ctx)
	if err != nil {
		return err
	}

	configureHeadlessPermissions(&engineCfg, os.Stderr)
	engineCfg.CommandEntrypoint = commands.EntrypointHeadless

	eng := engine.NewQueryEngine(engineCfg)
	defer eng.Close()
	defer printResumeHint(os.Stderr, eng)
	if err := resumeConfiguredSession(ctx, eng); err != nil {
		return err
	}

	events, _ := eng.SubmitMessage(ctx, prompt)
	return consumeHeadlessEvents(os.Stdout, os.Stderr, events)
}

func configureHeadlessPermissions(engineCfg *engine.QueryEngineConfig, stderr io.Writer) {
	engineCfg.PermissionPrompt = nil
	if engineCfg.PermissionMode == permission.ModeBypassPermissions {
		engineCfg.CanUseTool = func(_ context.Context, _ string, _ map[string]any, _ *engine.ToolUseContext) (bool, string) {
			return true, ""
		}
		return
	}
	engineCfg.CanUseTool = func(_ context.Context, toolName string, _ map[string]any, _ *engine.ToolUseContext) (bool, string) {
		fmt.Fprintf(stderr, "[permission denied: %s] headless mode (use -y to auto-allow)\n", toolName)
		return false, "headless mode: no interactive permission prompt available (use -y to auto-allow)"
	}
}

func consumeHeadlessEvents(stdout, stderr io.Writer, events <-chan engine.QueryEvent) error {
	var terminalErr error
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
				if len(content) > 500 {
					content = content[:500] + "..."
				}
				fmt.Fprintf(stderr, "[%s] %s\n", name, content)
			}
		case engine.EventCommandResult:
			if evt.CommandResult != nil {
				if evt.CommandResult.Output != "" {
					fmt.Fprint(stdout, evt.CommandResult.Output)
				}
				if evt.CommandResult.Status == engine.CommandResultFailed ||
					evt.CommandResult.Status == engine.CommandResultUnsupported {
					terminalErr = fmt.Errorf(
						"command %s: %s",
						evt.CommandResult.Command,
						evt.CommandResult.Status,
					)
				}
			}
		case engine.EventCompactBoundary:
			fmt.Fprintln(stderr, "--- context compacted ---")
		case engine.EventMaxTurnsReached:
			fmt.Fprintln(stderr, "[max turns reached]")
			terminalErr = errMaxTurnsReached
		case engine.EventTerminal:
			if evt.TerminalInfo != nil && evt.TerminalInfo.Err != nil {
				fmt.Fprintf(stderr, "[error: %v]\n", evt.TerminalInfo.Err)
				terminalErr = evt.TerminalInfo.Err
			}
		default:
			// Skip other events
		}
	}
	fmt.Fprintln(stdout)
	return terminalErr
}

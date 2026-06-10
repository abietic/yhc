package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/permission"
)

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

	engineCfg, _, _, err := buildEngineConfig()
	if err != nil {
		return err
	}

	// In headless mode without yolo, auto-deny all permission requests
	// (there's no UI to prompt the user).
	// With yolo, the engine's permission mode already auto-allows.
	if !resolvePermissionMode(nil).IsBypassMode() {
		engineCfg.CanUseTool = func(_ context.Context, _ string, _ map[string]any, _ *engine.ToolUseContext) (bool, string) {
			return false, "headless mode: no interactive permission prompt available (use -y to auto-allow)"
		}
		// Override: if yolo was set via resolvePermissionMode in buildEngineConfig,
		// the ShouldAutoAllow check in the engine will bypass CanUseTool anyway.
	}
	if engineCfg.PermissionMode == permission.ModeBypassPermissions {
		engineCfg.CanUseTool = func(_ context.Context, _ string, _ map[string]any, _ *engine.ToolUseContext) (bool, string) {
			return true, ""
		}
	}

	eng := engine.NewQueryEngine(engineCfg)
	defer eng.Close()
	defer printResumeHint(os.Stderr, eng)
	if err := resumeConfiguredSession(ctx, eng); err != nil {
		return err
	}

	events, _ := eng.SubmitMessage(ctx, prompt)
	for evt := range events {
		switch evt.Type {
		case engine.EventAssistant:
			if evt.AssistantMessage != nil {
				fmt.Print(evt.AssistantMessage.Content)
			} else if evt.Message != nil {
				fmt.Print(evt.Message.Content)
			}
		case engine.EventToolResult:
			// Print tool results to stderr so stdout is clean agent output
			if evt.ToolResultMessage != nil {
				name := evt.ToolResultMessage.ToolName
				if name == "" {
					name = "tool"
				}
				content := evt.ToolResultMessage.Content
				if len(content) > 500 {
					content = content[:500] + "..."
				}
				fmt.Fprintf(os.Stderr, "[%s] %s\n", name, content)
			}
		case engine.EventCompactBoundary:
			fmt.Fprintf(os.Stderr, "[compacting context...]\n")
		default:
			// Skip other events
		}
	}
	fmt.Println() // Final newline
	return nil
}

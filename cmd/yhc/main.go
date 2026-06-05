package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/abietic/yhc/cmd/eino-agent/tui"
	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/engine/queue"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

func main() {
	providerFlag := flag.String("provider", "", "Model provider (openai, claude)")
	modelFlag := flag.String("model", "", "Model name")
	apiKeyFlag := flag.String("api-key", "", "API key")
	plainFlag := flag.Bool("plain", false, "Use plain text REPL instead of TUI")
	resumeFlag := flag.String("resume", "", "Resume a previous session by ID")
	flag.Parse()

	cwd := mustCwd()

	// --- Step 1: Load effective configuration (user + project) ---
	appConfig, err := config.LoadEffectiveConfig(cwd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to load config: %v\n", err)
		appConfig = config.DefaultConfig()
	}

	// Resolve provider config from flags > env vars > config file
	cfg := provider.Config{
		Provider: provider.Provider(*providerFlag),
		Model:    *modelFlag,
		APIKey:   *apiKeyFlag,
	}
	// Use config file model as fallback when flag is empty
	if cfg.Model == "" && appConfig.Model != "" {
		cfg.Model = appConfig.Model
	}

	ctx := context.Background()
	chatModel, err := provider.NewChatModel(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Model init error: %v\n", err)
		fmt.Fprintf(os.Stderr, "\nNote: agentic providers (agenticdeepseek, agenticclaude, agenticgemini,\n")
		fmt.Fprintf(os.Stderr, "  agenticopenai, agenticark, agenticqwen) are not yet supported in the CLI REPL.\n")
		fmt.Fprintf(os.Stderr, "  Use a standard provider: openai, claude, gemini, ark, openrouter, deepseek\n")
		fmt.Fprintf(os.Stderr, "\nSupported providers (chat):  openai, claude, gemini, ark, openrouter, deepseek\n")
		fmt.Fprintf(os.Stderr, "Set PROV, PROV_API_KEY, PROV_MODEL env vars or use --provider, --api-key, --model flags\n")
		os.Exit(1)
	}

	// Build tool registry with real implementations
	reg := tools.NewRegistry()
	tools.RegisterDefaults(reg)

	// --- Step 2: Wire permission mode from config ---
	permMode := permission.Mode(appConfig.PermissionMode)
	if permMode == "" {
		permMode = permission.ModeDefault
	}

	// --- Step 3: Wire hook executor ---
	hookExec := hooks.NewExecutor()

	// --- Step 4: Wire queue manager ---
	queueMgr := queue.NewManager()

	// --- Step 5: Wire slash commands ---
	cmdRegistry := commands.NewRegistry()
	commands.RegisterDefaults(cmdRegistry)

	// --- Step 6: Handle session resume ---
	var resumedMessages []*engine.ResumedMessages
	if *resumeFlag != "" {
		resumed, err := session.ResumeSession(ctx, session.ResumeOptions{
			SessionID:        *resumeFlag,
			ProjectDir:       cwd,
			ValidateMessages: true,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Resume error: %v\n", err)
			os.Exit(1)
		}
		resumedMessages = append(resumedMessages, &engine.ResumedMessages{
			SessionID: resumed.SessionID,
			Messages:  resumed.Messages,
		})
		fmt.Fprintf(os.Stderr, "Resumed session %s (%d messages)\n", resumed.SessionID, len(resumed.Messages))
	}

	// Determine max turns from config or default
	maxTurns := appConfig.MaxTurns
	if maxTurns == 0 {
		maxTurns = 50
	}

	// Determine system prompt
	systemPrompt := "You are a helpful AI assistant with access to tools. Use the available tools to accomplish tasks. When a tool would help answer a question or complete a task, call it directly rather than describing what you would do."
	if appConfig.CustomSystemPrompt != "" {
		systemPrompt = appConfig.CustomSystemPrompt
	}

	// Build engine config with all subsystems wired
	engineCfg := engine.QueryEngineConfig{
		CWD:                cwd,
		CustomSystemPrompt: systemPrompt,
		MaxTurns:           maxTurns,
		ChatModel:          chatModel,
		ToolRegistry:       reg,
		Tools:              reg.List(),
		Model:              cfg.Model,
		PermissionMode:     permMode,
		HookExecutor:       hookExec,
		QueueManager:       queueMgr,
	}

	if *plainFlag {
		eng := engine.NewQueryEngine(engineCfg)
		if resumedMessages != nil {
			eng.SetResumedMessages(resumedMessages[0].Messages)
		}
		runPlainREPL(ctx, eng, cfg, cmdRegistry)
		return
	}

	// Run TUI
	app := tui.New(tui.Config{
		Model: string(cfg.Provider) + ":" + cfg.Model,
	})

	engineCfg.CanUseTool = app.MakeCanUseToolFn()
	eng := engine.NewQueryEngine(engineCfg)
	if resumedMessages != nil {
		eng.SetResumedMessages(resumedMessages[0].Messages)
	}
	app.SetEngine(eng)

	p := tea.NewProgram(app, tea.WithAltScreen())
	app.SetProgram(p)

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "TUI error: %v\n", err)
		os.Exit(1)
	}
}

func runPlainREPL(ctx context.Context, eng *engine.QueryEngine, cfg provider.Config, cmdReg *commands.Registry) {
	fmt.Printf("Model: %s:%s\n", cfg.Provider, cfg.Model)
	fmt.Println("Type a prompt or /exit")

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "/exit" || input == "/quit" || input == "exit" {
			fmt.Println("Goodbye.")
			break
		}
		if input == "" {
			continue
		}

		// --- Slash command dispatch ---
		if commands.IsCommand(input) {
			cmdCtx := &commands.CommandContext{
				SessionID: eng.SessionID(),
				CWD:       mustCwd(),
				Model:     cfg.Model,
				Messages:  eng.GetMessages(),
				Engine:    eng,
			}
			result, err := cmdReg.Dispatch(cmdCtx, input)
			if err != nil {
				fmt.Printf("Command error: %v\n", err)
			} else if result != nil {
				fmt.Println(result.Output)
				if result.Action == commands.ActionQuit {
					return
				}
			}
			continue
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
			case engine.EventStreamRequestStart:
				// Don't display
			case engine.EventCompactBoundary:
				fmt.Print("\n[compacting context...]\n")
			default:
				// Skip other events
			}
		}
		fmt.Println()
	}
}

func mustCwd() string {
	d, err := os.Getwd()
	if err != nil {
		return "/tmp"
	}
	return d
}

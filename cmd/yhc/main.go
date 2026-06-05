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
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/tools"
)

func main() {
	providerFlag := flag.String("provider", "", "Model provider (openai, claude)")
	modelFlag := flag.String("model", "", "Model name")
	apiKeyFlag := flag.String("api-key", "", "API key")
	plainFlag := flag.Bool("plain", false, "Use plain text REPL instead of TUI")
	flag.Parse()

	// Resolve config from flags, then env vars
	cfg := provider.Config{
		Provider: provider.Provider(*providerFlag),
		Model:    *modelFlag,
		APIKey:   *apiKeyFlag,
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

	if *plainFlag {
		eng := engine.NewQueryEngine(engine.QueryEngineConfig{
			CWD:                mustCwd(),
			CustomSystemPrompt: "You are a helpful AI assistant with access to tools. Use the available tools to accomplish tasks. When a tool would help answer a question or complete a task, call it directly rather than describing what you would do.",
			MaxTurns:           50,
			ChatModel:          chatModel,
			ToolRegistry:       reg,
			Tools:              reg.List(),
			Model:              cfg.Model,
		})
		runPlainREPL(ctx, eng, cfg)
		return
	}

	// Run TUI
	app := tui.New(tui.Config{
		Model: string(cfg.Provider) + ":" + cfg.Model,
	})

	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		CWD:                mustCwd(),
		CustomSystemPrompt: "You are a helpful AI assistant with access to tools. Use the available tools to accomplish tasks. When a tool would help answer a question or complete a task, call it directly rather than describing what you would do.",
		MaxTurns:           50,
		ChatModel:          chatModel,
		ToolRegistry:       reg,
		Tools:              reg.List(),
		Model:              cfg.Model,
		CanUseTool:         app.MakeCanUseToolFn(),
	})
	app.SetEngine(eng)

	p := tea.NewProgram(app, tea.WithAltScreen())
	app.SetProgram(p)

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "TUI error: %v\n", err)
		os.Exit(1)
	}
}

func runPlainREPL(ctx context.Context, eng *engine.QueryEngine, cfg provider.Config) {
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

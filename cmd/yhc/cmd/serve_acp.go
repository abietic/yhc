package cmd

import (
	"fmt"
	"os"

	"github.com/coder/acp-go-sdk"
	"github.com/spf13/cobra"

	"github.com/abietic/yhc/engine/config"
	acpserver "github.com/abietic/yhc/server/acp"
)

var serveACPCmd = &cobra.Command{
	Use:   "acp",
	Short: "Start ACP server (stdio)",
	Long:  "Start eino-agent as an ACP (Agent Client Protocol) server over stdio for IDE integration.",
	RunE:  runServeACP,
}

func runServeACP(cmd *cobra.Command, args []string) error {
	cwd := mustCwd()
	appConfig, err := config.LoadEffectiveConfig(cwd)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	maxTurns := resolveMaxTurns(appConfig)
	if maxTurns < 0 {
		return fmt.Errorf("max turns must be zero (unlimited) or positive")
	}

	agent, err := acpserver.NewAgent(acpserver.Config{
		ProviderFlag:       providerFlag,
		ModelFlag:          modelFlag,
		APIKeyFlag:         apiKeyFlag,
		BaseURLFlag:        baseURLFlag,
		FallbackModelFlag:  fallbackModelFlag,
		ProviderPreflight:  providerPreflight || envFlagEnabled("EINO_AGENT_PROVIDER_PREFLIGHT"),
		PermissionModeFlag: permissionModeFlag,
		YoloMode:           yoloFlag,
		MaxTurns:           maxTurns,
		CWD:                cwd,
		ToolsFlag:          append([]string(nil), toolsFlag...),
		ToolsFlagSet:       toolsFlagSet,
		SimpleTools:        envFlagEnabled("EINO_AGENT_SIMPLE"),
	})
	if err != nil {
		return fmt.Errorf("failed to create ACP agent: %w", err)
	}
	defer agent.Close()

	conn := acp.NewAgentSideConnection(agent, os.Stdout, os.Stdin)
	agent.SetConnection(conn)

	fmt.Fprintf(os.Stderr, "eino-agent ACP server started (stdio)\n")
	<-conn.Done()
	return nil
}

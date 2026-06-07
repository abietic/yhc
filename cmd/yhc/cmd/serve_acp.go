package cmd

import (
	"fmt"
	"os"

	"github.com/coder/acp-go-sdk"
	"github.com/spf13/cobra"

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

	agent, err := acpserver.NewAgent(acpserver.Config{
		ProviderFlag:       providerFlag,
		ModelFlag:          modelFlag,
		APIKeyFlag:         apiKeyFlag,
		PermissionModeFlag: permissionModeFlag,
		YoloMode:           yoloFlag,
		MaxTurns:           resolveMaxTurns(nil),
		CWD:                cwd,
	})
	if err != nil {
		return fmt.Errorf("failed to create ACP agent: %w", err)
	}

	conn := acp.NewAgentSideConnection(agent, os.Stdout, os.Stdin)
	agent.SetConnection(conn)

	fmt.Fprintf(os.Stderr, "eino-agent ACP server started (stdio)\n")
	<-conn.Done()
	return nil
}

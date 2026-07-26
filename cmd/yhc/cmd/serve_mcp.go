package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	mcpserver "github.com/abietic/yhc/server/mcp"
)

func newServeMCPCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start MCP server (stdio)",
		Long:  "Start eino-agent as an MCP server over stdio, exposing built-in tools to MCP clients.",
		Args:  noArgs,
		RunE:  runServeMCP,
	}
}

func runServeMCP(cmd *cobra.Command, args []string) error {
	cwd := mustCwd()

	fmt.Fprintln(cmd.ErrOrStderr(), "eino-agent MCP server starting (stdio)")
	return mcpserver.Serve(cmd.Context(), mcpserver.Config{
		CWD: cwd,
	})
}

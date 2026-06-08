package cmd

import "github.com/spf13/cobra"

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start a protocol server",
	Long:  "Start eino-agent as a protocol server. Available protocols: acp, mcp.",
}

func init() {
	serveCmd.AddCommand(serveACPCmd)
	serveCmd.AddCommand(serveMCPCmd)
}

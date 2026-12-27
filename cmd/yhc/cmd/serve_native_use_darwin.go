package cmd

import (
	"github.com/spf13/cobra"

	"github.com/abietic/yhc/internal/nativeuse"
	"github.com/abietic/yhc/server/appserver"
)

func addNativeUseCommand(serve *cobra.Command) {
	var helper, window, document, controlDir string
	command := &cobra.Command{
		Use:    "native-use",
		Hidden: true,
		Short:  "Serve a host-approved macOS window or TextEdit document over MCP",
		Args:   noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer appserver.DesktopControlExit(controlDir)()
			return nativeuse.Serve(cmd.Context(), helper, window, document, controlDir)
		},
	}
	command.Flags().StringVar(&helper, "helper", "", "Host-provided Swift helper")
	command.Flags().StringVar(&window, "window", "", "Approved window token")
	command.Flags().StringVar(&document, "document", "", "Approved TextEdit document")
	command.Flags().StringVar(&controlDir, "control-dir", "", "Private control directory")
	serve.AddCommand(command)
}

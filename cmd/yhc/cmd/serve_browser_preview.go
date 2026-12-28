package cmd

import (
	"github.com/spf13/cobra"

	"github.com/abietic/yhc/internal/browserpreview"
	"github.com/abietic/yhc/server/appserver"
)

func addBrowserPreviewCommand(serve *cobra.Command) {
	var node, driver, origin, controlDirectory string
	var openHome, floatingPreview bool
	command := &cobra.Command{
		Use:    "browser-preview",
		Hidden: true,
		Short:  "Serve one host-approved isolated local browser preview over MCP",
		Args:   noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer appserver.DesktopControlExit(controlDirectory)()
			return browserpreview.Serve(cmd.Context(), node, driver, origin, controlDirectory, openHome, floatingPreview)
		},
	}
	command.Flags().StringVar(&node, "node", "", "Host-provided Node executable")
	command.Flags().StringVar(&driver, "driver", "", "Host-provided browser worker")
	command.Flags().StringVar(&origin, "origin", "", "Approved local origin")
	command.Flags().StringVar(&controlDirectory, "control-dir", "", "Private browser control directory")
	command.Flags().BoolVar(&openHome, "open-home", false, "Open the approved origin before accepting tools")
	command.Flags().BoolVar(&floatingPreview, "floating-preview", false, "Enable the host floating-preview transport")
	serve.AddCommand(command)
}

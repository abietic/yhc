//go:build desktop_slim

package cmd

import (
	"github.com/spf13/cobra"

	"github.com/abietic/yhc/internal/identity"
)

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:               identity.CommandName,
		Short:             identity.ProductLongName + " Desktop backend",
		Args:              noArgs,
		SilenceErrors:     true,
		SilenceUsage:      true,
		PersistentPreRunE: bindPluginProfile,
	}
	serve := &cobra.Command{
		Use:   "serve",
		Short: "Start the Desktop app-server",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return usageErrorf("serve requires the app protocol")
		},
	}
	addNativeUseCommand(serve)
	addBrowserPreviewCommand(serve)
	serve.AddCommand(newServeAppCommand())
	config := &cobra.Command{
		Use:   "config",
		Short: "Inspect shared configuration",
		Args:  noArgs,
		RunE: func(*cobra.Command, []string) error {
			return usageErrorf("config requires settings")
		},
	}
	config.AddCommand(newConfigSettingsCommand())
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(serve, config, newExecCommand(), newVersionCommand())
	installFlagErrorHandlers(root)
	return root
}

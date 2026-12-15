package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/plugins"
)

func bindPluginProfile(cmd *cobra.Command, _ []string) error {
	top := cmd
	for top.HasParent() && top.Parent().HasParent() {
		top = top.Parent()
	}
	switch top.Name() {
	case "exec", "serve", "resume", "sessions", "goal":
	default:
		if top != cmd.Root() {
			return nil
		}
	}
	path := config.UserPluginProfilePath()
	selection, err := plugins.ReadSelection(path)
	if err != nil {
		return fmt.Errorf("load plugin settings: %w", err)
	}
	profile, err := commandRuntimeProfile(cmd).ConfigureInstalled(path, selection)
	if err != nil {
		return fmt.Errorf("assemble plugins: %w", err)
	}
	cmd.SetContext(context.WithValue(cmd.Context(), runtimeProfileKey{}, profile))
	return nil
}

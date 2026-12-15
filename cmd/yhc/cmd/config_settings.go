package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	engineconfig "github.com/abietic/yhc/engine/config"
)

func newConfigSettingsCommand() *cobra.Command {
	scope := "user"
	command := &cobra.Command{
		Use:   "settings",
		Short: "Show shared editable settings and their sources as JSON",
		Args:  exactArgs(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runConfigSettings(cmd, scope, nil)
		},
	}
	command.Flags().StringVar(&scope, "scope", "user", "Settings scope (user or project)")
	return command
}

func runConfigSettings(cmd *cobra.Command, scope string, changes map[string]json.RawMessage) error {
	if err := cmd.Context().Err(); err != nil {
		return err
	}
	projectDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolve settings project directory: %w", err)
	}
	snapshot, err := engineconfig.SettingsSnapshot(projectDir, scope)
	if err != nil {
		return fmt.Errorf("read shared settings: %w", err)
	}
	if changes != nil {
		if err := cmd.Context().Err(); err != nil {
			return err
		}
		snapshot, err = engineconfig.SettingsPatchContext(cmd.Context(), projectDir, scope, snapshot.Revision, changes)
		if err != nil {
			return fmt.Errorf("update shared settings: %w", err)
		}
	}
	encoder := json.NewEncoder(cmd.OutOrStdout())
	encoder.SetIndent("", "  ")
	return encoder.Encode(snapshot)
}

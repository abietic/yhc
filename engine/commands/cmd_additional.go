package commands

// registerAdditionalCommands keeps non-workflow compatibility and extension
// controls in the compiled core. Prompt recipes are loaded from the bundled
// workflow pack by the engine-owned prompt-command generation.
func registerAdditionalCommands(r *Registry) {
	r.mustRegister(&Command{
		Name:        "reload-plugins",
		Description: "Reload bundled and configured prompt commands for the current session",
		Usage:       "/reload-plugins",
		legacyExecute: func(_ *CommandContext, _ string) (*CommandResult, error) {
			return &CommandResult{Action: ActionReload}, nil
		},
	})
}

// NewControlRegistry keeps the command-generation control and session exit available.
func NewControlRegistry() *Registry {
	r := NewRegistry()
	registerQuit(r)
	registerAdditionalCommands(r)
	return r
}

func registerQuit(r *Registry) {
	r.mustRegister(&Command{
		Name:        "quit",
		Aliases:     []string{"exit"},
		Description: "Exit the session",
		Usage:       "/quit",
		legacyExecute: func(ctx *CommandContext, args string) (*CommandResult, error) {
			return &CommandResult{
				Output: "Goodbye!",
				Action: ActionQuit,
			}, nil
		},
	})
}

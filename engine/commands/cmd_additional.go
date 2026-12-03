package commands

import "strings"

const ActionReloadAgents CommandAction = "reload_agents"

// registerAdditionalCommands keeps non-workflow compatibility and extension
// controls in the compiled core. Prompt recipes are loaded from the bundled
// workflow pack by the engine-owned prompt-command generation.
func registerAdditionalCommands(r *Registry) {
	r.mustRegister(&Command{
		Name:        "reload-plugins",
		Description: "Reload prompt commands, or use agents to refresh project agent definitions",
		Usage:       "/reload-plugins [agents]",
		legacyExecute: func(_ *CommandContext, args string) (*CommandResult, error) {
			if strings.EqualFold(strings.TrimSpace(args), "agents") {
				return &CommandResult{Action: ActionReloadAgents}, nil
			}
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

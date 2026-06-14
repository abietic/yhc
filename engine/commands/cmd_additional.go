package commands

import "strings"

// registerAdditionalCommands adds useful commands beyond the core set.
// Reference: src/commands/ has ~101 command directories; these port useful
// missing ones that aren't product-specific or internal.
func registerAdditionalCommands(r *Registry) {
	r.Register(&Command{
		Name:        "plugin",
		Description: "Manage plugins (list, install, uninstall)",
		Usage:       "/plugin [list|install|uninstall] [args]",
		Execute: func(ctx *CommandContext, args string) (*CommandResult, error) {
			return &CommandResult{
				Output: "Plugin management:\n\n  /plugin list           Show installed plugins\n  /plugin install <path> Install from local directory\n  /plugin uninstall <name> Remove a plugin\n\nPlugins extend the agent with skills, hooks, MCP servers, and commands.",
			}, nil
		},
	})

	r.Register(&Command{
		Name:        "summary",
		Description: "Show conversation summary",
		Usage:       "/summary",
		Execute: func(ctx *CommandContext, args string) (*CommandResult, error) {
			return &CommandResult{
				Action: ActionPrompt,
				Output: "Please provide a brief summary of our conversation so far, highlighting key decisions made and actions taken.",
			}, nil
		},
	})

	r.Register(&Command{
		Name:        "issue",
		Description: "Create or view GitHub issues",
		Usage:       "/issue [number|url|description]",
		Execute: func(ctx *CommandContext, args string) (*CommandResult, error) {
			args = strings.TrimSpace(args)
			if args == "" {
				return &CommandResult{
					Action: ActionPrompt,
					Output: "Please list the open GitHub issues for this repository using `gh issue list`.",
				}, nil
			}
			return &CommandResult{
				Action: ActionPrompt,
				Output: "Please work on the following GitHub issue: " + args,
			}, nil
		},
	})

	r.Register(&Command{
		Name:        "onboarding",
		Description: "Initialize project configuration",
		Usage:       "/onboarding",
		Execute: func(ctx *CommandContext, args string) (*CommandResult, error) {
			return &CommandResult{
				Action: ActionPrompt,
				Output: "Please help me set up this project for the agent. Check if AGENTS.md or .claude/settings.json exists, and if not, help create initial configuration based on the project structure.",
			}, nil
		},
	})

	r.Register(&Command{
		Name:        "commit-push-pr",
		Aliases:     []string{"cpr"},
		Description: "Commit, push, and create a pull request",
		Usage:       "/commit-push-pr [title]",
		Execute: func(ctx *CommandContext, args string) (*CommandResult, error) {
			prompt := "Please commit the current changes, push to remote, and create a pull request. Follow the repository's commit message conventions and PR template if available."
			args = strings.TrimSpace(args)
			if args != "" {
				prompt += " PR title hint: " + args
			}
			return &CommandResult{
				Action: ActionPrompt,
				Output: prompt,
			}, nil
		},
	})
}

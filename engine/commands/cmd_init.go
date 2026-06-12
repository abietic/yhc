package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func executeInit(ctx *CommandContext, args string) (*CommandResult, error) {
	force := strings.Contains(strings.ToLower(args), "--force")

	// Ensure .claude/ directory exists with default settings
	claudeDir := filepath.Join(ctx.CWD, ".claude")
	if err := ensureClaudeDir(claudeDir); err != nil {
		// Non-fatal: log but continue
		_ = err
	}

	// Check if CLAUDE.md already exists
	claudeMDPath := filepath.Join(ctx.CWD, "CLAUDE.md")
	if _, err := os.Stat(claudeMDPath); err == nil && !force {
		return &CommandResult{
			Output: initPromptUpdate(ctx.CWD),
			Action: ActionPrompt,
		}, nil
	}

	return &CommandResult{
		Output: initPromptCreate(ctx.CWD),
		Action: ActionPrompt,
	}, nil
}

// ensureClaudeDir creates the .claude/ directory with default settings if it does not exist.
func ensureClaudeDir(claudeDir string) error {
	if _, err := os.Stat(claudeDir); err == nil {
		return nil // already exists
	}

	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		return fmt.Errorf("failed to create .claude directory: %w", err)
	}

	// Create default settings.json
	settingsPath := filepath.Join(claudeDir, "settings.json")
	defaultSettings := map[string]any{
		"permissions": map[string]any{
			"allow": []string{},
			"deny":  []string{},
		},
	}
	data, err := json.MarshalIndent(defaultSettings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(settingsPath, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("failed to write settings.json: %w", err)
	}

	return nil
}

func initPromptCreate(cwd string) string {
	return fmt.Sprintf(`Please analyze the codebase in %s and create a CLAUDE.md file in the project root. The file should contain:

1. **Project Overview**: A brief description of what this project does and its main purpose.

2. **Build & Test Commands**: The exact commands to build, test, lint, and run the project. Include:
   - How to build the project
   - How to run the full test suite
   - How to run a single test file or test case
   - How to lint or format code
   - Any other common development commands

3. **Code Architecture**: A high-level overview of the project structure:
   - Key directories and what they contain
   - The main entry points
   - Important patterns or abstractions used

4. **Code Style & Conventions**: Any notable patterns observed:
   - Naming conventions
   - Error handling patterns
   - Import organization
   - Testing patterns

Analyze the actual project files (package.json, go.mod, Makefile, Cargo.toml, etc.) to determine the correct commands. Do not guess — verify by reading the configuration files.

Write the CLAUDE.md file to: %s`, cwd, filepath.Join(cwd, "CLAUDE.md"))
}

func initPromptUpdate(cwd string) string {
	return fmt.Sprintf(`A CLAUDE.md file already exists at %s/CLAUDE.md. Please review it and update it if needed:

1. Read the current CLAUDE.md
2. Scan the project for any changes since it was last updated (new directories, changed build commands, etc.)
3. Update the file if you find outdated or missing information
4. If everything looks current, let me know it's up to date

Focus on accuracy — verify commands by reading actual config files rather than guessing.`, cwd)
}

// Package config provides configuration management for the eino-agent engine.
//
// It supports a two-tier configuration model:
//   - User-level settings stored in ~/.claude/settings.json
//   - Project-level overrides stored in <projectDir>/.claude/settings.json
//
// Project-level settings take precedence over user-level settings when both exist.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config holds the full agent configuration. Fields are loaded from
// ~/.claude/settings.json (user-level) and optionally overridden by
// <project>/.claude/settings.json (project-level).
type Config struct {
	// Provider selects the model provider. Short and internal names are accepted.
	Provider string `json:"provider,omitempty"`
	// Model is the default model to use
	Model string `json:"model,omitempty"`
	// APIBaseURL overrides the selected provider endpoint.
	APIBaseURL string `json:"api_base_url,omitempty"`
	// FallbackModel is selected after bounded overload retries.
	FallbackModel string `json:"fallback_model,omitempty"`
	// ModelAliases maps user-facing model names to model identifiers.
	ModelAliases map[string]string `json:"model_aliases,omitempty"`
	// MaxTurns is the maximum turns per interaction
	MaxTurns int `json:"max_turns"`
	// CustomSystemPrompt overrides the default system prompt
	CustomSystemPrompt string `json:"custom_system_prompt,omitempty"`
	// PermissionMode is the default permission mode
	PermissionMode string `json:"permission_mode,omitempty"`
	// PermissionRules are tool permission rules
	PermissionRules []string `json:"permission_rules,omitempty"`
	// AutoCompact enables proactive compaction
	AutoCompact bool `json:"auto_compact,omitempty"`
	// MCPServers configures MCP server connections
	MCPServers map[string]MCPServerConfig `json:"mcp_servers,omitempty"`
	// AllowedTools restricts which tools are available
	AllowedTools []string `json:"allowed_tools,omitempty"`
	// DisabledTools explicitly disables specific tools
	DisabledTools []string `json:"disabled_tools,omitempty"`
	// Theme is the UI theme preference
	Theme string `json:"theme,omitempty"`
	// ReducedMotion disables non-essential TUI animation
	ReducedMotion bool `json:"reduced_motion,omitempty"`
	// Verbose enables verbose output
	Verbose bool `json:"verbose,omitempty"`
	// Goal gates the saved-root TUI Goal workflow. It is disabled by default,
	// and no token budget is implied unless a positive value is configured.
	Goal *GoalConfig `json:"goal,omitempty"`

	maxTurnsSet bool
}

// GoalConfig is the field-presence-aware configuration for the opt-in Goal
// workflow. Pointer fields let project settings override one field without
// erasing a user-level choice for the other.
type GoalConfig struct {
	Enabled            *bool   `json:"enabled,omitempty"`
	DefaultTokenBudget *uint64 `json:"default_token_budget,omitempty"`
}

// MCPServerConfig describes how to connect to an MCP tool server.
type MCPServerConfig struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Transport string            `json:"transport,omitempty"`
}

// DefaultMaxTurns leaves agent loops unlimited. Independent cancellation,
// context, token, prompt, retry, and recursion controls remain in force.
const DefaultMaxTurns = 0

// DefaultConfig returns the default configuration.
func DefaultConfig() *Config {
	disabled := false
	return &Config{
		Model:          "default",
		MaxTurns:       DefaultMaxTurns,
		PermissionMode: "default",
		AutoCompact:    true,
		Theme:          "dark",
		Goal: &GoalConfig{
			Enabled: &disabled,
		},
	}
}

// ---------- Path helpers ----------

// UserConfigDir returns the path to the user-level configuration directory (~/.claude/).
func UserConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		// Fallback: use $HOME directly (should not happen in practice).
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".claude")
}

// UserConfigPath returns the path to the user-level settings file (~/.claude/settings.json).
func UserConfigPath() string {
	return filepath.Join(UserConfigDir(), "settings.json")
}

// ProjectConfigPath returns the path to a project-level settings file
// (<projectDir>/.claude/settings.json).
func ProjectConfigPath(projectDir string) string {
	return filepath.Join(projectDir, ".claude", "settings.json")
}

// ProjectLocalConfigPath returns the path to a project-level local settings file
// (<projectDir>/.claude/settings.local.json). This file is not committed to git.
func ProjectLocalConfigPath(projectDir string) string {
	return filepath.Join(projectDir, ".claude", "settings.local.json")
}

// ---------- Loading ----------

// LoadUserConfig loads configuration from ~/.claude/settings.json.
// If the file does not exist, a nil config and nil error are returned.
func LoadUserConfig() (*Config, error) {
	return loadConfigFromPath(UserConfigPath())
}

// LoadProjectConfig loads project-specific configuration from .claude/settings.json
// relative to the given project directory.
// If the file does not exist, a nil config and nil error are returned.
func LoadProjectConfig(projectDir string) (*Config, error) {
	return loadConfigFromPath(ProjectConfigPath(projectDir))
}

// LoadProjectLocalConfig loads project-specific local configuration from
// .claude/settings.local.json relative to the given project directory.
// This file is intended for private per-developer settings not committed to git.
// If the file does not exist, a nil config and nil error are returned.
func LoadProjectLocalConfig(projectDir string) (*Config, error) {
	return loadConfigFromPath(ProjectLocalConfigPath(projectDir))
}

// LoadEffectiveConfig loads and merges user + project configurations.
// The result is the user config with project-level overrides applied on top.
// If neither file exists, the default configuration is returned.
func LoadEffectiveConfig(projectDir string) (*Config, error) {
	user, err := LoadUserConfig()
	if err != nil {
		return nil, err
	}

	project, err := LoadProjectConfig(projectDir)
	if err != nil {
		return nil, err
	}

	return MergeConfigs(user, project), nil
}

// ---------- Merging ----------

// MergeConfigs merges project config over user config (project wins on conflicts).
// Nil inputs are treated as empty configs. If both are nil, the default config is returned.
func MergeConfigs(user, project *Config) *Config {
	base := DefaultConfig()

	// Apply user-level settings onto defaults.
	if user != nil {
		applyOverrides(base, user)
	}

	// Apply project-level settings over user settings.
	if project != nil {
		applyOverrides(base, project)
	}

	return base
}

// applyOverrides applies non-zero fields from src onto dst.
func applyOverrides(dst, src *Config) {
	if src.Provider != "" {
		dst.Provider = src.Provider
	}
	if src.Model != "" {
		dst.Model = src.Model
	}
	if src.APIBaseURL != "" {
		dst.APIBaseURL = src.APIBaseURL
	}
	if src.FallbackModel != "" {
		dst.FallbackModel = src.FallbackModel
	}
	if src.ModelAliases != nil {
		if dst.ModelAliases == nil {
			dst.ModelAliases = make(map[string]string)
		}
		for name, model := range src.ModelAliases {
			dst.ModelAliases[name] = model
		}
	}
	if src.maxTurnsSet || src.MaxTurns != 0 {
		dst.MaxTurns = src.MaxTurns
	}
	if src.CustomSystemPrompt != "" {
		dst.CustomSystemPrompt = src.CustomSystemPrompt
	}
	if src.PermissionMode != "" {
		dst.PermissionMode = src.PermissionMode
	}
	if src.PermissionRules != nil {
		dst.PermissionRules = src.PermissionRules
	}
	// AutoCompact: bool — only override if the source explicitly sets it.
	// We use the JSON presence to determine intent; since Go unmarshals missing
	// booleans as false, we always apply the source value when loading from a file
	// that was successfully parsed. This means explicit "false" in a project config
	// can disable the default "true".
	// For a more granular approach we would use *bool, but the spec uses plain bool.
	// We handle this by always copying the AutoCompact value from src.
	dst.AutoCompact = src.AutoCompact

	if src.MCPServers != nil {
		if dst.MCPServers == nil {
			dst.MCPServers = make(map[string]MCPServerConfig)
		}
		for k, v := range src.MCPServers {
			dst.MCPServers[k] = v
		}
	}
	if src.AllowedTools != nil {
		dst.AllowedTools = src.AllowedTools
	}
	if src.DisabledTools != nil {
		dst.DisabledTools = src.DisabledTools
	}
	if src.Theme != "" {
		dst.Theme = src.Theme
	}
	if src.ReducedMotion {
		dst.ReducedMotion = true
	}
	if src.Verbose {
		dst.Verbose = true
	}
	if src.Goal != nil {
		if dst.Goal == nil {
			dst.Goal = &GoalConfig{}
		}
		if src.Goal.Enabled != nil {
			enabled := *src.Goal.Enabled
			dst.Goal.Enabled = &enabled
		}
		if src.Goal.DefaultTokenBudget != nil {
			budget := *src.Goal.DefaultTokenBudget
			dst.Goal.DefaultTokenBudget = &budget
		}
	}
}

// ---------- Saving ----------

// SaveUserConfig persists the user configuration to ~/.claude/settings.json.
// The parent directory is created if it does not exist.
func SaveUserConfig(cfg *Config) error {
	dir := UserConfigDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(UserConfigPath(), data, 0o600)
}

// ---------- Internal ----------

// loadConfigFromPath reads and unmarshals a config file.
// Returns (nil, nil) when the file does not exist.
func loadConfigFromPath(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.Goal != nil &&
		cfg.Goal.DefaultTokenBudget != nil &&
		*cfg.Goal.DefaultTokenBudget == 0 {
		return nil, fmt.Errorf("goal.default_token_budget must be positive")
	}
	return &cfg, nil
}

// UnmarshalJSON records whether max_turns was present so an explicit zero can
// override a finite value from a lower-priority settings file.
func (c *Config) UnmarshalJSON(data []byte) error {
	type configAlias Config
	var decoded configAlias
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*c = Config(decoded)
	_, c.maxTurnsSet = fields["max_turns"]
	return nil
}

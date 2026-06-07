package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// ConfigTool returns a tool that reads and writes agent configuration settings.
// Mirrors the reference ConfigTool — lets the model adjust user settings programmatically.
func ConfigTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "Config",
			Desc: "Read or write agent configuration settings. " +
				"Supports get, set, and list operations on settings.json and related config files.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"action": {Type: schema.String, Desc: "The action to perform: 'get', 'set', or 'list'", Required: true},
				"key":    {Type: schema.String, Desc: "The config key (e.g., 'model', 'permissions.allow')"},
				"value":  {Type: schema.String, Desc: "The value to set (required for 'set' action)"},
			}),
		},
		Execute: executeConfig,
	}
}

func executeConfig(input string) (string, error) {
	var params struct {
		Action string `json:"action"`
		Key    string `json:"key"`
		Value  string `json:"value"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("invalid Config input: %w", err)
	}

	configDir := resolveConfigDir()

	switch params.Action {
	case "list":
		return listConfig(configDir)
	case "get":
		if params.Key == "" {
			return "", fmt.Errorf("key is required for 'get' action")
		}
		return getConfig(configDir, params.Key)
	case "set":
		if params.Key == "" {
			return "", fmt.Errorf("key is required for 'set' action")
		}
		return setConfig(configDir, params.Key, params.Value)
	default:
		return "", fmt.Errorf("unknown action %q (must be 'get', 'set', or 'list')", params.Action)
	}
}

func resolveConfigDir() string {
	// Prefer .eino-agent/ in CWD, fall back to ~/.eino-agent/
	if _, err := os.Stat(".eino-agent"); err == nil {
		return ".eino-agent"
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".eino-agent")
}

func listConfig(configDir string) (string, error) {
	settingsPath := filepath.Join(configDir, "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "{}", nil
		}
		return "", fmt.Errorf("read settings: %w", err)
	}

	// Pretty-print the JSON
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return string(data), nil
	}
	pretty, _ := json.MarshalIndent(raw, "", "  ")
	return string(pretty), nil
}

func getConfig(configDir, key string) (string, error) {
	settingsPath := filepath.Join(configDir, "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("key %q not found (no settings file)", key)
		}
		return "", fmt.Errorf("read settings: %w", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", fmt.Errorf("parse settings: %w", err)
	}

	// Support dotted keys (e.g., "permissions.allow")
	val := getNestedValue(raw, strings.Split(key, "."))
	if val == nil {
		return "", fmt.Errorf("key %q not found", key)
	}

	switch v := val.(type) {
	case string:
		return v, nil
	default:
		encoded, _ := json.MarshalIndent(v, "", "  ")
		return string(encoded), nil
	}
}

func setConfig(configDir, key, value string) (string, error) {
	settingsPath := filepath.Join(configDir, "settings.json")

	// Ensure config directory exists
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return "", fmt.Errorf("create config dir: %w", err)
	}

	var raw map[string]any
	data, err := os.ReadFile(settingsPath)
	if err == nil {
		if err := json.Unmarshal(data, &raw); err != nil {
			raw = make(map[string]any)
		}
	} else {
		raw = make(map[string]any)
	}

	// Try to parse value as JSON first, fall back to string
	var parsedValue any
	if err := json.Unmarshal([]byte(value), &parsedValue); err != nil {
		parsedValue = value
	}

	// Set nested value
	setNestedValue(raw, strings.Split(key, "."), parsedValue)

	// Write back
	encoded, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode settings: %w", err)
	}
	if err := os.WriteFile(settingsPath, encoded, 0o644); err != nil {
		return "", fmt.Errorf("write settings: %w", err)
	}

	return fmt.Sprintf("Set %s = %v", key, parsedValue), nil
}

func getNestedValue(m map[string]any, keys []string) any {
	if len(keys) == 0 {
		return nil
	}
	val, ok := m[keys[0]]
	if !ok {
		return nil
	}
	if len(keys) == 1 {
		return val
	}
	nested, ok := val.(map[string]any)
	if !ok {
		return nil
	}
	return getNestedValue(nested, keys[1:])
}

func setNestedValue(m map[string]any, keys []string, value any) {
	if len(keys) == 0 {
		return
	}
	if len(keys) == 1 {
		m[keys[0]] = value
		return
	}
	nested, ok := m[keys[0]].(map[string]any)
	if !ok {
		nested = make(map[string]any)
		m[keys[0]] = nested
	}
	setNestedValue(nested, keys[1:], value)
}

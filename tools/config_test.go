package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigToolCreation(t *testing.T) {
	tool := ConfigTool()
	if tool.Info.Name != "Config" {
		t.Errorf("name = %q", tool.Info.Name)
	}
}

func TestConfigValidateInput(t *testing.T) {
	tool := ConfigTool()

	if err := tool.ValidateInput(map[string]any{"setting": "model"}); err != nil {
		t.Errorf("valid setting should pass: %v", err)
	}
	if err := tool.ValidateInput(map[string]any{"setting": ""}); err == nil {
		t.Error("empty setting should fail")
	}
	if err := tool.ValidateInput(map[string]any{}); err == nil {
		t.Error("missing setting should fail")
	}
}

func TestConfigGetSet(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, ".eino-agent")
	_ = os.MkdirAll(configDir, 0o755)
	_ = os.Chdir(dir)

	tool := ConfigTool()

	// Set a value
	input := `{"setting":"model","value":"gpt-4o"}`
	result, err := tool.Execute(input)
	if err != nil {
		t.Fatal(err)
		return
	}
	if !strings.Contains(result, "gpt-4o") {
		t.Errorf("set result should contain value, got %q", result)
	}

	// Get the value back
	input = `{"setting":"model"}`
	result, err = tool.Execute(input)
	if err != nil {
		t.Fatal(err)
		return
	}
	if !strings.Contains(result, "gpt-4o") {
		t.Errorf("get result should contain value, got %q", result)
	}
}

func TestConfigNestedKey(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, ".eino-agent")
	_ = os.MkdirAll(configDir, 0o755)
	_ = os.Chdir(dir)

	tool := ConfigTool()

	input := `{"setting":"permissions.defaultMode","value":"acceptEdits"}`
	_, err := tool.Execute(input)
	if err != nil {
		t.Fatal(err)
		return
	}

	// Verify nested structure
	data, _ := os.ReadFile(filepath.Join(configDir, "settings.json"))
	var raw map[string]any
	_ = json.Unmarshal(data, &raw)

	perms, ok := raw["permissions"].(map[string]any)
	if !ok {
		t.Fatal("permissions key should be a map")
	}
	if perms["defaultMode"] != "acceptEdits" {
		t.Errorf("defaultMode = %v", perms["defaultMode"])
	}
}

func TestConfigValidationOptions(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, ".eino-agent")
	_ = os.MkdirAll(configDir, 0o755)
	_ = os.Chdir(dir)

	tool := ConfigTool()

	// Invalid theme option
	input := `{"setting":"theme","value":"neon"}`
	_, err := tool.Execute(input)
	if err == nil {
		t.Error("invalid theme should fail")
	}
	if !strings.Contains(err.Error(), "invalid value") {
		t.Errorf("error should mention invalid value: %v", err)
	}

	// Valid theme option
	input = `{"setting":"theme","value":"dark"}`
	_, err = tool.Execute(input)
	if err != nil {
		t.Errorf("valid theme should succeed: %v", err)
	}
}

func TestConfigBooleanValidation(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, ".eino-agent")
	_ = os.MkdirAll(configDir, 0o755)
	_ = os.Chdir(dir)

	tool := ConfigTool()

	// Invalid boolean
	input := `{"setting":"memory.enabled","value":"yes"}`
	_, err := tool.Execute(input)
	if err == nil {
		t.Error("invalid boolean should fail")
	}

	// Valid boolean
	input = `{"setting":"memory.enabled","value":"true"}`
	_, err = tool.Execute(input)
	if err != nil {
		t.Errorf("valid boolean should succeed: %v", err)
	}
}

func TestConfigList(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, ".eino-agent")
	_ = os.MkdirAll(configDir, 0o755)
	_ = os.WriteFile(filepath.Join(configDir, "settings.json"), []byte(`{"model":"test"}`), 0o644)
	_ = os.Chdir(dir)

	tool := ConfigTool()

	// Legacy list action
	input := `{"action":"list","setting":"_"}`
	result, err := tool.Execute(input)
	if err != nil {
		t.Fatal(err)
		return
	}
	if !strings.Contains(result, "model") {
		t.Errorf("list should show settings, got %q", result)
	}
}

package permission

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPersistRulesToNewFile(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, ".claude", "settings.local.json")

	err := addRulesToSettingsFile(filePath, []string{"Bash(npm *)", "Read"}, ActionAllow)
	if err != nil {
		t.Fatalf("addRulesToSettingsFile: %v", err)
		return
	}

	// Verify file contents.
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
		return
	}

	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("Unmarshal: %v", err)
		return
	}

	perms, ok := settings["permissions"].(map[string]any)
	if !ok {
		t.Fatal("permissions section missing")
	}
	allow := toStringSlice(perms["allow"])
	if len(allow) != 2 {
		t.Fatalf("expected 2 allow rules, got %d: %v", len(allow), allow)
	}
	if allow[0] != "Bash(npm *)" || allow[1] != "Read" {
		t.Fatalf("unexpected rules: %v", allow)
	}
}

func TestPersistRulesToExistingFile(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "settings.json")

	// Pre-create file with other keys.
	existing := map[string]any{
		"model": "claude-3-opus",
		"permissions": map[string]any{
			"allow": []any{"Read"},
		},
	}
	data, _ := json.MarshalIndent(existing, "", "  ")
	_ = os.MkdirAll(filepath.Dir(filePath), 0o755)
	_ = os.WriteFile(filePath, data, 0o644)

	err := addRulesToSettingsFile(filePath, []string{"Bash(go test *)"}, ActionAllow)
	if err != nil {
		t.Fatalf("addRulesToSettingsFile: %v", err)
		return
	}

	// Read back and verify.
	data, _ = os.ReadFile(filePath)
	var settings map[string]any
	_ = json.Unmarshal(data, &settings)

	// Other keys preserved.
	if settings["model"] != "claude-3-opus" {
		t.Fatal("model key lost")
	}

	perms := settings["permissions"].(map[string]any)
	allow := toStringSlice(perms["allow"])
	if len(allow) != 2 {
		t.Fatalf("expected 2 allow rules, got %d: %v", len(allow), allow)
	}
	if allow[0] != "Read" || allow[1] != "Bash(go test *)" {
		t.Fatalf("unexpected rules: %v", allow)
	}
}

func TestPersistDuplicateRule(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "settings.json")

	// Add a rule.
	err := addRulesToSettingsFile(filePath, []string{"Bash(npm *)"}, ActionAllow)
	if err != nil {
		t.Fatal(err)
		return
	}

	// Add the same rule again.
	err = addRulesToSettingsFile(filePath, []string{"Bash(npm *)"}, ActionAllow)
	if err != nil {
		t.Fatal(err)
		return
	}

	// Should still have only one.
	data, _ := os.ReadFile(filePath)
	var settings map[string]any
	_ = json.Unmarshal(data, &settings)
	perms := settings["permissions"].(map[string]any)
	allow := toStringSlice(perms["allow"])
	if len(allow) != 1 {
		t.Fatalf("expected 1 allow rule after dedup, got %d: %v", len(allow), allow)
	}
}

func TestRemoveRules(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "settings.json")

	// Seed with rules.
	err := addRulesToSettingsFile(filePath, []string{"Bash(npm *)", "Read", "Edit"}, ActionAllow)
	if err != nil {
		t.Fatal(err)
		return
	}

	// Remove one rule.
	err = removeRulesFromSettingsFile(filePath, []string{"Read"}, ActionAllow)
	if err != nil {
		t.Fatal(err)
		return
	}

	data, _ := os.ReadFile(filePath)
	var settings map[string]any
	_ = json.Unmarshal(data, &settings)
	perms := settings["permissions"].(map[string]any)
	allow := toStringSlice(perms["allow"])
	if len(allow) != 2 {
		t.Fatalf("expected 2 allow rules after removal, got %d: %v", len(allow), allow)
	}
	for _, r := range allow {
		if r == "Read" {
			t.Fatal("Read rule should have been removed")
		}
	}
}

func TestFormatRuleString(t *testing.T) {
	cases := []struct {
		tool, pattern, want string
	}{
		{"Read", "", "Read"},
		{"Bash", "npm *", "Bash(npm *)"},
		{"Edit", "/home/user/project/*", "Edit(/home/user/project/*)"},
		{"Bash", "echo \\(hello\\)", "Bash(echo \\\\\\(hello\\\\\\))"},
	}
	for _, tc := range cases {
		got := FormatRuleString(tc.tool, tc.pattern)
		if got != tc.want {
			t.Errorf("FormatRuleString(%q, %q) = %q, want %q", tc.tool, tc.pattern, got, tc.want)
		}
	}
}

func TestFormatRuleRoundTrip(t *testing.T) {
	cases := []struct {
		rule string
	}{
		{"Bash(npm *)"},
		{"Read"},
		{"Edit(/home/user/project/*)"},
	}
	for _, tc := range cases {
		toolName, inputPattern := parseRuleValueString(tc.rule)
		got := FormatRuleString(toolName, inputPattern)
		if got != tc.rule {
			t.Errorf("round-trip failed: %q → (%q, %q) → %q", tc.rule, toolName, inputPattern, got)
		}
	}
}

func TestBuildRuleFromInvocation(t *testing.T) {
	cwd := "/home/user/project"

	cases := []struct {
		name  string
		tool  string
		input map[string]any
		want  string
	}{
		{
			name:  "bash single command",
			tool:  "Bash",
			input: map[string]any{"command": "npm install"},
			want:  "Bash(npm *)",
		},
		{
			name:  "bash single word",
			tool:  "Bash",
			input: map[string]any{"command": "ls"},
			want:  "Bash(ls)",
		},
		{
			name:  "read file",
			tool:  "Read",
			input: map[string]any{"file_path": "/home/user/project/src/main.go"},
			want:  "Read(/home/user/project/src/*)",
		},
		{
			name:  "edit file",
			tool:  "Edit",
			input: map[string]any{"file_path": "src/main.go"},
			want:  "Edit(/home/user/project/src/*)",
		},
		{
			name:  "unknown tool",
			tool:  "WebFetch",
			input: map[string]any{"url": "https://example.com"},
			want:  "WebFetch",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildRuleFromInvocation(tc.tool, tc.input, cwd)
			if got != tc.want {
				t.Errorf("BuildRuleFromInvocation(%q, %v, %q) = %q, want %q",
					tc.tool, tc.input, cwd, got, tc.want)
			}
		})
	}
}

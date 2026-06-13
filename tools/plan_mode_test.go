package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetPlanFilePath(t *testing.T) {
	cwd := "/project"
	got := GetPlanFilePath(cwd, "")
	want := filepath.Join("/project", ".claude", "PLAN.md")
	if got != want {
		t.Errorf("GetPlanFilePath(%q, %q) = %q, want %q", cwd, "", got, want)
	}

	gotAgent := GetPlanFilePath(cwd, "agent-1")
	wantAgent := filepath.Join("/project", ".claude", "plan-agent-1.md")
	if gotAgent != wantAgent {
		t.Errorf("GetPlanFilePath with agent = %q, want %q", gotAgent, wantAgent)
	}
}

func TestSaveAndGetPlan(t *testing.T) {
	dir := t.TempDir()
	content := "## My Plan\n\n1. Step one\n2. Step two"

	err := SavePlan(dir, "", content)
	if err != nil {
		t.Fatal(err)
	}

	got := GetPlan(dir, "")
	if got != content {
		t.Errorf("GetPlan = %q, want %q", got, content)
	}
}

func TestGetPlanMissing(t *testing.T) {
	dir := t.TempDir()
	got := GetPlan(dir, "")
	if got != "" {
		t.Errorf("GetPlan on missing file = %q, want empty", got)
	}
}

func TestSaveAndGetPlanWithAgent(t *testing.T) {
	dir := t.TempDir()
	content := "Agent-specific plan"

	err := SavePlan(dir, "explore-agent", content)
	if err != nil {
		t.Fatal(err)
	}

	got := GetPlan(dir, "explore-agent")
	if got != content {
		t.Errorf("GetPlan with agent = %q, want %q", got, content)
	}

	mainPlan := GetPlan(dir, "")
	if mainPlan != "" {
		t.Error("main plan should be empty when only agent plan saved")
	}
}

func TestExitPlanModeToolCreation(t *testing.T) {
	tool := ExitPlanModeTool()
	if tool.Info.Name != "ExitPlanMode" {
		t.Errorf("name = %q", tool.Info.Name)
	}
	if tool.NeedsPermissions != true {
		t.Error("ExitPlanMode should require permissions")
	}
	if tool.IsReadOnly {
		t.Error("ExitPlanMode should not be classified as generally read-only")
	}
	if !tool.IsPlanModeTransition {
		t.Error("ExitPlanMode should be classified as a plan-mode transition")
	}
}

func TestExitPlanModeExecuteEmptyPlan(t *testing.T) {
	tool := ExitPlanModeTool()
	result, err := tool.Execute("{}")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "approved exiting plan mode") {
		t.Errorf("empty plan result = %q", result)
	}
}

func TestExitPlanModeExecuteWithPlan(t *testing.T) {
	dir := t.TempDir()
	os.Chdir(dir)

	SavePlan(dir, "", "## Plan\n\n- Do the thing")

	tool := ExitPlanModeTool()
	result, err := tool.Execute("{}")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "Approved Plan") {
		t.Errorf("result should contain approved plan, got %q", result)
	}
	if !strings.Contains(result, "Do the thing") {
		t.Errorf("result should contain plan content")
	}
}

func TestExitPlanModeWithAllowedPrompts(t *testing.T) {
	dir := t.TempDir()
	os.Chdir(dir)

	SavePlan(dir, "", "## Plan\n\nRun tests")

	tool := ExitPlanModeTool()
	input := `{"allowedPrompts":[{"tool":"Bash","prompt":"run tests"}]}`
	result, err := tool.Execute(input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "Allowed Actions") {
		t.Errorf("result should contain allowed actions section")
	}
	if !strings.Contains(result, "run tests") {
		t.Errorf("result should contain the allowed prompt")
	}
}

func TestEnterPlanModeToolCreation(t *testing.T) {
	tool := EnterPlanModeTool()
	if tool.Info.Name != "EnterPlanMode" {
		t.Errorf("name = %q", tool.Info.Name)
	}
	if !tool.IsReadOnly {
		t.Error("EnterPlanMode should be read-only")
	}
	if !tool.IsPlanModeTransition {
		t.Error("EnterPlanMode should be classified as a plan-mode transition")
	}
}

func TestPlanFilePathCreatesDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "subdir", ".claude", "PLAN.md")
	err := os.MkdirAll(filepath.Dir(path), 0755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(path)); os.IsNotExist(err) {
		t.Error("directory should exist after MkdirAll")
	}
}

func TestAllowedPromptParsing(t *testing.T) {
	input := `{"allowedPrompts":[{"tool":"Bash","prompt":"run tests"},{"tool":"Bash","prompt":"install deps"}]}`
	var parsed ExitPlanModeInput
	if err := json.Unmarshal([]byte(input), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.AllowedPrompts) != 2 {
		t.Fatalf("got %d prompts, want 2", len(parsed.AllowedPrompts))
	}
	if parsed.AllowedPrompts[0].Tool != "Bash" {
		t.Errorf("tool = %q", parsed.AllowedPrompts[0].Tool)
	}
	if parsed.AllowedPrompts[1].Prompt != "install deps" {
		t.Errorf("prompt = %q", parsed.AllowedPrompts[1].Prompt)
	}
}

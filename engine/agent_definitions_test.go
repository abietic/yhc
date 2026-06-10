package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAgentDefinitionsLoadsProjectAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	agentsDir := filepath.Join(root, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `---
name: verifier
description: Verify a change without modifying files
tools: Read, Grep, Glob
disallowedTools:
  - Edit
  - Write
permissionMode: plan
maxTurns: 18
---
You are a verification specialist. Report evidence for every conclusion.
`
	path := filepath.Join(agentsDir, "verifier.md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	defs, errs := LoadAgentDefinitions(root)
	if len(errs) != 0 {
		t.Fatalf("LoadAgentDefinitions errors: %v", errs)
	}
	def, ok := defs["verifier"]
	if !ok {
		t.Fatal("project agent was not loaded")
	}
	if def.Source != agentSourceProject || def.FilePath != path {
		t.Fatalf("unexpected source: %#v", def)
	}
	if def.MaxTurns != 18 || !def.ReadOnly || def.PermissionMode != "plan" {
		t.Fatalf("frontmatter was not applied: %#v", def)
	}
	if def.SystemPrompt != "You are a verification specialist. Report evidence for every conclusion." {
		t.Fatalf("unexpected prompt: %q", def.SystemPrompt)
	}

	exec := &SubAgentExecutor{AgentDefinitions: defs}
	if got := exec.defaultMaxTurns("VERIFIER"); got != 18 {
		t.Fatalf("defaultMaxTurns = %d, want 18", got)
	}
	if got := exec.agentTypeDescription("verifier"); got != def.SystemPrompt {
		t.Fatalf("agentTypeDescription = %q, want custom prompt", got)
	}
}

func TestLoadAgentDefinitionsProjectOverridesBuiltIn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	agentsDir := filepath.Join(root, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `---
name: Explore
description: Project-specific exploration agent
maxTurns: 40
---
Use the project's exploration procedure.
`
	if err := os.WriteFile(filepath.Join(agentsDir, "explore.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	defs, errs := LoadAgentDefinitions(root)
	if len(errs) != 0 {
		t.Fatalf("LoadAgentDefinitions errors: %v", errs)
	}
	if defs["Explore"].Source != agentSourceProject || defs["Explore"].MaxTurns != 40 {
		t.Fatalf("project definition did not override built-in: %#v", defs["Explore"])
	}
}

func TestLoadAgentDefinitionsSkipsDocumentationAndReportsMalformedAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	agentsDir := filepath.Join(root, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentsDir, "README.md"), []byte("not frontmatter"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := "---\nname: bad\n---\nprompt\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "bad.md"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}

	defs, errs := LoadAgentDefinitions(root)
	if len(errs) != 1 {
		t.Fatalf("errors = %v, want one parse error", errs)
	}
	if _, ok := defs["bad"]; ok {
		t.Fatal("malformed agent should not be active")
	}
}

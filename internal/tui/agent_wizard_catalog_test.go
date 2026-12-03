package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/plugins"
)

func TestAgentWizardReadsActiveCatalogAndRefreshesAfterSave(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	dir := filepath.Join(root, "team-agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "team.md"), []byte("---\nname: team\ndescription: Project reviewer\n---\ninspect project\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := engine.QueryEngineConfig{CWD: root, TranscriptDir: t.TempDir()}
	profile, err := plugins.NewRuntimeProfile(engine.NewAgentDefinitionDirsModule("test.dirs", func(cwd string) []string {
		return []string{filepath.Join(cwd, "team-agents")}
	}))
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeProfile = profile
	app := newTestApp(80, 24)
	app.engine = engine.NewQueryEngine(cfg)
	t.Cleanup(app.engine.Close)
	app.openAgentWizardEdit("TEAM")
	if app.state != StateAgentWizard || app.agentWizard.instructionsArea.Value() != "inspect project" {
		t.Fatal("editor did not resolve configured project source")
	}
	app.popDialog(StateAgentWizard)
	result := &AgentWizardResult{Name: "reviewer", Description: "UI saved description", Instructions: "UI saved prompt", Tools: []string{"Read"}}
	app.saveAgentFromWizard(result)
	app.openAgentWizardEdit("REVIEWER")
	if app.state != StateAgentWizard || app.agentWizard.descriptionInput.Value() != result.Description || app.agentWizard.instructionsArea.Value() != result.Instructions {
		t.Fatal("wizard did not read back the saved definition")
	}
	if def, ok := app.engine.AgentDefinition("reviewer"); !ok || def.SystemPrompt != result.Instructions {
		t.Fatal("saved definition absent from live engine")
	}
}

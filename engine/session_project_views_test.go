package engine

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
)

func TestPreparedProjectViewsKeepActiveAndStagedSessionsSeparate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a, b, transcripts := t.TempDir(), t.TempDir(), t.TempDir()
	for root, marker := range map[string]string{a: "A", b: "B"} {
		writeReviewerDefinition(t, filepath.Join(root, ".claude", "agents"), marker)
		writeProjectGreeting(t, root, "from "+marker)
	}
	writeP234aRestoreSource(t, transcripts, "target", b)

	failTarget := true
	activateFailure := errors.New("target project views activation failed")
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
		Name:            "test.project-views",
		SessionRequires: []string{"engine.session"},
		Configure: func(f *plugins.RuntimeFactories) error {
			f.LoadSkills = func(cwd string) (*skills.SkillRegistry, error) {
				registry := skills.NewSkillRegistry()
				marker := "A"
				if cwd == b {
					marker = "B"
				}
				registry.Register(&skills.Skill{Name: "project-" + marker, Content: marker})
				return registry, nil
			}
			return nil
		},
		Session: func(scope *plugins.ModuleScope) error {
			identity, err := plugins.SessionIdentityService.Get(scope)
			if err != nil {
				return err
			}
			if identity().SessionID == "target" && failTarget {
				failTarget = false
				return activateFailure
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	config := func(id, cwd string) QueryEngineConfig {
		cfg := p234aEngineConfig(t, transcripts, id)
		cfg.CWD, cfg.RuntimeProfile, cfg.ToolRegistry = cwd, profile, tools.NewBuiltinRegistry()
		cfg.SkillRegistry = nil
		cfg.ChatModel = &fixedResponseModel{response: "done"}
		return cfg
	}
	assertPreparedViews := func(t *testing.T, engine *QueryEngine, marker string) {
		t.Helper()
		if def, ok := engine.AgentDefinition("reviewer"); !ok || def.WhenToUse != "show-"+marker {
			t.Fatalf("reviewer definition does not use project %s", marker)
		}
		assertProjectGreeting(t, engine.GetCommandRegistry(), "from "+marker)
		if _, ok := engine.GetSkillRegistry().Get("project-" + marker); !ok {
			t.Fatalf("project-%s skill is unavailable", marker)
		}
	}
	assertViews := func(t *testing.T, engine *QueryEngine, marker string) {
		t.Helper()
		assertReviewerView(t, engine, marker)
		assertPreparedViews(t, engine, marker)
	}

	active := NewQueryEngine(config("active", a))
	t.Cleanup(active.Close)
	assertViews(t, active, "A")

	staged := NewRestoreStagingQueryEngine(config("staged-abort", a))
	if _, err := staged.ResumeSession(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	assertPreparedViews(t, staged, "B")
	assertViews(t, active, "A")
	if err := staged.AbortRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	staged.Close()
	assertViews(t, active, "A")

	retry := NewRestoreStagingQueryEngine(config("staged-retry", a))
	t.Cleanup(retry.Close)
	if _, err := retry.ResumeSession(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	if err := retry.CommitRestoreStaging(); !errors.Is(err, activateFailure) {
		t.Fatalf("first target activation = %v", err)
	}
	assertPreparedViews(t, retry, "B")
	assertViews(t, active, "A")
	if err := retry.CommitRestoreStaging(); err != nil {
		t.Fatal(err)
	}
	assertViews(t, retry, "B")
}

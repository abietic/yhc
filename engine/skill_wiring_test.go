package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/skills"
)

func TestQueryEngineLoadsProjectSkillsForCommands(t *testing.T) {
	dir := t.TempDir()
	skillsDir := filepath.Join(dir, ".claude", "skills")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		t.Fatal(err)
		return
	}
	content := "---\nname: local-check\ndescription: Check this project\n---\nRun the local check.\n"
	if err := os.WriteFile(filepath.Join(skillsDir, "local-check.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
		return
	}

	eng := NewQueryEngine(QueryEngineConfig{CWD: dir})
	t.Cleanup(eng.Close)
	if _, ok := eng.GetSkillRegistry().Get("local-check"); !ok {
		t.Fatal("project skill was not loaded into the engine registry")
	}

	result, err := eng.ensureCommandRegistry().Dispatch(
		context.Background(),
		commands.EntrypointPlain,
		&commands.CommandContext{CWD: dir, Engine: eng},
		"/skills",
	)
	if err != nil {
		t.Fatal(err)
		return
	}
	if result == nil || !strings.Contains(result.Output, "local-check") {
		t.Fatalf("/skills output does not include project skill: %#v", result)
		return
	}
}

func TestProjectSkillBindingAcrossRestore(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		staged, disabled, empty bool
	}{
		{name: "ordinary"},
		{name: "staged before replay", staged: true},
		{name: "disabled workspace tools", disabled: true},
		{name: "empty target", empty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := t.TempDir(), t.TempDir()
			var loads []string
			p, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "project-skills", Configure: func(f *plugins.RuntimeFactories) error {
				f.LoadSkills = func(cwd string) (*skills.SkillRegistry, error) {
					loads = append(loads, cwd)
					r := skills.NewSkillRegistry()
					name := "alpha"
					if cwd == b {
						if tc.empty {
							return nil, errors.New("skills unavailable")
						}
						name = "beta"
					}
					r.Register(&skills.Skill{Name: name, Content: name + " instructions"})
					return r, nil
				}
				return nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			if tc.disabled {
				p, err = p.WithModules(map[string]bool{"yhc.tools.workspace": false})
				if err != nil {
					t.Fatal(err)
				}
			}
			reg, err := p.NewToolRegistry()
			if err != nil {
				t.Fatal(err)
			}
			cfg := QueryEngineConfig{SessionID: "current", CWD: a, TranscriptDir: t.TempDir(), RuntimeProfile: p, ToolRegistry: reg, ChatModel: &fixedResponseModel{response: "done"}}
			e, err := openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{restoreStaging: tc.staged})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(e.Close)
			commandView := e.GetCommandRegistry()
			if tc.staged && len(loads) != 0 {
				t.Fatalf("passive staging loaded %v", loads)
			}
			if !tc.staged && commandView.GetFor(commands.EntrypointPlain, "skill:alpha") == nil {
				t.Fatal("A has no /skill:alpha")
			}
			transcripts := filepath.Join(b, "transcripts")
			record := writeEngineSelectedSession(t, transcripts, "target", "stored prompt")
			resumed, err := e.ResumeSessionInfo(t.Context(), session.SessionInfo{SessionID: "target", CWD: b, TranscriptDir: transcripts, TranscriptPath: record.Path()})
			if err != nil {
				t.Fatal(err)
			}
			if commandView.GetFor(commands.EntrypointPlain, "skill:alpha") != nil || (commandView.GetFor(commands.EntrypointPlain, "skill:beta") != nil) == tc.empty {
				t.Fatal("replay commands do not match B")
			}
			if tc.empty && !strings.Contains(strings.Join(resumed.Warnings, " "), "skills unavailable") {
				t.Fatalf("missing skill diagnostic: %v", resumed.Warnings)
			}
			if tc.staged {
				if err := e.CommitRestoreStaging(); err != nil {
					t.Fatal(err)
				}
			}
			want := []string{a, b}
			if tc.staged {
				want = []string{b}
			}
			if !slices.Equal(want, loads) {
				t.Fatalf("loads %v, want %v", loads, want)
			}
			if e.subagentExecutor == nil || e.subagentExecutor.SkillRegistry != e.GetSkillRegistry() {
				t.Fatal("child did not inherit target skills")
			}
			impl, ok := reg.Get("Skill")
			if ok == tc.disabled {
				t.Fatalf("Skill present = %v", ok)
			}
			if ok {
				if strings.Contains(impl.Info.Desc, "alpha") {
					t.Fatal("A still visible")
				}
				if !tc.empty {
					output, err := impl.ExecuteCtx(t.Context(), `{"skill":"beta"}`)
					if err != nil || !strings.Contains(output, "beta instructions") {
						t.Fatalf("B dispatch = %q, %v", output, err)
					}
				}
			}
		})
	}
}

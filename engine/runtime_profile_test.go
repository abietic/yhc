package engine

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
)

// A real cross-directory resume must rebind both project-scoped loaders and
// retain the same compiled modules for subsequent child sessions.
func TestRuntimeProfileSurvivesCrossProjectResume(t *testing.T) {
	cwd, other := t.TempDir(), t.TempDir()
	var skillDirs, hookDirs []string
	var identity func() plugins.SessionIdentity
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "project-notes", SessionRequires: []string{"engine.session"}, Session: func(scope *plugins.ModuleScope) error {
		var err error
		identity, err = plugins.SessionIdentityService.Get(scope)
		return err
	}, Configure: func(f *plugins.RuntimeFactories) error {
		f.LoadSkills = func(dir string) (*skills.SkillRegistry, error) {
			skillDirs = append(skillDirs, dir)
			r := skills.NewSkillRegistry()
			r.Register(&skills.Skill{Name: "note", Content: dir})
			return r, nil
		}
		f.LoadShellHooks = func(dir string) (*hooks.ShellHookConfig, error) {
			hookDirs = append(hookDirs, dir)
			return &hooks.ShellHookConfig{}, nil
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	transcripts := filepath.Join(other, "transcripts")
	record := writeEngineSelectedSession(t, transcripts, "selected", "stored prompt")
	e := NewQueryEngine(QueryEngineConfig{SessionID: "current", CWD: cwd, TranscriptDir: t.TempDir(), RuntimeProfile: profile, ToolRegistry: tools.NewBuiltinRegistry(), ChatModel: &fixedResponseModel{response: "done"}, CommandEntrypoint: commands.EntrypointPlain})
	t.Cleanup(e.Close)
	if _, err := e.ResumeSessionInfo(t.Context(), session.SessionInfo{SessionID: "selected", CWD: other, TranscriptDir: transcripts, TranscriptPath: record.Path()}); err != nil {
		t.Fatal(err)
	}
	if got := identity(); got.SessionID != "selected" || got.CWD != other {
		t.Fatalf("resumed scope identity = %#v", got)
	}
	if !slices.Equal(skillDirs, []string{cwd, other}) || !slices.Equal(hookDirs, []string{cwd, other}) {
		t.Fatalf("skill roots %v, hook roots %v", skillDirs, hookDirs)
	}
	note, ok := e.GetSkillRegistry().Get("note")
	if !ok || note.Content != other || e.GetCommandRegistry().GetFor(commands.EntrypointPlain, "skill:note") == nil {
		t.Fatal("resumed project skill missing from active generation")
	}
	if e.subagentExecutor == nil || e.subagentExecutor.RuntimeProfile != profile {
		t.Fatal("child lost host profile")
	}
}

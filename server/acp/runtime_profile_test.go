package acp

import (
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/skills"
)

func TestRuntimeProfileACPNewAndResumedHosts(t *testing.T) {
	cwd := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	var skillsLoaded, hooksLoaded int
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "example", Configure: func(f *plugins.RuntimeFactories) error {
		f.LoadSkills = func(dir string) (*skills.SkillRegistry, error) {
			skillsLoaded++
			r := skills.NewSkillRegistry()
			r.Register(&skills.Skill{Name: "example", Content: dir})
			return r, nil
		}
		f.LoadShellHooks = func(string) (*hooks.ShellHookConfig, error) { hooksLoaded++; return nil, nil }
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewAgent(Config{CWD: cwd, RuntimeProfile: profile})
	if err != nil {
		t.Fatal(err)
	}
	a.mockModel = &mockChatModel{}
	for _, construct := range []func() (*engine.QueryEngine, error){
		func() (*engine.QueryEngine, error) { return a.createEngine("new", cwd) },
		func() (*engine.QueryEngine, error) { return a.createEngineForSession("resumed", cwd) },
	} {
		eng, err := construct()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(eng.Close)
		example, ok := eng.GetSkillRegistry().Get("example")
		if !ok || example.Content != cwd {
			t.Fatal("missing profile skill")
		}
	}
	if skillsLoaded != 2 || hooksLoaded != 2 {
		t.Fatalf("skill and hook loads = %d and %d", skillsLoaded, hooksLoaded)
	}
}

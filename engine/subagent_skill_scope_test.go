package engine

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func TestWorktreeChildKeepsParentSkillToolBinding(t *testing.T) {
	parentDir, childDir := t.TempDir(), t.TempDir()
	parent := skills.NewSkillRegistry()
	parent.Register(&skills.Skill{Name: "note", Description: "parent catalog", Content: "parent instructions"})
	child := skills.NewSkillRegistry()
	child.Register(&skills.Skill{Name: "note", Description: "child catalog", Content: "child instructions"})

	var childBuilds, childCalls atomic.Int32
	profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "child-skill", Configure: func(f *plugins.RuntimeFactories) error {
		f.WorktreeSkills = func(*skills.SkillRegistry, string) (*skills.SkillRegistry, error) { return child, nil }
		f.SkillTool = func(registry *skills.SkillRegistry) tools.ToolImpl {
			impl := tools.SkillToolForRegistry(registry)
			// A linked implementation may capture its catalog in Execute.
			impl.ExecuteCtx = nil
			if registry == child {
				childBuilds.Add(1)
				run := impl.Execute
				impl.Execute = func(input string) (string, error) { childCalls.Add(1); return run(input) }
			}
			return impl
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}

	registry := tools.NewRegistry()
	// A standalone executor can borrow a caller-owned dispatch registry.
	registry.Register(profile.Factories().SkillTool(parent))
	mdl := &canonicalScriptModel{responses: []canonicalModelResponse{
		{chunks: []*schema.Message{schema.AssistantMessage("", []schema.ToolCall{canonicalNamedToolCall("first", "Skill", `{"skill":"note"}`)})}},
		{chunks: []*schema.Message{schema.AssistantMessage("", []schema.ToolCall{canonicalNamedToolCall("second", "Skill", `{"skill":"note"}`)})}},
		{chunks: []*schema.Message{schema.AssistantMessage("finished", nil)}},
	}}
	executor := NewSubAgentExecutor(mdl, registry, parentDir)
	executor.RuntimeProfile = profile
	executor.SkillRegistry = parent

	if _, err := executor.ExecuteAgent(t.Context(), tools.AgentExecOptions{
		Task: "complete the scoped task", SessionID: "child", ThreadID: "child", AgentID: "child", CWD: childDir,
		Isolation: "worktree", TranscriptDir: t.TempDir(), AllowedTools: []string{"Skill"}, Mode: "bypassPermissions",
	}); err != nil {
		t.Fatal(err)
	}

	if childBuilds.Load() != 1 || childCalls.Load() != 2 {
		t.Fatalf("worktree Skill built %d times and called %d times; want one instance for two calls", childBuilds.Load(), childCalls.Load())
	}
	shared, ok := registry.Get("Skill")
	if !ok || strings.Contains(shared.Info.Desc, "child") || !strings.Contains(shared.Info.Desc, "parent catalog") {
		t.Fatalf("shared parent Skill description = %#v", shared.Info)
	}
	output, err := shared.ExecuteCtx(context.Background(), `{"skill":"note"}`)
	if err != nil || !strings.Contains(output, "parent instructions") {
		t.Fatalf("shared parent Skill dispatch = %q, %v", output, err)
	}
}

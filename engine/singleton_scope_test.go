package engine

import (
	"context"
	"testing"

	"github.com/abietic/yhc/tools"
)

func TestAgentRunnerIsolationBetweenEngines(t *testing.T) {
	runner1 := tools.NewAgentRunner(2)
	runner2 := tools.NewAgentRunner(4)

	ctx := context.Background()
	ctx1 := tools.WithAgentRunner(ctx, runner1)
	ctx2 := tools.WithAgentRunner(ctx, runner2)

	got1 := tools.AgentRunnerFromCtx(ctx1)
	got2 := tools.AgentRunnerFromCtx(ctx2)

	if got1 != runner1 {
		t.Error("ctx1 should return runner1")
	}
	if got2 != runner2 {
		t.Error("ctx2 should return runner2")
	}
	if got1 == got2 {
		t.Error("runners should be different instances")
	}

	// Bare context falls back to DefaultAgentRunner
	gotDefault := tools.AgentRunnerFromCtx(ctx)
	if gotDefault != tools.DefaultAgentRunner {
		t.Error("bare context should fall back to DefaultAgentRunner")
	}
}

func TestMCPManagerIsolationBetweenEngines(t *testing.T) {
	mgr1 := tools.NewMCPToolManager()
	mgr2 := tools.NewMCPToolManager()

	ctx := context.Background()
	ctx1 := tools.WithMCPManager(ctx, mgr1)
	ctx2 := tools.WithMCPManager(ctx, mgr2)

	got1 := tools.MCPManagerFromCtx(ctx1)
	got2 := tools.MCPManagerFromCtx(ctx2)

	if got1 != mgr1 {
		t.Error("ctx1 should return mgr1")
	}
	if got2 != mgr2 {
		t.Error("ctx2 should return mgr2")
	}
	if got1 == got2 {
		t.Error("managers should be different instances")
	}
}

func TestSkillRegistryIsolationBetweenEngines(t *testing.T) {
	reg1 := tools.SkillRegistryFromCtx(context.Background())
	// Should fall back to DefaultSkillRegistry
	if reg1 != tools.DefaultSkillRegistry {
		t.Error("bare context should fall back to DefaultSkillRegistry")
	}
}

func TestWebFetchSideModelPerEngine(t *testing.T) {
	// Bare context falls back to global
	got := tools.WebFetchModelFromCtx(context.Background())
	if got != tools.WebFetchSideModel {
		t.Error("bare context should fall back to WebFetchSideModel")
	}
}

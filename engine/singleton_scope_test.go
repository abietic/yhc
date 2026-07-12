package engine

import (
	"context"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
)

type engineIsolationExecutor struct {
	entered chan<- string
}

func (e engineIsolationExecutor) ExecuteAgent(ctx context.Context, opts tools.AgentExecOptions) (*tools.AgentExecResult, error) {
	e.entered <- opts.Task
	<-ctx.Done()
	return nil, ctx.Err()
}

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

func TestConcurrentEnginesOwnAndShutdownIndependentRuntimes(t *testing.T) {
	engine1 := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
	engine2 := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
	t.Cleanup(engine1.Close)
	t.Cleanup(engine2.Close)
	if engine1.agentRunner == engine2.agentRunner || engine1.GetMCPManager() == engine2.GetMCPManager() {
		t.Fatal("top-level engines unexpectedly share runtime dependencies")
	}

	entered := make(chan string, 2)
	engine1.agentRunner.SetExecutor(engineIsolationExecutor{entered: entered})
	engine2.agentRunner.SetExecutor(engineIsolationExecutor{entered: entered})
	agent1, err := tools.RunAgentBackground(context.Background(), engine1.agentRunner, tools.AgentExecOptions{Task: "engine-1"})
	if err != nil {
		t.Fatal(err)
	}
	agent2, err := tools.RunAgentBackground(context.Background(), engine2.agentRunner, tools.AgentExecOptions{Task: "engine-2"})
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool, 2)
	for len(seen) < 2 {
		select {
		case task := <-entered:
			seen[task] = true
		case <-time.After(time.Second):
			t.Fatal("concurrent engine agents did not start")
		}
	}

	engine1.Close()
	first, _ := engine1.agentRunner.GetAgentSnapshot(agent1.ID)
	second, _ := engine2.agentRunner.GetAgentSnapshot(agent2.ID)
	if first.Status != "aborted" {
		t.Fatalf("closed engine Agent status = %q, want aborted", first.Status)
	}
	if second.Status != "running" {
		t.Fatalf("other engine Agent status = %q, want running", second.Status)
	}
}

func TestCloneFileStateCacheIsMutationIsolated(t *testing.T) {
	parent := NewFileStateCache()
	parent.ReadFiles["parent.go"] = true
	child := cloneFileStateCache(parent)
	child.mu.Lock()
	child.ReadFiles["child.go"] = true
	child.mu.Unlock()

	parent.mu.RLock()
	_, leaked := parent.ReadFiles["child.go"]
	parent.mu.RUnlock()
	if leaked {
		t.Fatal("child file-state mutation leaked into parent")
	}
}

var _ tools.AgentExecutor = engineIsolationExecutor{}

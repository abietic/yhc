package engine

import (
	"errors"
	"sync"
	"testing"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
)

type subagentFactoryObservation struct {
	model    model.BaseChatModel
	registry *tools.Registry
	cwd      string
	executor *SubAgentExecutor
}

func TestSubagentExecutorModuleCreatesIndependentInheritedExecutors(t *testing.T) {
	var mu sync.Mutex
	observations := make(map[string]subagentFactoryObservation)
	profile, err := plugins.NewRuntimeProfile(NewSubAgentExecutorModule(
		"test.subagents",
		func(chatModel model.BaseChatModel, registry *tools.Registry, cwd string) (*SubAgentExecutor, error) {
			executor := NewSubAgentExecutor(chatModel, registry, cwd)
			mu.Lock()
			observations[cwd] = subagentFactoryObservation{
				model:    chatModel,
				registry: registry,
				cwd:      cwd,
				executor: executor,
			}
			mu.Unlock()
			return executor, nil
		},
	))
	if err != nil {
		t.Fatal(err)
	}

	type rootFixture struct {
		cwd       string
		model     *fixedResponseModel
		registry  *tools.Registry
		approvals *permission.ApprovalTracker
		tasks     *tools.TaskManager
		mcp       *tools.MCPToolManager
		engine    *QueryEngine
	}
	newRoot := func(id string) rootFixture {
		t.Helper()
		cwd := t.TempDir()
		fixture := rootFixture{
			cwd:       cwd,
			model:     &fixedResponseModel{response: "child complete"},
			registry:  tools.NewBuiltinRegistry(),
			approvals: permission.NewApprovalTracker(),
			tasks:     tools.NewTaskManager(),
			mcp:       tools.NewMCPToolManager(),
		}
		engine, err := OpenQueryEngine(QueryEngineConfig{
			RuntimeProfile:  profile,
			SessionID:       "root-" + id,
			ThreadID:        "root-" + id,
			CWD:             cwd,
			TranscriptDir:   cwd,
			ChatModel:       fixture.model,
			ToolRegistry:    fixture.registry,
			ApprovalTracker: fixture.approvals,
			TaskManager:     fixture.tasks,
			MCPManager:      fixture.mcp,
			PermissionMode:  permission.ModeBypassPermissions,
		})
		if err != nil {
			t.Fatal(err)
		}
		fixture.engine = engine
		t.Cleanup(engine.Close)
		return fixture
	}

	left, right := newRoot("left"), newRoot("right")
	for _, fixture := range []rootFixture{left, right} {
		mu.Lock()
		observed := observations[fixture.cwd]
		mu.Unlock()
		if observed.executor != fixture.engine.subagentExecutor ||
			observed.model != fixture.model || observed.registry != fixture.registry {
			t.Fatalf("factory result for %q = %#v, engine executor = %p", fixture.cwd, observed, fixture.engine.subagentExecutor)
		}
		executor := fixture.engine.subagentExecutor
		if executor.ParentApprovals != fixture.approvals ||
			executor.TaskManager != fixture.tasks || executor.MCPManager != fixture.mcp ||
			executor.PermissionMode != permission.ModeBypassPermissions ||
			executor.AgentRunner != fixture.engine.agentRunner ||
			executor.ExecutionBindings != fixture.engine.executionBindings ||
			executor.ExecutionPolicy != fixture.engine.executionPolicy {
			t.Fatalf("executor for %q did not inherit the root runtime dependencies", fixture.cwd)
		}
		executor.ParentFileState.ReadFiles["parent-owned.go"] = true
		result, err := executor.ExecuteAgent(t.Context(), tools.AgentExecOptions{
			Task: "finish this child task", SubagentType: "general-purpose", TranscriptDir: fixture.cwd,
		})
		if err != nil || result == nil || result.Result != "child complete" {
			t.Fatalf("child execution for %q result=%#v err=%v", fixture.cwd, result, err)
		}
		mu.Lock()
		child := observations[fixture.cwd].executor
		mu.Unlock()
		if child == nil || child == executor || child.TaskManager != fixture.tasks ||
			child.AgentRunner != executor.AgentRunner || child.ParentApprovals != fixture.approvals ||
			child.ToolRegistry != fixture.registry || child.MCPManager != fixture.mcp ||
			child.logicalWorkAdapter != executor.logicalWorkAdapter ||
			child.ParentFileState == executor.ParentFileState ||
			!child.ParentFileState.ReadFiles["parent-owned.go"] {
			t.Fatalf("child of %q did not inherit the active root owners", fixture.cwd)
		}
		if _, err := fixture.tasks.CreateWithError("after child", "parent remains active", "", nil); err != nil {
			t.Fatalf("parent task manager after child for %q: %v", fixture.cwd, err)
		}
	}
	if left.engine.subagentExecutor == right.engine.subagentExecutor ||
		left.engine.subagentExecutor.TaskManager == right.engine.subagentExecutor.TaskManager ||
		left.engine.subagentExecutor.MCPManager == right.engine.subagentExecutor.MCPManager {
		t.Fatal("independent roots shared a subagent executor dependency")
	}
}

func TestSubagentExecutorModuleFactoryFailureDoesNotPublishRootOwnership(t *testing.T) {
	want := errors.New("reject subagent executor")
	profile, err := plugins.NewRuntimeProfile(NewSubAgentExecutorModule(
		"test.broken-subagents",
		func(model.BaseChatModel, *tools.Registry, string) (*SubAgentExecutor, error) {
			return nil, want
		},
	))
	if err != nil {
		t.Fatal(err)
	}
	tasks := tools.NewTaskManager()
	runner := tools.NewAgentRunner(1)
	cfg := QueryEngineConfig{
		RuntimeProfile: profile,
		SessionID:      "factory-failure",
		CWD:            t.TempDir(),
		TranscriptDir:  t.TempDir(),
		ChatModel:      &fixedResponseModel{response: "unused"},
		ToolRegistry:   tools.NewBuiltinRegistry(),
		TaskManager:    tasks,
		AgentRunner:    runner,
	}
	engine, err := OpenQueryEngine(cfg)
	if engine != nil || !errors.Is(err, want) {
		t.Fatalf("OpenQueryEngine result engine=%p err=%v, want factory error", engine, err)
	}
	if tasks.AuthorityBound() || runner.HasExecutor() {
		t.Fatal("failed executor construction published root task or runner ownership")
	}
	cfg.RuntimeProfile, err = profile.WithModules(map[string]bool{"test.broken-subagents": false})
	if err != nil {
		t.Fatal(err)
	}
	engine, err = OpenQueryEngine(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	if engine.subagentExecutor == nil || !runner.HasExecutor() || !tasks.AuthorityBound() {
		t.Fatal("disabling the linked constructor did not restore the default")
	}
}

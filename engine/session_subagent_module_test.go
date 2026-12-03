package engine

import (
	"strings"
	"testing"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
)

func TestSubAgentModuleRejectsMissingFactory(t *testing.T) {
	if _, err := plugins.NewRuntimeProfile(NewSubAgentExecutorModule("test.invalid-agent", nil)); err == nil {
		t.Fatal("configured an executor module without a constructor")
	}
}

func TestSubAgentModuleRejectsReusedExecutorBeforePublication(t *testing.T) {
	var shared *SubAgentExecutor
	factory := func(m model.BaseChatModel, r *tools.Registry, cwd string) (*SubAgentExecutor, error) {
		if shared == nil {
			shared = NewSubAgentExecutor(m, r, cwd)
		}
		return shared, nil
	}
	profile, err := plugins.NewRuntimeProfile(NewSubAgentExecutorModule("test.once", factory))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plugins.NewRuntimeProfile(NewSubAgentExecutorModule("test.a", factory), NewSubAgentExecutorModule("test.b", factory)); err == nil {
		t.Fatal("two enabled constructors claimed the same service")
	}
	config := QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir(), ChatModel: &fixedResponseModel{response: "done"}, ToolRegistry: tools.NewRegistry(), RuntimeProfile: profile}
	first := NewQueryEngine(config)
	t.Cleanup(first.Close)
	config.TaskManager = tools.NewTaskManager()
	second, err := OpenQueryEngine(config)
	if second != nil || err == nil || !strings.Contains(err.Error(), "fresh executor") || config.TaskManager.AuthorityBound() {
		t.Fatalf("reused executor admitted or task authority published: %p, %v", second, err)
	}
	if shared.TaskManager != first.taskManager {
		t.Fatal("the rejected session rebound the first executor")
	}
}

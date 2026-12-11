package engine

import (
	"fmt"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
)

// SubAgentExecutorFactory constructs an idle, fresh native executor for one
// engine. Use NewSubAgentExecutor to initialize its private execution state.
// The session binds inherited capabilities after successful construction.
type SubAgentExecutorFactory func(model.BaseChatModel, *tools.Registry, string) (*SubAgentExecutor, error)

var subagentConstructor = plugins.NewRuntimeService[SubAgentExecutorFactory]("subagent constructor")

// NewSubAgentExecutorModule contributes the constructor when this linked Go
// module is enabled. Two enabled constructors are a profile composition error.
func NewSubAgentExecutorModule(name string, factory SubAgentExecutorFactory) plugins.RuntimeModule {
	return plugins.RuntimeModule{Name: name, Configure: func(f *plugins.RuntimeFactories) error {
		if factory == nil {
			return fmt.Errorf("subagent module %q has no executor constructor", name)
		}
		return subagentConstructor.Provide(f, factory)
	}}
}

var pendingSubagent = plugins.NewScopeService[*SubAgentExecutor]("unbound subagent executor")

func (e *QueryEngine) constructSubagent(cwd string) (*SubAgentExecutor, error) {
	cfg := &e.config
	if cfg.ChatModel == nil || cfg.ToolRegistry == nil {
		return nil, nil
	}
	var child *SubAgentExecutor
	if factory, ok := subagentConstructor.Lookup(cfg.RuntimeProfile.Factories()); ok {
		var err error
		child, err = factory(cfg.ChatModel, cfg.ToolRegistry, cwd)
		if err != nil {
			return nil, fmt.Errorf("construct subagent executor: %w", err)
		}
	} else {
		child = newSubAgentExecutor(cfg.ChatModel, cfg.ToolRegistry, cwd)
	}
	if child == nil || !child.sessionBound.CompareAndSwap(false, true) {
		return nil, fmt.Errorf("subagent constructor must return a fresh executor")
	}
	if child.goalBindings == nil || child.admittedChildren == nil {
		return nil, fmt.Errorf("subagent constructor returned an uninitialized executor")
	}
	child.captureAgentDefinitionOverrides()
	return child, nil
}

func (e *QueryEngine) installSubagent(subExec *SubAgentExecutor, work *sessionWorkBinding) {
	if subExec == nil {
		if e.ownsRunnerScope {
			e.runnerScope.Publish(nil, false)
		}
		return
	}
	e.bindSessionSubagentDependencies(subExec, work)
	e.worktrees.bindExecutor(subExec)
	config := &e.config
	if config.SubagentModel != nil {
		subExec.SubagentModel = config.SubagentModel
		subExec.SubagentModelSelector = config.SubagentModelSelector
	}

	e.mu.Lock()
	e.bindAgentCatalogLocked(e.agentCatalog.forExecutor(subExec), subExec)
	_ = subExec.InitializeAgentMemorySnapshots()
	owned := e.ownsAgentRunner || e.subagentExecutorInstalled
	e.mu.Unlock()
	installed := e.ownsRunnerScope && e.runnerScope.Publish(subExec, owned)
	e.mu.Lock()
	e.subagentExecutor, e.subagentExecutorInstalled = subExec, installed
	e.mu.Unlock()
}

func (e *SubAgentExecutor) inheritWork(work *sessionWorkBinding) {
	if e == nil {
		return
	}
	e.TaskManager = work.taskManager
	e.workBoardShadow = work.workBoardShadow
	e.logicalWorkAdapter = work.logicalWorkAdapter
}

func (e *QueryEngine) currentSubagentExecutor() *SubAgentExecutor {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.subagentExecutor
}

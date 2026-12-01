package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

func TestChildShutdownAndFailedStartLeaveParentScheduleAvailable(t *testing.T) {
	root := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
	defer root.Close()
	borrowed := root.config.scheduleScope
	cfg := QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir(), scheduleScope: borrowed}
	child, err := openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{foregroundChild: true})
	if err != nil {
		t.Fatal(err)
	}
	child.Close()
	failedStart := errors.New("reject child activation")
	cfg.RuntimeProfile, err = plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "probe", Session: func(*plugins.ModuleScope) error {
		return failedStart
	}})
	if err != nil {
		t.Fatal(err)
	}
	if child, err = openQueryEngineWithOptions(cfg, queryEngineConstructionOptions{foregroundChild: true}); child != nil || !errors.Is(err, failedStart) {
		t.Fatalf("failed startup returned engine=%p err=%v", child, err)
	}
	if _, err := tools.ScheduleWakeupTool().ExecuteCtx(tools.WithScheduleScope(t.Context(), borrowed), `{"delay_seconds":60,"message":"parent still owns this"}`); err != nil {
		t.Fatal(err)
	}
}

type serialSchedulingExecutor struct {
	started chan struct{}
	release <-chan struct{}
	once    sync.Once
}

func (e *serialSchedulingExecutor) ExecuteAgent(ctx context.Context, _ tools.AgentExecOptions) (*tools.AgentExecResult, error) {
	e.once.Do(func() { close(e.started) })
	select {
	case <-e.release:
		return &tools.AgentExecResult{Result: "released"}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSerialSchedulingProfileSharesAgentAndScheduleScope(t *testing.T) {
	profile, err := plugins.NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Scheduling: "yhc.serial-agents"})
	if err != nil {
		t.Fatal(err)
	}
	model := &p170ToolSequenceModel{}
	root := NewQueryEngine(QueryEngineConfig{
		RuntimeProfile: profile,
		ChatModel:      model,
		ToolRegistry:   tools.NewBuiltinRegistry(),
		CWD:            t.TempDir(),
		TranscriptDir:  t.TempDir(),
	})
	if root.subagentExecutor == nil || root.config.scheduleScope == nil {
		root.Close()
		t.Fatal("root did not assemble its child and schedule scope")
	}
	if root.agentRunner != root.subagentExecutor.AgentRunner || root.config.scheduleScope != root.subagentExecutor.scheduleScope {
		root.Close()
		t.Fatal("child did not borrow the root scheduling authorities")
	}

	release := make(chan struct{})
	executor := &serialSchedulingExecutor{started: make(chan struct{}), release: release}
	root.agentRunner.SetExecutor(executor)
	if _, err := tools.RunAgentBackground(context.Background(), root.agentRunner, tools.AgentExecOptions{Task: "first"}); err != nil {
		root.Close()
		t.Fatalf("first serial agent: %v", err)
	}
	select {
	case <-executor.started:
	case <-time.After(time.Second):
		root.Close()
		t.Fatal("first agent did not begin")
	}
	if _, err := tools.RunAgentBackground(context.Background(), root.agentRunner, tools.AgentExecOptions{Task: "second"}); err == nil || !strings.Contains(err.Error(), "max concurrent agents reached (1)") {
		root.Close()
		t.Fatalf("second serial agent = %v, want concurrency rejection", err)
	}
	close(release)
	waitForSerialAgentCount(t, root.agentRunner, 0)
	if _, err := tools.RunAgentBackground(context.Background(), root.agentRunner, tools.AgentExecOptions{Task: "after release"}); err != nil {
		root.Close()
		t.Fatalf("serial agent after release: %v", err)
	}
	waitForSerialAgentCount(t, root.agentRunner, 0)

	borrowedScope := root.subagentExecutor.scheduleScope
	wakeup := tools.ScheduleWakeupTool()
	if _, err := wakeup.ExecuteCtx(tools.WithScheduleScope(context.Background(), borrowedScope), `{"delay_seconds":1,"message":"owned by root"}`); err != nil {
		root.Close()
		t.Fatalf("child-borrowed scope did not admit wakeup: %v", err)
	}
	root.Close()
	if _, err := wakeup.ExecuteCtx(tools.WithScheduleScope(context.Background(), borrowedScope), `{"delay_seconds":1,"message":"after close"}`); err == nil || !strings.Contains(err.Error(), "scope is closed") {
		t.Fatalf("closed borrowed scope = %v, want closure rejection", err)
	}
}

func waitForSerialAgentCount(t *testing.T, runner *tools.AgentRunner, want int) {
	t.Helper()
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if runner.ActiveCount() == want {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("active agents = %d, want %d", runner.ActiveCount(), want)
		case <-tick.C:
		}
	}
}

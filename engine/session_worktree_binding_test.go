package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/worktree"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestSessionWorktreeBindingPublishesTargetOnlyAfterRestoreCommit(t *testing.T) {
	projectA := t.TempDir()
	projectB := t.TempDir()
	dir := t.TempDir()
	writeP234aRestoreSource(t, dir, "target", projectB)
	registry := tools.NewBuiltinRegistry()
	newConfig := func(sessionID string) QueryEngineConfig {
		return QueryEngineConfig{
			SessionID: sessionID, ThreadID: sessionID, CWD: projectA, TranscriptDir: dir,
			ChatModel: &fixedResponseModel{response: "unused"}, ToolRegistry: registry,
			AgentRunner: tools.NewAgentRunner(1),
		}
	}

	t.Run("ordinary resume rebinds root and child", func(t *testing.T) {
		engine := NewQueryEngine(newConfig("source"))
		t.Cleanup(engine.Close)
		previous := engine.WorktreeLifecycleService()
		if _, err := engine.ResumeSessionInfo(t.Context(), session.SessionInfo{
			SessionID: "target", CWD: projectB, TranscriptDir: dir,
		}); err != nil {
			t.Fatal(err)
		}
		child := engine.currentSubagentExecutor()
		if child == nil || engine.WorktreeLifecycleService() == previous ||
			child.WorktreeService != engine.WorktreeLifecycleService() ||
			child.AgentWorktreeSourceDir() != projectB || child.OwnerSessionID != "target" {
			t.Fatalf("restored worktree binding root=%p previous=%p child=%#v", engine.WorktreeLifecycleService(), previous, child.AgentWorktreeBindingSnapshot())
		}
	})

	t.Run("staged abort retains source binding", func(t *testing.T) {
		engine := NewRestoreStagingQueryEngine(newConfig("staged-source"))
		previousMemory := engine.memoryStore
		t.Cleanup(engine.Close)
		previous := engine.WorktreeLifecycleService()
		if _, err := engine.ResumeSessionInfo(t.Context(), session.SessionInfo{
			SessionID: "target", CWD: projectB, TranscriptDir: dir,
		}); err != nil {
			t.Fatal(err)
		}
		if engine.WorktreeLifecycleService() != previous {
			t.Fatal("staged restore published target worktree service before commit")
		}
		if err := engine.AbortRestoreStaging(); err != nil {
			t.Fatal(err)
		}
		if engine.memoryStore != previousMemory || engine.WorktreeLifecycleService() != previous {
			t.Fatal("aborting staging published target memory or worktrees")
		}
	})
}

func TestAgentWorktreeCleanupCannotRaceExecution(t *testing.T) {
	project := newEngineWorktreeProject(t)
	runner := tools.NewAgentRunner(1)
	runner.SetOutputDir(filepath.Join(t.TempDir(), "agent-output"))
	var engine *QueryEngine
	const id = "active-agent"
	model := &funcModel{fn: func(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
		agent, found := runner.GetAgentSnapshot(id)
		if !found || agent.Worktree == nil {
			return nil, os.ErrNotExist
		}
		wait, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		if _, err := engine.RetryAgentWorktreeCleanup(wait, id); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("cleanup did not wait for executor: %v", err)
		}
		record, found, err := engine.WorktreeLifecycleService().Get(ctx, agent.Worktree.RecordID)
		if err != nil || !found || record.State != worktree.StateReady {
			t.Errorf("active record changed: %s, %v", record.State, err)
		}
		if _, err := os.Stat(filepath.Join(agent.Worktree.Path, "tracked.txt")); err != nil {
			return nil, err
		}
		return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
	}}
	engine = NewQueryEngine(QueryEngineConfig{
		SessionID: "parent", ThreadID: "parent", CWD: project, TranscriptDir: t.TempDir(),
		ChatModel: model, ToolRegistry: tools.NewBuiltinRegistry(), AgentRunner: runner,
	})
	t.Cleanup(engine.Close)
	ctx := tools.WithAgentExecutor(tools.WithAgentRunner(t.Context(), runner), engine.currentSubagentExecutor())
	result, err := tools.RunAgent(ctx, runner, tools.AgentExecOptions{
		AgentID: id, ParentSessionID: "parent", ParentThreadID: "parent",
		Task: "use the worktree", Isolation: "worktree",
	})
	if err != nil || result.Worktree == nil || result.Worktree.State != worktree.StateRemoved {
		t.Fatalf("agent finalization: %+v, %v", result, err)
	}
}

type rejectWorktreeLaunch struct {
	*SubAgentExecutor
	recordID string
}

func (e *rejectWorktreeLaunch) RecordAgentLaunch(_ context.Context, launch tools.AgentLaunchSnapshot) error {
	e.recordID = launch.Worktree.RecordID
	return errors.New("reject prepared worktree launch")
}

func TestAgentWorktreeRejectedLaunchReleasesExecution(t *testing.T) {
	project := newEngineWorktreeProject(t)
	runner := tools.NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	engine := NewQueryEngine(QueryEngineConfig{
		SessionID: "parent", ThreadID: "parent", CWD: project, TranscriptDir: t.TempDir(),
		ChatModel: &fixedResponseModel{response: "unused"}, ToolRegistry: tools.NewBuiltinRegistry(), AgentRunner: runner,
	})
	t.Cleanup(engine.Close)
	executor := &rejectWorktreeLaunch{SubAgentExecutor: engine.currentSubagentExecutor()}
	ctx := tools.WithAgentExecutor(tools.WithAgentRunner(t.Context(), runner), executor)
	_, err := tools.RunAgent(ctx, runner, tools.AgentExecOptions{
		AgentID: "rejected", ParentSessionID: "parent", ParentThreadID: "parent",
		Task: "reject launch", Isolation: "worktree",
	})
	if err == nil || !strings.Contains(err.Error(), "reject prepared worktree launch") {
		t.Fatalf("launch: %v", err)
	}
	service := engine.WorktreeLifecycleService()
	record, found, err := service.Get(ctx, executor.recordID)
	if err != nil || !found || record.State != worktree.StateRemoved {
		t.Fatalf("abandoned checkout: %s, %v", record.State, err)
	}
	check, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if _, err := service.RetryCleanup(check, record.ID, record.Owner); err != nil {
		t.Fatalf("rejected launch still holds the checkout: %v", err)
	}
}

func TestSessionWorktreeBindingForkPreservesSourceAgentWorktree(t *testing.T) {
	project := newEngineWorktreeProject(t)

	runner := tools.NewAgentRunner(1)
	runner.SetOutputDir(filepath.Join(t.TempDir(), "agent-output"))
	registry := tools.NewRegistry()
	tools.RegisterDefaults(registry)
	model := &funcModel{fn: func(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
		agent, found := runner.GetAgentSnapshot("source-agent")
		if !found || agent.Worktree == nil || agent.Worktree.Path == "" {
			return nil, os.ErrNotExist
		}
		if err := os.WriteFile(filepath.Join(agent.Worktree.Path, "retain.txt"), []byte("dirty\n"), 0o600); err != nil {
			return nil, err
		}
		return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
	}}
	engine := NewQueryEngine(QueryEngineConfig{
		SessionID: "source", ThreadID: "source", CWD: project, TranscriptDir: t.TempDir(),
		ChatModel: model, ToolRegistry: registry, AgentRunner: runner,
	})
	t.Cleanup(engine.Close)
	if err := engine.GetTranscript().Replace([]*schema.Message{
		{Role: schema.User, Content: "fork source"},
		{Role: schema.Assistant, Content: "ready"},
	}); err != nil {
		t.Fatal(err)
	}
	writeProjectGraphRootTestMetadata(t, engine.GetTranscript(), &session.SessionMetadataFull{
		SessionID: "source", ThreadID: "source", CWD: project,
	})
	if _, err := engine.ResumeSession(t.Context(), "source"); err != nil {
		t.Fatal(err)
	}

	ctx := tools.WithAgentExecutor(tools.WithAgentRunner(t.Context(), runner), engine.currentSubagentExecutor())
	if _, err := tools.RunAgent(ctx, runner, tools.AgentExecOptions{
		AgentID: "source-agent", ParentSessionID: "source", ParentThreadID: "source",
		Task: "retain worktree", Description: "retain worktree", Isolation: "worktree",
	}); err != nil {
		t.Fatal(err)
	}
	agent, found := runner.GetAgentSnapshot("source-agent")
	if !found || agent.Worktree == nil || agent.Worktree.State != worktree.StateRetained {
		t.Fatalf("retained source Agent worktree = %#v, found=%t", agent.Worktree, found)
	}

	if _, _, err := engine.ForkSessionInfo(t.Context(), session.SessionInfo{
		SessionID: "source", CWD: project, TranscriptDir: engine.GetTranscriptDir(),
	}); err != nil {
		t.Fatal(err)
	}
	if engine.SessionID() == "source" {
		t.Fatal("fork did not activate a distinct child session")
	}
	if _, err := engine.RetryAgentWorktreeCleanup(t.Context(), "source-agent"); err == nil || !strings.Contains(err.Error(), "belongs to session") {
		t.Fatalf("fork cleanup ownership check = %v", err)
	}
	record, found, err := engine.WorktreeLifecycleService().Get(t.Context(), agent.Worktree.RecordID)
	if err != nil || !found || record.State != worktree.StateRetained {
		t.Fatalf("source worktree record after rejected cleanup = %#v, found=%t, err=%v", record, found, err)
	}
	if data, err := os.ReadFile(filepath.Join(agent.Worktree.Path, "retain.txt")); err != nil || string(data) != "dirty\n" {
		t.Fatalf("source worktree file after fork cleanup = %q, %v", data, err)
	}
}

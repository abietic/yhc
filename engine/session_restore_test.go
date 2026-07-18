package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

const sessionRestartReplayHelperEnv = "EINO_AGENT_SESSION_RESTART_REPLAY_HELPER"

func TestSessionCheckpointPersistsExecutionReferencesWithoutRequestPayloads(t *testing.T) {
	cwd := t.TempDir()
	additional := t.TempDir()
	dir := filepath.Join(cwd, "transcripts")
	store := NewRuntimeStateStore()
	if err := store.Apply(QueryEvent{
		RuntimeEventEnvelope: RuntimeEventEnvelope{
			SessionID: "session", ThreadID: "leader", TurnID: "turn", Sequence: 1, Timestamp: time.Now().UTC(),
		},
		Type: EventPermissionRequest,
		PermissionRequest: &PermissionRequestEvent{
			ToolUseID: "request-live", ToolName: "Bash", Input: map[string]any{"command": "secret payload"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Apply(QueryEvent{
		RuntimeEventEnvelope: RuntimeEventEnvelope{
			SessionID: "agent-session", ThreadID: "agent-thread", TurnID: "agent-launch:agent-1:1",
			AgentID: "agent-1", ParentSessionID: "session", ParentThreadID: "leader",
			Sequence: 1, Timestamp: time.Now().UTC(),
		},
		Type:           EventAgentLifecycle,
		AgentLifecycle: &AgentLifecycleEvent{Phase: "launched", Status: "running", StartedAt: time.Now().UTC()},
	}); err != nil {
		t.Fatal(err)
	}
	engine := NewQueryEngine(QueryEngineConfig{
		SessionID: "session", ThreadID: "leader", CWD: cwd, TranscriptDir: dir,
		RuntimeState: store, AdditionalDirs: []string{additional},
		WorktreePath: cwd, WorktreeBranch: "agent/test",
	})
	t.Cleanup(engine.Close)
	engine.SetResumedMessages([]*schema.Message{{Role: schema.User, Content: "hello"}})
	engine.SetModel("gpt-5")
	engine.SetPermissionMode(permission.ModePlan)

	loaded, err := transcript.NewRecorder("session", dir).LoadFull()
	if err != nil {
		t.Fatal(err)
	}
	metadata := session.ReadSessionMetadataFull(loaded)
	if metadata == nil {
		t.Fatal("checkpoint metadata missing")
	}
	if metadata.Model != "gpt-5" || metadata.PermissionMode != "plan" || metadata.ThreadID != "leader" || metadata.CWD != cwd {
		t.Fatalf("checkpoint context = %#v", metadata)
	}
	if len(metadata.AdditionalDirs) != 1 || metadata.AdditionalDirs[0] != additional || metadata.WorktreePath != cwd {
		t.Fatalf("checkpoint working scope = %#v", metadata)
	}
	if len(metadata.AgentIDs) != 1 || metadata.AgentIDs[0] != "agent-1" || len(metadata.PendingRequestIDs) != 1 || metadata.PendingRequestIDs[0] != "request-live" {
		t.Fatalf("checkpoint references = %#v", metadata)
	}
	data, err := os.ReadFile(transcript.NewRecorder("session", dir).Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret payload") {
		t.Fatal("checkpoint persisted interactive request payload")
	}
}

func TestResumeIntersectsPersistedRequestsWithLiveRuntime(t *testing.T) {
	cwd := t.TempDir()
	dir := filepath.Join(cwd, "transcripts")
	recorder := writeEngineSelectedSession(t, dir, "selected", "prompt")
	if err := session.WriteSessionMetadata(recorder, &session.SessionMetadataFull{
		SessionID: "selected", ThreadID: "selected-thread", CWD: cwd,
		PendingRequestIDs: []string{"live", "stale"},
		CreatedAt:         time.Now().UTC(), UpdatedAt: time.Now().UTC(), MessageCount: 2,
	}); err != nil {
		t.Fatal(err)
	}
	store := NewRuntimeStateStore()
	if err := store.Apply(QueryEvent{
		RuntimeEventEnvelope: RuntimeEventEnvelope{
			SessionID: "selected", ThreadID: "selected-thread", TurnID: "turn", Sequence: 1, Timestamp: time.Now().UTC(),
		},
		Type:              EventPermissionRequest,
		PermissionRequest: &PermissionRequestEvent{ToolUseID: "live", ToolName: "Read"},
	}); err != nil {
		t.Fatal(err)
	}
	engine := NewQueryEngine(QueryEngineConfig{
		SessionID: "current", CWD: cwd, TranscriptDir: dir, RuntimeState: store,
	})
	t.Cleanup(engine.Close)
	liveKey := permissionRequestKey{
		engineID:  engine.permissionEngineID,
		toolUseID: "live",
	}
	engine.permissionCoordinator.mu.Lock()
	engine.permissionCoordinator.pending[liveKey] = &permissionPendingRequest{
		request: PermissionPromptRequest{
			ToolUseID: "live",
			SessionID: "selected",
			ThreadID:  "selected-thread",
		},
	}
	engine.permissionCoordinator.mu.Unlock()
	t.Cleanup(func() {
		engine.permissionCoordinator.mu.Lock()
		delete(engine.permissionCoordinator.pending, liveKey)
		engine.permissionCoordinator.mu.Unlock()
	})
	resumed, err := engine.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID: "selected", CWD: cwd, TranscriptDir: dir, TranscriptPath: recorder.Path(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed.ActionableRequestIDs) != 1 || resumed.ActionableRequestIDs[0] != "live" {
		t.Fatalf("actionable requests = %#v", resumed.ActionableRequestIDs)
	}
	if !containsSessionWarning(resumed.Warnings, "ignored 1 persisted request") {
		t.Fatalf("stale request warning missing: %#v", resumed.Warnings)
	}
}

type replayAgentExecutor struct{}

func (replayAgentExecutor) ExecuteAgent(_ context.Context, _ tools.AgentExecOptions) (*tools.AgentExecResult, error) {
	return &tools.AgentExecResult{
		Result: "done",
		Messages: []*schema.Message{
			{Role: schema.User, Content: "inspect"},
			{Role: schema.Assistant, Content: "done"},
		},
	}, nil
}

type liveRestoreAgentExecutor struct {
	started chan struct{}
}

func (e liveRestoreAgentExecutor) ExecuteAgent(ctx context.Context, _ tools.AgentExecOptions) (*tools.AgentExecResult, error) {
	close(e.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestResumeReattachesAgentStillOwnedByCurrentRunner(t *testing.T) {
	cwd := t.TempDir()
	dir := filepath.Join(cwd, "transcripts")
	runner := tools.NewAgentRunner(1)
	runner.SetOutputDir(filepath.Join(cwd, "agent-output"))
	started := make(chan struct{})
	runner.SetExecutor(liveRestoreAgentExecutor{started: started})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() {
		cancel()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			snapshot, ok := runner.GetAgentSnapshot("agent-live")
			if !ok || snapshot.Status != "running" {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	})
	if _, err := tools.RunAgentBackground(ctx, runner, tools.AgentExecOptions{
		AgentID: "agent-live", SessionID: "agent-session", ThreadID: "agent-thread",
		ParentSessionID: "selected", ParentThreadID: "selected-thread", Task: "wait",
	}); err != nil {
		t.Fatal(err)
	}
	<-started

	recorder := writeEngineSelectedSession(t, dir, "selected", "prompt")
	if err := session.WriteSessionMetadata(recorder, &session.SessionMetadataFull{
		SessionID: "selected", ThreadID: "selected-thread", CWD: cwd,
		AgentIDs: []string{"agent-live"}, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), MessageCount: 2,
	}); err != nil {
		t.Fatal(err)
	}
	query := NewQueryEngine(QueryEngineConfig{SessionID: "current", CWD: cwd, TranscriptDir: dir, AgentRunner: runner})
	t.Cleanup(query.Close)

	resumed, err := query.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID: "selected", CWD: cwd, TranscriptDir: dir, TranscriptPath: recorder.Path(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed.RestoredAgents) != 1 || resumed.RestoredAgents[0].Mode != string(ThreadModeLiveAttach) || resumed.RestoredAgents[0].Status != "running" {
		t.Fatalf("live restored Agents = %#v warnings=%#v", resumed.RestoredAgents, resumed.Warnings)
	}
	catalog := query.ThreadCatalogSnapshot()
	found := false
	for _, entry := range catalog.Threads {
		if entry.ThreadID == "agent-thread" {
			found = entry.Mode == ThreadModeLiveAttach && entry.Status == RuntimeThreadRunning
		}
	}
	if !found {
		t.Fatalf("live Agent thread missing from catalog: %#v", catalog.Threads)
	}
}

func TestDiskRestoredRunningAgentBecomesNonActionableReplay(t *testing.T) {
	store := NewRuntimeStateStore()
	if err := store.RestoreAgentSnapshot(RuntimeAgentSnapshot{
		AgentID: "agent", SessionID: "agent-session", ThreadID: "agent-thread",
		ParentSessionID: "parent", Status: "running", StartedAt: time.Now().Add(-time.Minute),
	}, []*schema.Message{{Role: schema.Assistant, Content: "partial"}}, false); err != nil {
		t.Fatal(err)
	}
	agent, thread, _, ok := store.AgentThreadSnapshot("agent")
	if !ok || agent.Status != "aborted" || thread.Status != RuntimeThreadAborted || len(thread.PendingInteractions) != 0 {
		t.Fatalf("disk replay restored actionable running state: agent=%#v thread=%#v", agent, thread)
	}
}

func TestResumeRestoresPersistedAgentAsReplayOnly(t *testing.T) {
	cwd := t.TempDir()
	dir := filepath.Join(cwd, "transcripts")
	outputDir := filepath.Join(cwd, "agent-output")
	producer := tools.NewAgentRunner(1)
	producer.SetOutputDir(outputDir)
	producer.SetExecutor(replayAgentExecutor{})
	if _, err := tools.RunAgent(t.Context(), producer, tools.AgentExecOptions{
		AgentID: "agent-1", SessionID: "agent-session", ThreadID: "agent-thread",
		ParentSessionID: "selected", ParentThreadID: "selected-thread", Task: "inspect",
	}); err != nil {
		t.Fatal(err)
	}

	recorder := writeEngineSelectedSession(t, dir, "selected", "prompt")
	if err := session.WriteSessionMetadata(recorder, &session.SessionMetadataFull{
		SessionID: "selected", ThreadID: "selected-thread", CWD: cwd,
		AgentIDs: []string{"agent-1"}, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), MessageCount: 2,
	}); err != nil {
		t.Fatal(err)
	}
	fresh := tools.NewAgentRunner(1)
	fresh.SetOutputDir(outputDir)
	engine := NewQueryEngine(QueryEngineConfig{SessionID: "current", CWD: cwd, TranscriptDir: dir, AgentRunner: fresh})
	t.Cleanup(engine.Close)

	resumed, err := engine.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID: "selected", CWD: cwd, TranscriptDir: dir, TranscriptPath: recorder.Path(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed.RestoredAgents) != 1 || resumed.RestoredAgents[0].Mode != string(ThreadModeReplayOnly) || resumed.RestoredAgents[0].ThreadID != "agent-thread" {
		t.Fatalf("restored Agents = %#v warnings=%#v", resumed.RestoredAgents, resumed.Warnings)
	}
	catalog := engine.ThreadCatalogSnapshot()
	found := false
	for _, entry := range catalog.Threads {
		if entry.ThreadID == "agent-thread" {
			found = entry.Mode == ThreadModeReplayOnly && entry.Status == RuntimeThreadCompleted
		}
	}
	if !found {
		t.Fatalf("replay Agent thread missing from catalog: %#v", catalog.Threads)
	}
}

func TestProcessRestartRestoresAgentReplayAndLineage(t *testing.T) {
	if cwd := os.Getenv(sessionRestartReplayHelperEnv); cwd != "" {
		assertProcessRestartAgentReplay(t, cwd)
		return
	}

	cwd := t.TempDir()
	dir := filepath.Join(cwd, "transcripts")
	outputDir := filepath.Join(cwd, "agent-output")
	producer := tools.NewAgentRunner(1)
	producer.SetOutputDir(outputDir)
	started := make(chan struct{})
	producer.SetExecutor(liveRestoreAgentExecutor{started: started})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() {
		cancel()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			snapshot, ok := producer.GetAgentSnapshot("agent-restart")
			if !ok || snapshot.Status != "running" {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	})
	if _, err := tools.RunAgentBackground(ctx, producer, tools.AgentExecOptions{
		AgentID: "agent-restart", SessionID: "agent-session", ThreadID: "agent-thread",
		ParentSessionID: "selected", ParentThreadID: "selected-thread", Task: "inspect after restart",
	}); err != nil {
		t.Fatal(err)
	}
	<-started

	recorder := writeEngineSelectedSession(t, dir, "selected", "prompt")
	if err := session.WriteSessionMetadata(recorder, &session.SessionMetadataFull{
		SessionID: "selected", ThreadID: "selected-thread", CWD: cwd,
		AgentIDs: []string{"agent-restart"}, PendingRequestIDs: []string{"stale-permission"},
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), MessageCount: 2,
	}); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(os.Args[0], "-test.run=^TestProcessRestartRestoresAgentReplayAndLineage$")
	command.Env = append(os.Environ(), sessionRestartReplayHelperEnv+"="+cwd)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("restart helper failed: %v\n%s", err, output)
	}
}

func assertProcessRestartAgentReplay(t *testing.T, cwd string) {
	t.Helper()
	dir := filepath.Join(cwd, "transcripts")
	fresh := tools.NewAgentRunner(1)
	fresh.SetOutputDir(filepath.Join(cwd, "agent-output"))
	query := NewQueryEngine(QueryEngineConfig{
		SessionID: "new-process", CWD: cwd, TranscriptDir: dir, AgentRunner: fresh,
	})
	t.Cleanup(query.Close)

	resumed, err := query.ResumeSessionInfo(t.Context(), session.SessionInfo{
		SessionID: "selected", CWD: cwd, TranscriptDir: dir,
		TranscriptPath: transcript.NewRecorder("selected", dir).Path(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed.RestoredAgents) != 1 || resumed.RestoredAgents[0].Mode != string(ThreadModeReplayOnly) ||
		resumed.RestoredAgents[0].Status != "aborted" || len(resumed.ActionableRequestIDs) != 0 ||
		!containsSessionWarning(resumed.Warnings, "ignored 1 persisted request") {
		t.Fatalf("restart restored Agents = %#v warnings=%#v", resumed.RestoredAgents, resumed.Warnings)
	}
	detail, ok := query.AgentDetailSnapshot("agent-restart")
	if !ok || detail.Agent.ParentSessionID != "selected" || detail.Agent.ParentThreadID != "selected-thread" ||
		detail.Agent.Status != "aborted" || detail.Thread.Status != RuntimeThreadAborted || len(detail.Messages) != 1 ||
		detail.Messages[0].Role != string(schema.User) || detail.Messages[0].Content != "inspect after restart" ||
		len(detail.Thread.PendingInteractions) != 0 {
		t.Fatalf("restart detail = ok:%v %#v", ok, detail)
	}
}

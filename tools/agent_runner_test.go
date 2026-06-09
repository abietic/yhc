package tools

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

type fakeAgentExecutor struct {
	onExecute func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error)
}

func (f fakeAgentExecutor) ExecuteAgent(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
	return f.onExecute(ctx, opts)
}

func TestAgentRunnerRegistersLifecycleForSyncExecution(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())

	entered := make(chan struct{})
	release := make(chan struct{})
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		close(entered)
		<-release
		return &AgentExecResult{Result: "done"}, nil
	}})

	done := make(chan error, 1)
	go func() {
		_, err := RunAgent(context.Background(), runner, AgentExecOptions{
			Task:        "inspect lifecycle",
			Description: "Inspect lifecycle",
			ToolUseID:   "toolu_123",
		})
		done <- err
	}()

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("executor was not entered")
	}

	agent := onlyTrackedAgent(t, runner)
	if agent.Type != "local_agent" {
		t.Fatalf("expected local_agent type, got %q", agent.Type)
	}
	if agent.Status != "running" {
		t.Fatalf("expected running status while executor is active, got %q", agent.Status)
	}
	if agent.Description != "Inspect lifecycle" {
		t.Fatalf("expected description to be recorded, got %q", agent.Description)
	}
	if agent.ToolUseID != "toolu_123" {
		t.Fatalf("expected tool use id to be recorded, got %q", agent.ToolUseID)
	}
	if agent.OutputFile == "" {
		t.Fatal("expected output file metadata to be set at registration")
	}
	if agent.OutputOffset != 0 {
		t.Fatalf("expected zero output offset before completion, got %d", agent.OutputOffset)
	}
	if agent.Notified {
		t.Fatal("expected new sync lifecycle state to start unnotified")
	}
	if agent.StartedAt.IsZero() {
		t.Fatal("expected start time to be set")
	}
	if !agent.CompletedAt.IsZero() {
		t.Fatalf("expected no completed time before terminal transition, got %v", agent.CompletedAt)
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("RunAgent returned error: %v", err)
	}
}

func TestAgentRunnerMarksLifecycleCompletedOnSuccess(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		return &AgentExecResult{Result: "successful result", TurnCount: 2, TokensUsed: 17, ToolsUsed: []string{"Read"}}, nil
	}})

	result, err := RunAgent(context.Background(), runner, AgentExecOptions{Task: "do work", Description: "Do work"})
	if err != nil {
		t.Fatalf("RunAgent returned error: %v", err)
	}
	if result.Result != "successful result" {
		t.Fatalf("unexpected result: %q", result.Result)
	}

	agent := onlyTrackedAgent(t, runner)
	if agent.Status != "completed" {
		t.Fatalf("expected completed status, got %q", agent.Status)
	}
	if agent.Result != "successful result" {
		t.Fatalf("expected stored result, got %q", agent.Result)
	}
	if agent.Error != nil {
		t.Fatalf("expected no stored error, got %v", agent.Error)
	}
	if agent.CompletedAt.IsZero() || agent.CompletedAt.Before(agent.StartedAt) {
		t.Fatalf("expected completed time after start, start=%v completed=%v", agent.StartedAt, agent.CompletedAt)
	}
	if len(agent.Messages) != 2 || agent.Messages[1].Content != "successful result" {
		t.Fatalf("expected user and assistant messages to be recorded, got %#v", agent.Messages)
	}
}

func TestAgentRunnerMarksLifecycleFailedOnExecutorError(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	executorErr := errors.New("executor failed")
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		return nil, executorErr
	}})

	_, err := RunAgent(context.Background(), runner, AgentExecOptions{Task: "fail work", Description: "Fail work"})
	if err == nil || !strings.Contains(err.Error(), "executor failed") {
		t.Fatalf("expected wrapped executor error, got %v", err)
	}

	agent := onlyTrackedAgent(t, runner)
	if agent.Status != "failed" {
		t.Fatalf("expected failed status, got %q", agent.Status)
	}
	if !errors.Is(agent.Error, executorErr) {
		t.Fatalf("expected stored executor error, got %v", agent.Error)
	}
	if agent.Result != "" {
		t.Fatalf("expected no success result on failure, got %q", agent.Result)
	}
	if agent.CompletedAt.IsZero() || agent.CompletedAt.Before(agent.StartedAt) {
		t.Fatalf("expected completed time after start, start=%v completed=%v", agent.StartedAt, agent.CompletedAt)
	}
}

func TestAgentRunnerPersistsAgentOutputForTaskOutput(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		return &AgentExecResult{Result: "persist me"}, nil
	}})

	_, err := RunAgent(context.Background(), runner, AgentExecOptions{Task: "persist output", Description: "Persist output"})
	if err != nil {
		t.Fatalf("RunAgent returned error: %v", err)
	}

	agent := onlyTrackedAgent(t, runner)
	if agent.OutputFile == "" {
		t.Fatal("expected output file path")
	}
	data, err := os.ReadFile(agent.OutputFile)
	if err != nil {
		t.Fatalf("read output file: %v", err)
	}
	if string(data) != "persist me" {
		t.Fatalf("unexpected persisted output: %q", string(data))
	}
	if agent.OutputOffset != int64(len(data)) {
		t.Fatalf("expected output offset %d, got %d", len(data), agent.OutputOffset)
	}
}

func TestAgentRunnerRunAgentBackgroundRegistersLifecycleState(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())

	entered := make(chan struct{})
	release := make(chan struct{})
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		close(entered)
		<-release
		return &AgentExecResult{Result: "background done"}, nil
	}})

	agent, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{
		Task:        "background lifecycle",
		Description: "Background lifecycle",
		ToolUseID:   "toolu_background",
	})
	if err != nil {
		t.Fatalf("RunAgentBackground returned error: %v", err)
	}
	if agent.ID == "" {
		t.Fatal("expected stable background agent id")
	}
	if agent.OutputFile == "" {
		t.Fatal("expected output file metadata at launch")
	}

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("executor was not entered")
	}

	snapshot, ok := runner.GetAgentSnapshot(agent.ID)
	if !ok {
		t.Fatalf("expected background agent %q to be registered", agent.ID)
	}
	if snapshot.Status != "running" {
		t.Fatalf("expected running status while background executor is blocked, got %q", snapshot.Status)
	}
	if snapshot.Description != "Background lifecycle" {
		t.Fatalf("expected description to be recorded, got %q", snapshot.Description)
	}
	if snapshot.ToolUseID != "toolu_background" {
		t.Fatalf("expected tool use id to be recorded, got %q", snapshot.ToolUseID)
	}
	if snapshot.OutputFile != agent.OutputFile {
		t.Fatalf("expected launch output file %q, got %q", agent.OutputFile, snapshot.OutputFile)
	}

	close(release)
	waitForAgentStatus(t, runner, agent.ID, "completed")
}

func TestAgentRunnerRunAgentBackgroundPersistsFinalOutput(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		return &AgentExecResult{Result: "persisted background output"}, nil
	}})

	agent, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{Task: "persist", Description: "Persist"})
	if err != nil {
		t.Fatalf("RunAgentBackground returned error: %v", err)
	}
	snapshot := waitForAgentStatus(t, runner, agent.ID, "completed")

	data, err := os.ReadFile(snapshot.OutputFile)
	if err != nil {
		t.Fatalf("read output file: %v", err)
	}
	if string(data) != "persisted background output" {
		t.Fatalf("unexpected persisted background output: %q", string(data))
	}
	if snapshot.Result != "persisted background output" {
		t.Fatalf("expected stored background result, got %q", snapshot.Result)
	}
	if snapshot.OutputOffset != int64(len(data)) {
		t.Fatalf("expected output offset %d, got %d", len(data), snapshot.OutputOffset)
	}
}

func TestAgentRunnerRunAgentBackgroundMarksFailedOnExecutorError(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	executorErr := errors.New("background executor failed")
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		return nil, executorErr
	}})

	agent, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{Task: "fail", Description: "Fail"})
	if err != nil {
		t.Fatalf("RunAgentBackground returned launch error: %v", err)
	}
	snapshot := waitForAgentStatus(t, runner, agent.ID, "failed")
	if !errors.Is(snapshot.Error, executorErr) {
		t.Fatalf("expected stored executor error, got %v", snapshot.Error)
	}
	if snapshot.Result != "" {
		t.Fatalf("expected no success result on failure, got %q", snapshot.Result)
	}
	if snapshot.CompletedAt.IsZero() {
		t.Fatal("expected completed time on background failure")
	}
}

func TestAgentRunnerProgressUpdatesAreVisibleInSnapshots(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())

	entered := make(chan struct{})
	release := make(chan struct{})
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		close(entered)
		<-release
		return &AgentExecResult{Result: "progress complete", TokensUsed: 33, ToolsUsed: []string{"Read"}}, nil
	}})

	agent, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{Task: "track progress", Description: "Track progress"})
	if err != nil {
		t.Fatalf("RunAgentBackground returned error: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("executor was not entered")
	}

	if err := runner.UpdateAgentProgress(agent.ID, AgentProgress{
		ToolUseCount: 1,
		TokenCount:   17,
		LastActivity: &ToolActivity{ToolName: "Read", ActivityDescription: "Reading README.md"},
		Summary:      "Reading project docs",
	}); err != nil {
		t.Fatalf("UpdateAgentProgress returned error: %v", err)
	}

	snapshot, ok := runner.GetAgentSnapshot(agent.ID)
	if !ok {
		t.Fatalf("expected background agent %q to be registered", agent.ID)
	}
	if snapshot.Progress.ToolUseCount != 1 || snapshot.Progress.TokenCount != 17 {
		t.Fatalf("unexpected progress snapshot: %#v", snapshot.Progress)
	}
	if snapshot.Progress.LastActivity == nil || snapshot.Progress.LastActivity.ActivityDescription != "Reading README.md" {
		t.Fatalf("expected last activity to be copied into snapshot, got %#v", snapshot.Progress.LastActivity)
	}
	if snapshot.Progress.Summary != "Reading project docs" {
		t.Fatalf("expected progress summary to be preserved, got %q", snapshot.Progress.Summary)
	}

	close(release)
	completed := waitForAgentStatus(t, runner, agent.ID, "completed")
	if completed.Progress.Summary != "Reading project docs" {
		t.Fatalf("expected terminal progress to preserve running summary, got %q", completed.Progress.Summary)
	}
	if completed.Progress.TokenCount != 33 || completed.Progress.ToolUseCount != 1 {
		t.Fatalf("expected terminal progress to reflect result usage, got %#v", completed.Progress)
	}
}

func TestAgentRunnerPollsTerminalNotificationsOnceWithFailureStatus(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		return nil, errors.New("boom")
	}})

	agent, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{
		Task:        "notify failure",
		Description: "Notify failure",
		ToolUseID:   "toolu_notify",
	})
	if err != nil {
		t.Fatalf("RunAgentBackground returned launch error: %v", err)
	}
	waitForAgentStatus(t, runner, agent.ID, "failed")

	notifications := runner.PollAgentNotifications()
	if len(notifications) != 1 {
		t.Fatalf("expected one terminal notification, got %d: %#v", len(notifications), notifications)
	}
	notification := notifications[0]
	if notification.AgentID != agent.ID || notification.Status != "failed" || notification.ToolUseID != "toolu_notify" {
		t.Fatalf("unexpected notification metadata: %#v", notification)
	}
	for _, want := range []string{
		"<task-notification>",
		"<task-id>" + agent.ID + "</task-id>",
		"<tool-use-id>toolu_notify</tool-use-id>",
		"<output-file>" + notification.OutputFile + "</output-file>",
		"<status>failed</status>",
		"</task-notification>",
	} {
		if !strings.Contains(notification.Message, want) {
			t.Fatalf("expected reference-shaped failure notification XML to contain %q, got %q", want, notification.Message)
		}
	}
	for _, legacy := range []string{"task_notification", "task_id", "tool_use_id", "output_file"} {
		if strings.Contains(notification.Message, legacy) {
			t.Fatalf("expected reference-shaped failure notification XML not to contain legacy tag %q, got %q", legacy, notification.Message)
		}
	}
	if !strings.Contains(notification.Message, "boom") {
		t.Fatalf("expected failure notification to include error, got %q", notification.Message)
	}

	again := runner.PollAgentNotifications()
	if len(again) != 0 {
		t.Fatalf("expected notification to be marked delivered, got %#v", again)
	}
	snapshot, ok := runner.GetAgentSnapshot(agent.ID)
	if !ok {
		t.Fatalf("expected background agent %q to remain pollable", agent.ID)
	}
	if !snapshot.Notified {
		t.Fatal("expected polling notifications to mark agent notified")
	}
}

func TestSendMessageQueuesForRunningBackgroundAgentByNameAndRejectsTerminalAgent(t *testing.T) {
	oldRunner := DefaultAgentRunner
	t.Cleanup(func() { DefaultAgentRunner = oldRunner })

	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	entered := make(chan struct{})
	release := make(chan struct{})
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		close(entered)
		<-release
		return &AgentExecResult{Result: "message target complete"}, nil
	}})
	DefaultAgentRunner = runner

	agent, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{
		Task:        "receive updates",
		Description: "Receive updates",
		Name:        "worker-one",
	})
	if err != nil {
		t.Fatalf("RunAgentBackground returned error: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("executor was not entered")
	}

	resp, err := executeSendMessage(`{"recipient":"worker-one","content":"please continue"}`)
	if err != nil {
		t.Fatalf("executeSendMessage returned error: %v", err)
	}
	if !strings.Contains(resp, "Message delivered") {
		t.Fatalf("unexpected SendMessage response: %q", resp)
	}
	snapshot, ok := runner.GetAgentSnapshot(agent.ID)
	if !ok {
		t.Fatalf("expected background agent %q to be registered", agent.ID)
	}
	if snapshot.PendingMessageCount != 1 {
		t.Fatalf("expected pending message count to be visible, got %d", snapshot.PendingMessageCount)
	}
	drained, err := runner.DrainAgentMessages(agent.ID)
	if err != nil {
		t.Fatalf("DrainAgentMessages returned error: %v", err)
	}
	if len(drained) != 1 || drained[0].Content != "please continue" || drained[0].To != agent.ID {
		t.Fatalf("unexpected drained agent messages: %#v", drained)
	}

	close(release)
	waitForAgentStatus(t, runner, agent.ID, "completed")
	_, err = executeSendMessage(`{"recipient":"worker-one","content":"too late"}`)
	if err == nil || !strings.Contains(err.Error(), "is not running") {
		t.Fatalf("expected terminal agent SendMessage rejection, got %v", err)
	}
}

func TestSendMessageRoutesDuplicateNamesToLatestBackgroundAgent(t *testing.T) {
	oldRunner := DefaultAgentRunner
	t.Cleanup(func() { DefaultAgentRunner = oldRunner })

	runner := NewAgentRunner(2)
	runner.SetOutputDir(t.TempDir())
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		entered <- struct{}{}
		<-release
		return &AgentExecResult{Result: "done"}, nil
	}})
	DefaultAgentRunner = runner

	first, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{
		Task:        "first worker",
		Description: "First worker",
		Name:        "worker",
	})
	if err != nil {
		t.Fatalf("RunAgentBackground first returned error: %v", err)
	}
	second, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{
		Task:        "second worker",
		Description: "Second worker",
		Name:        "worker",
	})
	if err != nil {
		t.Fatalf("RunAgentBackground second returned error: %v", err)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("executor was not entered for both agents")
		}
	}

	resp, err := executeSendMessage(`{"recipient":"worker","content":"latest only"}`)
	if err != nil {
		t.Fatalf("executeSendMessage returned error: %v", err)
	}
	if !strings.Contains(resp, second.ID) {
		t.Fatalf("expected SendMessage response to identify latest agent %q, got %q", second.ID, resp)
	}

	firstSnapshot, ok := runner.GetAgentSnapshot(first.ID)
	if !ok {
		t.Fatalf("expected first agent %q to remain tracked", first.ID)
	}
	secondSnapshot, ok := runner.GetAgentSnapshot(second.ID)
	if !ok {
		t.Fatalf("expected second agent %q to remain tracked", second.ID)
	}
	if firstSnapshot.PendingMessageCount != 0 {
		t.Fatalf("expected first duplicate-name agent to receive no messages, got %d", firstSnapshot.PendingMessageCount)
	}
	if secondSnapshot.PendingMessageCount != 1 || secondSnapshot.PendingMessages[0].Content != "latest only" {
		t.Fatalf("expected latest duplicate-name agent to receive message, got %#v", secondSnapshot.PendingMessages)
	}

	close(release)
	waitForAgentStatus(t, runner, first.ID, "completed")
	waitForAgentStatus(t, runner, second.ID, "completed")
}

func TestAgentToolBackgroundResponseIncludesAgentIDAndOutputFile(t *testing.T) {
	oldRunner := DefaultAgentRunner
	t.Cleanup(func() { DefaultAgentRunner = oldRunner })

	runner := NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	entered := make(chan struct{})
	release := make(chan struct{})
	runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
		close(entered)
		<-release
		return &AgentExecResult{Result: "tool background done"}, nil
	}})
	DefaultAgentRunner = runner

	resp, err := AgentTool().Execute(`{"description":"Tool background","prompt":"run in background","run_in_background":true}`)
	if err != nil {
		t.Fatalf("AgentTool background Execute returned error: %v", err)
	}
	agentID := responseValue(t, resp, "Agent ID")
	outputFile := responseValue(t, resp, "Output file")
	if agentID == "" {
		t.Fatalf("expected response to include Agent ID, got:\n%s", resp)
	}
	if outputFile == "" {
		t.Fatalf("expected response to include output file, got:\n%s", resp)
	}

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("executor was not entered")
	}
	snapshot, ok := runner.GetAgentSnapshot(agentID)
	if !ok {
		t.Fatalf("expected response agent id %q to identify tracked lifecycle state", agentID)
	}
	if snapshot.OutputFile != outputFile {
		t.Fatalf("expected response output file %q, got tracked %q", outputFile, snapshot.OutputFile)
	}

	close(release)
	waitForAgentStatus(t, runner, agentID, "completed")
}

func onlyTrackedAgent(t *testing.T, runner *AgentRunner) *RunningAgent {
	t.Helper()
	runner.mu.RLock()
	defer runner.mu.RUnlock()
	if len(runner.activeAgents) != 1 {
		t.Fatalf("expected one tracked agent, got %d", len(runner.activeAgents))
	}
	for _, agent := range runner.activeAgents {
		agent.mu.Lock()
		defer agent.mu.Unlock()
		copy := *agent
		copy.Messages = append([]*schema.Message(nil), agent.Messages...)
		return &copy
	}
	t.Fatal("unreachable")
	return nil
}

func waitForAgentStatus(t *testing.T, runner *AgentRunner, agentID, status string) RunningAgent {
	t.Helper()
	deadline := time.After(time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-deadline:
			snapshot, ok := runner.GetAgentSnapshot(agentID)
			if !ok {
				t.Fatalf("agent %q was not registered", agentID)
			}
			t.Fatalf("timed out waiting for status %q, got %q", status, snapshot.Status)
		case <-ticker.C:
			snapshot, ok := runner.GetAgentSnapshot(agentID)
			if ok && snapshot.Status == status {
				return snapshot
			}
		}
	}
}

func responseValue(t *testing.T, response, key string) string {
	t.Helper()
	prefix := key + ": "
	for _, line := range strings.Split(response, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

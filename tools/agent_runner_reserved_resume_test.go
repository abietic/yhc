package tools

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

func TestReservedSlotsAdmitStoppedAndEvictedSendMessageResume(t *testing.T) {
	newRunner := func(t *testing.T) (*AgentRunner, chan struct{}) {
		runner := NewAgentRunnerWithAdmission(2, 1)
		runner.SetOutputDir(t.TempDir())
		release := make(chan struct{})
		t.Cleanup(func() {
			close(release)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := runner.Shutdown(ctx); err != nil {
				t.Errorf("join background agents: %v", err)
			}
		})
		return runner, release
	}
	t.Run("stopped agent", func(t *testing.T) {
		runner, release := newRunner(t)
		blockerStarted := make(chan struct{})
		resumed := make(chan struct{})
		var once sync.Once
		runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
			switch opts.Task {
			case "original":
				return &AgentExecResult{Result: "done", Messages: []*schema.Message{{Role: schema.User, Content: "original"}}}, nil
			case "blocker":
				once.Do(func() { close(blockerStarted) })
				<-release
				return &AgentExecResult{Result: "released"}, nil
			case "resume":
				close(resumed)
				return &AgentExecResult{Result: "resumed"}, nil
			default:
				t.Fatalf("unexpected task %q", opts.Task)
				return nil, nil
			}
		}})
		target, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{Task: "original", Name: "target"})
		if err != nil {
			t.Fatal(err)
		}
		waitForAgentStatus(t, runner, target.ID, "completed")
		if _, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{Task: "blocker", Name: "blocker"}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-blockerStarted:
		case <-time.After(time.Second):
			t.Fatal("blocker did not start")
		}
		if _, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{Task: "extra"}); err == nil || !strings.Contains(err.Error(), "new agent capacity reached (1)") {
			t.Fatalf("new launch error = %v", err)
		}
		response, err := executeSendMessageWithRuntime(`{"recipient":"target","content":"resume"}`, runner, NewTaskManager())
		if err != nil || !strings.Contains(response, "resumed") {
			t.Fatalf("stopped resume = %q, %v", response, err)
		}
		select {
		case <-resumed:
		case <-time.After(time.Second):
			t.Fatal("stopped resume did not run")
		}
		waitForAgentStatus(t, runner, target.ID, "completed")
	})

	t.Run("evicted agent", func(t *testing.T) {
		runner, release := newRunner(t)
		blockerStarted := make(chan struct{})
		resumed := make(chan struct{})
		runner.SetExecutor(fakeAgentExecutor{onExecute: func(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error) {
			switch opts.Task {
			case "evict":
				return &AgentExecResult{Result: "done", Messages: []*schema.Message{{Role: schema.User, Content: "evict"}}}, nil
			case "blocker":
				close(blockerStarted)
				<-release
				return &AgentExecResult{Result: "released"}, nil
			case "resume":
				close(resumed)
				return &AgentExecResult{Result: "resumed"}, nil
			default:
				t.Fatalf("unexpected task %q", opts.Task)
				return nil, nil
			}
		}})
		target, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{Task: "evict", Name: "evicted"})
		if err != nil {
			t.Fatal(err)
		}
		waitForAgentStatus(t, runner, target.ID, "completed")
		runner.Cleanup(-time.Second)
		if _, err := RunAgentBackground(context.Background(), runner, AgentExecOptions{Task: "blocker", Name: "blocker"}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-blockerStarted:
		case <-time.After(time.Second):
			t.Fatal("blocker did not start")
		}
		response, err := executeSendMessageWithRuntime(`{"recipient":"evicted","content":"resume"}`, runner, NewTaskManager())
		if err != nil || !strings.Contains(response, "resumed") {
			t.Fatalf("evicted resume = %q, %v", response, err)
		}
		select {
		case <-resumed:
		case <-time.After(time.Second):
			t.Fatal("evicted resume did not run")
		}
		waitForAgentStatus(t, runner, target.ID, "completed")
	})
}

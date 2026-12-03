package engine

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abietic/yhc/tools"
)

func TestSharedAgentRunnerRoutesDeletedFirstRootToActiveToolOwner(t *testing.T) {
	runner := tools.NewAgentRunner(1)
	runner.SetOutputDir(t.TempDir())
	profile := runnerProfile(t, "test.runner-routing")

	firstConfig := runnerEngineConfig(t, runner, profile)
	firstConfig.SessionID = "runner-routing-b"
	firstConfig.ThreadID = "runner-routing-b"
	firstConfig.ChatModel = &fixedResponseModel{response: "model-b"}
	firstConfig.ToolRegistry = tools.NewBuiltinRegistry()
	first := NewQueryEngine(firstConfig)
	defer first.Close()

	secondConfig := runnerEngineConfig(t, runner, profile)
	secondConfig.SessionID = "runner-routing-a"
	secondConfig.ThreadID = "runner-routing-a"
	activeModel := &preResponseBlockingModel{entered: make(chan struct{}, 1), release: make(chan struct{})}
	const activeReply = "launch metadata complete"
	release := sync.OnceFunc(func() { close(activeModel.release) })
	defer release()
	secondConfig.ChatModel = activeModel
	secondConfig.ToolRegistry = tools.NewBuiltinRegistry()
	second := NewQueryEngine(secondConfig)
	defer second.Close()

	p311bWriteTranscript(t, first.GetTranscript(), first.config.SessionID)
	deleted, err := first.SessionService().Delete(t.Context(), first.config.SessionID)
	if err != nil || !deleted.TranscriptRemoved {
		t.Fatalf("delete first root = %+v, %v", deleted, err)
	}

	response, err := second.toolExecutor(t.Context(), "Agent", `{
		"description":"route active root",
		"prompt":"return the active root marker",
		"run_in_background":true
	}`)
	if err != nil {
		t.Fatalf("launch through active root tool context: %v", err)
	}
	agentID := runnerRoutingResponseValue(response, "Agent ID")
	if agentID == "" {
		t.Fatalf("launch response omitted Agent ID:\n%s", response)
	}
	select {
	case <-activeModel.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("active root model was never called")
	}
	if err := runner.PauseAgentGeneration(agentID, 1); err != nil {
		t.Fatalf("pause active root child: %v", err)
	}
	if err := runner.ResumeAgentGeneration(agentID, 1); err != nil {
		t.Fatalf("resume active root child: %v", err)
	}
	release()
	initial := waitForAgentStatus(t, runner, agentID, "completed", 5*time.Second)
	if initial.Result != activeReply {
		t.Fatalf("initial child result = %q, want active root model-a", initial.Result)
	}

	resumedID, disposition, err := runner.SendOrResumeAgentMessage(
		agentID,
		tools.MessagePayload{Content: "continue with active root"},
	)
	if err != nil || resumedID != agentID || disposition != "resumed" {
		t.Fatalf("resume child = (%q, %q, %v), want (%q, resumed, nil)", resumedID, disposition, err, agentID)
	}
	resumed := waitForAgentStatus(t, runner, agentID, "completed", 5*time.Second)
	if resumed.Result != activeReply {
		t.Fatalf("resumed child result = %q, want active root model-a", resumed.Result)
	}
	runner.Cleanup(0)
	if _, ok := runner.GetAgentSnapshot(agentID); ok {
		t.Fatal("completed child is still resident")
	}
	_, disposition, err = runner.SendOrResumeAgentMessage(agentID, tools.MessagePayload{Content: "continue from disk"})
	if err != nil || disposition != "resumed" {
		t.Fatalf("resume evicted child = %q, %v", disposition, err)
	}
	if got := waitForAgentStatus(t, runner, agentID, "completed", 5*time.Second).Result; got != activeReply {
		t.Fatalf("evicted continuation used another root's model: %q", got)
	}
}

func runnerRoutingResponseValue(response, key string) string {
	prefix := key + ": "
	for _, line := range strings.Split(response, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}

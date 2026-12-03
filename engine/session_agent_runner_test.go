package engine

import (
	"errors"
	"testing"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/components/model"
)

func runnerProfile(t *testing.T, name string) *plugins.RuntimeProfile {
	t.Helper()
	profile, err := plugins.NewRuntimeProfile(plugins.NewPersistenceModule(name, transcript.NewRecorder))
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Persistence: name})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func runnerEngineConfig(t *testing.T, runner *tools.AgentRunner, profile *plugins.RuntimeProfile) QueryEngineConfig {
	t.Helper()
	return QueryEngineConfig{SessionID: "root-" + t.Name(), ThreadID: t.Name(), CWD: t.TempDir(), TranscriptDir: t.TempDir(), AgentRunner: runner, RuntimeProfile: profile}
}

func TestSharedAgentRunnerBindsFirstRootRuntime(t *testing.T) {
	runner := tools.NewAgentRunner(1)
	profile := runnerProfile(t, "test.runner-storage")
	first, err := OpenQueryEngine(runnerEngineConfig(t, runner, profile))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := OpenQueryEngine(runnerEngineConfig(t, runner, profile))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if second.sessionDeletionGate == first.sessionDeletionGate {
		t.Fatal("shared runner reused the first root deletion gate")
	}
	if second.sessionWorkBinding.defaults.MutationAdmission == nil {
		t.Fatal("borrower WorkBoard did not inherit runner admission")
	}
}

func TestSharedAgentRunnerRejectsAnotherStorageBeforeWorkboardPublication(t *testing.T) {
	runner := tools.NewAgentRunner(1)
	first, err := OpenQueryEngine(runnerEngineConfig(t, runner, runnerProfile(t, "test.runner-one")))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	other := runnerEngineConfig(t, runner, runnerProfile(t, "test.runner-two"))
	other.TaskManager = tools.NewTaskManager()
	second, err := OpenQueryEngine(other)
	if second != nil || err == nil {
		t.Fatalf("second root=%p err=%v, want storage binding rejection", second, err)
	}
	if other.TaskManager.AuthorityBound() {
		t.Fatal("rejected root published its WorkBoard")
	}
	if !first.sessionDeletionGate.open() {
		t.Fatal("rejected borrower changed the first root deletion gate")
	}
}

func TestSharedAgentRunnerRecognizesBuiltinJSONLAcrossProfiles(t *testing.T) {
	runner := tools.NewAgentRunner(1)
	firstProfile, err := plugins.NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	secondProfile, err := plugins.NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	first, err := OpenQueryEngine(runnerEngineConfig(t, runner, firstProfile))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := OpenQueryEngine(runnerEngineConfig(t, runner, secondProfile))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if second.sessionDeletionGate == first.sessionDeletionGate {
		t.Fatal("independent built-in JSONL profiles shared a root-local deletion gate")
	}
}

func TestSharedAgentRunnerModelLessRootLeavesExecutorAvailable(t *testing.T) {
	runner := tools.NewAgentRunner(1)
	profile := runnerProfile(t, "test.runner-model")
	cfg := runnerEngineConfig(t, runner, profile)
	first := NewQueryEngine(cfg)
	t.Cleanup(first.Close)
	if runner.HasExecutor() {
		t.Fatal("model-less root published an uninitialized executor")
	}
	cfg = runnerEngineConfig(t, runner, profile)
	cfg.ChatModel = &fixedResponseModel{response: "second root"}
	cfg.ToolRegistry = tools.NewBuiltinRegistry()
	second := NewQueryEngine(cfg)
	t.Cleanup(second.Close)
	if !runner.HasExecutor() || !second.subagentExecutorInstalled || second.subagentExecutor.logicalWorkAdapter == nil {
		t.Fatal("second root failed to publish its initialized executor")
	}
}

func TestSharedAgentRunnerDeleteKeepsOtherRootWorkBoardWritable(t *testing.T) {
	runner := tools.NewAgentRunner(1)
	profile := runnerProfile(t, "test.runner-delete")
	firstConfig := runnerEngineConfig(t, runner, profile)
	firstConfig.SessionID = "runner-delete-first"
	firstConfig.ThreadID = "runner-delete-first"
	first := NewQueryEngine(firstConfig)
	defer first.Close()
	secondConfig := runnerEngineConfig(t, runner, profile)
	secondConfig.SessionID = "runner-delete-second"
	secondConfig.ThreadID = "runner-delete-second"
	second := NewQueryEngine(secondConfig)
	defer second.Close()
	if first.sessionDeletionGate == second.sessionDeletionGate {
		t.Fatal("roots unexpectedly share a deletion gate")
	}
	if _, err := first.GetTaskManager().CreateWithError("first", "delete me", "", nil); err != nil {
		t.Fatal(err)
	}
	p311bWriteTranscript(t, first.GetTranscript(), first.config.SessionID)
	result, err := first.SessionService().Delete(t.Context(), first.config.SessionID)
	if err != nil || !result.TranscriptRemoved {
		t.Fatalf("delete first root result=%+v err=%v", result, err)
	}
	if _, err := second.GetTaskManager().CreateWithError("second", "still writable", "", nil); err != nil {
		t.Fatalf("first root deletion blocked second WorkBoard: %v", err)
	}
}

func TestFailedSubagentConstructionDoesNotBindBorrowedRunner(t *testing.T) {
	runner := tools.NewAgentRunner(1)
	want := errors.New("reject executor")
	broken, err := plugins.NewRuntimeProfile(
		plugins.NewPersistenceModule("test.runner-broken", transcript.NewRecorder),
		NewSubAgentExecutorModule("test.runner-constructor", func(model.BaseChatModel, *tools.Registry, string) (*SubAgentExecutor, error) {
			return nil, want
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	broken, err = broken.WithCore(plugins.CoreSelection{Persistence: "test.runner-broken"})
	if err != nil {
		t.Fatal(err)
	}
	failed := runnerEngineConfig(t, runner, broken)
	failed.ChatModel = &fixedResponseModel{response: "unused"}
	failed.ToolRegistry = tools.NewBuiltinRegistry()
	failed.PermissionMode = permission.ModeBypassPermissions
	if engine, err := OpenQueryEngine(failed); engine != nil || !errors.Is(err, want) {
		t.Fatalf("broken engine=%p err=%v", engine, err)
	}
	good, err := OpenQueryEngine(runnerEngineConfig(t, runner, runnerProfile(t, "test.runner-after-failure")))
	if err != nil {
		t.Fatalf("failed constructor claimed borrowed runner: %v", err)
	}
	good.Close()
}

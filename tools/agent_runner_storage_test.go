package tools

import (
	"context"
	"testing"

	"github.com/abietic/yhc/engine/transcript"
)

type testAgentRunnerExecutor struct{}

func (testAgentRunnerExecutor) ExecuteAgent(context.Context, AgentExecOptions) (*AgentExecResult, error) {
	return &AgentExecResult{}, nil
}

func TestAgentRunnerUsesConfiguredTranscriptOpener(t *testing.T) {
	dir := t.TempDir()
	want := transcript.NewRecorder("selected", dir)
	runner := NewAgentRunner(1)
	called := 0
	runner.SetTranscriptOpener(func(sessionID, dir string) (*transcript.Recorder, error) {
		called++
		if sessionID != "selected" || dir != want.Dir {
			t.Fatalf("open arguments = %q, %q", sessionID, dir)
		}
		return want, nil
	})

	runner.mu.Lock()
	got, err := runner.openTranscriptLocked("selected", dir)
	runner.mu.Unlock()
	if err != nil {
		t.Fatalf("open transcript: %v", err)
	}
	if got != want || called != 1 {
		t.Fatalf("configured opener got = %p, calls = %d", got, called)
	}
}

type testAgentRunnerRuntime struct {
	open  func(string, string) (*transcript.Recorder, error)
	allow func() bool
}

func (r *testAgentRunnerRuntime) OpenRecorder(id, dir string) (*transcript.Recorder, error) {
	return r.open(id, dir)
}

func (r *testAgentRunnerRuntime) AdmissionOpen() bool { return r.allow() }

func TestAgentRunnerSessionRuntimeKeepsFirstBinding(t *testing.T) {
	runner := NewAgentRunner(1)
	firstGate := true
	firstCalls := 0
	first := &testAgentRunnerRuntime{
		open: func(id, dir string) (*transcript.Recorder, error) {
			firstCalls++
			return transcript.NewRecorder(id, dir), nil
		},
		allow: func() bool { return firstGate },
	}
	bound, err := runner.BindSessionRuntime(first)
	if err != nil || bound != first {
		t.Fatalf("first binding = %#v, %v", bound, err)
	}
	installed := runner.NewExecutionScope(first.AdmissionOpen).Publish(testAgentRunnerExecutor{}, false)
	if !installed {
		t.Fatalf("first executor admission installed=%t", installed)
	}
	second := &testAgentRunnerRuntime{open: func(id, dir string) (*transcript.Recorder, error) {
		t.Fatal("compatible borrower replaced transcript opener")
		return nil, nil
	}, allow: func() bool { return true }}
	bound, err = runner.BindSessionRuntime(second)
	if err != nil || bound != first {
		t.Fatalf("compatible binding = %#v, %v", bound, err)
	}
	installed = runner.NewExecutionScope(second.AdmissionOpen).Publish(testAgentRunnerExecutor{}, false)
	if installed {
		t.Fatalf("compatible executor admission installed=%t", installed)
	}
	runner.SetTranscriptOpener(second.open)
	runner.SetLifecycleAdmission(second.allow)
	firstGate = false
	if runner.agentAdmitted("unscoped") {
		t.Fatal("compatible borrower replaced first deletion gate")
	}
	runner.mu.Lock()
	_, err = runner.openTranscriptLocked("first", t.TempDir())
	runner.mu.Unlock()
	if err != nil || firstCalls != 1 {
		t.Fatalf("first opener calls=%d err=%v", firstCalls, err)
	}
}

func TestAgentRunnerSessionRuntimeElectsOneConcurrentRoot(t *testing.T) {
	runner := NewAgentRunner(1)
	start := make(chan struct{})
	results := make(chan AgentRunnerSessionRuntime, 2)
	errs := make(chan error, 2)
	owners := []*testAgentRunnerRuntime{{open: func(id, dir string) (*transcript.Recorder, error) { return transcript.NewRecorder(id, dir), nil }, allow: func() bool { return true }}, {open: func(id, dir string) (*transcript.Recorder, error) { return transcript.NewRecorder(id, dir), nil }, allow: func() bool { return true }}}
	for _, owner := range owners {
		go func(owner *testAgentRunnerRuntime) {
			<-start
			bound, err := runner.BindSessionRuntime(owner)
			results <- bound
			errs <- err
		}(owner)
	}
	close(start)
	first, second := <-results, <-results
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("concurrent roots selected two owners: %p and %p", first, second)
	}
}

func TestAgentRunnerExecutorAdmissionUsesExecutorOwnerAfterNoModelRoot(t *testing.T) {
	runner := NewAgentRunner(1)
	noModelGate := false
	noModel := &testAgentRunnerRuntime{
		open:  func(id, dir string) (*transcript.Recorder, error) { return transcript.NewRecorder(id, dir), nil },
		allow: func() bool { return noModelGate },
	}
	if _, err := runner.BindSessionRuntime(noModel); err != nil {
		t.Fatal(err)
	}
	executorGate := true
	executorOwner := &testAgentRunnerRuntime{
		open:  func(id, dir string) (*transcript.Recorder, error) { return transcript.NewRecorder(id, dir), nil },
		allow: func() bool { return executorGate },
	}
	installed := runner.NewExecutionScope(executorOwner.AdmissionOpen).Publish(testAgentRunnerExecutor{}, false)
	if !installed {
		t.Fatalf("executor admission installed=%t", installed)
	}
	if !runner.agentAdmitted("unscoped") {
		t.Fatal("no-model root gate owned selected executor admission")
	}
	executorGate = false
	if runner.agentAdmitted("unscoped") {
		t.Fatal("selected executor deletion gate did not close admission")
	}
}

func TestAgentRunnerExecutorAdmissionClaimsExternalExecutorOnce(t *testing.T) {
	runner := NewAgentRunner(1)
	runner.SetExecutor(testAgentRunnerExecutor{})
	gate := true
	owner := &testAgentRunnerRuntime{
		open:  func(id, dir string) (*transcript.Recorder, error) { return transcript.NewRecorder(id, dir), nil },
		allow: func() bool { return gate },
	}
	installed := runner.NewExecutionScope(owner.AdmissionOpen).Publish(testAgentRunnerExecutor{}, false)
	if installed {
		t.Fatalf("external executor admission installed=%t", installed)
	}
	runner.SetExecutor(testAgentRunnerExecutor{})
	gate = false
	if runner.agentAdmitted("unscoped") {
		t.Fatal("external executor was not paired with its first root gate")
	}
}

func TestAgentRunnerExecutorAdmissionPairsConcurrentWinner(t *testing.T) {
	runner := NewAgentRunner(1)
	start := make(chan struct{})
	type result struct {
		runtime   *testAgentRunnerRuntime
		installed bool
	}
	results := make(chan result, 2)
	for range 2 {
		gate := true
		runtime := &testAgentRunnerRuntime{
			open:  func(id, dir string) (*transcript.Recorder, error) { return transcript.NewRecorder(id, dir), nil },
			allow: func() bool { return gate },
		}
		go func(runtime *testAgentRunnerRuntime) {
			<-start
			installed := runner.NewExecutionScope(runtime.AdmissionOpen).Publish(testAgentRunnerExecutor{}, false)
			results <- result{runtime: runtime, installed: installed}
		}(runtime)
	}
	close(start)
	first, second := <-results, <-results
	if first.installed == second.installed {
		t.Fatalf("concurrent executor admission installed=%t,%t; want one winner", first.installed, second.installed)
	}
	winner := first.runtime
	if !first.installed {
		winner = second.runtime
	}
	winner.allow = func() bool { return false }
	if runner.agentAdmitted("unscoped") {
		t.Fatal("runner admission was not paired with the elected executor owner")
	}
}

func TestAgentRunnerBorrowerCannotClaimWorktreeHandoff(t *testing.T) {
	runner := NewAgentRunner(1)
	permit := func() bool { return true }
	refuse := func() bool { return false }
	owner := runner.NewExecutionScope(refuse)
	if !owner.Publish(testAgentRunnerExecutor{}, false) {
		t.Fatal("first root did not acquire the executor")
	}
	runner.SetExecutor(nil)
	if runner.NewExecutionScope(permit).Publish(testAgentRunnerExecutor{}, false) || runner.InstallExecutorIfAbsent(testAgentRunnerExecutor{}) {
		t.Fatal("borrower installed an executor during the owner's worktree handoff")
	}
	if !owner.Publish(testAgentRunnerExecutor{}, true) || runner.agentAdmitted("unscoped") {
		t.Fatal("restored owner did not retain its deletion gate")
	}
}

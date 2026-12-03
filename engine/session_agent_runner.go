package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/abietic/yhc/engine/scheduling"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

// agentRunnerDependencies is the immutable session runtime retained by a shared
// runner. It deliberately does not retain a QueryEngine or its owned runner.
type agentRunnerDependencies struct {
	storage             session.Storage
	sessionDeletionGate *sessionDeletionGate
}

func (d *agentRunnerDependencies) OpenRecorder(id, dir string) (*transcript.Recorder, error) {
	return d.storage.OpenRecorder(id, dir)
}

func (d *agentRunnerDependencies) AdmissionOpen() bool {
	return d.sessionDeletionGate.open()
}

// sessionAgentRunnerBinding keeps root-local runner ownership while asking a
// shared runner to retain only immutable session dependencies.
type sessionAgentRunnerBinding struct {
	agentRunner         *tools.AgentRunner
	sessionDeletionGate *sessionDeletionGate
	ownsAgentRunner     bool
	runnerScope         *tools.AgentExecutionScope
	ownsRunnerScope     bool
	storage             session.Storage
}

func newSessionAgentRunnerBinding(runner *tools.AgentRunner, storage session.Storage, gate *sessionDeletionGate, scope *tools.AgentExecutionScope, policy scheduling.Policy) sessionAgentRunnerBinding {
	owned := runner == nil
	if runner == nil {
		runner = tools.NewAgentRunnerWithAdmission(policy.AgentLimit(), policy.NewAgentLimit())
	}
	if gate == nil {
		gate = &sessionDeletionGate{}
	}
	ownsScope := scope == nil
	if ownsScope {
		scope = runner.NewExecutionScope(gate.open)
	}
	return sessionAgentRunnerBinding{
		runnerScope: scope, ownsRunnerScope: ownsScope,
		agentRunner: runner, storage: storage, sessionDeletionGate: gate, ownsAgentRunner: owned,
	}
}

// Check the recorder before publishing this root's WorkBoard. Executor
// admission is elected later, once the executor is fully initialized.
func (b *sessionAgentRunnerBinding) bindStorage() error {
	current := &agentRunnerDependencies{storage: b.storage, sessionDeletionGate: b.sessionDeletionGate}
	selected, err := b.agentRunner.BindSessionRuntime(current)
	if err != nil {
		return err
	}
	bound, ok := selected.(*agentRunnerDependencies)
	if !ok || bound == nil || bound.storage != b.storage {
		return fmt.Errorf("agent runner: shared runner already uses another session storage backend")
	}
	return nil
}

func (b *sessionAgentRunnerBinding) shutdown() {
	if b != nil && b.ownsRunnerScope {
		b.runnerScope.Close()
	}
	if b == nil || !b.ownsAgentRunner || b.agentRunner == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = b.agentRunner.Shutdown(ctx)
}

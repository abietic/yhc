package engine

import (
	"testing"

	"github.com/abietic/yhc/engine/transcript"
)

func TestProjectGraphCheckpointBindingUsesRecorderOrMemory(t *testing.T) {
	scope := RuntimeInputScope{
		SessionID: "checkpoint-session",
		ThreadID:  "checkpoint-thread",
		AgentID:   "checkpoint-agent",
	}
	recorder := transcript.NewRecorder(scope.SessionID, t.TempDir())
	durable, err := newProjectGraphCheckpointBinding(recorder, scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	if durable.path != projectGraphCheckpointPath(recorder.Path()) {
		t.Fatalf("durable checkpoint path = %q, want %q", durable.path, projectGraphCheckpointPath(recorder.Path()))
	}

	inMemory, err := newProjectGraphCheckpointBinding(nil, scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	if inMemory.path != "" {
		t.Fatalf("direct-query checkpoint path = %q, want empty", inMemory.path)
	}
	if inMemory.checkpointID != durable.checkpointID {
		t.Fatalf("checkpoint ID differs by persistence path: durable=%q memory=%q", durable.checkpointID, inMemory.checkpointID)
	}
}

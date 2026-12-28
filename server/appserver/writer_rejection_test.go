package appserver

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/abietic/yhc/engine"
)

type latePersistenceFailure struct{ *fakeSessionEngine }

func (f *latePersistenceFailure) SubmitMessage(context.Context, string) (<-chan engine.QueryEvent, engine.Terminal) {
	events := make(chan engine.QueryEvent, 1)
	events <- engine.QueryEvent{Type: engine.EventTerminal, TerminalInfo: &engine.Terminal{
		Reason: engine.TerminalPersistenceError,
		Err:    errors.New("transcript revision changed. Reopen the session before continuing"),
	}}
	close(events)
	return events, engine.Terminal{}
}

func TestLatePersistenceErrorDoesNotRejectPrompt(t *testing.T) {
	s := &session{
		id: "session", threadID: "thread", status: "running", activeTurnID: "client",
		engine: &latePersistenceFailure{newFakeSessionEngine(EngineOptions{}, true)},
		events: newEventLog(8), activity: newActivityLog(),
	}
	s.wg.Add(1)
	s.runTurn(t.Context(), "client", "test", "prompt")
	events, _, unsubscribe, _, err := s.events.subscribe(0)
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	for _, event := range events {
		if event.Type != "turn.finished" {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatal(err)
		}
		if data["reason"] != string(engine.TerminalPersistenceError) || data["prompt_rejected"] != nil {
			t.Fatalf("late failure changed admission: %v", data)
		}
		return
	}
	t.Fatal("missing completion")
}

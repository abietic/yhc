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
	if _, rejected := s.events.snapshotCursor(); len(rejected) != 0 {
		t.Fatal("late failure produced a rejection receipt")
	}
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

func TestRejectionSnapshotOutlivesEventBuffer(t *testing.T) {
	s := &session{
		id: "session", threadID: "thread", engine: newFakeSessionEngine(EngineOptions{}, true),
		events: newEventLog(2), activity: newActivityLog(), permissions: newPermissionBroker(),
	}
	s.publishSynthetic("session.created", "", nil)
	s.publishSynthetic("turn.finished", "first", map[string]any{"reason": "persistence_error", "prompt_rejected": true})
	for range 5 {
		s.publishSynthetic("activity", "", nil)
	}
	if _, _, _, _, err := s.events.subscribe(1); !errors.Is(err, errReplayGap) {
		t.Fatalf("wanted a real replay gap: %v", err)
	}
	rejections := func() []string {
		t.Helper()
		raw, err := json.Marshal(s.snapshot())
		if err != nil {
			t.Fatal(err)
		}
		var snap struct {
			IDs []string `json:"rejected_prompt_turn_ids"`
		}
		if err := json.Unmarshal(raw, &snap); err != nil {
			t.Fatal(err)
		}
		return snap.IDs
	}
	if ids := rejections(); len(ids) != 1 || ids[0] != "first" {
		t.Fatalf("missing admission rejection after eviction: %v", ids)
	}
	s.publishSynthetic("turn.accepted", "first", nil)
	s.publishSynthetic("turn.finished", "first", map[string]any{"reason": "persistence_error"})
	if ids := rejections(); len(ids) != 0 {
		t.Fatalf("reused turn inherited a rejection: %v", ids)
	}
}

package appserver

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/abietic/yhc/engine"
)

type phaseEngine struct {
	*recoveredProjectGraphEngine
	terminal *engine.Terminal
	claimed  bool
}

func (e *phaseEngine) ClaimNextRuntimeItem() (engine.RuntimeItem, bool, error) {
	if e.claimed {
		return engine.RuntimeItem{}, false, nil
	}
	e.claimed = true
	return e.recoveredProjectGraphEngine.ClaimNextRuntimeItem()
}

func (e *phaseEngine) SubmitRuntimeItem(context.Context, engine.RuntimeItem) (<-chan engine.QueryEvent, engine.Terminal) {
	events := make(chan engine.QueryEvent, 1)
	if e.terminal != nil {
		events <- engine.QueryEvent{RuntimeEventEnvelope: engine.RuntimeEventEnvelope{TurnID: "engine", Sequence: 4}, Type: engine.EventTerminal, TerminalInfo: e.terminal}
	}
	close(events)
	return events, engine.Terminal{}
}

func TestTurnPhaseTerminal(t *testing.T) {
	for _, tc := range []struct {
		name     string
		resume   bool
		terminal *engine.Terminal
		want     engine.TerminalReason
		status   string
	}{
		{"owned cancel", false, &engine.Terminal{Reason: engine.TerminalAbortedStreaming, Err: context.Canceled}, engine.TerminalAbortedStreaming, "idle"},
		{"max turns", false, &engine.Terminal{Reason: engine.TerminalMaxTurns}, engine.TerminalMaxTurns, "error"},
		{"lost terminal", false, nil, engine.TerminalModelError, "error"},
		{"resume stopped", true, &engine.Terminal{Reason: engine.TerminalHookStopped}, engine.TerminalHookStopped, "error"},
		{"resume waiting", true, &engine.Terminal{Reason: engine.TerminalWaitingInput}, engine.TerminalWaitingInput, "waiting"},
		{"resume cancelled", true, &engine.Terminal{Reason: engine.TerminalAbortedTools}, engine.TerminalAbortedTools, "idle"},
		{"resume completed", true, &engine.Terminal{Reason: engine.TerminalCompleted}, engine.TerminalCompleted, "idle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &phaseEngine{recoveredProjectGraphEngine: &recoveredProjectGraphEngine{
				fakeSessionEngine: newFakeSessionEngine(EngineOptions{}, false),
				pending:           engine.PermissionRequestEvent{ToolUseID: "approval", Source: "project_graph"},
				resolved:          make(chan struct{}),
			}, terminal: tc.terminal}
			s := &session{
				id: "session", threadID: "thread", status: "running", activeTurnID: "client", engine: f,
				permissions: newPermissionBroker(), events: newEventLog(32), activity: newActivityLog(),
			}
			s.wg.Add(1)
			if tc.resume {
				f.pendingActive.Store(true)
				// A closed broker supplies a cancellation response without waiting.
				s.permissions.close()
				s.runTurn(t.Context(), "client", "new prompt", "input")
				var wantSubmit int32
				if tc.want == engine.TerminalCompleted {
					wantSubmit = 1
				}
				if f.submitMessageCalls.Load() != wantSubmit {
					t.Errorf("submitted %d new prompts after %s", f.submitMessageCalls.Load(), tc.name)
				}
			} else {
				s.immediateCancelTurnID = "client"
				s.runRuntimeItem(t.Context(), "client", engine.RuntimeItem{})
			}
			wantRejected := tc.resume && tc.want != engine.TerminalCompleted
			_, rejected := s.events.snapshotCursor()
			if (wantRejected && !slices.Equal(rejected, []string{"client"})) || (!wantRejected && len(rejected) != 0) {
				t.Errorf("rejected prompts %v", rejected)
			}
			events, _, stop, _, err := s.events.subscribe(0)
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			var order []string
			for _, evt := range events {
				if evt.Type != "terminal" && evt.Type != "turn.finished" {
					continue
				}
				order = append(order, evt.Type+"/"+evt.TurnID)
				var data struct {
					Reason   engine.TerminalReason
					Error    string
					Rejected bool `json:"prompt_rejected"`
				}
				if err := json.Unmarshal(evt.Data, &data); err != nil {
					t.Fatal(err)
				}
				if data.Reason != tc.want || (data.Error != "") != (tc.status == "error") || data.Rejected != (evt.Type == "turn.finished" && wantRejected) {
					t.Errorf("%s data %+v", evt.Type, data)
				}
			}
			want := []string{"turn.finished/client"}
			if tc.terminal != nil {
				want = append([]string{"terminal/engine"}, want...)
			}
			if !slices.Equal(order, want) || s.status != tc.status {
				t.Fatalf("events %v status %s", order, s.status)
			}
		})
	}
}

package tui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
)

func TestPlanFollowUpRequiresCommittedCommand(t *testing.T) {
	eng := engine.NewQueryEngine(engine.QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir(), CommandEntrypoint: commands.EntrypointTUI})
	defer eng.Close()
	for _, reason := range []engine.TerminalReason{engine.TerminalPersistenceError, engine.TerminalCompleted} {
		t.Run(string(reason), func(t *testing.T) {
			app := New(Config{Engine: eng, ReducedMotion: true})
			app.handleEngineEvent(engine.QueryEvent{Type: engine.EventCommandResult, CommandResult: &engine.CommandResultEvent{
				Status: engine.CommandResultSucceeded, Action: commands.ActionPlanMode, FollowUpPrompt: "draft a plan",
			}})
			terminal := &engine.Terminal{Reason: reason}
			if reason == engine.TerminalPersistenceError {
				terminal.Err = errors.New("checkpoint failed")
			}
			cmd := app.handleEngineEvent(engine.QueryEvent{Type: engine.EventTerminal, TerminalInfo: terminal})
			if app.cancelFn != nil {
				app.cancelFn()
			}
			if (cmd != nil) != (reason == engine.TerminalCompleted) || app.pendingCommandPrompt != "" {
				t.Errorf("follow-up started=%v pending=%q", cmd != nil, app.pendingCommandPrompt)
			}
		})
	}
}

func TestCommandBatchCannotCloseItsFollowUp(t *testing.T) {
	app, _ := newQueueTestApp(t)
	app.running = true
	old := app.queryID
	_, cmd := app.Update(engineBatchMsg{queryID: old, done: true, events: []engine.QueryEvent{
		{Type: engine.EventCommandResult, CommandResult: &engine.CommandResultEvent{
			Status: engine.CommandResultSucceeded, Action: commands.ActionPlanMode, FollowUpPrompt: "draft a plan",
		}},
		{Type: engine.EventTerminal, TerminalInfo: &engine.Terminal{Reason: engine.TerminalCompleted}},
		// A trailing result must not arm a second follow-up on the new query.
		{Type: engine.EventCommandResult, CommandResult: &engine.CommandResultEvent{
			Status: engine.CommandResultSucceeded, FollowUpPrompt: "stale",
		}},
	}})
	if app.cancelFn != nil {
		defer app.cancelFn()
	}
	if cmd == nil || app.queryID != old+1 || !app.running || app.cancelFn == nil {
		t.Fatalf("new query=%d running=%v cancellable=%v", app.queryID, app.running, app.cancelFn != nil)
	}
	if app.pendingCommandPrompt != "" {
		t.Fatalf("old batch left a pending prompt %q", app.pendingCommandPrompt)
	}

	live := make(chan engine.QueryEvent)
	app.Update(engineStartMsg{queryID: app.queryID, events: live})
	terminal := engine.QueryEvent{Type: engine.EventTerminal}
	for _, stale := range []tea.Msg{
		engineStartMsg{queryID: old, events: make(chan engine.QueryEvent)},
		engineEventMsg{queryID: old, event: terminal},
		engineBatchMsg{queryID: old, events: []engine.QueryEvent{terminal}, done: true},
		eventsDoneMsg{queryID: old},
	} {
		app.Update(stale)
		if app.eventChan != live || app.queryID != old+1 || !app.running || app.cancelFn == nil {
			t.Fatalf("%T from old query disturbed the follow-up", stale)
		}
	}
}

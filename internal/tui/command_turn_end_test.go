package tui

import (
	"errors"
	"testing"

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
	}})
	if app.cancelFn != nil {
		defer app.cancelFn()
	}
	if cmd == nil || app.queryID != old+1 || !app.running || app.cancelFn == nil {
		t.Fatalf("new query=%d running=%v cancellable=%v", app.queryID, app.running, app.cancelFn != nil)
	}
}

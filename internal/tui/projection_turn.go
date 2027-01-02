package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
)

func (a *App) clearTurnActivity() {
	a.activeTasks = make(map[string]*taskEntry)
	a.activeTools = make(map[string]*inlineToolEntry)
	a.activeToolsOrder = nil
}

func (a *App) projectCommandResult(result *engine.CommandResultEvent) {
	if result == nil {
		return
	}
	output := result.Output
	if result.Status == engine.CommandResultSucceeded {
		switch result.Action {
		case commands.ActionNew:
			a.chat.Reset()
			if a.engine != nil {
				a.rebindLeaderThreadView(a.engine.ThreadID())
			}
		case commands.ActionClear:
			a.chat.Reset()
		case commands.ActionCompact:
			if output != "" {
				a.chat.AppendCompactBoundary(output)
				output = ""
			}
		case commands.ActionChangeModel:
			if a.engine != nil {
				a.model = a.engine.GetModelName()
				a.showNotification("Model switched to: "+a.model, NotifySuccess)
			}
		case commands.ActionChangeMode, commands.ActionPlanMode:
			if a.engine != nil {
				a.permMode = a.engine.PermissionMode()
			}
		case commands.ActionAddDir:
			a.showNotification("Working directory added", NotifySuccess)
		case commands.ActionFork:
			a.showNotification("Forked and resumed new session", NotifySuccess)
		}
		a.pendingCommandPrompt = result.FollowUpPrompt
	} else {
		a.showNotification(
			fmt.Sprintf("/%s %s", result.Command, result.Status),
			NotifyWarning,
		)
	}
	if output != "" {
		a.chat.AppendSystem(output)
	}
}

func (a *App) projectTerminal(evt engine.QueryEvent) tea.Cmd {
	a.eventChan = nil
	a.stopTurn = nil
	a.appendExecutionCompletionRecap(evt)
	a.refreshInputDeliveryReceipts()
	assistantSeen := a.composerSuggestionTurnSeen
	a.composerSuggestionTurnSeen = false
	a.chat.FinishAssistant()
	a.running = false
	a.cancelFn = nil
	a.clearTurnActivity()
	a.hookStatus = ""
	a.classifierChecking = ""
	a.permissionReview = ""
	if evt.Message != nil && evt.Message.Content != "" {
		a.chat.AppendSystem(evt.Message.Content)
	}
	if evt.TerminalInfo != nil && evt.TerminalInfo.Err != nil && !strings.HasPrefix(evt.TerminalInfo.Err.Error(), "command:") {
		errMsg := evt.TerminalInfo.Err.Error()
		entry := ClassifyError(errMsg)
		var displayMsg string
		if entry.Title != "" && entry.Title != errMsg {
			displayMsg = fmt.Sprintf("[%s] %s: %s", entry.Category, entry.Title, errMsg)
		} else {
			displayMsg = fmt.Sprintf("[%s] %s", entry.Category, errMsg)
		}
		if len(entry.Suggestions) > 0 {
			displayMsg += "\n  Suggestion: " + entry.Suggestions[0].Label
		}
		a.chat.AppendSystem(displayMsg)
	}
	followUpPrompt := a.pendingCommandPrompt
	a.pendingCommandPrompt = ""
	completed := evt.TerminalInfo != nil && evt.TerminalInfo.Reason == engine.TerminalCompleted
	if followUpPrompt != "" && completed {
		return a.startEngineRequest(followUpPrompt)
	}
	if next := a.scheduleNextRuntimeWork(); next != nil {
		return next
	}
	if assistantSeen && completed {
		return a.requestComposerSuggestion()
	}
	return nil
}

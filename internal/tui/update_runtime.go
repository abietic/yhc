package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/abietic/yhc/engine"
)

// Palette settlement observes the changes made by this event, including
// a possible handoff to a new query. Async hooks have no submission to settle.
func (a *App) projectQueryEvent(queryID uint64, evt engine.QueryEvent) tea.Cmd {
	cmd := a.handleEngineEvent(evt)
	a.settleCommandPaletteEngineEvent(queryID, evt)
	return cmd
}

func (a *App) updateQueryBatch(msg engineBatchMsg) tea.Cmd {
	if msg.queryID != a.queryID {
		return nil
	}
	var cmds []tea.Cmd
	for _, evt := range msg.events {
		if cmd := a.projectQueryEvent(msg.queryID, evt); cmd != nil {
			cmds = append(cmds, cmd)
		}
		// A committed command can start a follow-up. Neither the remaining
		// events nor the close belong to that new subscription.
		if msg.queryID != a.queryID {
			a.updateLayout()
			return tea.Batch(cmds...)
		}
	}
	if !msg.done {
		a.updateLayout()
		cmds = append(cmds, a.waitForEvent())
		return tea.Batch(cmds...)
	}
	// A terminal event may already have scheduled the next runtime work.
	wasRunning := a.running
	a.finishQuerySubscription()
	a.updateLayout()
	if wasRunning {
		cmds = append(cmds, a.scheduleNextRuntimeWork())
	}
	cmds = append(cmds, a.scheduleSessionViewSave())
	return tea.Batch(cmds...)
}

func (a *App) finishQuerySubscription() {
	a.clearCommandPaletteEngineSubmission(a.queryID)
	a.pendingCommandPrompt = ""
	a.stopTurn = nil
	a.running = false
	a.eventChan = nil
	a.cancelFn = nil
	a.chat.FinishAssistant()
}

func (a *App) syncRuntimeItems() {
	if a.engine == nil {
		return
	}
	if err := a.engine.SyncRuntimeItems(context.Background()); err != nil {
		a.showNotification("Runtime input synchronization failed: "+err.Error(), NotifyError)
	}
}

func (a *App) updateSpinner() tea.Cmd {
	a.spinnerTickScheduled = false
	a.syncRuntimeItems()
	attentionCmd := a.syncRuntimeThreadAttention()
	agentRunning := a.syncAgentToolTraces()
	threadRunning, transcriptCmd := a.refreshActiveThreadProjectionWithCmd()
	if a.running || agentRunning || threadRunning {
		if !a.reducedMotion {
			a.spinnerCount++
			a.chat.SetSpinnerCount(a.spinnerCount)
			a.streamingCtx.Tick()
			a.thinkingInd.Tick()
			a.chat.AnimateStep()
		} else {
			a.chat.FinishScrollAnimation()
		}
		// Permission timeout and runtime polling remain functional.
		if a.permQueue.IsActive() {
			if a.permQueue.Prompt().Tick() {
				// Timeout expired — advance queue
				if !a.permQueue.AdvanceQueue() {
					a.popDialog(StatePermission)
				}
			}
		}
		tick := a.ensureSpinnerTick()
		return tea.Batch(tick, attentionCmd, transcriptCmd)
	}
	return tea.Batch(attentionCmd, transcriptCmd)
}

func (a *App) updateAgentPanel(state AppState) tea.Cmd {
	agentRunning := a.syncAgentToolTraces()
	threadRunning, transcript := a.refreshActiveThreadProjectionWithCmd()
	var tick, panelTranscript, spinner tea.Cmd
	if a.hasDialog(state) {
		switch state {
		case StateBackgroundTasks:
			a.backgroundTasks.Refresh()
			panelTranscript = a.backgroundTasks.ensureTranscriptPage()
			tick = bgTaskTickCmd()
		case StateTeams:
			a.teamsPanel.Refresh()
			panelTranscript = a.teamsPanel.ensureTranscriptPage()
			tick = teamsTickCmd()
		}
	}
	if agentRunning || threadRunning {
		spinner = a.ensureSpinnerTick()
	}
	return tea.Batch(tick, spinner, transcript, panelTranscript)
}

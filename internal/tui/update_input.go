package tui

import tea "charm.land/bubbletea/v2"

func (a *App) updateWindowSize(msg tea.WindowSizeMsg) tea.Cmd {
	a.stopSelectionEdgeScroll()
	// Bubble Tea ticks cannot be cancelled. Invalidate the old delay before
	// every resize so a delayed message cannot animate against new geometry.
	// An active idle sequence is also reset; its already-pending frame tick
	// will then be inert. Visible resizes deliberately preserve click
	// sequences, whose immediate interaction contract is independent.
	idleActive := a.mascotAnim.IdleActive()
	a.invalidateMascotIdle()
	if a.width != msg.Width || a.height != msg.Height {
		a.selection.clearExpandSelection()
		a.renderEnvironment = a.renderEnvironment.withGeometry()
		if a.threadViews != nil {
			a.threadViews.SetRenderEnvironment(a.renderEnvironment)
		} else {
			a.chat.SetRenderEnvironment(a.renderEnvironment)
		}
		a.projectModalRenderEnvironment()
	}
	a.width = msg.Width
	a.height = msg.Height
	a.updateLayout()
	if !a.mascotVisible() || idleActive {
		a.mascotAnim.Stop()
	}
	return a.ensureMascotIdleTick()
}

func (a *App) updateKeyPress(msg tea.KeyPressMsg) tea.Cmd {
	a.stopSelectionEdgeScroll()
	cmd := a.handleKey(msg)
	if msg.String() == "ctrl+c" &&
		a.running &&
		a.cancelFn == nil &&
		a.hookStatus == "Cancelling..." {
		// handleInterrupt has accepted cancellation of the live query.
		// Do not wait for a terminal event to invalidate palette truth.
		a.clearCommandPaletteEngineSubmission(a.queryID)
	}
	if a.quitting {
		a.dismissChangeReview()
		a.dismissSideQuestion()
		a.removeDialog(StateDiffContext)
		a.dismissComposerSuggestion()
		a.stopMascotIdle()
		a.invalidateSessionViewSave()
		_ = a.persistSessionViewState()
		return tea.Quit
	}
	mascot := a.reconcileMascotIdle()
	a.updateLayout()
	return tea.Batch(cmd, mascot, a.scheduleSessionViewSave())
}

func (a *App) updatePaste(msg tea.PasteMsg) tea.Cmd {
	state, active := a.activeDialogState()
	if active && state == StateSideQuestion {
		a.sideQuestionDialog.HandlePaste(msg.Content)
		return nil
	}
	if active && state == StateCommandPalette {
		if a.commandPaletteTargetMatches() {
			a.commandPalette.HandlePaste(msg.Content)
		}
		return nil
	}
	// Only the top manager's search field may consume paste; the draft stays frozen.
	if a.hasDialog(StateContextManager) {
		return a.updateComposerContextQuery(msg)
	}
	if active {
		return a.updateEditorMessage(msg)
	}
	cmd := a.handleComposerPaste(msg)
	a.updateLayout()
	save := a.scheduleSessionViewSave()
	return tea.Batch(cmd, a.ensureMentionIndex(), save)
}

func (a *App) updateMouse(original tea.MouseMsg) tea.Cmd {
	msg := normalizeMouseMsg(original)
	if msg.Shift {
		a.stopSelectionEdgeScroll()
		if a.selection.IsDragging() {
			a.selection.Clear()
		}
		return nil
	}
	if msg.Button == tea.MouseLeft &&
		(msg.Action == mouseActionPress ||
			msg.Action == mouseActionRelease) {
		a.stopSelectionEdgeScroll()
	}
	if cmd, handled := a.handleMascotMouse(msg); handled {
		return cmd
	}
	// Modal layers own pointer input; never leak clicks to the chat below.
	if dialogState, ok := a.activeDialogState(); ok {
		if dialogState == StatePlanApproval {
			a.planDialog.HandleMouse(msg)
		}
		return nil
	}
	// The dedicated Task Explorer owns its full overlay while open. Route
	// render-derived local coordinates to it before sidebar/chat handling,
	// and consume every pointer event so none can mutate chat selection.
	if a.state == StateTaskPanel {
		if a.taskExplorer != nil && a.taskExplorer.provider != nil &&
			msg.X >= a.layout.overlayRect.X &&
			msg.X < a.layout.overlayRect.X+a.layout.overlayRect.Width &&
			msg.Y >= a.layout.overlayRect.Y &&
			msg.Y < a.layout.overlayRect.Y+a.layout.overlayRect.Height {
			local := msg
			local.X -= a.layout.overlayRect.X
			local.Y -= a.layout.overlayRect.Y
			a.taskExplorer.HandleMouse(local)
		}
		return nil
	}
	if a.layout.sidebarRect.Width > 0 && msg.X >= a.layout.sidebarRect.X {
		return nil
	}

	// Expand view: handle selection and scroll
	if a.state == StateExpand {
		switch msg.Button {
		case tea.MouseWheelUp:
			a.expandOffset -= 3
			if a.expandOffset < 0 {
				a.expandOffset = 0
			}
		case tea.MouseWheelDown:
			a.expandOffset += 3
			max := len(a.expandLines) - a.height + 4
			if max < 0 {
				max = 0
			}
			if a.expandOffset > max {
				a.expandOffset = max
			}
		default:
			// Selection in expand view
			contentRow, selectable := a.expandMouseSelectionRow(msg)
			if selectable && a.selection.HandleExpandMouse(msg, msg.X, contentRow, a.expandLines) {
				if !a.selection.isDragging && a.selection.HasExpandSelection() {
					text := a.selection.ExtractExpandText(
						a.expandLines,
						a.renderEnvironment.normalized().profile,
					)
					if text != "" {
						cmd := a.requestClipboardCopy(
							ClipboardCallerExpandSelection,
							text,
						)
						return cmd
					}
				}
			}
		}
		return nil
	}

	// Adjust mouse coordinates to be relative to chat viewport.
	chatX := msg.X
	chatY := msg.Y - a.layout.chatRect.Y

	// Click on the new-messages / jump-to-bottom pill: snap to bottom.
	if msg.Button == tea.MouseLeft && msg.Action == mouseActionPress {
		if a.pillClickHits(chatX, chatY) {
			a.chat.ResetFollow()
			return nil
		}
	}

	// Edge-scroll during drag: auto-scroll when dragging near/beyond edges.
	if a.selection.IsDragging() && msg.Action == mouseActionMotion {
		return a.handleSelectionEdgeMotion(chatX, chatY)
	}

	// Text selection: handle drag/multi-click events for copy-on-select.
	if a.selection.HandleMouseForChat(msg, chatX, chatY, a.chat) {
		// On drag finish or multi-click selection, copy selected text.
		if !a.selection.isDragging && a.selection.HasSelection() {
			text := a.selection.ExtractTextFromChat(a.chat)
			if text != "" {
				cmd := a.requestClipboardCopy(
					ClipboardCallerChatSelection,
					text,
				)
				return cmd
			}
		} else if msg.Button == tea.MouseLeft && msg.Action == mouseActionRelease {
			if agentID, ok := a.chat.AgentTraceTargetAtViewportRow(chatY); ok {
				return a.openAgentDetail(agentID)
			}
		}
		return nil
	}
	if msg.Button == tea.MouseLeft &&
		msg.Action == mouseActionRelease &&
		!a.selection.HasSelection() {
		if agentID, ok := a.chat.AgentTraceTargetAtViewportRow(chatY); ok {
			return a.openAgentDetail(agentID)
		}
	}
	switch msg.Button {
	case tea.MouseWheelUp:
		a.stopSelectionEdgeScroll()
		a.selection.Clear()
		a.chat.ScrollUp(3)
		return a.loadOlderActiveAgentTranscript()
	case tea.MouseWheelDown:
		a.stopSelectionEdgeScroll()
		a.selection.Clear()
		a.chat.ScrollDown(3)
	}
	return nil
}

func (a *App) updateEditorMessage(msg tea.Msg) tea.Cmd {
	if a.hasDialog(StatePlanApproval) && a.planDialog.feedbackFocused() {
		cmd := a.planDialog.Update(msg)
		a.updateLayout()
		return cmd
	}
	if state, active := a.activeDialogState(); active {
		switch state {
		case StateContextManager:
			return a.updateComposerContextQuery(msg)
		case StateDiffContext, StateInputDelivery, StateInputQueue, StateCommandPalette, StateSideQuestion, StateChangeReview:
			return nil
		}
	}

	var cmd tea.Cmd
	a.textarea, cmd = a.textarea.Update(msg)
	a.updateLayout()
	return cmd
}

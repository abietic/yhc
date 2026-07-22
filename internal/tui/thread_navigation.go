package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine"
)

func (a *App) leaderThreadViewID() string {
	if a != nil && a.threadViews != nil {
		return a.threadViews.leaderThreadID
	}
	if a != nil && a.engine != nil {
		return normalizeThreadViewID(a.engine.ThreadID())
	}
	return fallbackLeaderThreadID
}

func (a *App) isLeaderThreadView() bool {
	return a == nil || a.activeThreadViewID() == "" || a.activeThreadViewID() == a.leaderThreadViewID()
}

func (a *App) threadNavigationEntries() []engine.RuntimeThreadCatalogEntry {
	if a == nil {
		return nil
	}
	leaderID := a.leaderThreadViewID()
	var items []engine.RuntimeThreadCatalogEntry
	if a.threadCatalogProvider != nil {
		items = a.threadCatalogProvider().Threads
	}
	seen := make(map[string]struct{}, len(items)+1)
	deduplicated := make([]engine.RuntimeThreadCatalogEntry, 0, len(items)+1)
	for _, item := range items {
		item.ThreadID = strings.TrimSpace(item.ThreadID)
		if item.ThreadID == "" {
			continue
		}
		if _, exists := seen[item.ThreadID]; exists {
			continue
		}
		item.IsActive = item.ThreadID == a.activeThreadViewID()
		seen[item.ThreadID] = struct{}{}
		deduplicated = append(deduplicated, item)
	}
	if _, exists := seen[leaderID]; !exists {
		sessionID := ""
		if a.engine != nil {
			sessionID = a.engine.SessionID()
		}
		deduplicated = append(deduplicated, engine.RuntimeThreadCatalogEntry{
			ThreadID:  leaderID,
			SessionID: sessionID,
			Status:    engine.RuntimeThreadRunning,
			Mode:      engine.ThreadModeLiveAttach,
			IsActive:  leaderID == a.activeThreadViewID(),
		})
	}
	return stableThreadCatalogOrder(deduplicated, leaderID)
}

func (a *App) threadNavigationEntry(threadID string) (engine.RuntimeThreadCatalogEntry, bool) {
	if a == nil {
		return engine.RuntimeThreadCatalogEntry{}, false
	}
	if a.threadCatalogProvider != nil {
		for _, item := range a.threadCatalogProvider().Threads {
			if item.ThreadID == threadID {
				item.IsActive = item.ThreadID == a.activeThreadViewID()
				return item, true
			}
		}
	}
	if threadID == a.leaderThreadViewID() {
		return engine.RuntimeThreadCatalogEntry{
			ThreadID: threadID, Status: engine.RuntimeThreadRunning,
			Mode: engine.ThreadModeLiveAttach, IsActive: a.isLeaderThreadView(),
		}, true
	}
	return engine.RuntimeThreadCatalogEntry{}, false
}

func (a *App) openAgentThreadPicker() {
	if a == nil || a.agentPicker == nil {
		return
	}
	a.agentPicker.Show(a.threadNavigationEntries(), a.activeThreadViewID(), a.leaderThreadViewID())
	a.pushDialog(StateAgentPicker)
}

func (a *App) navigateAgentThread(delta int) tea.Cmd {
	items := a.threadNavigationEntries()
	if len(items) <= 1 {
		a.showToast("No other Agent threads")
		return nil
	}
	active := a.activeThreadViewID()
	index := 0
	for i, item := range items {
		if item.ThreadID == active {
			index = i
			break
		}
	}
	target := items[(index+delta+len(items))%len(items)]
	pageCmd, err := a.activateThreadEntry(target)
	if err != nil {
		a.showNotification(err.Error(), NotifyError)
		return nil
	}
	return tea.Batch(pageCmd, a.ensureSpinnerTick())
}

func (a *App) activateThreadByID(threadID string) error {
	cmd, err := a.activateThreadByIDWithCmd(threadID)
	if err != nil || cmd == nil {
		return err
	}
	if msg := cmd(); msg != nil {
		if loaded, ok := msg.(agentTranscriptPageLoadedMsg); ok {
			a.applyAgentTranscriptPage(loaded)
		}
	}
	return nil
}

func (a *App) activateThreadByIDWithCmd(threadID string) (tea.Cmd, error) {
	entry, ok := a.threadNavigationEntry(threadID)
	if !ok {
		return nil, fmt.Errorf("agent thread %q is no longer available", threadID)
	}
	return a.activateThreadEntry(entry)
}

func (a *App) activateThreadEntry(entry engine.RuntimeThreadCatalogEntry) (tea.Cmd, error) {
	if a == nil {
		return nil, fmt.Errorf("agent thread navigation is unavailable")
	}
	if entry.ThreadID == a.leaderThreadViewID() || entry.AgentID == "" {
		if err := a.switchThreadView(a.leaderThreadViewID(), engine.ThreadModeLiveAttach); err != nil {
			return nil, err
		}
		a.syncRuntimeThreadAttention()
		a.presentNextThreadAttention()
		return nil, nil
	}
	// Standalone TUI fixtures may install only the legacy detail reader. The
	// production binding always supplies AgentTranscriptPage and never enters
	// this compatibility path.
	if a.agentTranscriptProvider == nil && a.agentDetailProvider != nil {
		detail, ok := a.agentDetailProvider(entry.AgentID)
		if !ok {
			return nil, fmt.Errorf("agent thread %q has no readable transcript", entry.ThreadID)
		}
		if err := a.switchThreadView(entry.ThreadID, entry.Mode); err != nil {
			return nil, err
		}
		if view := a.threadViews.active(); view != nil {
			view.displayLabel = agentThreadLabel(entry, a.leaderThreadViewID())
		}
		a.projectAgentThread(detail)
		a.syncRuntimeThreadAttention()
		a.presentNextThreadAttention()
		return nil, nil
	}
	selection, _, ok := a.agentTranscriptSelection(entry)
	if !ok {
		return nil, fmt.Errorf("agent thread %q has no current generation", entry.ThreadID)
	}
	if a.agentTranscriptProvider == nil {
		return nil, fmt.Errorf("agent thread transcript is unavailable")
	}
	if err := a.switchThreadView(entry.ThreadID, entry.Mode); err != nil {
		return nil, err
	}
	if view := a.threadViews.active(); view != nil {
		view.displayLabel = agentThreadLabel(entry, a.leaderThreadViewID())
		view.transcript.bind(selection)
		a.projectActiveAgentTranscript()
		request, started := view.transcript.begin(agentTranscriptSurfaceThread, false)
		if started {
			a.syncRuntimeThreadAttention()
			a.presentNextThreadAttention()
			return agentTranscriptPageCmd(a.agentTranscriptProvider, request), nil
		}
	}
	a.syncRuntimeThreadAttention()
	a.presentNextThreadAttention()
	return nil, nil
}

func (a *App) agentTranscriptSelection(entry engine.RuntimeThreadCatalogEntry) (agentTranscriptSelection, uint64, bool) {
	if a == nil || a.taskAgentSnapshotProvider == nil {
		return agentTranscriptSelection{}, 0, false
	}
	snapshot := a.taskAgentSnapshotProvider()
	for _, task := range snapshot.Tasks {
		if task.Kind != engine.AppStateTaskLocalAgent || task.SourceID != entry.AgentID || task.ThreadID != entry.ThreadID {
			continue
		}
		selection := agentTranscriptSelectionFromTask(task, entry.Mode)
		return selection, snapshot.Revision, selection.valid()
	}
	return agentTranscriptSelection{}, snapshot.Revision, false
}

func (a *App) agentTranscriptSelectionByAgent(agentID string) (agentTranscriptSelection, bool) {
	if a == nil || a.threadCatalogProvider == nil {
		return agentTranscriptSelection{}, false
	}
	for _, entry := range a.threadCatalogProvider().Threads {
		if entry.AgentID == agentID {
			selection, _, found := a.agentTranscriptSelection(entry)
			return selection, found
		}
	}
	return agentTranscriptSelection{}, false
}

func (a *App) projectActiveAgentTranscript() {
	if a == nil || a.threadViews == nil || a.chat == nil {
		return
	}
	view := a.threadViews.active()
	if view == nil || view.ThreadID == a.leaderThreadViewID() {
		return
	}
	follow := a.chat.follow
	offsetIdx := a.chat.offsetIdx
	offsetLine := a.chat.offsetLine
	scrollAwayCount := a.chat.scrollAwayCount
	anchor := ""
	if !follow && offsetIdx >= 0 && offsetIdx < len(view.projectedIDs) {
		anchor = view.projectedIDs[offsetIdx]
	}
	a.chat.Reset()
	identities := make([]string, 0, len(view.transcript.messages))
	for _, message := range view.transcript.messages {
		identity := agentTranscriptMessageIdentity(message)
		if identity == "" {
			continue
		}
		identities = append(identities, identity)
		a.chat.AppendHistoryItem(newAgentTranscriptHistoryItem(message))
	}
	if view.transcript.err != "" {
		a.chat.AppendSystem("Agent transcript: " + view.transcript.err)
	}
	if follow {
		a.chat.ResetFollow()
	} else {
		a.chat.follow = false
		a.chat.offsetIdx = min(max(0, offsetIdx), max(0, len(a.chat.items)-1))
		if anchor != "" {
			for index, identity := range identities {
				if identity == anchor {
					a.chat.offsetIdx = index
					break
				}
			}
		}
		a.chat.offsetLine = max(0, offsetLine)
		a.chat.scrollAwayCount = min(max(0, scrollAwayCount), len(a.chat.items))
		a.chat.viewDirty = true
	}
	if a.selection != nil {
		a.selection.Clear()
	}
	view.projectedAgentID = view.transcript.selection.AgentID
	view.projectedRevision = view.transcript.revision
	view.projectedIDs = identities
}

func (a *App) applyAgentTranscriptPage(msg agentTranscriptPageLoadedMsg) bool {
	if a == nil {
		return false
	}
	switch msg.request.surface {
	case agentTranscriptSurfaceThread:
		if a.threadViews == nil {
			return false
		}
		view := a.threadViews.views[msg.request.selection.ThreadID]
		if view == nil || view.ThreadID != a.activeThreadViewID() {
			if view != nil {
				view.transcript.discard(msg)
			}
			return false
		}
		entry, exists := a.threadNavigationEntry(view.ThreadID)
		if !exists {
			view.transcript.discard(msg)
			return false
		}
		current, _, exists := a.agentTranscriptSelection(entry)
		if !exists || current != msg.request.selection {
			view.transcript.bind(current)
			a.projectActiveAgentTranscript()
			return false
		}
		if !view.transcript.apply(msg) {
			return false
		}
		view.Mode = view.transcript.selection.Mode
		a.projectActiveAgentTranscript()
		return true
	case agentTranscriptSurfaceBackground:
		return a.backgroundTasks != nil && a.backgroundTasks.applyTranscriptPage(msg)
	case agentTranscriptSurfaceTeams:
		return a.teamsPanel != nil && a.teamsPanel.applyTranscriptPage(msg)
	default:
		return false
	}
}

func (a *App) loadOlderActiveAgentTranscript() tea.Cmd {
	if a == nil || a.isLeaderThreadView() || a.threadViews == nil || a.agentTranscriptProvider == nil {
		return nil
	}
	view := a.threadViews.active()
	if view == nil || a.chat == nil || a.chat.offsetIdx > 0 || a.chat.offsetLine > 0 {
		return nil
	}
	request, started := view.transcript.older(agentTranscriptSurfaceThread)
	if !started {
		return nil
	}
	return agentTranscriptPageCmd(a.agentTranscriptProvider, request)
}

func (a *App) projectAgentThread(detail engine.AgentDetailSnapshot) {
	if a == nil || a.threadViews == nil || a.chat == nil {
		return
	}
	view := a.threadViews.active()
	if view == nil || view.ThreadID == a.leaderThreadViewID() {
		return
	}
	if detail.PendingMessageCount < len(a.queuedInputPreview) {
		removeCount := len(a.queuedInputPreview) - max(0, detail.PendingMessageCount)
		a.queuedInputPreview = append([]threadQueuedInput(nil), a.queuedInputPreview[removeCount:]...)
	}
	if view.projectedAgentID == detail.Agent.AgentID && view.projectedRevision == detail.Revision && len(a.chat.Items()) > 0 {
		return
	}
	follow := a.chat.follow
	offsetIdx := a.chat.offsetIdx
	offsetLine := a.chat.offsetLine
	scrollAwayCount := a.chat.scrollAwayCount
	a.chat.Reset()
	for _, message := range detail.Messages {
		a.appendAgentDetailMessage(message)
	}
	if detail.LoadError != "" {
		a.chat.AppendSystem("Agent detail: " + detail.LoadError)
	}
	if isThreadTerminalStatus(detail.Thread.Status) {
		a.chat.FinishAssistant()
	}
	if follow {
		a.chat.ResetFollow()
	} else {
		a.chat.follow = false
		a.chat.offsetIdx = min(max(0, offsetIdx), max(0, len(a.chat.items)-1))
		a.chat.offsetLine = max(0, offsetLine)
		a.chat.scrollAwayCount = min(max(0, scrollAwayCount), len(a.chat.items))
		a.chat.viewDirty = true
	}
	view.projectedAgentID = detail.Agent.AgentID
	view.projectedRevision = detail.Revision
}

func (a *App) appendAgentDetailMessage(message engine.AgentDetailMessage) {
	role := strings.ToLower(strings.TrimSpace(message.Role))
	switch role {
	case string(schema.User):
		a.chat.AppendUser(message.Content)
	case string(schema.Assistant):
		if message.ReasoningContent != "" {
			a.chat.StreamThinkingDelta(message.ReasoningContent)
			if message.Completed {
				a.chat.FinishThinking()
			}
		}
		if message.Content != "" {
			a.chat.AppendOrUpdateAssistant(message.Content)
			if message.Completed {
				a.chat.FinishAssistant()
			}
		}
		for _, call := range message.ToolCalls {
			a.chat.AppendOrUpdateTool(call.ID, call.Name, call.InputPreview)
		}
	case string(schema.Tool):
		if message.ToolCallID != "" || message.ToolName != "" {
			a.chat.UpdateToolResult(message.ToolCallID, message.ToolName, message.Content)
		} else if message.Content != "" {
			a.chat.AppendSystem(message.Content)
		}
	case string(schema.System):
		a.chat.AppendSystem(message.Content)
	default:
		if strings.TrimSpace(message.Content) != "" {
			a.chat.AppendSystem(message.Content)
		}
	}
}

func (a *App) refreshActiveThreadProjection() bool {
	running, cmd := a.refreshActiveThreadProjectionWithCmd()
	if cmd != nil {
		if msg := cmd(); msg != nil {
			if loaded, ok := msg.(agentTranscriptPageLoadedMsg); ok {
				a.applyAgentTranscriptPage(loaded)
			}
		}
	}
	return running
}

func (a *App) refreshActiveThreadProjectionWithCmd() (bool, tea.Cmd) {
	if a == nil || a.isLeaderThreadView() {
		return false, nil
	}
	entry, ok := a.threadNavigationEntry(a.activeThreadViewID())
	if !ok {
		leaderID := a.leaderThreadViewID()
		if err := a.switchThreadView(leaderID, engine.ThreadModeLiveAttach); err == nil {
			a.showNotification("Active Agent thread closed; returned to main", NotifyWarning)
			a.syncRuntimeThreadAttention()
			a.presentNextThreadAttention()
		}
		return false, nil
	}
	view := a.threadViews.active()
	if view != nil {
		view.Mode = entry.Mode
		view.displayLabel = agentThreadLabel(entry, a.leaderThreadViewID())
	}
	var pageCmd tea.Cmd
	if view != nil && entry.AgentID != "" {
		if a.agentTranscriptProvider == nil && a.agentDetailProvider != nil {
			if detail, exists := a.agentDetailProvider(entry.AgentID); exists {
				a.projectAgentThread(detail)
			}
		} else if selection, revision, found := a.agentTranscriptSelection(entry); found {
			changed := view.transcript.bind(selection)
			if changed {
				a.projectActiveAgentTranscript()
			}
			force := !changed && view.transcript.initialized && selection.writable() &&
				a.chat.follow && revision > view.transcript.revision
			if request, started := view.transcript.begin(agentTranscriptSurfaceThread, force); started {
				pageCmd = agentTranscriptPageCmd(a.agentTranscriptProvider, request)
			}
		}
	}
	if isThreadActiveStatus(entry.Status) {
		if view != nil {
			view.refreshTicks = 0
		}
		return true, pageCmd
	}
	if view != nil && view.refreshTicks > 0 {
		view.refreshTicks--
		return true, pageCmd
	}
	return false, pageCmd
}

func (a *App) sendActiveAgentThreadMessage(content string) tea.Cmd {
	entry, ok := a.threadNavigationEntry(a.activeThreadViewID())
	if !ok || entry.AgentID == "" {
		a.showNotification("Active Agent thread is no longer available", NotifyError)
		return nil
	}
	if entry.Mode == engine.ThreadModeReplayOnly || entry.Mode == engine.ThreadModeEvictedTranscript {
		a.showNotification("Replay and evicted Agent views are read-only", NotifyWarning)
		return nil
	}
	if a.agentSendProvider == nil {
		a.showNotification("Agent messaging is unavailable", NotifyError)
		return nil
	}
	result, err := a.agentSendProvider(entry.AgentID, content)
	if err != nil {
		a.showNotification(err.Error(), NotifyError)
		return nil
	}
	display := strings.TrimSpace(a.textarea.Value())
	if display == "" {
		display = content
	}
	if result.Disposition == "queued" {
		a.queuedInputPreview = cloneThreadQueuedInputs(append(a.queuedInputPreview, threadQueuedInput{
			ID: result.MessageID, Content: display, Prompt: content,
			Elements: a.composerDisplayElements(),
		}))
	} else {
		a.chat.ResetFollow()
		a.chat.AppendUserWithComposer(display, a.composerDisplayElements())
	}
	if view := a.threadViews.active(); view != nil {
		view.projectedRevision = 0
		view.refreshTicks = 50
	}
	a.clearInputAfterSubmit(content)
	if result.Disposition == "resumed" {
		a.showToast("Agent resumed")
	} else {
		a.showToast("Message queued")
	}
	return a.ensureSpinnerTick()
}

func (a *App) activeThreadDisplayLabel() string {
	if a == nil || a.isLeaderThreadView() {
		return "thread:main"
	}
	label := ""
	if a.threadViews != nil && a.threadViews.active() != nil {
		label = a.threadViews.active().displayLabel
	}
	if strings.TrimSpace(label) == "" {
		label = a.activeThreadViewID()
	}
	return "thread:@" + truncateDisplay(label, 20)
}

func isThreadActiveStatus(status engine.RuntimeThreadStatus) bool {
	switch status {
	case engine.RuntimeThreadRunning, engine.RuntimeThreadPaused, engine.RuntimeThreadWaitingInput:
		return true
	default:
		return false
	}
}

func isThreadTerminalStatus(status engine.RuntimeThreadStatus) bool {
	switch status {
	case engine.RuntimeThreadCompleted, engine.RuntimeThreadFailed, engine.RuntimeThreadAborted:
		return true
	default:
		return false
	}
}

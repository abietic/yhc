package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/abietic/yhc/engine"
)

type (
	startQueuedInputMsg      struct{}
	startGoalContinuationMsg struct{}
)

type runtimeInputReadyMsg struct {
	engine *engine.QueryEngine
}

type goalContinuationReadyMsg struct {
	engine *engine.QueryEngine
}

func (a *App) enqueueLeaderInput(display, prompt string, images []engine.UserImage) tea.Cmd {
	if a.engine == nil {
		a.showNotification("Queue is unavailable without an engine", NotifyError)
		return nil
	}
	queued, err := a.engine.EnqueueUserInput(engine.UserTurnInput{
		Display: display, Prompt: prompt, Images: images,
	})
	if err != nil {
		a.showNotification(err.Error(), NotifyError)
		return nil
	}
	a.queuedInputPreview = cloneThreadQueuedInputs(append(a.queuedInputPreview, threadQueuedInput{
		ID: queued.ID, Content: display, Prompt: prompt,
		Images: images, Elements: a.composerDisplayElements(),
	}))
	a.clearInputAfterSubmit(prompt)
	a.showToast("Input queued")
	return nil
}

func (a *App) scheduleNextQueuedInput() tea.Cmd {
	if a.engine == nil {
		return nil
	}
	for _, item := range a.engine.RuntimeItems() {
		if item.Kind != engine.RuntimeItemGoalContinuation {
			return func() tea.Msg { return startQueuedInputMsg{} }
		}
	}
	return nil
}

func (a *App) scheduleNextGoalContinuation() tea.Cmd {
	if a.engine == nil {
		return nil
	}
	for _, item := range a.engine.RuntimeItems() {
		if item.Kind == engine.RuntimeItemGoalContinuation {
			return func() tea.Msg { return startGoalContinuationMsg{} }
		}
	}
	return nil
}

func (a *App) scheduleNextRuntimeWork() tea.Cmd {
	if next := a.scheduleNextQueuedInput(); next != nil {
		return next
	}
	return a.scheduleNextGoalContinuation()
}

func (a *App) startNextGoalContinuation() tea.Cmd {
	if a.engine == nil || a.running {
		return nil
	}
	item, ok, err := a.engine.ClaimNextGoalContinuation()
	if err != nil {
		a.showNotification("Goal continuation was not claimed: "+err.Error(), NotifyError)
		return nil
	}
	if !ok {
		return nil
	}
	a.showToast("Continuing active Goal")
	return a.startEngineGoalContinuation(item)
}

func (a *App) waitForGoalContinuation() tea.Cmd {
	if a == nil || a.engine == nil {
		return nil
	}
	eng := a.engine
	ready := eng.SubscribeGoalContinuations()
	if ready == nil {
		return nil
	}
	return func() tea.Msg {
		<-ready
		return goalContinuationReadyMsg{engine: eng}
	}
}

func (a *App) startNextQueuedInput() tea.Cmd {
	if a.engine == nil || a.running {
		return nil
	}
	item, ok, err := a.engine.ClaimNextRuntimeItem()
	if err != nil {
		a.showNotification("Runtime input was not claimed: "+err.Error(), NotifyError)
		return nil
	}
	if !ok {
		return nil
	}
	if item.Kind == engine.RuntimeItemUserPrompt && item.UserPrompt != nil {
		preview, _ := a.consumeQueuedPreview(a.leaderThreadViewID(), item.ID)
		display := item.UserPrompt.Display
		elements := []threadComposerElement(nil)
		if preview.ID != "" {
			display = preview.Content
			elements = preview.Elements
		}
		a.appendQueuedUserToThread(a.leaderThreadViewID(), display, elements)
		a.showToast("Starting queued input")
	} else {
		a.showNotification(runtimeInputNotice(item), NotifyWarning)
	}
	return a.startEngineRuntimeItem(item)
}

func (a *App) waitForRuntimeInput() tea.Cmd {
	if a == nil || a.engine == nil {
		return nil
	}
	eng := a.engine
	ready := eng.SubscribeRuntimeItems()
	if ready == nil {
		return nil
	}
	return func() tea.Msg {
		<-ready
		return runtimeInputReadyMsg{engine: eng}
	}
}

func (a *App) hydrateQueuedInputPreview() {
	if a == nil || a.engine == nil {
		return
	}
	existing := make(map[string]threadQueuedInput, len(a.queuedInputPreview))
	for _, preview := range a.queuedInputPreview {
		existing[preview.ID] = preview
	}
	hydrated := make([]threadQueuedInput, 0)
	for _, queued := range a.engine.QueuedUserInputs() {
		preview := existing[queued.ID]
		preview.ID = queued.ID
		preview.Content = queued.Display
		preview.Prompt = queued.Prompt
		preview.Images = append([]engine.UserImage(nil), queued.Images...)
		hydrated = append(hydrated, preview)
	}
	a.queuedInputPreview = hydrated
}

func runtimeInputNotice(item engine.RuntimeItem) string {
	switch item.Kind {
	case engine.RuntimeItemAgentNotification:
		return "Background agent completed; continuing the model"
	case engine.RuntimeItemAgentMessage:
		return "Agent message received; continuing the model"
	case engine.RuntimeItemAsyncRewake:
		return "Background hook requested model attention"
	case engine.RuntimeItemPermissionDecision:
		return "Permission decision accepted; resuming the Graph"
	default:
		return "Runtime input received; continuing the model"
	}
}

func (a *App) consumeQueuedPreview(threadID, inputID string) (threadQueuedInput, bool) {
	if a == nil || strings.TrimSpace(inputID) == "" {
		return threadQueuedInput{}, false
	}
	if threadID == "" {
		threadID = a.activeThreadViewID()
	}
	if threadID == a.activeThreadViewID() {
		for i, queued := range a.queuedInputPreview {
			if queued.ID == inputID {
				a.queuedInputPreview = append(a.queuedInputPreview[:i], a.queuedInputPreview[i+1:]...)
				return queued, true
			}
		}
		return threadQueuedInput{}, false
	}
	if a.threadViews == nil || a.threadViews.views[threadID] == nil {
		return threadQueuedInput{}, false
	}
	view := a.threadViews.views[threadID]
	for i, queued := range view.QueuePreview {
		if queued.ID == inputID {
			view.QueuePreview = append(view.QueuePreview[:i], view.QueuePreview[i+1:]...)
			return queued, true
		}
	}
	return threadQueuedInput{}, false
}

func (a *App) appendQueuedUserToThread(threadID, content string, elements []threadComposerElement) {
	if strings.TrimSpace(content) == "" {
		return
	}
	if threadID == a.activeThreadViewID() {
		a.chat.AppendUserWithComposer(content, elements)
		return
	}
	if a.threadViews != nil {
		if view := a.threadViews.views[threadID]; view != nil && view.Chat != nil {
			view.Chat.AppendUserWithComposer(content, elements)
		}
	}
}

func (a *App) handleQueuedCommandStarted(threadID, inputID string) {
	preview, ok := a.consumeQueuedPreview(threadID, inputID)
	if !ok {
		return
	}
	a.appendQueuedUserToThread(threadID, preview.Content, preview.Elements)
}

func (a *App) renderQueuedInputRows() string {
	if len(a.queuedInputPreview) == 0 {
		return ""
	}
	const maxVisible = 3
	start := max(0, len(a.queuedInputPreview)-maxVisible)
	lines := make([]string, 0, min(maxVisible, len(a.queuedInputPreview))+1)
	if start > 0 {
		lines = append(lines, a.styles.Subtle.Render(fmt.Sprintf(" %d earlier queued", start)))
	}
	for _, queued := range a.queuedInputPreview[start:] {
		content := strings.Join(strings.Fields(queued.Content), " ")
		line := fmt.Sprintf(" queued %-8s %s", shortQueueID(queued.ID), content)
		line = contentEllipsize(
			a.renderEnvironment.profile,
			line,
			max(20, a.width-8),
			0,
			"…",
		)
		lines = append(lines, a.styles.Subtle.Render(line))
	}
	return strings.Join(lines, "\n")
}

func shortQueueID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

func (a *App) handleQueueSlashCommand(value string) {
	fields := strings.Fields(strings.TrimSpace(value))
	action := "list"
	target := "last"
	if len(fields) > 1 {
		action = strings.ToLower(fields[1])
	}
	if len(fields) > 2 {
		target = fields[2]
	}

	switch action {
	case "list":
		a.chat.AppendSystem(a.queueSummary())
	case "edit":
		queued, ok := a.findQueuedPreview(target)
		if !ok {
			a.showNotification("Queued input not found", NotifyWarning)
			return
		}
		if !a.cancelQueuedPreview(queued) {
			a.showNotification("Queued input is already processing", NotifyWarning)
			return
		}
		a.consumeQueuedPreview(a.activeThreadViewID(), queued.ID)
		a.restoreComposerHistoryEntry(queued.Content, queued.Elements)
		a.inputMode = InputNormal
		a.syncInputModeFromText()
		a.showToast("Queued input restored for editing")
	case "remove", "cancel":
		if strings.EqualFold(target, "all") {
			removed := 0
			for len(a.queuedInputPreview) > 0 {
				queued := a.queuedInputPreview[len(a.queuedInputPreview)-1]
				if !a.cancelQueuedPreview(queued) {
					break
				}
				a.consumeQueuedPreview(a.activeThreadViewID(), queued.ID)
				removed++
			}
			a.showToast(fmt.Sprintf("Removed %d queued inputs", removed))
			return
		}
		queued, ok := a.findQueuedPreview(target)
		if !ok || !a.cancelQueuedPreview(queued) {
			a.showNotification("Queued input not found or already processing", NotifyWarning)
			return
		}
		a.consumeQueuedPreview(a.activeThreadViewID(), queued.ID)
		a.showToast("Queued input removed")
	default:
		a.chat.AppendSystem("Usage: /queue [list|edit <id|last>|remove <id|last|all>]")
	}
}

func (a *App) queueSummary() string {
	if len(a.queuedInputPreview) == 0 {
		return "No queued input for this thread."
	}
	lines := []string{fmt.Sprintf("Queued input (%d):", len(a.queuedInputPreview))}
	for _, queued := range a.queuedInputPreview {
		lines = append(lines, fmt.Sprintf("%s  %s", shortQueueID(queued.ID), strings.Join(strings.Fields(queued.Content), " ")))
	}
	return strings.Join(lines, "\n")
}

func (a *App) findQueuedPreview(target string) (threadQueuedInput, bool) {
	if len(a.queuedInputPreview) == 0 {
		return threadQueuedInput{}, false
	}
	if target == "" || strings.EqualFold(target, "last") {
		return a.queuedInputPreview[len(a.queuedInputPreview)-1], true
	}
	for _, queued := range a.queuedInputPreview {
		if queued.ID == target || strings.HasPrefix(queued.ID, target) {
			return queued, true
		}
	}
	return threadQueuedInput{}, false
}

func (a *App) cancelQueuedPreview(queued threadQueuedInput) bool {
	if a.isLeaderThreadView() {
		return a.engine != nil && a.engine.CancelQueuedUserInput(queued.ID)
	}
	entry, ok := a.threadNavigationEntry(a.activeThreadViewID())
	if !ok || entry.AgentID == "" || a.agentCancelInputProvider == nil {
		return false
	}
	cancelled, err := a.agentCancelInputProvider(entry.AgentID, queued.ID)
	return err == nil && cancelled
}

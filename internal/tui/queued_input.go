package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/abietic/yhc/engine"
)

type startQueuedInputMsg struct{}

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
	if a.engine == nil || len(a.engine.QueuedUserInputs()) == 0 {
		return nil
	}
	return func() tea.Msg { return startQueuedInputMsg{} }
}

func (a *App) startNextQueuedInput() tea.Cmd {
	if a.engine == nil || a.running {
		return nil
	}
	queued, ok := a.engine.ClaimNextQueuedUserInput()
	if !ok {
		return nil
	}
	preview, _ := a.consumeQueuedPreview(a.leaderThreadViewID(), queued.ID)
	display := queued.Display
	elements := []threadComposerElement(nil)
	if preview.ID != "" {
		display = preview.Content
		elements = preview.Elements
	}
	a.appendQueuedUserToThread(a.leaderThreadViewID(), display, elements)
	a.showToast("Starting queued input")
	return a.startEngineRequestWithImages(queued.Prompt, queued.Images)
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
		lines = append(lines, a.styles.Subtle.Render(truncateDisplay(line, max(20, a.width-8))))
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

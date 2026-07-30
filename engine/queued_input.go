package engine

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const maxQueuedUserInputs = 32

// UserTurnInput is an immutable TUI/headless input snapshot suitable for
// queueing while a turn is running.
type UserTurnInput struct {
	Display string
	Prompt  string
	Images  []UserImage
}

// QueuedUserInput is the public projection of a pending user queue command.
type QueuedUserInput struct {
	ID         string
	Display    string
	Prompt     string
	Images     []UserImage
	EnqueuedAt time.Time
	State      RuntimeItemState
}

// EnqueueUserInput adds a user input to the engine-owned durable coordinator.
// It never starts or interrupts a turn by itself.
func (e *QueryEngine) EnqueueUserInput(input UserTurnInput) (QueuedUserInput, error) {
	e.goalProviderBoundary.RLock()
	defer e.goalProviderBoundary.RUnlock()
	coordinator, scope, err := e.runtimeInputOwner()
	if err != nil {
		return QueuedUserInput{}, err
	}
	input.Prompt = strings.TrimSpace(input.Prompt)
	input.Display = strings.TrimSpace(input.Display)
	if input.Prompt == "" {
		return QueuedUserInput{}, fmt.Errorf("queued input is empty")
	}
	if input.Display == "" {
		input.Display = input.Prompt
	}
	itemID := generateUUID()
	item := RuntimeItem{
		ID:         itemID,
		Kind:       RuntimeItemUserPrompt,
		Priority:   RuntimePriorityNext,
		Scope:      scope,
		IsMeta:     false,
		Origin:     "user",
		Provenance: "tui_busy_submit",
		UserPrompt: &RuntimeUserPrompt{
			Display: input.Display,
			Prompt:  input.Prompt,
			Images:  append([]UserImage(nil), input.Images...),
		},
	}
	if len(input.Images) > 0 && coordinator.Durable() {
		if err := e.beginMediaLifecycleWrite(); err != nil {
			return QueuedUserInput{}, err
		}
		defer e.endMediaLifecycleWrite()
		record, recordErr := buildDurableRuntimePrompt(
			context.Background(),
			coordinator.mediaStore,
			generateUUID(),
			input.Prompt,
			append([]UserImage(nil), input.Images...),
		)
		if recordErr != nil {
			return QueuedUserInput{}, recordErr
		}
		item, err = coordinator.enqueueDurableUserPrompt(
			item,
			record,
			maxQueuedUserInputs,
		)
	} else {
		item, err = coordinator.EnqueueBounded(item, maxQueuedUserInputs)
	}
	if err != nil {
		return QueuedUserInput{}, err
	}
	if item.UserPrompt != nil && item.UserPrompt.durablePrompt != nil {
		queued := queuedUserInput(item)
		queued.Images = append([]UserImage(nil), input.Images...)
		for index := range queued.Images {
			queued.Images[index].Name = ""
			queued.Images[index].Path = ""
		}
		return queued, nil
	}
	return queuedUserInput(item), nil
}

// QueuedUserInputs returns defensive snapshots of pending user inputs for this
// engine/thread.
func (e *QueryEngine) QueuedUserInputs() []QueuedUserInput {
	coordinator, scope, err := e.runtimeInputOwner()
	if err != nil {
		return nil
	}
	items := coordinator.Snapshot(scope)
	result := make([]QueuedUserInput, 0, len(items))
	for _, item := range items {
		if item.Kind != RuntimeItemUserPrompt {
			continue
		}
		if item.UserPrompt != nil && item.UserPrompt.durablePrompt != nil {
			materialized, materializeErr := coordinator.materializeRuntimePrompt(item)
			if materializeErr == nil {
				item = materialized
			}
		}
		result = append(result, queuedUserInput(item))
	}
	return result
}

// CancelQueuedUserInput removes one still-pending user input.
func (e *QueryEngine) CancelQueuedUserInput(id string) bool {
	if strings.TrimSpace(id) == "" {
		return false
	}
	coordinator, scope, err := e.runtimeInputOwner()
	if err != nil {
		return false
	}
	for _, item := range coordinator.Snapshot(scope) {
		if item.ID != id || item.Kind != RuntimeItemUserPrompt {
			continue
		}
		cancelled, err := coordinator.Cancel(id)
		return err == nil && cancelled
	}
	return false
}

// ClaimNextQueuedUserInput transfers the next pending user input out of the
// coordinator for compatibility callers that own submission themselves.
//
// Deprecated: use ClaimNextRuntimeItem followed by SubmitRuntimeItem so
// transcript persistence remains the delivery-settlement boundary.
func (e *QueryEngine) ClaimNextQueuedUserInput() (QueuedUserInput, bool) {
	coordinator, scope, err := e.runtimeInputOwner()
	if err != nil {
		return QueuedUserInput{}, false
	}
	items := coordinator.Snapshot(scope)
	for _, item := range items {
		if item.Kind != RuntimeItemUserPrompt {
			continue
		}
		claimed, ok, err := coordinator.claimByID(item.ID)
		if err != nil || !ok {
			return QueuedUserInput{}, false
		}
		if err := coordinator.Settle(claimed.ID); err != nil {
			_, _ = coordinator.Release(claimed.ID)
			return QueuedUserInput{}, false
		}
		return queuedUserInput(claimed), true
	}
	return QueuedUserInput{}, false
}

// ClaimNextRuntimeItem atomically claims the next pending input for an idle
// transport. TUI uses this to auto-rewake; transports that cannot legally
// originate a prompt leave the item pending until their next inbound request.
func (e *QueryEngine) ClaimNextRuntimeItem() (RuntimeItem, bool, error) {
	coordinator, scope, err := e.runtimeInputOwner()
	if err != nil {
		return RuntimeItem{}, false, err
	}
	e.mu.Lock()
	checkpoint := e.projectGraphCheckpoint
	e.mu.Unlock()
	if checkpoint != nil {
		if active, waiting := checkpoint.ActiveInterrupt(); waiting {
			// A durable Graph interrupt owns the next invocation. Leave Agent
			// notifications, queued prompts, and hook wakeups pending until the
			// exact permission decision resumes or terminates that Graph run.
			for _, item := range coordinator.Snapshot(scope) {
				if item.Kind != RuntimeItemPermissionDecision ||
					item.PermissionDecision == nil {
					continue
				}
				if err := validateProjectGraphResumeDecision(
					active,
					*item.PermissionDecision,
				); err != nil {
					return RuntimeItem{}, false, err
				}
				return coordinator.claimByID(item.ID)
			}
			return RuntimeItem{}, false, nil
		}
	}
	item, ok, err := coordinator.ClaimNextIdle(scope)
	if err != nil || !ok {
		return item, ok, err
	}
	if err := e.preflightClaimedRuntimeItem(
		context.Background(),
		item,
	); err != nil {
		if _, releaseErr := coordinator.Release(item.ID); releaseErr != nil {
			return RuntimeItem{}, false, releaseErr
		}
		return RuntimeItem{}, false, err
	}
	return item, true, nil
}

// RuntimeItems returns detached pending inputs for the current runtime scope.
func (e *QueryEngine) RuntimeItems() []RuntimeItem {
	coordinator, scope, err := e.runtimeInputOwner()
	if err != nil {
		return nil
	}
	return coordinator.Snapshot(scope)
}

// SubscribeRuntimeItems exposes a coalesced idle-rewake signal.
func (e *QueryEngine) SubscribeRuntimeItems() <-chan struct{} {
	coordinator, _, err := e.runtimeInputOwner()
	if err != nil {
		return nil
	}
	return coordinator.Subscribe()
}

// SubscribeGoalContinuations exposes the dedicated interactive Goal wake
// channel without widening the generic runtime-item subscription.
func (e *QueryEngine) SubscribeGoalContinuations() <-chan struct{} {
	if !e.goalWorkflowEnabled() {
		return nil
	}
	coordinator, _, err := e.runtimeInputOwner()
	if err != nil {
		return nil
	}
	return coordinator.SubscribeGoalContinuation()
}

// ClaimNextGoalContinuation transfers only the exact active Goal cursor. It
// does not widen ClaimNextRuntimeItem or any generic transport contract.
func (e *QueryEngine) ClaimNextGoalContinuation() (RuntimeItem, bool, error) {
	if !e.goalWorkflowEnabled() {
		return RuntimeItem{}, false, fmt.Errorf(
			"goal continuation requires an enabled saved root TUI, Plain, dedicated headless Goal, or negotiated ACP session",
		)
	}
	e.goalControlMu.Lock()
	defer e.goalControlMu.Unlock()
	return e.claimGoalContinuation()
}

func (e *QueryEngine) runtimeInputOwner() (
	*RuntimeInputCoordinator,
	RuntimeInputScope,
	error,
) {
	if e == nil {
		return nil, RuntimeInputScope{}, fmt.Errorf("runtime input coordinator is unavailable")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	scope := RuntimeInputScope{
		SessionID: e.config.SessionID,
		ThreadID:  e.config.ThreadID,
		AgentID:   e.config.AgentID,
	}
	if e.inputCoordinatorErr != nil {
		return nil, scope, fmt.Errorf(
			"runtime input coordinator is unavailable: %w",
			e.inputCoordinatorErr,
		)
	}
	if e.inputCoordinator == nil {
		return nil, scope, fmt.Errorf("runtime input coordinator is unavailable")
	}
	return e.inputCoordinator, scope, nil
}

func (e *QueryEngine) runtimeInputScope() RuntimeInputScope {
	_, scope, _ := e.runtimeInputOwner()
	return scope
}

func queuedUserInput(item RuntimeItem) QueuedUserInput {
	if item.UserPrompt == nil {
		return QueuedUserInput{}
	}
	return QueuedUserInput{
		ID: item.ID, Display: item.UserPrompt.Display, Prompt: runtimeItemPrompt(item),
		Images:     runtimeItemUserImages(item),
		EnqueuedAt: item.EnqueuedAt, State: item.State,
	}
}

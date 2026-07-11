package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/abietic/yhc/engine/queue"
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
	State      queue.CommandState
}

// EnqueueUserInput adds a user input to the engine-owned queue used by the
// active query loop. It never starts or interrupts a turn by itself.
func (e *QueryEngine) EnqueueUserInput(input UserTurnInput) (QueuedUserInput, error) {
	if e == nil || e.config.QueueManager == nil {
		return QueuedUserInput{}, fmt.Errorf("queue is unavailable")
	}
	input.Prompt = strings.TrimSpace(input.Prompt)
	input.Display = strings.TrimSpace(input.Display)
	if input.Prompt == "" {
		return QueuedUserInput{}, fmt.Errorf("queued input is empty")
	}
	if input.Display == "" {
		input.Display = input.Prompt
	}
	command := &queue.Command{
		UUID: generateUUID(), Mode: "prompt", Source: queue.SourceUser,
		Priority: queue.PriorityNext, Origin: "user", Provenance: "tui_busy_submit",
		AgentID: e.config.AgentID, Prompt: input.Prompt, Display: input.Display,
		Images: queueImages(input.Images),
	}
	if !e.config.QueueManager.EnqueueBounded(command, maxQueuedUserInputs, e.isOwnUserQueueCommand) {
		return QueuedUserInput{}, fmt.Errorf("queue is full or draining (maximum %d user inputs)", maxQueuedUserInputs)
	}
	return queuedUserInput(command), nil
}

// QueuedUserInputs returns defensive snapshots of pending user inputs for this
// engine/thread.
func (e *QueryEngine) QueuedUserInputs() []QueuedUserInput {
	if e == nil || e.config.QueueManager == nil {
		return nil
	}
	commands := e.config.QueueManager.Snapshot(e.isOwnUserQueueCommand)
	result := make([]QueuedUserInput, 0, len(commands))
	for _, command := range commands {
		result = append(result, queuedUserInput(command))
	}
	return result
}

// CancelQueuedUserInput removes one still-pending user input.
func (e *QueryEngine) CancelQueuedUserInput(id string) bool {
	if e == nil || e.config.QueueManager == nil || strings.TrimSpace(id) == "" {
		return false
	}
	cancelled := e.config.QueueManager.CancelByFilter(func(command *queue.Command) bool {
		return command.UUID == id && e.isOwnUserQueueCommand(command)
	})
	return len(cancelled) > 0
}

// ClaimNextQueuedUserInput atomically removes the next pending user input so a
// caller can start it as a fresh turn after the previous query terminates.
func (e *QueryEngine) ClaimNextQueuedUserInput() (QueuedUserInput, bool) {
	if e == nil || e.config.QueueManager == nil {
		return QueuedUserInput{}, false
	}
	command := e.config.QueueManager.TakeNext(e.isOwnUserQueueCommand)
	if command == nil {
		return QueuedUserInput{}, false
	}
	return queuedUserInput(command), true
}

func (e *QueryEngine) isOwnUserQueueCommand(command *queue.Command) bool {
	return command != nil && command.Source == queue.SourceUser && command.Mode == "prompt" &&
		command.AgentID == e.config.AgentID
}

func queuedUserInput(command *queue.Command) QueuedUserInput {
	if command == nil {
		return QueuedUserInput{}
	}
	return QueuedUserInput{
		ID: command.UUID, Display: command.Display, Prompt: command.Prompt,
		Images: userImages(command.Images), EnqueuedAt: command.Timestamp, State: command.State,
	}
}

func queueImages(images []UserImage) []queue.Image {
	result := make([]queue.Image, 0, len(images))
	for _, image := range images {
		result = append(result, queue.Image{
			Name: image.Name, Path: image.Path, MIMEType: image.MIMEType, Base64Data: image.Base64Data,
		})
	}
	return result
}

func userImages(images []queue.Image) []UserImage {
	result := make([]UserImage, 0, len(images))
	for _, image := range images {
		result = append(result, UserImage{
			Name: image.Name, Path: image.Path, MIMEType: image.MIMEType, Base64Data: image.Base64Data,
		})
	}
	return result
}

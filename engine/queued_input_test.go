package engine

import (
	"fmt"
	"testing"

	"github.com/abietic/yhc/engine/queue"
)

func TestQueryEngineOwnsQueueAndClaimsPendingUserInput(t *testing.T) {
	engine := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
	t.Cleanup(engine.Close)

	queued, err := engine.EnqueueUserInput(UserTurnInput{
		Display: "compact label", Prompt: "full prompt",
		Images: []UserImage{{Name: "a.png", MIMEType: "image/png", Base64Data: "cG5n"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if queued.ID == "" || queued.State != queue.StatePending {
		t.Fatalf("queued input = %#v", queued)
	}

	snapshot := engine.QueuedUserInputs()
	if len(snapshot) != 1 || snapshot[0].Prompt != "full prompt" || len(snapshot[0].Images) != 1 {
		t.Fatalf("queue snapshot = %#v", snapshot)
	}
	snapshot[0].Images[0].Base64Data = "mutated"
	if engine.QueuedUserInputs()[0].Images[0].Base64Data != "cG5n" {
		t.Fatal("queue image snapshot aliases manager state")
	}

	claimed, ok := engine.ClaimNextQueuedUserInput()
	if !ok || claimed.ID != queued.ID || claimed.State != queue.StateProcessing {
		t.Fatalf("claimed input = %#v, %v", claimed, ok)
	}
	if len(engine.QueuedUserInputs()) != 0 {
		t.Fatal("claimed input remains pending")
	}
}

func TestQueryEngineCancelsOnlyOwnUserQueueInput(t *testing.T) {
	manager := queue.NewManager()
	engine := NewQueryEngine(QueryEngineConfig{
		CWD: t.TempDir(), TranscriptDir: t.TempDir(), QueueManager: manager,
	})
	t.Cleanup(engine.Close)
	queued, err := engine.EnqueueUserInput(UserTurnInput{Prompt: "remove me"})
	if err != nil {
		t.Fatal(err)
	}
	manager.Enqueue(&queue.Command{
		UUID: "system", Mode: "task-notification", Source: queue.SourceSystem, Prompt: "keep",
	})

	if !engine.CancelQueuedUserInput(queued.ID) {
		t.Fatal("pending user input was not cancelled")
	}
	if engine.CancelQueuedUserInput("system") {
		t.Fatal("user API cancelled a system queue command")
	}
	if manager.Len() != 1 {
		t.Fatalf("remaining queue length = %d", manager.Len())
	}
}

func TestCommandToAttachmentMessagePreservesQueuedImages(t *testing.T) {
	message := commandToAttachmentMessage(&queue.Command{
		UUID: "queued-image", Mode: "prompt", Prompt: "inspect", Images: []queue.Image{{
			Name: "screen.png", MIMEType: "image/png", Base64Data: "cG5n",
		}},
	})
	if len(message.UserInputMultiContent) != 2 || message.UserInputMultiContent[1].Image == nil ||
		message.UserInputMultiContent[1].Image.Base64Data == nil ||
		*message.UserInputMultiContent[1].Image.Base64Data != "cG5n" {
		t.Fatalf("queued multimodal message = %#v", message)
	}
}

func TestQueryEngineBoundsPendingUserInputs(t *testing.T) {
	engine := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), TranscriptDir: t.TempDir()})
	t.Cleanup(engine.Close)
	for i := 0; i < maxQueuedUserInputs; i++ {
		if _, err := engine.EnqueueUserInput(UserTurnInput{Prompt: fmt.Sprintf("queued-%d", i)}); err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}
	if _, err := engine.EnqueueUserInput(UserTurnInput{Prompt: "overflow"}); err == nil {
		t.Fatal("queue accepted input beyond the bounded user limit")
	}
}

package engine

import (
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

func TestP294RuntimeReducerRetractsOnlyTombstonedAttempt(t *testing.T) {
	store := NewRuntimeStateStore()
	now := time.Now()
	event := func(
		sequence uint64,
		eventType QueryEventType,
		attemptID string,
		content string,
	) QueryEvent {
		result := QueryEvent{
			RuntimeEventEnvelope: RuntimeEventEnvelope{
				SessionID: "session",
				ThreadID:  "thread",
				TurnID:    "turn",
				Sequence:  sequence,
				Timestamp: now.Add(time.Duration(sequence) * time.Millisecond),
			},
			Type: eventType,
			ModelAttempt: &ModelAttemptEvent{
				AttemptID: attemptID,
			},
		}
		if content != "" {
			result.Message = &schema.Message{
				Role: schema.Assistant, Content: content,
			}
		}
		if eventType == EventTombstone {
			result.TombstoneUUID = attemptID
		}
		return result
	}

	if err := store.Apply(event(
		1,
		EventAssistant,
		"attempt-1",
		"first partial",
	)); err != nil {
		t.Fatal(err)
	}
	before := store.Snapshot("thread").Threads["thread"]
	if before.LiveMessage == nil ||
		before.LiveMessage.ModelAttemptID != "attempt-1" {
		t.Fatalf("live attempt before tombstone = %#v", before.LiveMessage)
	}
	if err := store.Apply(event(
		2,
		EventTombstone,
		"attempt-1",
		"",
	)); err != nil {
		t.Fatal(err)
	}
	after := store.Snapshot("thread").Threads["thread"]
	if after.LiveMessage != nil || len(after.Messages) != 0 {
		t.Fatalf(
			"tombstoned runtime output remained: live=%#v messages=%#v",
			after.LiveMessage,
			after.Messages,
		)
	}
	if err := store.Apply(event(
		3,
		EventAssistant,
		"attempt-2",
		"second partial",
	)); err != nil {
		t.Fatal(err)
	}
	next := store.Snapshot("thread").Threads["thread"]
	if next.LiveMessage == nil ||
		next.LiveMessage.ModelAttemptID != "attempt-2" ||
		next.LiveMessage.Content != "second partial" {
		t.Fatalf("next runtime attempt = %#v", next.LiveMessage)
	}
}

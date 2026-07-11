package engine

import (
	"context"
	"testing"
	"time"
)

func TestQueryEngineEmitsStableRuntimeIdentityAcrossTurns(t *testing.T) {
	fixed := time.Date(2026, 7, 10, 14, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID: "leader-session",
		CWD:       t.TempDir(),
		Clock:     func() time.Time { return fixed },
	})
	defer eng.Close()

	first := drainRuntimeEvents(t, eng, "/help")
	second := drainRuntimeEvents(t, eng, "/help")
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("command event counts = %d/%d, want 1/1", len(first), len(second))
	}
	if first[0].SessionID != "leader-session" || first[0].ThreadID != "leader-session" || first[0].AgentID != "" {
		t.Fatalf("leader identity = %#v", first[0].RuntimeEventEnvelope)
	}
	if first[0].TurnID == "" || second[0].TurnID == "" || first[0].TurnID == second[0].TurnID {
		t.Fatalf("turn identities = %q/%q, want distinct non-empty values", first[0].TurnID, second[0].TurnID)
	}
	if first[0].Sequence != 1 || second[0].Sequence != 2 {
		t.Fatalf("sequences = %d/%d, want 1/2", first[0].Sequence, second[0].Sequence)
	}
	if !first[0].Timestamp.Equal(fixed.UTC()) || !second[0].Timestamp.Equal(fixed.UTC()) {
		t.Fatalf("timestamps = %v/%v, want %v", first[0].Timestamp, second[0].Timestamp, fixed.UTC())
	}
	if first[0].Type != EventTerminal || second[0].Type != EventTerminal {
		t.Fatalf("command events = %q/%q, want terminal", first[0].Type, second[0].Type)
	}
	if err := eng.RuntimeStateError(); err != nil {
		t.Fatalf("engine runtime reducer rejected generated events: %v", err)
	}
	snapshot := eng.RuntimeSnapshot()
	thread, ok := snapshot.Threads["leader-session"]
	if !ok {
		t.Fatalf("leader thread missing from snapshot: %#v", snapshot)
	}
	if snapshot.ActiveThreadID != "leader-session" || snapshot.SessionID != "leader-session" || snapshot.Revision != 2 {
		t.Fatalf("snapshot identity/revision = %#v", snapshot)
	}
	if thread.Status != RuntimeThreadCompleted || thread.ActiveTurnID != second[0].TurnID || thread.LastSequence != 2 {
		t.Fatalf("leader thread state = %#v", thread)
	}
}

func TestQueryEngineSharesChildRuntimeSnapshotWithLineage(t *testing.T) {
	store := NewRuntimeStateStore()
	eng := NewQueryEngine(QueryEngineConfig{
		SessionID:       "child-session",
		ThreadID:        "child-thread",
		AgentID:         "child-agent",
		ParentSessionID: "leader-session",
		ParentThreadID:  "leader-thread",
		ParentAgentID:   "parent-agent",
		ParentToolUseID: "spawn-call",
		RuntimeState:    store,
		CWD:             t.TempDir(),
	})
	defer eng.Close()

	events := drainRuntimeEvents(t, eng, "/help")
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	evt := events[0]
	if evt.SessionID != "child-session" || evt.ThreadID != "child-thread" || evt.AgentID != "child-agent" ||
		evt.ParentSessionID != "leader-session" || evt.ParentThreadID != "leader-thread" ||
		evt.ParentAgentID != "parent-agent" || evt.ParentToolUseID != "spawn-call" || evt.CausationID != "spawn-call" {
		t.Fatalf("child event lineage = %#v", evt.RuntimeEventEnvelope)
	}
	snapshot := store.Snapshot("leader-thread")
	child, ok := snapshot.Threads["child-thread"]
	if !ok {
		t.Fatalf("shared store missing child thread: %#v", snapshot.Threads)
	}
	if child.AgentID != "child-agent" || child.ParentThreadID != "leader-thread" || child.ParentToolUseID != "spawn-call" {
		t.Fatalf("child snapshot lineage = %#v", child)
	}
	agent, ok := snapshot.Agents["child-agent"]
	if !ok || agent.ThreadID != "child-thread" || agent.Status != string(RuntimeThreadCompleted) {
		t.Fatalf("child Agent projection = %#v, ok=%v", agent, ok)
	}
}

func drainRuntimeEvents(t *testing.T, eng *QueryEngine, prompt string) []QueryEvent {
	t.Helper()
	events, _ := eng.SubmitMessage(context.Background(), prompt)
	out := make([]QueryEvent, 0)
	for evt := range events {
		out = append(out, evt)
	}
	return out
}

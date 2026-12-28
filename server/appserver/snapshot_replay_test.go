package appserver

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/transcript"
)

type snapshotTestEngine struct {
	*fakeSessionEngine
	store *engine.RuntimeStateStore
}

func TestSnapshotReplayDuringModelCallKeepsOneDurablePrompt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	model := &desktopGoalModel{inputs: make(chan string, 2), release: make(chan struct{})}
	s, err := newSession(t.Context(), func(_ context.Context, input EngineOptions) (SessionEngine, error) {
		return engine.NewQueryEngine(engine.QueryEngineConfig{
			CWD: input.CWD, TranscriptDir: input.TranscriptDir, SessionID: input.SessionID, ThreadID: input.ThreadID,
			CommandEntrypoint: commands.EntrypointAppServer, ChatModel: model,
		}), nil
	}, nil, "snapshot-test", CreateSessionRequest{CWD: t.TempDir()}, nil, 128, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(func() { close(model.release) })
	defer func() {
		release()
		if err := s.close(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	_, updates, stop, _, err := s.events.subscribe(s.events.latestCursor())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	waitFinished := func() {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for {
			select {
			case event, ok := <-updates:
				if !ok {
					t.Fatal("event stream closed before turn finished")
				}
				if event.Type == "turn.finished" {
					return
				}
			case <-deadline:
				t.Fatal("turn did not finish")
			}
		}
	}
	request := StartTurnRequest{Prompt: "question"}
	if _, err := s.startTurn(request); err != nil {
		t.Fatal(err)
	}
	select {
	case <-model.inputs:
	case <-time.After(10 * time.Second):
		t.Fatal("model did not receive the prompt")
	}
	var promptID string
	for range 2 {
		snap := s.snapshot()
		if len(snap.Messages) != 1 || snap.Messages[0].Source != "durable" || snap.Messages[0].Content != "question" {
			t.Fatalf("active snapshot has %d rows, want one durable question", len(snap.Messages))
		}
		id := snap.Messages[0].MessageID
		if id == "" || (promptID != "" && promptID != id) {
			t.Fatal("prompt identity missing or changed during the turn")
		}
		promptID = id
	}
	if model.calls.Load() != 1 {
		t.Fatal("reading the snapshot repeated the model call")
	}
	release()
	waitFinished()
	if _, err := s.startTurn(request); err != nil {
		t.Fatal(err)
	}
	waitFinished()
	messages := s.snapshot().Messages
	if len(messages) != 4 || messages[0].MessageID != promptID || messages[2].MessageID == promptID ||
		messages[2].MessageID == "" || messages[2].Content != request.Prompt || model.calls.Load() != 2 {
		t.Fatalf("expected two distinct prompts and replies, got %d rows, %d calls", len(messages), model.calls.Load())
	}
}

func (e *snapshotTestEngine) RuntimeSnapshot() engine.RuntimeSnapshot {
	return e.store.Snapshot(e.threadID)
}

func newSnapshotTestSession(t *testing.T, buffer int) *session {
	t.Helper()
	f := &snapshotTestEngine{
		fakeSessionEngine: newFakeSessionEngine(EngineOptions{SessionID: "session", ThreadID: "thread"}, false),
		store:             engine.NewRuntimeStateStore(),
	}
	s := &session{
		id: f.sessionID, threadID: f.threadID, engine: f,
		events: newEventLog(buffer), permissions: newPermissionBroker(), activity: newActivityLog(),
		status: "running", activeTurnID: "client-turn", activePrompt: "question",
	}
	t.Cleanup(s.permissions.close)
	t.Cleanup(s.events.close)
	s.publishSynthetic("turn.accepted", s.activeTurnID, map[string]string{"turn_id": s.activeTurnID})
	return s
}

func reduceSnapshotChunk(t *testing.T, s *session, n uint64, content string) engine.QueryEvent {
	t.Helper()
	event := engine.QueryEvent{
		RuntimeEventEnvelope: engine.RuntimeEventEnvelope{
			SessionID: s.id, ThreadID: s.threadID, TurnID: "engine-turn", Sequence: n, Timestamp: time.Now(),
		},
		Type: engine.EventAssistant, Message: &schema.Message{Role: schema.Assistant, Content: content},
	}
	if err := s.engine.(*snapshotTestEngine).store.Apply(event); err != nil {
		t.Fatal(err)
	}
	return event
}

func TestSnapshotReplayAcrossConcurrentHistoryRead(t *testing.T) {
	s := newSnapshotTestSession(t, 32)
	s.publishEngine(reduceSnapshotChunk(t, s, 1, "A"), s.activeTurnID)
	reading, release := make(chan struct{}), make(chan struct{})
	s.transcript = newStorageTranscriptPager("test", func(transcript.MessagePageRequest) (*transcript.MessagePageResult, error) {
		close(reading)
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			t.Error("publishing an event waited for a blocked history read")
		}
		return &transcript.MessagePageResult{}, nil
	})
	result := make(chan SessionSnapshot, 1)
	go func() { result <- s.snapshot() }()
	select {
	case <-reading:
	case <-time.After(5 * time.Second):
		t.Fatal("snapshot did not read history")
	}
	// Publishing must not wait for history I/O. The repeated bytes are distinct.
	s.publishEngine(reduceSnapshotChunk(t, s, 2, "B"), s.activeTurnID)
	s.publishEngine(reduceSnapshotChunk(t, s, 3, "B"), s.activeTurnID)
	close(release)
	snap := <-result
	s.publishEngine(reduceSnapshotChunk(t, s, 4, "C"), s.activeTurnID)

	// Read the real SSE endpoint with the cursor the renderer would use.
	server, err := New(Config{Token: "test-token", Factory: func(context.Context, EngineOptions) (SessionEngine, error) {
		return s.engine, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	server.sessions[s.id] = s
	defer server.cancel()
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	url := httpServer.URL + "/v1/sessions/" + s.id + "/events"
	client := &http.Client{Timeout: 5 * time.Second}
	subscribe := func(endpoint, lastID string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+server.Token())
		if lastID != "" {
			req.Header.Set("Last-Event-ID", lastID)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			t.Fatalf("subscribe returned %s", response.Status)
		}
		return response
	}
	response := subscribe(url+"?after="+strconv.FormatUint(snap.EventCursor, 10), "")
	defer response.Body.Close()
	scanner := bufio.NewScanner(response.Body)
	var text string
	for _, m := range snap.Messages {
		if m.Role == "assistant" {
			text += m.Content
		}
	}
	s.publishEngine(reduceSnapshotChunk(t, s, 5, "D"), s.activeTurnID)
	var last WireEvent
	for last.Sequence < 5 {
		last = nextNonActivitySSE(t, scanner)
		var data struct{ Message wireMessage }
		if err := json.Unmarshal(last.Data, &data); err != nil {
			t.Fatal(err)
		}
		text += data.Message.Content
	}
	if text != "ABBCD" {
		t.Fatalf("snapshot + replay + live = %q, want ABBCD (cursor %d)", text, snap.EventCursor)
	}
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	s.publishEngine(reduceSnapshotChunk(t, s, 6, "E"), s.activeTurnID)
	resumed := subscribe(url, strconv.FormatUint(last.ID, 10))
	defer resumed.Body.Close()
	if next := nextNonActivitySSE(t, bufio.NewScanner(resumed.Body)); next.Sequence != 6 || next.ID != last.ID+1 {
		t.Fatalf("unexpected first event after reconnect: %+v", next)
	}
}

func TestSnapshotReplayIncludesReducedButUnpublishedChunks(t *testing.T) {
	s := newSnapshotTestSession(t, 3)
	s.publishEngine(reduceSnapshotChunk(t, s, 1, "A"), s.activeTurnID)
	second := reduceSnapshotChunk(t, s, 2, "B")
	third := reduceSnapshotChunk(t, s, 3, "B")
	snap := s.snapshot()
	live := snap.Messages[len(snap.Messages)-1]
	if live.Content != "ABB" || live.Completed || live.TurnID != "engine-turn" || live.Sequence != 1 || live.ThroughSequence != 3 {
		t.Fatalf("wrong live snapshot range: %+v", live)
	}
	s.publishEngine(second, s.activeTurnID)
	s.publishEngine(third, s.activeTurnID)
	s.publishEngine(reduceSnapshotChunk(t, s, 4, "B"), s.activeTurnID)
	replay, _, stop, _, err := s.events.subscribe(snap.EventCursor)
	if err != nil {
		t.Fatal(err)
	}
	stop()
	if len(replay) != 3 || replay[0].Sequence != 2 || replay[1].Sequence != 3 || replay[2].Sequence != 4 {
		t.Fatalf("unexpected overlapping replay: %+v", replay)
	}
	s.publishEngine(reduceSnapshotChunk(t, s, 5, "C"), s.activeTurnID)
	if _, _, _, _, err := s.events.subscribe(snap.EventCursor); err != errReplayGap {
		t.Fatalf("evicted cursor returned %v, want replay gap", err)
	}
	replacement := s.snapshot()
	if last := replacement.Messages[len(replacement.Messages)-1]; last.Content != "ABBBC" || last.ThroughSequence != 5 {
		t.Fatalf("gap recovery: %+v", last)
	}
}

func TestSnapshotReplayPromotesLiveRowsByIdentity(t *testing.T) {
	s := newSnapshotTestSession(t, 8)
	s.activePromptID = uuid.NewString()
	id := uuid.NewString()
	event := engine.QueryEvent{
		RuntimeEventEnvelope: engine.RuntimeEventEnvelope{SessionID: s.id, ThreadID: s.threadID, TurnID: "engine-turn", Sequence: 1, Timestamp: time.Now()},
		Type:                 engine.EventAssistant, Message: &schema.Message{Role: schema.Assistant, Content: "partial", Extra: map[string]any{"message_id": id}},
	}
	if err := s.engine.(*snapshotTestEngine).store.Apply(event); err != nil {
		t.Fatal(err)
	}
	s.transcript = newStorageTranscriptPager("test", func(transcript.MessagePageRequest) (*transcript.MessagePageResult, error) {
		return &transcript.MessagePageResult{Entries: []transcript.MessagePageEntry{
			{RuntimeItemID: s.activePromptID, Message: &schema.Message{Role: schema.User, Content: "question"}},
			{Identity: transcript.MessageEntryIdentity{Index: 1}, Message: &schema.Message{Role: schema.Assistant, Content: "partial done", Extra: map[string]any{"message_id": id}}},
		}}, nil
	})
	rows := s.snapshot().Messages
	if len(rows) != 2 || rows[0].MessageID != s.activePromptID || rows[1].MessageID != id || rows[1].Content != "partial done" {
		t.Fatalf("durable rows did not replace both live projections: %+v", rows)
	}
	event.Message.Extra["message_id"] = "untrusted metadata"
	if messageData(event.Message).MessageID != "" {
		t.Fatal("non-UUID metadata escaped onto the wire")
	}
}

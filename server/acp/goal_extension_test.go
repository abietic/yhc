package acp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/permission"
)

func TestP49ACPGoalCapabilityDefaultsEnabled(t *testing.T) {
	capability := (&Agent{}).acpGoalCapabilityConfig(nil)
	if capability == nil ||
		!capability.Enabled ||
		capability.DefaultTokenBudget != nil ||
		capability.ACPNegotiated {
		t.Fatalf("unnegotiated nil config Goal capability = %#v", capability)
	}

	disabled := false
	negotiated := &Agent{
		initialized:           true,
		goalCapabilityVersion: acpGoalProtocolVersion,
	}
	capability = negotiated.acpGoalCapabilityConfig(&config.Config{
		Goal: &config.GoalConfig{Enabled: &disabled},
	})
	if capability.Enabled || !capability.ACPNegotiated {
		t.Fatalf("negotiated explicitly disabled Goal capability = %#v", capability)
	}
}

func TestP245cInitializeNegotiatesGoalCapabilityImmutably(t *testing.T) {
	compatible := acpsdk.InitializeRequest{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
		ClientCapabilities: acpsdk.ClientCapabilities{
			Meta: map[string]any{
				acpGoalCapabilityKey: map[string]any{
					"versions":      []any{float64(1)},
					"notifications": true,
				},
				"unrelated": "ignored",
			},
		},
	}
	agent, err := NewAgent(Config{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(agent.Close)

	response, err := agent.Initialize(t.Context(), compatible)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"version":       acpGoalProtocolVersion,
		"notifications": true,
	}
	if got := response.AgentCapabilities.Meta[acpGoalCapabilityKey]; !equalJSONValue(got, want) {
		t.Fatalf("negotiated capability = %#v, want %#v", got, want)
	}
	repeated, err := agent.Initialize(t.Context(), acpsdk.InitializeRequest{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := repeated.AgentCapabilities.Meta[acpGoalCapabilityKey]; !equalJSONValue(got, want) {
		t.Fatalf("repeated Initialize changed capability = %#v", got)
	}

	absent, err := NewAgent(Config{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(absent.Close)
	first, err := absent.Initialize(t.Context(), acpsdk.InitializeRequest{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.AgentCapabilities.Meta != nil {
		t.Fatalf("absent offer advertised Goal = %#v", first.AgentCapabilities.Meta)
	}
	second, err := absent.Initialize(t.Context(), compatible)
	if err != nil {
		t.Fatal(err)
	}
	if second.AgentCapabilities.Meta != nil {
		t.Fatalf("late offer changed immutable negotiation = %#v", second.AgentCapabilities.Meta)
	}
}

func TestP245cGoalNegotiationRejectsMalformedOffers(t *testing.T) {
	for _, offer := range []any{
		map[string]any{"versions": []any{}, "notifications": true},
		map[string]any{"versions": []any{1.5}, "notifications": true},
		map[string]any{"versions": []any{65536}, "notifications": true},
		map[string]any{"versions": []any{2}, "notifications": true},
		map[string]any{"versions": []any{1}, "notifications": false},
		map[string]any{
			"versions": []any{1}, "notifications": true, "extra": true,
		},
		"invalid",
	} {
		agent, err := NewAgent(Config{CWD: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		response, initializeErr := agent.Initialize(t.Context(), acpsdk.InitializeRequest{
			ProtocolVersion: acpsdk.ProtocolVersionNumber,
			ClientCapabilities: acpsdk.ClientCapabilities{Meta: map[string]any{
				acpGoalCapabilityKey: offer,
			}},
		})
		agent.Close()
		if initializeErr != nil {
			t.Fatal(initializeErr)
		}
		if response.AgentCapabilities.Meta != nil {
			t.Fatalf("malformed offer %#v advertised %#v", offer, response.AgentCapabilities.Meta)
		}
	}
}

func TestP245cGoalExtensionsRequireNegotiationAndStrictSchema(t *testing.T) {
	agent, err := NewAgent(Config{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(agent.Close)
	_, err = agent.HandleExtensionMethod(
		t.Context(),
		acpGoalGetMethod,
		json.RawMessage(`{"schemaVersion":1,"sessionId":"s","requestId":"r"}`),
	)
	var requestErr *acpsdk.RequestError
	if !errors.As(err, &requestErr) || requestErr.Code != CodeMethodNotFound {
		t.Fatalf("unnegotiated Goal error = %#v", err)
	}

	initializeP245cGoalAgent(t, agent)
	_, err = agent.HandleExtensionMethod(
		t.Context(),
		acpGoalGetMethod,
		json.RawMessage(`{"schemaVersion":1,"sessionId":"s","requestId":"r","extra":true}`),
	)
	if !errors.As(err, &requestErr) || requestErr.Code != CodeInvalidParams {
		t.Fatalf("unknown-field error = %#v", err)
	}
	_, err = agent.HandleExtensionMethod(
		t.Context(),
		acpGoalGetMethod,
		json.RawMessage(`{"schemaVersion":1,"sessionId":"missing","requestId":"r"}`),
	)
	if !errors.As(err, &requestErr) || requestErr.Code != CodeSessionNotFound {
		t.Fatalf("missing-session error = %#v", err)
	}
}

func TestP245cACPGoalEngineConstructionCapturesNegotiation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cwd := t.TempDir()
	settingsDir := filepath.Join(cwd, ".claude")
	if err := os.MkdirAll(settingsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(settingsDir, "settings.json"),
		[]byte(`{"goal":{"enabled":true,"default_token_budget":10000}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	negotiated, err := NewAgent(Config{CWD: cwd})
	if err != nil {
		t.Fatal(err)
	}
	negotiated.mockModel = &mockChatModel{}
	initializeP245cGoalAgent(t, negotiated)
	fresh, err := negotiated.createEngine("p24-5c-fresh", cwd)
	if err != nil {
		t.Fatal(err)
	}
	if available, reason := fresh.GoalCommandAvailability(); !available {
		t.Fatalf("fresh negotiated ACP Goal unavailable: %s", reason)
	}
	if command := fresh.GetCommandRegistry().GetFor(
		commands.EntrypointACP,
		"goal",
	); command != nil {
		t.Fatalf("negotiated ACP leaked Goal slash command = %#v", command)
	}
	fresh.Close()
	restored, err := negotiated.createEngineForSession("p24-5c-restored", cwd)
	if err != nil {
		t.Fatal(err)
	}
	if available, reason := restored.GoalCommandAvailability(); !available {
		t.Fatalf("restore negotiated ACP Goal unavailable: %s", reason)
	}
	restored.Close()
	negotiated.Close()

	unnegotiated, err := NewAgent(Config{CWD: cwd})
	if err != nil {
		t.Fatal(err)
	}
	unnegotiated.mockModel = &mockChatModel{}
	if _, err := unnegotiated.Initialize(t.Context(), acpsdk.InitializeRequest{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
	}); err != nil {
		t.Fatal(err)
	}
	unsupported, err := unnegotiated.createEngine("p24-5c-unnegotiated", cwd)
	if err != nil {
		t.Fatal(err)
	}
	if available, _ := unsupported.GoalCommandAvailability(); available {
		t.Fatal("unnegotiated ACP engine gained Goal authority")
	}
	unsupported.Close()
	unnegotiated.Close()

	disabledCWD := t.TempDir()
	disabledSettingsDir := filepath.Join(disabledCWD, ".claude")
	if err := os.MkdirAll(disabledSettingsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(disabledSettingsDir, "settings.json"),
		[]byte(`{"goal":{"enabled":false}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	disabled, err := NewAgent(Config{CWD: disabledCWD})
	if err != nil {
		t.Fatal(err)
	}
	disabled.mockModel = &mockChatModel{}
	initializeP245cGoalAgent(t, disabled)
	disabledEngine, err := disabled.createEngine(
		"p24-5c-disabled",
		disabledCWD,
	)
	if err != nil {
		t.Fatal(err)
	}
	if available, _ := disabledEngine.GoalCommandAvailability(); available {
		t.Fatal("negotiation bypassed the disabled Goal feature")
	}
	disabledEngine.Close()
	disabled.Close()
}

func TestP245cGoalControlProjectsOneDurableTransition(t *testing.T) {
	conn, client, agent := setupTestACPWithAgent(t, &mockChatModel{})
	initializeP245cGoalConnection(t, conn)
	sess := installP245cGoalSession(t, agent, &mockChatModel{})

	raw, err := conn.CallExtension(t.Context(), acpGoalControlMethod, map[string]any{
		"schemaVersion":    1,
		"sessionId":        string(sess.ID),
		"requestId":        "create-1",
		"operation":        "create",
		"expectedRevision": 0,
		"objective":        "finish the negotiated ACP Goal contract",
	})
	if err != nil {
		t.Fatal(err)
	}
	var created acpGoalResponse
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if created.Goal == nil ||
		created.Goal.Revision != 1 ||
		created.Goal.Status != "active" ||
		created.Goal.TokenBudget != nil ||
		!created.RequiresPrompt ||
		created.Phase != string(engine.GoalLifecycleCreated) {
		t.Fatalf("create response = %#v", created)
	}
	requireP245cGoalNotification(t, client, created.EventID, "create-1")

	_, err = conn.CallExtension(t.Context(), acpGoalControlMethod, map[string]any{
		"schemaVersion":    1,
		"sessionId":        string(sess.ID),
		"requestId":        "create-duplicate",
		"operation":        "create",
		"expectedRevision": 0,
		"objective":        "must not replace",
	})
	requireP245cWireError(t, err, CodeGoalConflict)
	current, _ := sess.Engine.GoalSnapshot()
	if current.Revision != created.Goal.Revision ||
		current.Objective != created.Goal.Objective {
		t.Fatalf("duplicate create changed Goal = %#v", current)
	}

	raw, err = conn.CallExtension(t.Context(), acpGoalGetMethod, map[string]any{
		"schemaVersion": 1,
		"sessionId":     string(sess.ID),
		"requestId":     "get-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	var got acpGoalResponse
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Goal == nil || got.Goal.GoalID != created.Goal.GoalID ||
		got.RequestID != "get-1" || got.EventID == "" {
		t.Fatalf("get response = %#v", got)
	}
}

func TestP245cGoalContinueConsumesExactCursorOnce(t *testing.T) {
	model := &mockChatModel{responses: []*schema.Message{
		p245cUsageMessage("first turn", 10),
		p245cUsageMessage("continued turn", 11),
	}}
	conn, _, agent := setupTestACPWithAgent(t, model)
	initializeP245cGoalConnection(t, conn)
	sess := installP245cGoalSession(t, agent, model)
	createP245cActiveGoal(t, sess.Engine)

	events, _ := sess.Engine.SubmitMessage(t.Context(), "start the Goal")
	for range events {
	}
	before, ok := sess.Engine.GoalSnapshot()
	if !ok || before.ContinuationOrdinal == 0 {
		t.Fatalf("first turn did not publish continuation = %#v", before)
	}
	request := map[string]any{
		"schemaVersion":               1,
		"sessionId":                   string(sess.ID),
		"requestId":                   "continue-1",
		"expectedGoalId":              before.GoalID,
		"expectedRevision":            before.Revision,
		"expectedObjectiveRevision":   before.ObjectiveRevision,
		"expectedContinuationOrdinal": before.ContinuationOrdinal,
	}
	raw, err := conn.CallExtension(t.Context(), acpGoalContinueMethod, request)
	if err != nil {
		t.Fatal(err)
	}
	var continued acpGoalResponse
	if err := json.Unmarshal(raw, &continued); err != nil {
		t.Fatal(err)
	}
	if continued.Goal == nil ||
		continued.Goal.ContinuationOrdinal <= before.ContinuationOrdinal ||
		continued.GoalTurnID == "" ||
		continued.TerminalReason == "" ||
		model.CallCount() != 2 {
		t.Fatalf("continue response = %#v, calls=%d", continued, model.CallCount())
	}

	_, err = conn.CallExtension(t.Context(), acpGoalContinueMethod, request)
	requireP245cWireError(t, err, CodeGoalConflict)
	if model.CallCount() != 2 {
		t.Fatalf("duplicate continue model calls = %d", model.CallCount())
	}
}

func TestP245cGoalContinueCancelJoinsAndPauses(t *testing.T) {
	blocking := &p245cSecondCallBlockingModel{
		secondStarted: make(chan struct{}),
	}
	conn, _, agent := setupTestACPWithAgent(t, blocking)
	initializeP245cGoalConnection(t, conn)
	sess := installP245cGoalSession(t, agent, blocking)
	createP245cActiveGoal(t, sess.Engine)

	events, _ := sess.Engine.SubmitMessage(t.Context(), "start the Goal")
	for range events {
	}
	before, ok := sess.Engine.GoalSnapshot()
	if !ok || before.ContinuationOrdinal == 0 {
		t.Fatalf("first turn did not publish continuation = %#v", before)
	}
	request := map[string]any{
		"schemaVersion":               1,
		"sessionId":                   string(sess.ID),
		"requestId":                   "continue-cancel",
		"expectedGoalId":              before.GoalID,
		"expectedRevision":            before.Revision,
		"expectedObjectiveRevision":   before.ObjectiveRevision,
		"expectedContinuationOrdinal": before.ContinuationOrdinal,
	}
	type continuationResult struct {
		raw json.RawMessage
		err error
	}
	done := make(chan continuationResult, 1)
	go func() {
		raw, callErr := conn.CallExtension(
			t.Context(),
			acpGoalContinueMethod,
			request,
		)
		done <- continuationResult{raw: raw, err: callErr}
	}()
	select {
	case <-blocking.secondStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("Goal continuation did not reach the model")
	}
	if err := conn.Cancel(t.Context(), acpsdk.CancelNotification{
		SessionId: sess.ID,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatal(result.err)
		}
		var response acpGoalResponse
		if err := json.Unmarshal(result.raw, &response); err != nil {
			t.Fatal(err)
		}
		if response.Goal == nil || response.Goal.Status != "paused" {
			t.Fatalf(
				"cancelled continuation response status=%q reason=%q full=%#v",
				response.Goal.Status,
				response.Goal.StatusReasonCode,
				response,
			)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled Goal continuation did not join")
	}
	sess.mu.Lock()
	promptActive := sess.promptActive
	sess.mu.Unlock()
	if promptActive {
		t.Fatal("cancelled Goal continuation retained Session prompt ownership")
	}
	if blocking.CallCount() != 2 {
		t.Fatalf("cancelled continuation model calls = %d", blocking.CallCount())
	}
}

func TestP245cGoalContinueCloseJoinsAndPauses(t *testing.T) {
	blocking := &p245cSecondCallBlockingModel{
		secondStarted: make(chan struct{}),
	}
	conn, _, agent := setupTestACPWithAgent(t, blocking)
	initializeP245cGoalConnection(t, conn)
	sess := installP245cGoalSession(t, agent, blocking)
	createP245cActiveGoal(t, sess.Engine)

	events, _ := sess.Engine.SubmitMessage(t.Context(), "start the Goal")
	for range events {
	}
	before, ok := sess.Engine.GoalSnapshot()
	if !ok || before.ContinuationOrdinal == 0 {
		t.Fatalf("first turn did not publish continuation = %#v", before)
	}
	request := map[string]any{
		"schemaVersion":               1,
		"sessionId":                   string(sess.ID),
		"requestId":                   "continue-close",
		"expectedGoalId":              before.GoalID,
		"expectedRevision":            before.Revision,
		"expectedObjectiveRevision":   before.ObjectiveRevision,
		"expectedContinuationOrdinal": before.ContinuationOrdinal,
	}
	type continuationResult struct {
		raw json.RawMessage
		err error
	}
	done := make(chan continuationResult, 1)
	go func() {
		raw, callErr := conn.CallExtension(
			t.Context(),
			acpGoalContinueMethod,
			request,
		)
		done <- continuationResult{raw: raw, err: callErr}
	}()
	select {
	case <-blocking.secondStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("Goal continuation did not reach the model")
	}
	closed := make(chan struct{})
	go func() {
		sess.close()
		close(closed)
	}()
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatal(result.err)
		}
		var response acpGoalResponse
		if err := json.Unmarshal(result.raw, &response); err != nil {
			t.Fatal(err)
		}
		if response.Goal == nil || response.Goal.Status != "paused" {
			t.Fatalf("closed continuation response = %#v", response)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Session close did not join the Goal continuation")
	}
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Session close did not finish after Goal continuation joined")
	}
	sess.mu.Lock()
	sessionClosed := sess.closed
	promptActive := sess.promptActive
	sess.mu.Unlock()
	if !sessionClosed || promptActive {
		t.Fatalf(
			"closed Session state: closed=%t promptActive=%t",
			sessionClosed,
			promptActive,
		)
	}
	if blocking.CallCount() != 2 {
		t.Fatalf("closed continuation model calls = %d", blocking.CallCount())
	}
}

func TestP245cGoalContinueDeliveryFailureCannotReplayTurn(t *testing.T) {
	model := &mockChatModel{responses: []*schema.Message{
		p245cUsageMessage("first turn", 10),
		p245cUsageMessage("continued turn", 11),
	}}
	agent := newP231FailingWireAgent(t)
	initializeP245cGoalAgent(t, agent)
	sess := installP245cGoalSession(t, agent, model)
	createP245cActiveGoal(t, sess.Engine)

	events, _ := sess.Engine.SubmitMessage(t.Context(), "start the Goal")
	for range events {
	}
	before, ok := sess.Engine.GoalSnapshot()
	if !ok || before.ContinuationOrdinal == 0 {
		t.Fatalf("first turn did not publish continuation = %#v", before)
	}
	params, err := json.Marshal(map[string]any{
		"schemaVersion":               1,
		"sessionId":                   string(sess.ID),
		"requestId":                   "continue-delivery-failure",
		"expectedGoalId":              before.GoalID,
		"expectedRevision":            before.Revision,
		"expectedObjectiveRevision":   before.ObjectiveRevision,
		"expectedContinuationOrdinal": before.ContinuationOrdinal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agent.HandleExtensionMethod(
		t.Context(),
		acpGoalContinueMethod,
		params,
	); err == nil || !strings.Contains(err.Error(), "delivery failed") {
		t.Fatalf("delivery failure error = %v", err)
	}
	after, _ := sess.Engine.GoalSnapshot()
	if after == nil || after.Revision <= before.Revision {
		t.Fatalf(
			"delivery failure did not settle durable truth: before=%#v after=%#v",
			before,
			after,
		)
	}
	if model.CallCount() != 2 {
		t.Fatalf("delivery failure model calls = %d", model.CallCount())
	}
	if _, err := agent.HandleExtensionMethod(
		t.Context(),
		acpGoalContinueMethod,
		params,
	); err == nil {
		t.Fatal("delivery-unknown continuation replayed without conflict")
	} else {
		var requestErr *acpsdk.RequestError
		if !errors.As(err, &requestErr) ||
			requestErr.Code != CodeGoalConflict {
			t.Fatalf("delivery-unknown retry error = %#v", err)
		}
	}
	if model.CallCount() != 2 {
		t.Fatalf("delivery-unknown retry model calls = %d", model.CallCount())
	}
}

func installP245cGoalSession(
	t *testing.T,
	agent *Agent,
	chatModel model.BaseChatModel,
) *Session {
	t.Helper()
	cwd := t.TempDir()
	sessionID := acpsdk.SessionId("p24-5c-" + filepath.Base(cwd))
	queryEngine := engine.NewQueryEngine(engine.QueryEngineConfig{
		SessionID:         string(sessionID),
		ThreadID:          string(sessionID),
		CWD:               cwd,
		TranscriptDir:     filepath.Join(cwd, "transcripts"),
		ChatModel:         chatModel,
		PermissionMode:    permission.ModeBypassPermissions,
		CommandEntrypoint: commands.EntrypointACP,
		GoalCapability: &engine.GoalCapabilityConfig{
			Enabled:       true,
			ACPNegotiated: true,
		},
	})
	sess := newSession(sessionID, queryEngine, cwd)
	agent.mu.Lock()
	agent.sessions[sessionID] = sess
	agent.mu.Unlock()
	return sess
}

type p245cSecondCallBlockingModel struct {
	mu            sync.Mutex
	calls         int
	secondStarted chan struct{}
	once          sync.Once
}

func (m *p245cSecondCallBlockingModel) Generate(
	ctx context.Context,
	_ []*schema.Message,
	_ ...model.Option,
) (*schema.Message, error) {
	m.mu.Lock()
	m.calls++
	call := m.calls
	m.mu.Unlock()
	if call == 1 {
		return p245cUsageMessage("first turn", 10), nil
	}
	m.once.Do(func() { close(m.secondStarted) })
	<-ctx.Done()
	return p245cUsageMessage("cancelled turn usage", 1), nil
}

func (m *p245cSecondCallBlockingModel) Stream(
	ctx context.Context,
	input []*schema.Message,
	options ...model.Option,
) (*schema.StreamReader[*schema.Message], error) {
	message, err := m.Generate(ctx, input, options...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.Message{message}), nil
}

func (m *p245cSecondCallBlockingModel) CallCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func createP245cActiveGoal(t *testing.T, queryEngine *engine.QueryEngine) {
	t.Helper()
	if _, err := queryEngine.ApplyGoalControl(engine.GoalControlRequest{
		Operation:        engine.GoalControlCreate,
		ExpectedRevision: 0,
		Objective:        "complete the ACP continuation test",
	}); err != nil {
		t.Fatal(err)
	}
}

func initializeP245cGoalAgent(t *testing.T, agent *Agent) {
	t.Helper()
	response, err := agent.Initialize(t.Context(), acpsdk.InitializeRequest{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
		ClientCapabilities: acpsdk.ClientCapabilities{Meta: map[string]any{
			acpGoalCapabilityKey: map[string]any{
				"versions":      []int{1},
				"notifications": true,
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.AgentCapabilities.Meta == nil {
		t.Fatal("Goal capability was not negotiated")
	}
}

func initializeP245cGoalConnection(
	t *testing.T,
	conn *acpsdk.ClientSideConnection,
) {
	t.Helper()
	response, err := conn.Initialize(t.Context(), acpsdk.InitializeRequest{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
		ClientCapabilities: acpsdk.ClientCapabilities{Meta: map[string]any{
			acpGoalCapabilityKey: map[string]any{
				"versions":      []int{1},
				"notifications": true,
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.AgentCapabilities.Meta == nil {
		t.Fatal("Goal capability was not negotiated")
	}
}

func p245cUsageMessage(content string, tokens int) *schema.Message {
	return &schema.Message{
		Role:    schema.Assistant,
		Content: content,
		ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{
			PromptTokens:     tokens - 1,
			CompletionTokens: 1,
			TotalTokens:      tokens,
		}},
	}
}

func requireP245cGoalNotification(
	t *testing.T,
	client *testClient,
	eventID string,
	requestID string,
) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, notification := range client.getExtensions() {
			if notification.Method != acpGoalUpdatedMethod {
				continue
			}
			var projected acpGoalResponse
			if err := json.Unmarshal(notification.Params, &projected); err != nil {
				t.Fatal(err)
			}
			if projected.EventID == eventID &&
				projected.RequestID == requestID {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf(
				"missing Goal notification event=%q request=%q: %#v",
				eventID,
				requestID,
				client.getExtensions(),
			)
		}
		time.Sleep(time.Millisecond)
	}
}

func requireP245cWireError(t *testing.T, err error, code int) {
	t.Helper()
	var requestErr *acpsdk.RequestError
	if !errors.As(err, &requestErr) || requestErr.Code != code {
		t.Fatalf("request error = %#v, want code %d", err, code)
	}
}

func equalJSONValue(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil &&
		rightErr == nil &&
		string(leftJSON) == string(rightJSON)
}

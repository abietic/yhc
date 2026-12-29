package appserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"

	"github.com/abietic/yhc/engine"
	enginesession "github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/internal/statepath"
)

var (
	errSessionBusy           = errors.New("session already has an active turn")
	errSessionClosed         = errors.New("session is closed")
	errInteractionNotFound   = errors.New("interaction not found")
	errPlanReviewUnavailable = errors.New("plan review unavailable")
	errPlanReviewTooLarge    = errors.New("plan review too large")
	errPlanReviewChanged     = errors.New("plan review changed")
)

const (
	maxSessionIDBytes  = 256
	maxPlanReviewBytes = 1 << 20
)

func normalizeSessionID(value string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" || len(id) > maxSessionIDBytes {
		return "", errors.New("session_id must be a bounded safe identifier")
	}
	for index := 0; index < len(id); index++ {
		character := id[index]
		alphanumeric := character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9'
		if alphanumeric || index > 0 &&
			(character == '.' || character == '_' || character == '-') {
			continue
		}
		return "", errors.New("session_id must be a bounded safe identifier")
	}
	return id, nil
}

func isSupportedSessionID(value string) bool {
	_, err := normalizeSessionID(value)
	return err == nil
}

// SessionEngine is the runtime authority owned by one app-server session.
type SessionEngine interface {
	SubmitMessage(context.Context, string) (<-chan engine.QueryEvent, engine.Terminal)
	SubmitRuntimeItem(context.Context, engine.RuntimeItem) (<-chan engine.QueryEvent, engine.Terminal)
	ClaimNextRuntimeItem() (engine.RuntimeItem, bool, error)
	PendingProjectGraphPermissionRequest() (engine.PermissionRequestEvent, bool)
	ResolvePermissionInteraction(string, engine.PermissionInteractionResult) bool
	RequestStop(engine.RuntimeStopMode, string) error
	RuntimeSnapshot() engine.RuntimeSnapshot
	SubscribeAsyncHookEvents() <-chan engine.QueryEvent
	SessionID() string
	ThreadID() string
	AgentID() string
	TranscriptPath() string
	Close()
}

// EngineOptions contains transport-neutral callbacks and runtime identity.
type EngineOptions struct {
	SessionID              string
	ThreadID               string
	CWD                    string
	TranscriptDir          string
	Resume                 bool
	PermissionPrompt       engine.PermissionPromptFn
	RepeatedToolCallPrompt engine.RepeatedToolCallPromptFn
}

// EngineFactory builds one engine after the app-server owns its live-session slot.
type EngineFactory func(context.Context, EngineOptions) (SessionEngine, error)

type session struct {
	computerUse     *capabilityMount // guarded by turnAdmissionMu
	browserUse      *capabilityMount // guarded by turnAdmissionMu
	mu              sync.Mutex
	turnAdmissionMu sync.Mutex
	cancelRequestMu sync.Mutex
	closeOnce       sync.Once
	runtimePumpOnce sync.Once
	wg              sync.WaitGroup
	closeDone       chan struct{}
	closeErr        error

	id             string
	threadID       string
	cwd            string
	title          string
	workspaceLabel string
	createdAt      time.Time
	updatedAt      time.Time
	status         string
	lastError      string

	engine      SessionEngine
	server      *Server // immutable before runtime pump admission
	lease       *sessionLease
	events      *eventLog
	activity    *activityLog
	permissions *permissionBroker
	transcript  *transcriptPager
	rootCtx     context.Context
	rootCancel  context.CancelFunc
	runtimeWake chan struct{}

	activeTurnID            string
	activePrompt            string
	activePromptID          string
	activeCancel            context.CancelFunc
	activeStop              engine.TurnStopFunc
	promptSuggestionRequest *promptSuggestionRequest
	immediateCancelTurnID   string
	runtimeDrainBlocked     bool
	closed                  bool
}

func newSession(
	ctx context.Context,
	factory EngineFactory,
	store enginesession.Storage,
	serverID string,
	input CreateSessionRequest,
	admitted *enginesession.SessionInfo,
	eventBuffer int,
	now time.Time,
) (*session, error) {
	cwd, transcriptDir, err := sessionStorageAdmission(input, admitted)
	if err != nil {
		return nil, err
	}
	sessionID := strings.TrimSpace(input.SessionID)
	if sessionID == "" {
		sessionID = uuid.NewString()
	} else if sessionID, err = normalizeSessionID(sessionID); err != nil {
		return nil, err
	}
	if input.Resume && admitted == nil {
		return nil, fmt.Errorf("session resume is unavailable until an explicit first-turn attach")
	}
	if input.Resume && strings.TrimSpace(input.SessionID) == "" {
		return nil, fmt.Errorf("resume requires session_id")
	}
	lease, err := acquireSessionLease(transcriptDir, sessionID, serverID)
	if err != nil {
		return nil, err
	}
	permissions := newPermissionBroker()
	sessionCtx, sessionCancel := context.WithCancel(ctx)
	options := EngineOptions{SessionID: sessionID, ThreadID: sessionID, CWD: cwd, TranscriptDir: transcriptDir, Resume: input.Resume, PermissionPrompt: permissions.prompt, RepeatedToolCallPrompt: permissions.repeatedPrompt}
	runtime, err := factory(sessionCtx, options)
	if err != nil {
		sessionCancel()
		permissions.close()
		_ = lease.close()
		return nil, fmt.Errorf("create session engine: %w", err)
	}
	if runtime == nil {
		sessionCancel()
		permissions.close()
		_ = lease.close()
		return nil, fmt.Errorf("create session engine: factory returned nil runtime")
	}
	if actual := strings.TrimSpace(runtime.SessionID()); actual != sessionID {
		sessionCancel()
		runtime.Close()
		permissions.close()
		_ = lease.close()
		return nil, fmt.Errorf("session engine identity mismatch: got %q, want %q", actual, sessionID)
	}
	threadID := sessionID
	if actual := strings.TrimSpace(runtime.ThreadID()); actual != "" {
		threadID = actual
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = baseName(cwd)
	}
	if store == nil {
		store = enginesession.NewJSONLStorage(nil)
	}
	s := &session{id: sessionID, threadID: threadID, cwd: cwd, title: title, workspaceLabel: workspaceLabel(cwd), createdAt: now, updatedAt: now, status: "idle", engine: runtime, lease: lease, events: newEventLog(eventBuffer), activity: newActivityLog(), permissions: permissions, transcript: newStorageTranscriptPager(runtime.TranscriptPath(), store.LoadMessagePage), rootCtx: sessionCtx, rootCancel: sessionCancel, runtimeWake: make(chan struct{}, 1), closeDone: make(chan struct{})}
	s.startAsyncHookPump()
	s.publishSynthetic("session.created", "", map[string]any{"workspace_label": s.workspaceLabel, "resumed": input.Resume})
	return s, nil
}

func sessionStorageAdmission(
	input CreateSessionRequest,
	admitted *enginesession.SessionInfo,
) (string, string, error) {
	if admitted != nil {
		if !input.Resume || admitted.SessionID != strings.TrimSpace(input.SessionID) {
			return "", "", fmt.Errorf("durable session admission identity mismatch")
		}
		cwd, err := validateCWD(admitted.CWD)
		if err != nil {
			return "", "", err
		}
		transcriptDir := strings.TrimSpace(admitted.TranscriptDir)
		if transcriptDir == "" || !filepath.IsAbs(transcriptDir) || admitted.ReadOnly || admitted.NeedsImport {
			return "", "", fmt.Errorf("durable session admission is not canonical and writable")
		}
		return cwd, filepath.Clean(transcriptDir), nil
	}
	cwd, err := validateCWD(input.CWD)
	if err != nil {
		return "", "", err
	}
	roots, err := statepath.ProjectRoots(cwd)
	if err != nil {
		return "", "", fmt.Errorf("resolve canonical session storage: %w", err)
	}
	return cwd, filepath.Join(roots.Canonical, "transcripts"), nil
}

func (s *session) startAsyncHookPump() {
	events := s.engine.SubscribeAsyncHookEvents()
	if events == nil {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			select {
			case event, open := <-events:
				if !open {
					return
				}
				s.publishEngine(event, "")
			case <-s.rootCtx.Done():
				return
			}
		}
	}()
}

func (s *session) summary() SessionSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.summaryLocked()
}

func (s *session) summaryLocked() SessionSummary {
	return SessionSummary{
		ID:             s.id,
		ThreadID:       s.threadID,
		WorkspaceLabel: s.workspaceLabel,
		Status:         s.status,
		ActiveTurnID:   s.activeTurnID,
		CreatedAt:      s.createdAt,
		UpdatedAt:      s.updatedAt,
		LastError:      s.lastError,
	}
}

func (s *session) snapshot() SessionSnapshot {
	// Subscribe from BEFORE sampling runtime state. In particular, a slow
	// transcript read must neither block publication nor consume its events.
	eventCursor, rejected := s.events.snapshotCursor()
	s.mu.Lock()
	summary := s.summaryLocked()
	activeTurnID, activePrompt, promptID := summary.ActiveTurnID, s.activePrompt, s.activePromptID
	s.mu.Unlock()
	runtime := s.engine.RuntimeSnapshot()
	threadID := runtime.ActiveThreadID
	if threadID == "" {
		threadID = s.threadID
	}
	thread, ok := runtime.Threads[threadID]
	if !ok {
		threadID = s.threadID
		thread = runtime.Threads[threadID]
	}
	messages, transcriptErr := s.transcript.latest(256)
	durableLoaded := transcriptErr == nil
	if transcriptErr != nil {
		messages = make([]SnapshotMessage, 0, len(thread.Messages)+1)
		if source, ok := s.engine.(interface{ GetMessages() []*schema.Message }); ok {
			history := source.GetMessages()
			if len(history) > 256 {
				history = history[len(history)-256:]
			}
			for index, message := range history {
				if message == nil || message.Role == schema.System {
					continue
				}
				if isMeta, _ := message.Extra["is_meta"].(bool); isMeta {
					continue
				}
				messages = append(messages, snapshotConversationMessage(message, uint64(index+1)))
			}
		}
	}

	known := make(map[string]struct{}, len(messages))
	promptPresent, livePersisted := false, false
	for _, message := range messages {
		if message.ID != "" {
			known[message.ID] = struct{}{}
		}
		if message.MessageID != "" {
			if message.Role == string(schema.User) && message.MessageID == promptID {
				promptPresent = true
			}
			if message.Role == string(schema.Assistant) && thread.LiveMessage != nil && message.MessageID == thread.LiveMessage.ID {
				livePersisted = true
			}
		}
	}
	for _, message := range thread.Messages {
		if message.TurnID == activeTurnID && message.Role == string(schema.User) {
			promptPresent = true
		}
		if durableLoaded && message.Completed && strings.TrimSpace(message.TranscriptEntryID) == "" {
			continue
		}
		snapshot := snapshotMessage(message)
		if snapshot.ID == "" {
			messages = append(messages, snapshot)
			continue
		}
		if _, exists := known[snapshot.ID]; !exists {
			messages = append(messages, snapshot)
			known[snapshot.ID] = struct{}{}
		}
	}
	if activeTurnID != "" && activePrompt != "" && !promptPresent {
		messages = append(messages, SnapshotMessage{
			ID:        "runtime-prompt:" + activeTurnID,
			MessageID: promptID,
			TurnID:    activeTurnID,
			Role:      string(schema.User),
			Content:   truncateSnapshotText(activePrompt, 32<<10),
			Completed: true,
			Source:    "runtime",
		})
	}
	if live := thread.LiveMessage; live != nil && !livePersisted {
		snapshot := snapshotMessage(*live)
		// The engine reduces chunks before they reach publishEngine. A suffix
		// of the replay can therefore overlap this exact assistant stream.
		snapshot.ThreadID = threadID
		snapshot.ThroughSequence = max(live.Sequence, thread.LastSequence)
		if snapshot.ID == "" {
			messages = append(messages, snapshot)
		} else if _, exists := known[snapshot.ID]; !exists {
			messages = append(messages, snapshot)
			known[snapshot.ID] = struct{}{}
		}
	}
	queued, _ := s.readQueuedPrompts()
	return SessionSnapshot{Session: summary, EventCursor: eventCursor, RejectedPromptTurnIDs: rejected, Messages: messages, Interactions: s.permissions.interactions(), Activity: s.activity.snapshot(), QueuedPrompts: queued.Items, QueuedPromptsRevision: queued.Revision}
}

func snapshotConversationMessage(message *schema.Message, sequence uint64) SnapshotMessage {
	toolCalls := make([]SnapshotToolCall, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		toolCalls = append(toolCalls, SnapshotToolCall{
			ID:           call.ID,
			Name:         call.Function.Name,
			InputPreview: truncateSnapshotText(call.Function.Arguments, 512),
		})
	}
	return SnapshotMessage{
		MessageID:        projectionMessageID(message),
		Sequence:         sequence,
		Role:             string(message.Role),
		Content:          truncateSnapshotText(message.Content, 32<<10),
		ReasoningContent: truncateSnapshotText(message.ReasoningContent, 8<<10),
		ToolCallID:       message.ToolCallID,
		ToolName:         message.ToolName,
		ToolCalls:        toolCalls,
		Completed:        true,
		Source:           "conversation-fallback",
	}
}

func snapshotMessage(message engine.RuntimeMessageSnapshot) SnapshotMessage {
	toolCalls := make([]SnapshotToolCall, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		toolCalls = append(toolCalls, SnapshotToolCall{
			ID:           call.ID,
			Name:         call.Name,
			InputPreview: call.InputPreview,
		})
	}
	id := strings.TrimSpace(message.TranscriptEntryID)
	source := "durable"
	if id == "" {
		id = message.ID
		source = "runtime"
	}
	// The engine bounds the live answer separately. Truncating it again
	// would drop bytes covered by ThroughSequence on reconnect.
	content, reasoning := message.Content, message.ReasoningContent
	if message.Completed {
		content = truncateSnapshotText(content, 32<<10)
		reasoning = truncateSnapshotText(reasoning, 8<<10)
	}
	return SnapshotMessage{
		ID:               id,
		MessageID:        projectionUUID(message.ID),
		TurnID:           message.TurnID,
		Sequence:         message.Sequence,
		Role:             message.Role,
		Content:          content,
		ReasoningContent: reasoning,
		ToolCallID:       message.ToolCallID,
		ToolName:         message.ToolName,
		ToolCalls:        toolCalls,
		Completed:        message.Completed,
		Timestamp:        message.Timestamp,
		Source:           source,
	}
}

func truncateSnapshotText(value string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes]) + "\n…[truncated]"
}

func (s *session) startTurn(input StartTurnRequest) (StartTurnResponse, error) {
	s.turnAdmissionMu.Lock()
	defer s.turnAdmissionMu.Unlock()
	return s.startTurnLocked(input)
}

// startTurnLocked joins Goal persistence and initial admission. Caller owns
// turnAdmissionMu; there is no window for another turn or session close.
func (s *session) startTurnLocked(input StartTurnRequest) (StartTurnResponse, error) {
	prompt, err := validatePromptText(input.Prompt)
	if err != nil {
		return StartTurnResponse{}, err
	}
	turnID := strings.TrimSpace(input.ClientTurnID)
	if turnID == "" {
		turnID = uuid.NewString()
	} else if _, err := uuid.Parse(turnID); err != nil {
		return StartTurnResponse{}, fmt.Errorf("client_turn_id must be a UUID: %w", err)
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return StartTurnResponse{}, errSessionClosed
	}
	if s.activeTurnID != "" {
		s.mu.Unlock()
		return StartTurnResponse{}, errSessionBusy
	}
	browser, browserReady := s.browserUse.turnGate()
	computer, computerReady := s.computerUse.turnGate()
	if !browserReady || !computerReady {
		s.mu.Unlock()
		return StartTurnResponse{}, errSessionBusy
	}
	parent := computer.BindContext(browser.BindContext(s.rootCtx))
	turnCtx, cancel := context.WithCancel(parent)
	s.cancelPromptSuggestionLocked()
	s.activeTurnID = turnID
	s.activePrompt = prompt
	promptID := uuid.NewString()
	s.activePromptID = promptID
	s.activeCancel = cancel
	s.activeStop = s.bindTurnStop(nil)
	s.immediateCancelTurnID = ""
	s.status = "running"
	s.updatedAt = time.Now().UTC()
	s.lastError = ""
	s.wg.Add(1)
	s.mu.Unlock()

	s.publishSynthetic("user_message", turnID, map[string]any{"content": prompt, "message_id": promptID})
	s.publishSynthetic("turn.accepted", turnID, map[string]any{"turn_id": turnID})
	go s.runTurn(turnCtx, turnID, prompt, promptID)
	return StartTurnResponse{SessionID: s.id, TurnID: turnID, Accepted: true}, nil
}

// restorePendingProjectGraph publishes a recovered, callback-backed project
// graph interaction without inventing a user prompt or active prompt.
func (s *session) restorePendingProjectGraph() (*InteractionSnapshot, error) {
	pending, ok := s.engine.PendingProjectGraphPermissionRequest()
	if !ok {
		return nil, nil
	}
	turnID := uuid.NewString()
	prompt := permissionPromptRequest(s.id, s.threadID, s.engine.AgentID(), pending)
	if _, ok := projectInteraction(prompt, turnID); !ok {
		return nil, fmt.Errorf("recovered project graph permission is not projectable")
	}
	s.permissions.prepare(prompt)
	s.permissions.observeEvent(prompt, turnID)
	interaction, ok := s.permissions.interaction(prompt.ToolUseID)
	if !ok {
		return nil, fmt.Errorf("recovered project graph permission is unavailable")
	}
	turnCtx, cancel := context.WithCancel(s.rootCtx)
	stop := s.bindTurnStop(nil)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return nil, errSessionClosed
	}
	s.activeTurnID = turnID
	s.activePrompt = ""
	s.activePromptID = ""
	s.activeCancel = cancel
	s.activeStop = stop
	s.immediateCancelTurnID = ""
	s.status = "waiting"
	s.updatedAt = time.Now().UTC()
	s.wg.Add(1)
	s.mu.Unlock()
	s.publishEngine(engine.QueryEvent{
		RuntimeEventEnvelope: engine.RuntimeEventEnvelope{
			SessionID: s.id,
			ThreadID:  s.threadID,
			TurnID:    turnID,
			Timestamp: time.Now().UTC(),
		},
		Type:              engine.EventPermissionRequest,
		PermissionRequest: &pending,
	}, turnID)
	go func() {
		defer s.wg.Done()
		err := s.resolveProjectGraphPermission(turnCtx, turnID, pending, true)
		if err != nil {
			s.finishTurn(turnID, engine.TerminalModelError, err)
			return
		}
		item, claimed, err := s.engine.ClaimNextRuntimeItem()
		if err != nil || !claimed || item.Kind != engine.RuntimeItemPermissionDecision {
			if err == nil {
				err = fmt.Errorf("project graph permission decision was not claimable")
			}
			s.finishTurn(turnID, engine.TerminalModelError, err)
			return
		}
		events, terminal := s.engine.SubmitRuntimeItem(turnCtx, item)
		reason, err := s.driveEvents(turnCtx, turnID, events, terminal)
		s.finishTurn(turnID, reason, err)
	}()
	return &interaction, nil
}

func (s *session) runTurn(ctx context.Context, turnID, prompt, promptID string) {
	defer s.wg.Done()
	reason, err := s.drivePendingProjectGraph(ctx, turnID)
	// The pending interaction belongs to the previous prompt. If it did
	// not finish successfully, keep the new draft out of the engine.
	rejected := err != nil || (reason != "" && reason != engine.TerminalCompleted)
	if !rejected {
		if reason == engine.TerminalCompleted {
			// The resumed prompt may have advanced the Goal boundary.
			stop := s.bindTurnStop(nil)
			s.mu.Lock()
			s.activeStop = stop
			s.mu.Unlock()
		}
		// Only the native engine owns this metadata contract. Do not bypass a
		// SessionEngine adapter's SubmitMessage via an embedded engine method.
		var events <-chan engine.QueryEvent
		var terminal engine.Terminal
		if native, ok := s.engine.(*engine.QueryEngine); ok {
			events, terminal = native.SubmitMessageWithMetadata(ctx, prompt, map[string]any{"message_id": promptID})
		} else {
			events, terminal = s.engine.SubmitMessage(ctx, prompt)
		}
		// The HTTP acknowledgement only reserved a turn. Never offer to
		// restore input based on a later checkpoint or tool failure.
		rejected = terminal.Reason == engine.TerminalPersistenceError && engine.IsSessionWriterConflict(terminal.Err)
		reason, err = s.driveEvents(ctx, turnID, events, terminal)
	}
	if reason == "" {
		reason, err = missingTurnOutcome(ctx, err)
	}
	s.finishSubmittedTurn(turnID, reason, err, rejected)
}

func missingTurnOutcome(ctx context.Context, err error) (engine.TerminalReason, error) {
	if ctx.Err() != nil && (err == nil || errors.Is(err, ctx.Err())) {
		return engine.TerminalAbortedStreaming, ctx.Err()
	}
	if err == nil {
		err = errors.New("engine stream closed without a terminal reason")
	}
	return engine.TerminalModelError, err
}

func (s *session) drivePendingProjectGraph(
	ctx context.Context,
	turnID string,
) (engine.TerminalReason, error) {
	pending, ok := s.engine.PendingProjectGraphPermissionRequest()
	if !ok {
		return "", nil
	}
	if err := s.resolveProjectGraphPermission(ctx, turnID, pending, false); err != nil {
		return "", err
	}
	item, claimed, err := s.engine.ClaimNextRuntimeItem()
	if err != nil {
		return "", err
	}
	if !claimed || item.Kind != engine.RuntimeItemPermissionDecision {
		return "", fmt.Errorf("project graph permission decision was not claimable")
	}
	events, terminal := s.engine.SubmitRuntimeItem(ctx, item)
	return s.driveEvents(ctx, turnID, events, terminal)
}

func (s *session) driveEvents(
	ctx context.Context,
	clientTurnID string,
	events <-chan engine.QueryEvent,
	submitTerminal engine.Terminal,
) (engine.TerminalReason, error) {
	for {
		terminalReason := submitTerminal.Reason
		terminalErr := submitTerminal.Err
		var interactionErr error
		for event := range events {
			if event.Type == engine.EventPermissionRequest && event.PermissionRequest != nil {
				request := permissionPromptRequest(s.id, s.threadID, s.engine.AgentID(), *event.PermissionRequest)
				if event.ThreadID != "" {
					request.ThreadID = event.ThreadID
				}
				if event.AgentID != "" {
					request.AgentID = event.AgentID
				}
				if event.SessionID != "" {
					request.SessionID = event.SessionID
				}
				s.permissions.observeEvent(request, event.TurnID)
				if event.PermissionRequest.Source == "project_graph" {
					// This session is the ProjectGraph callback owner. Freeze that
					// observation before publishing so the first visible card is
					// already resolvable; wait below is an idempotent duplicate.
					s.permissions.prepare(request)
				}
				if _, ready := s.permissions.awaitInteraction(
					ctx,
					event.PermissionRequest.ToolUseID,
				); !ready {
					continue
				}
			}
			s.publishEngine(event, clientTurnID)
			if event.Type == engine.EventPermissionRequest &&
				event.PermissionRequest != nil &&
				event.PermissionRequest.Source == "project_graph" {
				// Drain the stream even if the local answer was rejected.
				// The engine may still be committing its waiting checkpoint.
				interactionErr = s.resolveProjectGraphPermission(
					ctx,
					clientTurnID,
					*event.PermissionRequest,
					true,
				)
			}
			if event.Type == engine.EventTerminal && event.TerminalInfo != nil {
				terminalReason = event.TerminalInfo.Reason
				terminalErr = event.TerminalInfo.Err
			}
		}
		if terminalReason == "" {
			return missingTurnOutcome(ctx, errors.Join(terminalErr, interactionErr))
		}
		if terminalReason != engine.TerminalWaitingInput || terminalErr != nil {
			return terminalReason, terminalErr
		}
		if interactionErr != nil {
			return terminalReason, interactionErr
		}
		item, ok, err := s.engine.ClaimNextRuntimeItem()
		if err != nil {
			return terminalReason, err
		}
		if !ok || item.Kind != engine.RuntimeItemPermissionDecision {
			return terminalReason, terminalErr
		}
		events, submitTerminal = s.engine.SubmitRuntimeItem(ctx, item)
	}
}

func (s *session) resolveProjectGraphPermission(
	ctx context.Context,
	clientTurnID string,
	request engine.PermissionRequestEvent,
	alreadyPublished bool,
) error {
	prompt := permissionPromptRequest(s.id, s.threadID, s.engine.AgentID(), request)
	if !alreadyPublished {
		s.permissions.observeEvent(prompt, clientTurnID)
		s.permissions.prepare(prompt)
		s.publishEngine(engine.QueryEvent{
			RuntimeEventEnvelope: engine.RuntimeEventEnvelope{
				SessionID: s.id,
				ThreadID:  s.threadID,
				TurnID:    clientTurnID,
				Timestamp: time.Now().UTC(),
			},
			Type:              engine.EventPermissionRequest,
			PermissionRequest: &request,
		}, clientTurnID)
	}
	result := s.permissions.wait(ctx, prompt)
	if !s.engine.ResolvePermissionInteraction(request.ToolUseID, result) {
		return fmt.Errorf("project graph permission request %q is no longer active", request.ToolUseID)
	}
	// The graph can ask about another tool in this batch before it executes
	// either tool and emits permission_resolved. Retire this input card now
	// that the graph has accepted its answer.
	s.publishSynthetic("interaction_answered", clientTurnID, map[string]string{"request_id": request.ToolUseID})
	return nil
}

func (s *session) finishTurn(turnID string, reason engine.TerminalReason, err error) {
	s.finishSubmittedTurn(turnID, reason, err, false)
}

func (s *session) finishSubmittedTurn(turnID string, reason engine.TerminalReason, err error, rejected bool) {
	// RequestStop may wait for engine events, so keep their publication
	// independent. Serialize the outer finish and the next admission only.
	s.cancelRequestMu.Lock()
	defer s.cancelRequestMu.Unlock()
	s.turnAdmissionMu.Lock()
	defer s.turnAdmissionMu.Unlock()
	ownedImmediateCancel := s.ownsImmediateCancel(turnID)
	status := "idle"
	errText := terminalErrorText(reason, err, ownedImmediateCancel)
	if errText != "" {
		status = "error"
	}
	if reason == engine.TerminalWaitingInput {
		status = "waiting"
	}
	s.mu.Lock()
	if s.activeTurnID == turnID {
		s.activeTurnID = ""
		s.activePrompt = ""
		s.activePromptID = ""
		s.activeCancel = nil
		s.activeStop = nil
	}
	if s.immediateCancelTurnID == turnID {
		s.immediateCancelTurnID = ""
	}
	if !s.closed {
		s.status = status
	}
	s.updatedAt = time.Now().UTC()
	s.lastError = errText
	s.mu.Unlock()
	data := map[string]any{"reason": reason, "error": errText}
	if rejected {
		data["prompt_rejected"] = true
	}
	s.publishSynthetic("turn.finished", turnID, data)
	if status == "idle" {
		s.startNextRuntimeItemLocked()
	}
}

func (s *session) bindTurnStop(item *engine.RuntimeItem) engine.TurnStopFunc {
	if controller, ok := s.engine.(interface {
		BindTurnStop(*engine.RuntimeItem) engine.TurnStopFunc
	}); ok {
		return controller.BindTurnStop(item)
	}
	return nil
}

func (s *session) cancelTurn(input CancelTurnRequest) error {
	s.cancelRequestMu.Lock()
	defer s.cancelRequestMu.Unlock()

	mode := engine.RuntimeStopImmediate
	if strings.EqualFold(strings.TrimSpace(input.Mode), string(engine.RuntimeStopGraceful)) {
		mode = engine.RuntimeStopGraceful
	}
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "desktop user requested cancellation"
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errSessionClosed
	}
	activeTurnID := s.activeTurnID
	cancel := s.activeCancel
	stop := s.activeStop
	if activeTurnID == "" {
		s.mu.Unlock()
		return fmt.Errorf("session has no active turn")
	}
	if input.TurnID != "" && input.TurnID != activeTurnID {
		s.mu.Unlock()
		return fmt.Errorf("turn %s is not active", input.TurnID)
	}
	recordedImmediateCancel := false
	if mode == engine.RuntimeStopImmediate &&
		s.immediateCancelTurnID != activeTurnID {
		s.immediateCancelTurnID = activeTurnID
		recordedImmediateCancel = true
	}
	s.mu.Unlock()

	if stop == nil {
		stop = s.engine.RequestStop
	}
	if err := stop(mode, reason); err != nil {
		if recordedImmediateCancel {
			s.mu.Lock()
			if s.immediateCancelTurnID == activeTurnID {
				s.immediateCancelTurnID = ""
			}
			s.mu.Unlock()
		}
		return err
	}
	if mode == engine.RuntimeStopImmediate && cancel != nil {
		cancel()
	}
	s.publishSynthetic("turn.cancel.requested", activeTurnID, map[string]any{
		"mode":   mode,
		"reason": reason,
	})
	return nil
}

func (s *session) ownsImmediateCancel(turnID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return turnID != "" && s.immediateCancelTurnID == turnID
}

func (s *session) resolveInteraction(
	requestID string,
	input ResolveInteractionRequest,
) interactionResolveStatus {
	return s.permissions.resolve(requestID, input)
}

func (s *session) interactionPlanReview(requestID string) (PlanReviewResponse, error) {
	waiter, request, ok := s.permissions.reviewable(requestID)
	if !ok {
		return PlanReviewResponse{}, errInteractionNotFound
	}
	if request.Kind != engine.PermissionInteractionKindPlanApproval || request.PlanApproval == nil {
		return PlanReviewResponse{}, errPlanReviewUnavailable
	}
	file, err := os.Open(request.PlanApproval.PlanFileIdentity)
	if err != nil {
		return PlanReviewResponse{}, errPlanReviewUnavailable
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxPlanReviewBytes+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil || !utf8.Valid(data) {
		return PlanReviewResponse{}, errPlanReviewUnavailable
	}
	if len(data) > maxPlanReviewBytes {
		return PlanReviewResponse{}, errPlanReviewTooLarge
	}
	digest := engine.PlanBytesDigest(data)
	if digest != request.PlanApproval.InitialPlanDigest {
		return PlanReviewResponse{}, errPlanReviewChanged
	}
	if !s.permissions.recordPlanReview(
		request.ToolUseID,
		waiter,
		request.PlanApproval.PlanRevision,
		digest,
	) {
		return PlanReviewResponse{}, errInteractionNotFound
	}
	return PlanReviewResponse{
		Content:  string(data),
		Revision: request.PlanApproval.PlanRevision,
		Digest:   digest,
	}, nil
}

func (s *session) close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		go s.closeResources()
	})
	select {
	case <-s.closeDone:
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *session) closeResources() {
	defer close(s.closeDone)
	defer func() {
		if err := s.lease.close(); s.closeErr == nil && err != nil {
			s.closeErr = err
		}
	}()
	s.turnAdmissionMu.Lock()
	s.mu.Lock()
	s.closed = true
	s.status = "closed"
	s.activePrompt = ""
	s.activePromptID = ""
	s.activeCancel = nil
	s.updatedAt = time.Now().UTC()
	s.mu.Unlock()
	s.turnAdmissionMu.Unlock()

	s.permissions.close()
	s.rootCancel()
	_ = s.engine.RequestStop(engine.RuntimeStopImmediate, "app-server session closed")
	s.wg.Wait()
	s.engine.Close()
	for _, binding := range []*capabilityMount{s.browserUse, s.computerUse} {
		if binding != nil {
			if err := binding.control.release(); err != nil && s.closeErr == nil {
				s.closeErr = err
			}
		}
	}
	s.publishSynthetic("session.closed", "", map[string]any{})
	s.events.close()
}

func permissionPromptRequest(
	sessionID, threadID, agentID string,
	request engine.PermissionRequestEvent,
) engine.PermissionPromptRequest {
	return engine.PermissionPromptRequest{
		Kind:               request.Kind,
		Attempt:            request.Attempt,
		Source:             request.Source,
		ToolName:           request.ToolName,
		CanonicalToolName:  request.CanonicalToolName,
		ToolUseID:          request.ToolUseID,
		Input:              request.Input,
		Message:            request.Message,
		SessionID:          sessionID,
		ThreadID:           threadID,
		AgentID:            agentID,
		PlanApproval:       request.PlanApproval,
		Presentation:       clonePermissionPresentationForAppserver(request.Presentation),
		DecisionConstraint: request.DecisionConstraint,
	}
}

func clonePermissionPresentationForAppserver(value *engine.PermissionPresentation) *engine.PermissionPresentation {
	if value == nil {
		return nil
	}
	copy := *value
	copy.Evidence = append([]engine.PermissionPresentationEvidence(nil), value.Evidence...)
	copy.GrantScopes = append([]engine.PermissionInteractionDecision(nil), value.GrantScopes...)
	return &copy
}

func (s *session) publishSynthetic(eventType, turnID string, data any) {
	timestamp := time.Now().UTC()
	encoded := marshalEventData(data)
	fields, _ := data.(map[string]any)
	rejected := eventType == "turn.finished" && fields["prompt_rejected"] == true
	if _, published := s.events.publishWithAdmission(WireEvent{
		ProtocolVersion: ProtocolVersion,
		Type:            eventType,
		SessionID:       s.id,
		ThreadID:        s.threadID,
		TurnID:          turnID,
		Timestamp:       timestamp,
		Data:            encoded,
	}, rejected); !published {
		return
	}
	if entry, ok := projectSyntheticActivity(eventType, turnID, data, timestamp); ok {
		s.publishActivity(entry)
	}
}

func (s *session) publishEngine(event engine.QueryEvent, fallbackTurnID string) {
	timestamp := event.Timestamp
	if timestamp.IsZero() {
		timestamp = time.Now().UTC()
	}
	sessionID := event.SessionID
	if sessionID == "" {
		sessionID = s.id
	}
	threadID := event.ThreadID
	if threadID == "" {
		threadID = s.threadID
	}
	turnID := event.TurnID
	if turnID == "" {
		turnID = fallbackTurnID
	}
	event.TurnID = turnID
	event.Timestamp = timestamp
	wireType := string(event.Type)
	ownedImmediateCancel := false
	if event.Type == engine.EventTerminal {
		// The command targets the client turn, which may own several
		// engine turns. Preserve the engine ID on the wire.
		ownedImmediateCancel = s.ownsImmediateCancel(fallbackTurnID)
	}
	data := queryEventData(event, ownedImmediateCancel)
	if event.Type == engine.EventPermissionRequest && event.PermissionRequest != nil {
		interaction, ok := s.permissions.interaction(event.PermissionRequest.ToolUseID)
		if !ok {
			return
		}
		wireType = "interaction_requested"
		data = marshalEventData(interaction)
	} else if event.Type == engine.EventPermissionResolved && event.PermissionResolved != nil {
		wireType = "interaction_resolved"
		data = marshalEventData(map[string]string{"request_id": event.PermissionResolved.ToolUseID})
	}
	if _, published := s.events.publish(WireEvent{
		ProtocolVersion: ProtocolVersion,
		Type:            wireType,
		SessionID:       sessionID,
		ThreadID:        threadID,
		TurnID:          turnID,
		AgentID:         event.AgentID,
		Sequence:        event.Sequence,
		Timestamp:       timestamp,
		CausationID:     event.CausationID,
		Data:            data,
	}); !published {
		return
	}
	if entry, ok := projectEngineActivity(event, fallbackTurnID); ok {
		s.publishActivity(entry)
	}
	if event.Type == engine.EventCommandLifecycle &&
		event.CommandLifecycle != nil &&
		event.CommandLifecycle.Phase == engine.CommandLifecycleStarted {
		s.publishCurrentQueuedPrompts()
	}
}

func (s *session) publishActivity(entry ActivityEntry) {
	if s.activity == nil {
		return
	}
	normalized, updated := s.activity.upsertEntry(entry)
	if !updated {
		return
	}
	_, _ = s.events.publish(WireEvent{
		ProtocolVersion: ProtocolVersion,
		Type:            "activity",
		SessionID:       s.id,
		ThreadID:        s.threadID,
		TurnID:          normalized.TurnID,
		Timestamp:       normalized.Timestamp,
		Data:            marshalEventData(normalized),
	})
}

type wireMessage struct {
	MessageID        string            `json:"message_id,omitempty"`
	Role             schema.RoleType   `json:"role"`
	Content          string            `json:"content"`
	Name             string            `json:"name,omitempty"`
	ToolCalls        []schema.ToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string            `json:"tool_call_id,omitempty"`
	ToolName         string            `json:"tool_name,omitempty"`
	ReasoningContent string            `json:"reasoning_content,omitempty"`
}

// Only project canonical message identities. Never expose arbitrary message
// extras or infer identity from equal content.
func projectionUUID(id string) string {
	if len(id) == 36 && uuid.Validate(id) == nil {
		return id
	}
	return ""
}

func projectionMessageID(message *schema.Message) string {
	if message.Role != schema.User && message.Role != schema.Assistant {
		return ""
	}
	id, _ := message.Extra["message_id"].(string)
	return projectionUUID(id)
}

func messageData(message *schema.Message) *wireMessage {
	if message == nil {
		return nil
	}
	return &wireMessage{
		MessageID:        projectionMessageID(message),
		Role:             message.Role,
		Content:          message.Content,
		Name:             message.Name,
		ToolCalls:        message.ToolCalls,
		ToolCallID:       message.ToolCallID,
		ToolName:         message.ToolName,
		ReasoningContent: message.ReasoningContent,
	}
}

func queryEventData(event engine.QueryEvent, ownedImmediateCancel bool) json.RawMessage {
	switch event.Type {
	case engine.EventAssistant:
		message := event.AssistantMessage
		if message == nil {
			message = event.Message
		}
		return marshalEventData(map[string]any{
			"message":             messageData(message),
			"transcript_entry_id": event.TranscriptEntryID,
		})
	case engine.EventStream:
		message := event.StreamEvent
		if message == nil {
			message = event.Message
		}
		return marshalEventData(map[string]any{"message": messageData(message)})
	case engine.EventToolResult:
		message := event.ToolResultMessage
		if message == nil {
			message = event.Message
		}
		return marshalEventData(map[string]any{
			"message":             messageData(message),
			"transcript_entry_id": event.TranscriptEntryID,
		})
	case engine.EventTerminal:
		if event.TerminalInfo == nil {
			return marshalEventData(map[string]any{})
		}
		return marshalEventData(map[string]any{
			"reason":     event.TerminalInfo.Reason,
			"turn_count": event.TerminalInfo.TurnCount,
			"max_turns":  event.TerminalInfo.MaxTurns,
			"error": terminalErrorText(
				event.TerminalInfo.Reason,
				event.TerminalInfo.Err,
				ownedImmediateCancel,
			),
		})
	case engine.EventToolUseSummary:
		return marshalEventData(event.ToolUseSummary)
	case engine.EventCommandLifecycle:
		return marshalEventData(event.CommandLifecycle)
	case engine.EventCommandResult:
		return marshalEventData(event.CommandResult)
	case engine.EventToolProgress:
		return marshalEventData(event.ToolProgress)
	case engine.EventTaskProgress:
		return marshalEventData(event.TaskProgress)
	case engine.EventAgentLifecycle:
		return marshalEventData(event.AgentLifecycle)
	case engine.EventTaskLifecycle:
		return marshalEventData(event.TaskLifecycle)
	case engine.EventWorktreeLifecycle:
		return marshalEventData(event.WorktreeLifecycle)
	case engine.EventHookStatus:
		return marshalEventData(event.HookStatus)
	case engine.EventHookResponse:
		return marshalEventData(event.HookResponse)
	case engine.EventClassifierStatus:
		return marshalEventData(event.ClassifierStatus)
	case engine.EventPlanStateTransition:
		return marshalEventData(event.PlanStateTransition)
	case engine.EventGoalLifecycle:
		if event.GoalLifecycle != nil {
			return marshalEventData(map[string]any{"phase": event.GoalLifecycle.Phase, "goal": projectGoalSnapshot(&event.GoalLifecycle.Goal)})
		}
		return marshalEventData(map[string]any{})
	default:
		if event.Type == engine.EventAttachment && event.AttachmentMessage != nil &&
			event.AttachmentMessage.Extra["attachment_kind"] == "desktop_readback_recovery" {
			return marshalEventData(map[string]any{
				"kind": "desktop_readback_recovery", "transcript_entry_id": event.TranscriptEntryID,
			})
		}
		return marshalEventData(map[string]any{
			"transcript_entry_id": event.TranscriptEntryID,
		})
	}
}

func terminalErrorText(
	reason engine.TerminalReason,
	err error,
	ownedImmediateCancel bool,
) string {
	if err == nil {
		if reason.ThreadStatus() == engine.RuntimeThreadFailed {
			return fmt.Sprintf("execution stopped: %s", reason)
		}
		return ""
	}
	if ownedImmediateCancel && reason.ThreadStatus() == engine.RuntimeThreadAborted && errors.Is(err, context.Canceled) {
		return ""
	}
	return err.Error()
}

func marshalEventData(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err == nil {
		return encoded
	}
	fallback, _ := json.Marshal(map[string]string{"encoding_error": err.Error()})
	return fallback
}

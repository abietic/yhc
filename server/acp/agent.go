// Package acp implements an ACP (Agent Client Protocol) server surface
// that wraps the eino-agent engine for IDE integration.
package acp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/google/uuid"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/provider"
	"github.com/abietic/yhc/engine/queue"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/tools"
)

// Config holds the configuration for the ACP agent.
type Config struct {
	ProviderFlag       string
	ModelFlag          string
	APIKeyFlag         string
	PermissionModeFlag string
	YoloMode           bool
	MaxTurns           int
	CWD                string
}

// Agent implements the acp.Agent interface, bridging ACP protocol
// to the eino-agent engine.
type Agent struct {
	mu       sync.Mutex
	sessions map[acpsdk.SessionId]*Session
	conn     *acpsdk.AgentSideConnection
	config   Config
	callID   atomic.Int64

	// mockModel is used in tests to inject a mock chat model instead of
	// calling the real provider. Only set in test code.
	mockModel model.BaseChatModel
}

// Session holds per-session state for an ACP session.
type Session struct {
	ID       acpsdk.SessionId
	Engine   *engine.QueryEngine
	CancelFn context.CancelFunc
}

// NewAgent creates a new ACP agent with the given configuration.
func NewAgent(cfg Config) (*Agent, error) {
	return &Agent{
		sessions: make(map[acpsdk.SessionId]*Session),
		config:   cfg,
	}, nil
}

// SetConnection stores the ACP connection for sending notifications to the client.
func (a *Agent) SetConnection(conn *acpsdk.AgentSideConnection) {
	a.conn = conn
}

// Initialize handles the ACP initialize handshake.
func (a *Agent) Initialize(ctx context.Context, p acpsdk.InitializeRequest) (acpsdk.InitializeResponse, error) {
	return acpsdk.InitializeResponse{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
		AgentCapabilities: acpsdk.AgentCapabilities{
			LoadSession: false,
		},
	}, nil
}

// Authenticate handles authentication (no-op for local agent).
func (a *Agent) Authenticate(ctx context.Context, p acpsdk.AuthenticateRequest) (acpsdk.AuthenticateResponse, error) {
	return acpsdk.AuthenticateResponse{}, nil
}

// Logout terminates the authenticated session (no-op for local agent).
func (a *Agent) Logout(ctx context.Context, p acpsdk.LogoutRequest) (acpsdk.LogoutResponse, error) {
	return acpsdk.LogoutResponse{}, nil
}

// CloseSession closes an active session and frees its resources.
func (a *Agent) CloseSession(ctx context.Context, p acpsdk.CloseSessionRequest) (acpsdk.CloseSessionResponse, error) {
	a.mu.Lock()
	sess, ok := a.sessions[p.SessionId]
	if ok {
		delete(a.sessions, p.SessionId)
	}
	a.mu.Unlock()

	if ok && sess.CancelFn != nil {
		sess.CancelFn()
	}
	return acpsdk.CloseSessionResponse{}, nil
}

// ResumeSession resumes an existing session (not supported).
func (a *Agent) ResumeSession(ctx context.Context, p acpsdk.ResumeSessionRequest) (acpsdk.ResumeSessionResponse, error) {
	return acpsdk.ResumeSessionResponse{}, fmt.Errorf("session resume not supported")
}

// NewSession creates a new agent session with its own QueryEngine.
func (a *Agent) NewSession(ctx context.Context, p acpsdk.NewSessionRequest) (acpsdk.NewSessionResponse, error) {
	sessionID := acpsdk.SessionId(uuid.New().String())

	eng, err := a.createEngine(sessionID)
	if err != nil {
		return acpsdk.NewSessionResponse{}, fmt.Errorf("failed to create engine: %w", err)
	}

	sess := &Session{
		ID:     sessionID,
		Engine: eng,
	}

	a.mu.Lock()
	a.sessions[sessionID] = sess
	a.mu.Unlock()

	return acpsdk.NewSessionResponse{
		SessionId: sessionID,
	}, nil
}

// Prompt handles an incoming user prompt, driving the query loop and
// streaming results back to the client as SessionUpdate notifications.
func (a *Agent) Prompt(ctx context.Context, p acpsdk.PromptRequest) (acpsdk.PromptResponse, error) {
	a.mu.Lock()
	sess, ok := a.sessions[p.SessionId]
	a.mu.Unlock()
	if !ok {
		return acpsdk.PromptResponse{}, fmt.Errorf("session not found: %s", p.SessionId)
	}

	// Extract text from prompt content blocks
	promptText := extractPromptText(p.Prompt)
	if promptText == "" {
		return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonEndTurn}, nil
	}

	// Create cancellable context for this prompt
	promptCtx, cancel := context.WithCancel(ctx)
	sess.CancelFn = cancel
	defer func() {
		sess.CancelFn = nil
		cancel()
	}()

	// Submit to engine and stream events
	events, _ := sess.Engine.SubmitMessage(promptCtx, promptText)

	var terminalReason engine.TerminalReason
	for evt := range events {
		if evt.Type == engine.EventTerminal && evt.TerminalInfo != nil {
			terminalReason = evt.TerminalInfo.Reason
		}
		if err := a.streamEvent(ctx, p.SessionId, evt); err != nil {
			// Client disconnected or error — stop processing
			break
		}
	}

	// If the prompt context was canceled (via Cancel notification), report as cancelled
	// regardless of what the engine's terminal reason was, since context cancellation
	// causes model errors that mask the real cause.
	if promptCtx.Err() != nil {
		return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonCancelled}, nil
	}

	return acpsdk.PromptResponse{StopReason: mapStopReason(terminalReason)}, nil
}

// Cancel interrupts a running prompt.
func (a *Agent) Cancel(ctx context.Context, p acpsdk.CancelNotification) error {
	a.mu.Lock()
	sess, ok := a.sessions[p.SessionId]
	a.mu.Unlock()
	if !ok {
		return nil
	}
	if sess.CancelFn != nil {
		sess.CancelFn()
	}
	sess.Engine.Interrupt()
	return nil
}

// ListSessions returns all active sessions.
func (a *Agent) ListSessions(ctx context.Context, p acpsdk.ListSessionsRequest) (acpsdk.ListSessionsResponse, error) {
	a.mu.Lock()
	active := make(map[string]struct{}, len(a.sessions))
	for id := range a.sessions {
		active[string(id)] = struct{}{}
	}
	a.mu.Unlock()

	cwd := a.config.CWD
	if p.Cwd != nil && *p.Cwd != "" {
		cwd = *p.Cwd
	}
	listed, err := session.ListSessions(session.ListOptions{
		Dir:           cwd,
		TranscriptDir: filepath.Join(cwd, ".eino-agent", "transcripts"),
	})
	if err != nil {
		return acpsdk.ListSessionsResponse{}, err
	}

	sessions := make([]acpsdk.SessionInfo, 0, len(listed)+len(active))
	seen := make(map[string]struct{}, len(listed)+len(active))
	for _, info := range listed {
		title := info.Summary
		updatedAt := info.LastModified.UTC().Format(time.RFC3339)
		sessionCWD := info.CWD
		if sessionCWD == "" {
			sessionCWD = cwd
		}
		sessions = append(sessions, acpsdk.SessionInfo{
			SessionId: acpsdk.SessionId(info.SessionID),
			Cwd:       sessionCWD,
			Title:     &title,
			UpdatedAt: &updatedAt,
			Meta:      map[string]any{"summary": info.Summary, "gitBranch": info.GitBranch, "tag": info.Tag},
		})
		seen[info.SessionID] = struct{}{}
	}
	for id := range active {
		if _, ok := seen[id]; ok {
			continue
		}
		sessions = append(sessions, acpsdk.SessionInfo{SessionId: acpsdk.SessionId(id), Cwd: cwd})
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		if sessions[i].UpdatedAt == nil {
			return false
		}
		if sessions[j].UpdatedAt == nil {
			return true
		}
		return *sessions[i].UpdatedAt > *sessions[j].UpdatedAt
	})
	return acpsdk.ListSessionsResponse{
		Sessions: sessions,
	}, nil
}

// SetSessionConfigOption handles config changes (no-op for now).
func (a *Agent) SetSessionConfigOption(ctx context.Context, p acpsdk.SetSessionConfigOptionRequest) (acpsdk.SetSessionConfigOptionResponse, error) {
	return acpsdk.SetSessionConfigOptionResponse{}, nil
}

// SetSessionMode handles mode changes (no-op for now).
func (a *Agent) SetSessionMode(ctx context.Context, p acpsdk.SetSessionModeRequest) (acpsdk.SetSessionModeResponse, error) {
	return acpsdk.SetSessionModeResponse{}, nil
}

// --- Internal helpers ---

func (a *Agent) createEngine(sessionID acpsdk.SessionId) (*engine.QueryEngine, error) {
	cwd := a.config.CWD

	appConfig, err := config.LoadEffectiveConfig(cwd)
	if err != nil {
		appConfig = config.DefaultConfig()
	}

	provCfg := provider.Config{
		Provider: provider.Provider(a.config.ProviderFlag),
		Model:    a.config.ModelFlag,
		APIKey:   a.config.APIKeyFlag,
	}
	// Env var fallbacks
	if provCfg.Provider == "" {
		if v := os.Getenv("PROV"); v != "" {
			provCfg.Provider = provider.Provider(v)
		}
	}
	if provCfg.APIKey == "" {
		if v := os.Getenv("PROV_API_KEY"); v != "" {
			provCfg.APIKey = v
		}
	}
	if provCfg.Model == "" {
		if v := os.Getenv("PROV_MODEL"); v != "" {
			provCfg.Model = v
		}
	}
	if provCfg.Model == "" && appConfig.Model != "" {
		provCfg.Model = appConfig.Model
	}

	ctx := context.Background()
	var chatModel model.BaseChatModel
	if a.mockModel != nil {
		chatModel = a.mockModel
	} else {
		var err2 error
		chatModel, err2 = provider.NewChatModel(ctx, provCfg)
		if err2 != nil {
			return nil, fmt.Errorf("model init: %w", err2)
		}
	}

	reg := tools.NewRegistry()
	tools.RegisterDefaults(reg)

	permMode := a.resolvePermissionMode(appConfig)
	maxTurns := a.config.MaxTurns
	if maxTurns == 0 {
		if appConfig.MaxTurns > 0 {
			maxTurns = appConfig.MaxTurns
		} else {
			maxTurns = 50
		}
	}

	systemPrompt := "You are a helpful AI assistant with access to tools. Use the available tools to accomplish tasks. When a tool would help answer a question or complete a task, call it directly rather than describing what you would do."
	if appConfig.CustomSystemPrompt != "" {
		systemPrompt = appConfig.CustomSystemPrompt
	}

	engineCfg := engine.QueryEngineConfig{
		CWD:                cwd,
		CustomSystemPrompt: systemPrompt,
		MaxTurns:           maxTurns,
		ChatModel:          chatModel,
		ToolRegistry:       reg,
		Tools:              reg.List(),
		Model:              provCfg.Model,
		PermissionMode:     permMode,
		HookExecutor:       hooks.NewExecutor(),
		QueueManager:       queue.NewManager(),
	}

	// Wire permission handling
	if permMode.IsBypassMode() {
		engineCfg.CanUseTool = func(_ context.Context, _ string, _ map[string]any, _ *engine.ToolUseContext) (bool, string) {
			return true, ""
		}
	} else {
		// Delegate permission requests to the ACP client
		engineCfg.CanUseTool = a.makeACPCanUseTool(sessionID)
	}

	return engine.NewQueryEngine(engineCfg), nil
}

func (a *Agent) resolvePermissionMode(appConfig *config.Config) permission.Mode {
	if a.config.YoloMode {
		return permission.ModeBypassPermissions
	}
	if a.config.PermissionModeFlag != "" {
		return permission.Mode(a.config.PermissionModeFlag)
	}
	if appConfig != nil && appConfig.PermissionMode != "" {
		return permission.Mode(appConfig.PermissionMode)
	}
	return permission.ModeDefault
}

func (a *Agent) makeACPCanUseTool(sessionID acpsdk.SessionId) func(ctx context.Context, toolName string, input map[string]any, toolCtx *engine.ToolUseContext) (bool, string) {
	return func(ctx context.Context, toolName string, input map[string]any, toolCtx *engine.ToolUseContext) (bool, string) {
		if a.conn == nil {
			return false, "no ACP connection"
		}

		callID := acpsdk.ToolCallId(fmt.Sprintf("call_%d", a.callID.Add(1)))

		resp, err := a.conn.RequestPermission(ctx, acpsdk.RequestPermissionRequest{
			SessionId: sessionID,
			ToolCall: acpsdk.ToolCallUpdate{
				ToolCallId: callID,
				Title:      acpsdk.Ptr(fmt.Sprintf("Execute: %s", toolName)),
			},
			Options: []acpsdk.PermissionOption{
				{Kind: acpsdk.PermissionOptionKindAllowOnce, Name: "Allow", OptionId: "allow"},
				{Kind: acpsdk.PermissionOptionKindRejectOnce, Name: "Reject", OptionId: "reject"},
			},
		})
		if err != nil {
			return false, fmt.Sprintf("permission request failed: %v", err)
		}

		if resp.Outcome.Selected != nil && string(resp.Outcome.Selected.OptionId) == "allow" {
			return true, ""
		}
		return false, "user denied permission"
	}
}

func (a *Agent) streamEvent(ctx context.Context, sessionID acpsdk.SessionId, evt engine.QueryEvent) error {
	if a.conn == nil {
		return nil
	}

	switch evt.Type {
	case engine.EventAssistant:
		text := ""
		var toolCalls []schema.ToolCall
		if evt.AssistantMessage != nil {
			text = evt.AssistantMessage.Content
			toolCalls = evt.AssistantMessage.ToolCalls
		} else if evt.Message != nil {
			text = evt.Message.Content
			toolCalls = evt.Message.ToolCalls
		}
		// Stream tool call start notifications
		if len(toolCalls) > 0 {
			for _, tc := range toolCalls {
				_ = a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
					SessionId: sessionID,
					Update: acpsdk.StartToolCall(
						acpsdk.ToolCallId(tc.ID),
						tc.Function.Name,
					),
				})
			}
		}
		if text != "" {
			return a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
				SessionId: sessionID,
				Update:    acpsdk.UpdateAgentMessageText(text),
			})
		}

	case engine.EventToolResult:
		var toolCallID, content string
		if evt.ToolResultMessage != nil {
			toolCallID = evt.ToolResultMessage.ToolCallID
			content = evt.ToolResultMessage.Content
		} else if evt.Message != nil {
			toolCallID = evt.Message.ToolCallID
			content = evt.Message.Content
		}
		if toolCallID != "" {
			return a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
				SessionId: sessionID,
				Update: acpsdk.UpdateToolCall(
					acpsdk.ToolCallId(toolCallID),
					acpsdk.WithUpdateStatus(acpsdk.ToolCallStatusCompleted),
					acpsdk.WithUpdateContent([]acpsdk.ToolCallContent{
						acpsdk.ToolContent(acpsdk.TextBlock(content)),
					}),
				),
			})
		}

	case engine.EventToolProgress:
		if evt.ToolProgress != nil && evt.ToolProgress.ToolUseID != "" {
			return a.conn.SessionUpdate(ctx, acpsdk.SessionNotification{
				SessionId: sessionID,
				Update: acpsdk.UpdateToolCall(
					acpsdk.ToolCallId(evt.ToolProgress.ToolUseID),
					acpsdk.WithUpdateContent([]acpsdk.ToolCallContent{
						acpsdk.ToolContent(acpsdk.TextBlock(evt.ToolProgress.Content)),
					}),
				),
			})
		}
	}

	return nil
}

// mapStopReason converts engine terminal reasons to ACP stop reasons.
func mapStopReason(reason engine.TerminalReason) acpsdk.StopReason {
	switch reason {
	case engine.TerminalMaxTurns:
		return acpsdk.StopReasonMaxTurnRequests
	case engine.TerminalAbortedStreaming, engine.TerminalAbortedTools:
		return acpsdk.StopReasonCancelled
	default:
		return acpsdk.StopReasonEndTurn
	}
}

func extractPromptText(blocks []acpsdk.ContentBlock) string {
	var parts []string
	for _, block := range blocks {
		if block.Text != nil {
			parts = append(parts, block.Text.Text)
		}
	}
	return joinNonEmpty(parts)
}

func joinNonEmpty(parts []string) string {
	var result string
	for i, p := range parts {
		if p == "" {
			continue
		}
		if i > 0 && result != "" {
			result += "\n"
		}
		result += p
	}
	return result
}

// Ensure Agent satisfies the acp.Agent interface at compile time.
var _ acpsdk.Agent = (*Agent)(nil)

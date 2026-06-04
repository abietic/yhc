package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/budget"
	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/transcript"
	"github.com/abietic/yhc/tools"
)

// QueryEngine owns the query lifecycle and session state for a conversation.
// One QueryEngine per conversation. Each SubmitMessage() starts a new turn.
// Mirrors QueryEngine.ts:184-1177.
type QueryEngine struct {
	config            QueryEngineConfig
	mu                sync.Mutex
	messages          []*schema.Message
	totalUsage        *schema.TokenUsage
	abortController   *AbortController
	toolRegistry      *tools.Registry
	transcript        *transcript.Recorder
	permissionDenials []permission.Denial
	wrappedCanUseTool CanUseToolFn
}

// QueryEngineConfig holds configuration for the QueryEngine.
type QueryEngineConfig struct {
	SessionID          string
	TranscriptDir      string
	CWD                string
	Tools              []*schema.ToolInfo
	ToolRegistry       *tools.Registry
	ChatModel          model.BaseChatModel
	CustomSystemPrompt string
	AppendSystemPrompt string
	Model              string
	FallbackModel      string
	MaxTurns           int
	MaxBudgetUSD       float64
	TaskBudget         *TaskBudget
	TokenBudgetTracker *budget.TokenBudget
	JSONSchema         map[string]any
	Clock              func() time.Time
	CanUseTool         CanUseToolFn
	HookExecutor       *hooks.Executor
}

// NewQueryEngine creates a new QueryEngine.
func NewQueryEngine(config QueryEngineConfig) *QueryEngine {
	clock := config.Clock
	if clock == nil {
		clock = time.Now
	}
	config.Clock = clock
	if config.SessionID == "" {
		config.SessionID = fmt.Sprintf("session-%d", clock().UnixNano())
	}
	if config.TranscriptDir == "" {
		config.TranscriptDir = filepath.Join(config.CWD, ".eino-agent", "transcripts")
	}

	eng := &QueryEngine{
		config:            config,
		messages:          make([]*schema.Message, 0),
		totalUsage:        &schema.TokenUsage{},
		abortController:   newAbortController(),
		toolRegistry:      config.ToolRegistry,
		transcript:        transcript.NewRecorder(config.SessionID, config.TranscriptDir),
		permissionDenials: make([]permission.Denial, 0),
	}
	eng.wrappedCanUseTool = eng.wrapCanUseTool(config.CanUseTool)
	if loaded, err := eng.transcript.Load(); err == nil && len(loaded) > 0 {
		eng.messages = repairLoadedMessages(loaded)
	}
	return eng
}

// SubmitMessage sends a user prompt and returns an event channel.
// This is the primary public API.
func (e *QueryEngine) SubmitMessage(
	ctx context.Context,
	prompt string,
) (<-chan QueryEvent, Terminal) {
	events := make(chan QueryEvent, 32)

	e.mu.Lock()
	baseMessages := append([]*schema.Message(nil), e.messages...)
	turnAbortController := newAbortController()
	e.abortController = turnAbortController
	e.mu.Unlock()

	go func() {
		defer close(events)

		userMsg := &schema.Message{
			Role:    schema.User,
			Content: prompt,
		}
		baseMessages = append(baseMessages, userMsg)
		history := newConversationHistory(baseMessages)

		userContext := promptctx.BuildUserContext(e.config.CWD, e.config.Clock())
		systemContext := promptctx.BuildSystemContext(ctx, e.config.CWD)
		systemPrompt := &schema.Message{
			Role: schema.System,
			Content: promptctx.ComposeBaseSystemPrompt(
				e.config.CustomSystemPrompt,
				e.config.AppendSystemPrompt,
			),
		}

		toolCtx := &ToolUseContext{
			SessionID: e.config.SessionID,
			Options: &ToolUseOptions{
				Tools:              e.config.Tools,
				MainLoopModel:      e.config.Model,
				AppendSystemPrompt: e.config.AppendSystemPrompt,
				MaxBudgetUSD: func(v float64) *float64 {
					if v <= 0 {
						return nil
					}
					return &v
				}(e.config.MaxBudgetUSD),
			},
			AbortController: turnAbortController,
			Messages:        baseMessages,
		}

		_ = e.transcript.Record([]*schema.Message{userMsg}, false)

		e.resetPermissionDenials()

		maxTurns := e.config.MaxTurns
		params := QueryParams{
			Messages:           baseMessages,
			SystemPrompt:       systemPrompt,
			SessionID:          e.config.SessionID,
			UserContext:        userContext,
			SystemContext:      systemContext,
			CanUseTool:         e.wrappedCanUseTool,
			ToolUseContext:     toolCtx,
			FallbackModel:      e.config.FallbackModel,
			QuerySource:        QuerySourceSDK,
			MaxTurns:           &maxTurns,
			TaskBudget:         e.config.TaskBudget,
			TokenBudgetTracker: e.config.TokenBudgetTracker,
			ChatModel:          e.config.ChatModel,
			ToolRegistry:       e.toolRegistry,
			ToolExecutor:       e.toolExecutor,
			HookExecutor:       e.config.HookExecutor,
		}

		compactBoundaryCheckpointPending := false
		terminal := Query(ctx, params, func(evt QueryEvent) {
			if compactBoundaryCheckpointPending && evt.Type != EventCompactBoundary {
				checkpointMessages := history.Messages()
				_ = e.transcript.Replace(checkpointMessages)
				_ = e.transcript.Flush()
				compactBoundaryCheckpointPending = false
			}

			history.Observe(evt)
			if evt.Type == EventCompactBoundary {
				compactBoundaryCheckpointPending = true
			} else if shouldCheckpointTranscript(evt) {
				checkpointMessages := history.Messages()
				_ = e.transcript.Replace(checkpointMessages)
				_ = e.transcript.Flush()
			}
			select {
			case events <- evt:
			case <-ctx.Done():
			}
		})

		finalMessages := history.Messages()
		_ = e.transcript.Replace(finalMessages)
		_ = e.transcript.Flush()

		e.mu.Lock()
		e.messages = finalMessages
		e.mu.Unlock()

		_ = terminal
	}()

	return events, Terminal{}
}

func (e *QueryEngine) toolExecutor(ctx context.Context, toolName string, jsonInput string) (string, error) {
	if e.toolRegistry == nil {
		return "tool registry not configured", nil
	}
	impl, ok := e.toolRegistry.Get(toolName)
	if !ok {
		return "tool not found: " + toolName, nil
	}
	if impl.Execute == nil {
		return "tool has no execute function: " + toolName, nil
	}
	return impl.Execute(jsonInput)
}

// Interrupt aborts the current turn.
func (e *QueryEngine) Interrupt() {
	e.mu.Lock()
	abortController := e.abortController
	e.mu.Unlock()
	if abortController != nil {
		abortController.Abort()
	}
}

func newAbortController() *AbortController {
	ctx, cancel := context.WithCancel(context.Background())
	return &AbortController{Ctx: ctx, Cancel: cancel}
}

func shouldCheckpointTranscript(evt QueryEvent) bool {
	switch evt.Type {
	case EventToolResult, EventUserInterruption:
		return true
	case EventAttachment:
		return evt.AttachmentMessage != nil
	case EventMaxTurnsReached:
		return evt.MaxTurnsInfo != nil
	case EventAssistant:
		return evt.AssistantMessage != nil
	default:
		return false
	}
}

// GetMessages returns the full conversation history.
func (e *QueryEngine) GetMessages() []*schema.Message {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.messages) == 0 {
		return make([]*schema.Message, 0)
	}
	return append(make([]*schema.Message, 0, len(e.messages)), e.messages...)
}

// GetPermissionDenials returns the permission denials recorded for the current/last turn.
func (e *QueryEngine) GetPermissionDenials() []permission.Denial {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.permissionDenials) == 0 {
		return make([]permission.Denial, 0)
	}
	out := make([]permission.Denial, 0, len(e.permissionDenials))
	for _, denial := range e.permissionDenials {
		out = append(out, permission.Denial{
			ToolName:  denial.ToolName,
			ToolUseID: denial.ToolUseID,
			Input:     cloneInputMap(denial.Input),
		})
	}
	return out
}

func (e *QueryEngine) resetPermissionDenials() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.permissionDenials = e.permissionDenials[:0]
}

func (e *QueryEngine) wrapCanUseTool(inner CanUseToolFn) CanUseToolFn {
	if inner == nil {
		return nil
	}
	return func(ctx context.Context, toolName string, input map[string]any, toolCtx *ToolUseContext) (bool, string) {
		allowed, reason := inner(ctx, toolName, input, toolCtx)
		if !allowed {
			e.mu.Lock()
			e.permissionDenials = append(e.permissionDenials, permission.Denial{
				ToolName:  sdkCompatToolName(toolName),
				ToolUseID: currentToolUseID(ctx),
				Input:     cloneInputMap(input),
			})
			e.mu.Unlock()
		}
		return allowed, reason
	}
}

func sdkCompatToolName(name string) string {
	if strings.EqualFold(strings.TrimSpace(name), "Agent") {
		return "Task"
	}
	return name
}

type toolUseIDContextKey struct{}

func withToolUseID(ctx context.Context, toolUseID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, toolUseIDContextKey{}, toolUseID)
}

func currentToolUseID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(toolUseIDContextKey{}).(string); ok {
		return v
	}
	return ""
}

type conversationHistory struct {
	messages         []*schema.Message
	pendingAssistant *schema.Message
}

func newConversationHistory(base []*schema.Message) *conversationHistory {
	copied := append([]*schema.Message(nil), base...)
	return &conversationHistory{messages: copied}
}

func (h *conversationHistory) Observe(evt QueryEvent) {
	switch evt.Type {
	case EventAssistant:
		if evt.AssistantMessage != nil {
			h.flushPendingAssistant()
			h.messages = append(h.messages, evt.AssistantMessage)
			return
		}
		if evt.Message != nil {
			if evt.Message.Role == schema.Tool {
				h.flushPendingAssistant()
				h.messages = append(h.messages, evt.Message)
				return
			}
			if h.pendingAssistant == nil {
				h.pendingAssistant = &schema.Message{Role: schema.Assistant}
			}
			mergeAssistantChunk(h.pendingAssistant, evt.Message)
		}
	case EventToolResult:
		h.flushPendingAssistant()
		if evt.ToolResultMessage != nil {
			h.messages = append(h.messages, evt.ToolResultMessage)
		} else if evt.Message != nil {
			h.messages = append(h.messages, evt.Message)
		}
	case EventAttachment:
		h.flushPendingAssistant()
		if evt.AttachmentMessage != nil {
			h.messages = append(h.messages, evt.AttachmentMessage)
		}
	case EventCompactBoundary:
		h.flushPendingAssistant()
		if evt.CompactBoundaryMessage != nil {
			if isCompactBoundaryStart(evt.CompactBoundaryMessage) {
				h.messages = []*schema.Message{evt.CompactBoundaryMessage}
				return
			}
			h.messages = append(h.messages, evt.CompactBoundaryMessage)
		}
	case EventMaxTurnsReached:
		h.flushPendingAssistant()
		if msg := newMaxTurnsAttachmentMessage(evt.MaxTurnsInfo); msg != nil {
			h.messages = append(h.messages, msg)
		}
	case EventStreamRequestStart:
		h.flushPendingAssistant()
	case EventTombstone:
		h.pendingAssistant = nil
	case EventUserInterruption:
		h.pendingAssistant = nil
	}
}

func newMaxTurnsAttachmentMessage(info *MaxTurnsInfo) *schema.Message {
	if info == nil {
		return nil
	}
	return &schema.Message{
		Role:    schema.User,
		Content: fmt.Sprintf("Reached maximum number of turns (%d)", info.MaxTurns),
		Extra: map[string]any{
			"is_meta":         true,
			"attachment_kind": "max_turns_reached",
			"max_turns":       info.MaxTurns,
			"turn_count":      info.TurnCount,
		},
	}
}

func (h *conversationHistory) Messages() []*schema.Message {
	h.flushPendingAssistant()
	return append([]*schema.Message(nil), h.messages...)
}

func (h *conversationHistory) flushPendingAssistant() {
	if h.pendingAssistant == nil {
		return
	}
	if h.pendingAssistant.Content != "" || h.pendingAssistant.ReasoningContent != "" || len(h.pendingAssistant.AssistantGenMultiContent) > 0 || len(h.pendingAssistant.ToolCalls) > 0 {
		h.messages = append(h.messages, h.pendingAssistant)
	}
	h.pendingAssistant = nil
}

func isCompactBoundaryStart(msg *schema.Message) bool {
	if msg == nil || msg.Role != schema.System || msg.Extra == nil {
		return false
	}
	subtype, _ := msg.Extra["subtype"].(string)
	return subtype == "compact_boundary"
}

func mergeAssistantChunk(dst *schema.Message, chunk *schema.Message) {
	if dst == nil || chunk == nil {
		return
	}
	if chunk.Role != "" {
		dst.Role = chunk.Role
	}
	if chunk.Content != "" {
		dst.Content += chunk.Content
	}
	if chunk.ReasoningContent != "" {
		dst.ReasoningContent += chunk.ReasoningContent
	}
	if len(chunk.AssistantGenMultiContent) > 0 {
		dst.AssistantGenMultiContent = append(dst.AssistantGenMultiContent, chunk.AssistantGenMultiContent...)
	}
	for _, tc := range chunk.ToolCalls {
		mergeAssistantToolCall(dst, tc)
	}
}

func mergeAssistantToolCall(dst *schema.Message, incoming schema.ToolCall) {
	key := assistantToolCallKey(incoming)
	if key == "" {
		return
	}
	for i := range dst.ToolCalls {
		if assistantToolCallKey(dst.ToolCalls[i]) != key {
			continue
		}
		if incoming.ID != "" {
			dst.ToolCalls[i].ID = incoming.ID
		}
		if incoming.Type != "" {
			dst.ToolCalls[i].Type = incoming.Type
		}
		if incoming.Function.Name != "" {
			dst.ToolCalls[i].Function.Name = incoming.Function.Name
		}
		if incoming.Function.Arguments != "" && incoming.Function.Arguments != "{}" {
			dst.ToolCalls[i].Function.Arguments = incoming.Function.Arguments
		} else if dst.ToolCalls[i].Function.Arguments == "" {
			dst.ToolCalls[i].Function.Arguments = incoming.Function.Arguments
		}
		if dst.ToolCalls[i].ID == "" {
			dst.ToolCalls[i].ID = dst.ToolCalls[i].Function.Name
		}
		if dst.ToolCalls[i].Type == "" {
			dst.ToolCalls[i].Type = "function"
		}
		if dst.ToolCalls[i].Function.Arguments == "" {
			dst.ToolCalls[i].Function.Arguments = "{}"
		}
		return
	}
	if incoming.ID == "" {
		incoming.ID = incoming.Function.Name
	}
	if incoming.Type == "" {
		incoming.Type = "function"
	}
	if incoming.Function.Arguments == "" {
		incoming.Function.Arguments = "{}"
	}
	dst.ToolCalls = append(dst.ToolCalls, incoming)
}

func assistantToolCallKey(tc schema.ToolCall) string {
	if tc.ID != "" {
		return tc.ID
	}
	if tc.Function.Name != "" {
		return "name:" + tc.Function.Name
	}
	return ""
}

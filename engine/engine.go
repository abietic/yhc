package engine

import (
	"context"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/tools"
)

// QueryEngine owns the query lifecycle and session state for a conversation.
// One QueryEngine per conversation. Each SubmitMessage() starts a new turn.
// Mirrors QueryEngine.ts:184-1177.
type QueryEngine struct {
	config          QueryEngineConfig
	messages        []*schema.Message
	totalUsage      *schema.TokenUsage
	abortController *AbortController
	toolRegistry    *tools.Registry
}

// QueryEngineConfig holds configuration for the QueryEngine.
type QueryEngineConfig struct {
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
	JSONSchema         map[string]any
}

// NewQueryEngine creates a new QueryEngine.
func NewQueryEngine(config QueryEngineConfig) *QueryEngine {
	ctx, cancel := context.WithCancel(context.Background())
	return &QueryEngine{
		config:          config,
		messages:        make([]*schema.Message, 0),
		totalUsage:      &schema.TokenUsage{},
		abortController: &AbortController{Ctx: ctx, Cancel: cancel},
		toolRegistry:    config.ToolRegistry,
	}
}

// SubmitMessage sends a user prompt and returns an event channel.
// This is the primary public API.
func (e *QueryEngine) SubmitMessage(
	ctx context.Context,
	prompt string,
) (<-chan QueryEvent, Terminal) {
	events := make(chan QueryEvent, 32)

	go func() {
		defer close(events)

		// Build user message
		userMsg := &schema.Message{
			Role:    schema.User,
			Content: prompt,
		}
		e.messages = append(e.messages, userMsg)

		// Build system prompt from config
		systemPrompt := &schema.Message{
			Role:    schema.System,
			Content: e.config.CustomSystemPrompt,
		}

		// Build tool use context
		toolCtx := &ToolUseContext{
			Options: &ToolUseOptions{
				Tools:         e.config.Tools,
				MainLoopModel: e.config.Model,
			},
			AbortController: e.abortController,
			Messages:        e.messages,
		}

		maxTurns := e.config.MaxTurns
		params := QueryParams{
			Messages:       e.messages,
			SystemPrompt:   systemPrompt,
			ToolUseContext: toolCtx,
			FallbackModel:  e.config.FallbackModel,
			QuerySource:    QuerySourceSDK,
			MaxTurns:       &maxTurns,
			TaskBudget:     e.config.TaskBudget,
			ChatModel:      e.config.ChatModel,
			ToolExecutor:   e.toolExecutor,
		}

		terminal := Query(ctx, params, func(evt QueryEvent) {
			// Track messages on yield
			switch evt.Type {
			case EventAssistant:
				if evt.AssistantMessage != nil {
					e.messages = append(e.messages, evt.AssistantMessage)
				} else if evt.Message != nil {
					e.messages = append(e.messages, evt.Message)
				}
			case EventToolResult:
				if evt.ToolResultMessage != nil {
					e.messages = append(e.messages, evt.ToolResultMessage)
				} else if evt.Message != nil {
					e.messages = append(e.messages, evt.Message)
				}
			}
			select {
			case events <- evt:
			case <-ctx.Done():
			}
		})

		_ = terminal
	}()

	return events, Terminal{}
}

func (e *QueryEngine) toolExecutor(ctx context.Context, toolName string, jsonInput string) (string, error) {
	if e.toolRegistry == nil {
		return "", nil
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
	e.abortController.Abort()
}

// GetMessages returns the full conversation history.
func (e *QueryEngine) GetMessages() []*schema.Message {
	return e.messages
}

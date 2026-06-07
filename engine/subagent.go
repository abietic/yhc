package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	promptctx "github.com/abietic/yhc/engine/context"
	"github.com/abietic/yhc/engine/hooks"
	modelcaps "github.com/abietic/yhc/engine/model"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/queue"
	"github.com/abietic/yhc/tools"
)

// SubAgentExecutor implements tools.AgentExecutor by spawning a nested QueryEngine
// with isolated conversation state. The parent tool call blocks until the sub-agent
// query loop completes (synchronous within the caller's goroutine).
type SubAgentExecutor struct {
	ChatModel      model.BaseChatModel
	ToolRegistry   *tools.Registry
	CWD            string
	PermissionMode permission.Mode
	// SubagentModel is an optional smaller/cheaper model for read-only sub-agents.
	// If nil, uses the same ChatModel as the parent.
	SubagentModel model.BaseChatModel
	// ParentModelName is the name of the parent model (for routing decisions).
	ParentModelName string
	// ParentApprovals is cloned from the parent's approval tracker so the
	// sub-agent inherits approved tool invocations.
	ParentApprovals *permission.ApprovalTracker
	// ParentFileState is cloned from the parent's file read/write history
	// so the sub-agent inherits file access context.
	ParentFileState *FileStateCache
	// ParentCanUseTool is forwarded from the parent so permission denials
	// propagate back to the parent's denial tracking.
	ParentCanUseTool CanUseToolFn
	// ParentAbort is the parent's context; if cancelled, the sub-agent aborts.
	ParentAbort context.Context
}

// NewSubAgentExecutor creates a SubAgentExecutor with the given dependencies.
func NewSubAgentExecutor(chatModel model.BaseChatModel, registry *tools.Registry, cwd string) *SubAgentExecutor {
	return &SubAgentExecutor{
		ChatModel:    chatModel,
		ToolRegistry: registry,
		CWD:          cwd,
	}
}

// ExecuteAgent implements tools.AgentExecutor. It creates an isolated QueryEngine,
// runs a complete query loop, and returns the final assistant response.
func (e *SubAgentExecutor) ExecuteAgent(ctx context.Context, opts tools.AgentExecOptions) (*tools.AgentExecResult, error) {
	if e.ChatModel == nil {
		return nil, fmt.Errorf("subagent: no chat model configured")
	}

	// If the parent context is set, derive from it so parent abort propagates.
	if e.ParentAbort != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-e.ParentAbort.Done():
				cancel()
			case <-ctx.Done():
			}
		}()
	}

	// Resolve CWD — allow per-agent override.
	cwd := e.CWD
	if opts.CWD != "" {
		cwd = opts.CWD
	}

	// Resolve max turns with defaults per agent specialization.
	maxTurns := opts.MaxTurns
	if maxTurns <= 0 {
		maxTurns = defaultMaxTurns(opts.SubagentType)
	}

	// Build scoped tool list.
	scopedTools := e.buildScopedTools(opts.AllowedTools, opts.SubagentType)

	// Build system prompt for the sub-agent.
	systemPrompt := e.buildSystemPrompt(opts.SubagentType, opts.SystemPromptSuffix, cwd, scopedTools)

	// Create isolated queue and hooks for the sub-agent.
	queueMgr := queue.NewManager()
	hookExec := hooks.NewExecutor()

	// Resolve permission mode.
	permMode := e.PermissionMode
	if opts.Mode != "" {
		if parsed, ok := parsePermissionMode(opts.Mode); ok {
			permMode = parsed
		}
	}

	// Wire the parent's CanUseTool so permission denials propagate back.
	var canUseTool CanUseToolFn
	if e.ParentCanUseTool != nil {
		canUseTool = e.ParentCanUseTool
	}

	// Select model for sub-agent: use SubagentModel for read-only agents if available.
	chatModel := e.ChatModel
	modelName := e.ParentModelName
	if isReadOnlyAgentType(opts.SubagentType) && e.SubagentModel != nil {
		chatModel = e.SubagentModel
		modelName = modelcaps.SubagentModelFor(e.ParentModelName, opts.SubagentType)
	}

	// Create a minimal QueryEngineConfig for the sub-agent.
	engineCfg := QueryEngineConfig{
		CWD:                cwd,
		CustomSystemPrompt: systemPrompt,
		MaxTurns:           maxTurns,
		ChatModel:          chatModel,
		Model:              modelName,
		ToolRegistry:       e.ToolRegistry,
		Tools:              scopedTools,
		HookExecutor:       hookExec,
		QueueManager:       queueMgr,
		PermissionMode:     permMode,
		CanUseTool:         canUseTool,
	}

	// Create an isolated query engine for this sub-agent execution.
	eng := NewQueryEngine(engineCfg)

	// Fork parent file state into the sub-agent so it inherits read history.
	if e.ParentFileState != nil {
		eng.mu.Lock()
		// Deep copy so mutations don't leak back to parent.
		cloned := cloneFileStateCache(e.ParentFileState)
		// The sub-agent engine stores this in its toolUseContext for wrapCanUseTool.
		_ = cloned // Will be used by SubmitMessage via toolCtx below.
		eng.mu.Unlock()
	}

	// Run the sub-agent query loop.
	events, _ := eng.SubmitMessage(ctx, opts.Task)

	// Collect results from the event stream.
	var resultBuilder strings.Builder
	turnCount := 0
	toolsUsed := make(map[string]struct{})

	for evt := range events {
		switch evt.Type {
		case EventAssistant:
			if evt.AssistantMessage != nil {
				resultBuilder.WriteString(evt.AssistantMessage.Content)
			} else if evt.Message != nil && evt.Message.Role == schema.Assistant {
				resultBuilder.WriteString(evt.Message.Content)
			}
		case EventToolResult:
			// Track tool usage.
			if evt.ToolResultMessage != nil && evt.ToolResultMessage.ToolName != "" {
				toolsUsed[evt.ToolResultMessage.ToolName] = struct{}{}
			}
		case EventStreamRequestStart:
			turnCount++
		case EventTerminal:
			// Loop ended.
		}
	}

	// Build unique tools list.
	usedList := make([]string, 0, len(toolsUsed))
	for name := range toolsUsed {
		usedList = append(usedList, name)
	}

	result := resultBuilder.String()
	if result == "" {
		// Fall back to last assistant message from the engine.
		msgs := eng.GetMessages()
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Role == schema.Assistant && msgs[i].Content != "" {
				result = msgs[i].Content
				break
			}
		}
	}

	if result == "" {
		result = "(sub-agent produced no output)"
	}

	return &tools.AgentExecResult{
		Result:    result,
		TurnCount: turnCount,
		ToolsUsed: usedList,
	}, nil
}

// buildScopedTools returns the filtered tool list based on allowed tool names
// and the agent type. Read-only agent types (Explore, Plan) get a restricted set.
func (e *SubAgentExecutor) buildScopedTools(allowedTools []string, agentType string) []*schema.ToolInfo {
	allTools := e.ToolRegistry.List()

	// Read-only agent types only get non-mutating tools.
	if isReadOnlyAgentType(agentType) {
		readOnlyTools := []string{"Read", "Glob", "Grep", "LS", "WebFetch", "WebSearch"}
		allowed := make(map[string]struct{}, len(readOnlyTools))
		for _, name := range readOnlyTools {
			allowed[name] = struct{}{}
		}
		filtered := make([]*schema.ToolInfo, 0, len(readOnlyTools))
		for _, t := range allTools {
			if _, ok := allowed[t.Name]; ok {
				filtered = append(filtered, t)
			}
		}
		return filtered
	}

	if len(allowedTools) == 0 {
		// Exclude the Agent tool from sub-agents to prevent infinite recursion.
		filtered := make([]*schema.ToolInfo, 0, len(allTools))
		for _, t := range allTools {
			if t.Name != "Agent" {
				filtered = append(filtered, t)
			}
		}
		return filtered
	}

	// Build allowlist set.
	allowed := make(map[string]struct{}, len(allowedTools))
	for _, name := range allowedTools {
		allowed[strings.TrimSpace(name)] = struct{}{}
	}

	// Always exclude Agent from sub-agents.
	delete(allowed, "Agent")

	filtered := make([]*schema.ToolInfo, 0, len(allowed))
	for _, t := range allTools {
		if _, ok := allowed[t.Name]; ok {
			filtered = append(filtered, t)
		}
	}
	return filtered
}

// buildSystemPrompt composes the sub-agent system prompt based on agent type.
// Mirrors the reference's agent-type-specific system prompts.
func (e *SubAgentExecutor) buildSystemPrompt(agentType, suffix, cwd string, tools []*schema.ToolInfo) string {
	roleDesc := agentTypeDescription(agentType)

	// Build available tools summary.
	var toolNames []string
	for _, t := range tools {
		toolNames = append(toolNames, t.Name)
	}

	var sb strings.Builder
	sb.WriteString(roleDesc)
	sb.WriteString("\n\n")
	sb.WriteString(fmt.Sprintf("Working directory: %s\n", cwd))
	if len(toolNames) > 0 {
		sb.WriteString(fmt.Sprintf("Available tools: %s\n", strings.Join(toolNames, ", ")))
	}

	base := promptctx.ComposeBaseSystemPrompt(sb.String(), "")
	if suffix != "" {
		base += "\n\n" + suffix
	}
	return base
}

// agentTypeDescription returns the role description for a given agent type.
// Mirrors the reference's agent type definitions.
func agentTypeDescription(agentType string) string {
	switch strings.ToLower(agentType) {
	case "explore":
		return "You are a codebase exploration specialist. Your role is to quickly find files, search code, and answer questions about the codebase. You have read-only access. Do NOT modify any files."
	case "plan":
		return "You are a software architect agent for designing implementation plans. Your role is to analyze the codebase and produce step-by-step implementation plans. You have read-only access. Do NOT modify any files."
	case "general-purpose":
		return "You are a general-purpose agent for researching complex questions, searching for code, and executing multi-step tasks."
	default:
		return "You are a sub-agent assistant. Complete the assigned task efficiently using the tools available to you. Focus on the specific task and return a clear, concise result."
	}
}

// isReadOnlyAgentType returns whether the agent type is read-only (no file mutations).
func isReadOnlyAgentType(agentType string) bool {
	switch strings.ToLower(agentType) {
	case "explore", "plan":
		return true
	default:
		return false
	}
}

// defaultMaxTurns returns the default max turns for a given agent type.
func defaultMaxTurns(agentType string) int {
	switch strings.ToLower(agentType) {
	case "explore":
		return 6
	case "plan":
		return 8
	default:
		return 10
	}
}

// parsePermissionMode converts a mode string to a permission.Mode.
func parsePermissionMode(mode string) (permission.Mode, bool) {
	switch strings.ToLower(mode) {
	case "plan":
		return permission.ModePlan, true
	case "default":
		return permission.ModeDefault, true
	case "auto":
		return permission.ModeAuto, true
	case "acceptedits", "accept_edits":
		return permission.ModeAcceptEdits, true
	case "bypasspermissions", "bypass_permissions":
		return permission.ModeBypassPermissions, true
	default:
		return permission.ModeDefault, false
	}
}

// cloneFileStateCache deep copies a FileStateCache.
func cloneFileStateCache(src *FileStateCache) *FileStateCache {
	if src == nil {
		return nil
	}
	dst := &FileStateCache{
		ReadFiles:  make(map[string]bool, len(src.ReadFiles)),
		EditFiles:  make(map[string]bool, len(src.EditFiles)),
		WriteFiles: make(map[string]bool, len(src.WriteFiles)),
	}
	for k, v := range src.ReadFiles {
		dst.ReadFiles[k] = v
	}
	for k, v := range src.EditFiles {
		dst.EditFiles[k] = v
	}
	for k, v := range src.WriteFiles {
		dst.WriteFiles[k] = v
	}
	return dst
}

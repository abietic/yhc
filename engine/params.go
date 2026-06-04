package engine

import (
	"context"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/budget"
	"github.com/abietic/yhc/engine/execution"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/tools"
)

// QuerySource identifies the origin of the query (main thread, agent, compact, etc.).
type QuerySource string

const (
	QuerySourceMain    QuerySource = "repl_main_thread"
	QuerySourceSDK     QuerySource = "sdk"
	QuerySourceAgent   QuerySource = "agent"
	QuerySourceCompact QuerySource = "compact"
)

// CanUseToolFn checks whether a tool may be used.
type CanUseToolFn func(
	ctx context.Context,
	toolName string,
	input map[string]any,
	toolCtx *ToolUseContext,
) (allowed bool, reason string)

// TaskBudget tracks the API task_budget across compaction boundaries.
type TaskBudget struct {
	Total     int
	Remaining int
}

// QueryDeps holds injectable dependencies.
type QueryDeps struct {
	UUID      func() string
	CallModel func(
		ctx context.Context,
		chatModel model.BaseChatModel,
		messages []*schema.Message,
		systemPrompt *schema.Message,
		tools []*schema.ToolInfo,
		opts execution.CallModelOptions,
	) (*execution.CallModelResult, error)
}

// ToolExecutor executes a tool by name with the given JSON input and returns the result.
type ToolExecutor func(ctx context.Context, toolName string, jsonInput string) (string, error)

// QueryParams holds immutable parameters for a single query() call.
// Mirrors query.ts:181-199.
type QueryParams struct {
	Messages                []*schema.Message
	SystemPrompt            *schema.Message
	SessionID               string
	UserContext             map[string]string
	SystemContext           map[string]string
	CanUseTool              CanUseToolFn
	ToolUseContext          *ToolUseContext
	FallbackModel           string
	QuerySource             QuerySource
	MaxOutputTokensOverride *int
	MaxTurns                *int
	SkipCacheWrite          bool
	TaskBudget              *TaskBudget
	TokenBudgetTracker      *budget.TokenBudget
	Deps                    *QueryDeps
	ChatModel               model.BaseChatModel
	ToolRegistry            *tools.Registry
	ToolExecutor            ToolExecutor
	HookExecutor            *hooks.Executor
}

// ToolUseContext carries tool execution context through the loop.
type ToolUseContext struct {
	AgentID                 string
	SessionID               string
	Options                 *ToolUseOptions
	AbortController         *AbortController
	ReadFileState           *FileStateCache
	ContentReplacementState *ContentReplacementState
	Messages                []*schema.Message
	QueryTracking           *QueryTracking
}

// ToolUseOptions holds tool-related configuration.
type ToolUseOptions struct {
	Tools                   []*schema.ToolInfo
	MainLoopModel           string
	ThinkingConfig          *ThinkingConfig
	ToolChoice              string
	ForcedToolName          string
	IsNonInteractiveSession bool
	AgentDefinitions        *AgentDefinitions
	AppendSystemPrompt      string
	RefreshTools            func() []*schema.ToolInfo
	MaxBudgetUSD            *float64
}

// QueryTracking tracks the chain of nested agent calls.
type QueryTracking struct {
	ChainID string
	Depth   int
}

// CacheSafeParams holds parameters needed for compaction that are safe to cache.
type CacheSafeParams struct {
	SystemPrompt        *schema.Message
	UserContext         map[string]string
	SystemContext       map[string]string
	ToolUseContext      *ToolUseContext
	ForkContextMessages []*schema.Message
}

// ThinkingConfig controls model thinking behavior.
type ThinkingConfig struct {
	Type string // "adaptive", "enabled", "disabled"
}

// AgentDefinitions holds agent definitions available to the query.
type AgentDefinitions struct {
	ActiveAgents      []AgentDefinition
	AllAgents         []AgentDefinition
	AllowedAgentTypes []string
}

// AgentDefinition describes an available sub-agent.
type AgentDefinition struct {
	Name        string
	Description string
	AgentType   string
	MaxTurns    int
	Model       string
}

// AbortController manages cancellation.
type AbortController struct {
	Ctx    context.Context
	Cancel context.CancelFunc
	Reason string
}

func (a *AbortController) Abort() {
	a.Reason = "user_abort"
	a.Cancel()
}

func (a *AbortController) Aborted() bool {
	return a.Ctx.Err() != nil
}

// FileStateCache tracks which files the model has seen/edited.
type FileStateCache struct {
	ReadFiles  map[string]bool
	EditFiles  map[string]bool
	WriteFiles map[string]bool
}

// ContentReplacementState tracks tool result budget replacements.
type ContentReplacementState struct {
	Records []ContentReplacementRecord
}

// ContentReplacementRecord records a single tool result replacement.
type ContentReplacementRecord struct {
	ToolUseID    string
	Replaced     bool
	Replacements int
}

// ToolUseSummaryPromise wraps an async tool-use summary generation.
type ToolUseSummaryPromise struct {
	Settled    bool
	Summary    string
	ToolUseIDs []string
}

// CallModelOptions holds parameters for the model call.
type CallModelOptions struct {
	SystemPrompt     *schema.Message
	UserContext      map[string]string
	ThinkingConfig   *ThinkingConfig
	Tools            []*schema.ToolInfo
	Signal           context.Context
	Model            string
	FastMode         bool
	ToolChoice       string
	ForcedToolName   string
	IsNonInteractive bool
	FallbackModel    string
	QuerySource      QuerySource
	Agents           []AgentDefinition
	MaxOutputTokens  *int
	AgentID          string
	TaskBudget       *TaskBudget
	QueryTracking    *QueryTracking
	EffortValue      string
	AdvisorModel     string
	SkipCacheWrite   bool
}

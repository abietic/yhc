package tools

import (
	"context"
	"sort"

	"github.com/cloudwego/eino/schema"
)

// Registry maps tool names to their implementations and preserves registration order.
type Registry struct {
	tools map[string]ToolImpl
	order []string
}

// ToolImpl pairs a tool's schema with its execution function and runtime metadata.
type ToolImpl struct {
	Info              *schema.ToolInfo
	Execute           func(input string) (string, error)
	ExecuteCtx        func(ctx context.Context, input string) (string, error) // optional, takes precedence when set
	IsConcurrencySafe func(input map[string]any) bool
	SkipResultBudget  bool     // if true, results from this tool are never truncated
	Aliases           []string // alternative names this tool can be looked up by
}

// NewRegistry creates an empty tool registry.
func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]ToolImpl)}
}

// Register adds a tool implementation to the registry.
func (r *Registry) Register(impl ToolImpl) {
	if r == nil || impl.Info == nil || impl.Info.Name == "" {
		return
	}
	if _, exists := r.tools[impl.Info.Name]; !exists {
		r.order = append(r.order, impl.Info.Name)
	}
	r.tools[impl.Info.Name] = impl
	// Register aliases pointing to the same tool.
	for _, alias := range impl.Aliases {
		if alias != "" && alias != impl.Info.Name {
			r.tools[alias] = impl
		}
	}
}

// Get returns a tool implementation by name.
func (r *Registry) Get(name string) (ToolImpl, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// RegisterDefaults registers all built-in tools on the registry.
func RegisterDefaults(r *Registry) {
	for _, impl := range []ToolImpl{
		AgentTool(),
		TaskOutputTool(),
		BashTool(),
		GrepTool(),
		GlobTool(),
		ReadTool(),
		EditTool(),
		WriteTool(),
		WebFetchTool(),
		WebSearchTool(),
		AskUserQuestionTool(),
		TaskStopTool(),
		TaskCreateTool(),
		TaskGetTool(),
		TaskUpdateTool(),
		TaskListTool(),
		TaskTool(),
		EnterPlanModeTool(),
		ExitPlanModeTool(),
		MonitorTool(),
		SleepTool(),
		ToolSearchTool(),
		SkillTool(),
		SendMessageTool(),
		TodoWriteTool(),
		NotebookEditTool(),
		ScheduleCronTool(),
		ScheduleWakeupTool(),
		BashOutputTool(),
		KillShellTool(),
		TeamCreateTool(),
		TeamDeleteTool(),
		LSPTool(),
		MCPTool(),
		ListMcpResourcesTool(),
		ReadMcpResourceTool(),
		BriefTool(),
		EnterWorktreeTool(),
		ExitWorktreeTool(),
		ConfigTool(),
		McpAuthTool(),
	} {
		r.Register(impl)
	}
	DefaultRegistry = r
}

// ToolProgressEvent carries incremental progress from a running tool.
type ToolProgressEvent struct {
	ToolName  string
	ToolUseID string
	Content   string
	IsFinal   bool
}

// progressKeyType is the context key for progress callbacks.
type progressKeyType struct{}

// WithProgressFn returns a context carrying a tool progress callback.
func WithProgressFn(ctx context.Context, fn func(ToolProgressEvent)) context.Context {
	return context.WithValue(ctx, progressKeyType{}, fn)
}

// EmitProgress sends a progress event if a callback is registered on ctx.
func EmitProgress(ctx context.Context, evt ToolProgressEvent) {
	if fn, ok := ctx.Value(progressKeyType{}).(func(ToolProgressEvent)); ok && fn != nil {
		fn(evt)
	}
}

// List returns all registered tool infos in registration order.
func (r *Registry) List() []*schema.ToolInfo {
	infos := make([]*schema.ToolInfo, 0, len(r.order))
	for _, name := range r.order {
		if tool, ok := r.tools[name]; ok && tool.Info != nil {
			infos = append(infos, tool.Info)
		}
	}
	if len(infos) == 0 && len(r.tools) > 0 {
		keys := make([]string, 0, len(r.tools))
		for name := range r.tools {
			keys = append(keys, name)
		}
		sort.Strings(keys)
		for _, name := range keys {
			infos = append(infos, r.tools[name].Info)
		}
	}
	return infos
}

package tools

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino/schema"
)

// RegistryHook is called during tool lifecycle events (register/unregister).
type RegistryHook func(name string, impl ToolImpl)

// ToolMetadata tracks runtime statistics for a registered tool.
type ToolMetadata struct {
	Name            string
	RegisteredAt    time.Time
	CallCount       int64
	TotalDurationNs int64 // total execution time in nanoseconds
	LastError       string
	LastErrorAt     time.Time
	Enabled         bool
}

// AverageDuration returns the average execution duration for this tool.
func (m *ToolMetadata) AverageDuration() time.Duration {
	count := atomic.LoadInt64(&m.CallCount)
	if count == 0 {
		return 0
	}
	total := atomic.LoadInt64(&m.TotalDurationNs)
	return time.Duration(total / count)
}

// Registry maps tool names to their implementations and preserves registration order.
type Registry struct {
	mu                sync.RWMutex
	tools             map[string]ToolImpl
	order             []string
	disabled          map[string]bool
	metadata          map[string]*ToolMetadata
	onRegisterHooks   []RegistryHook
	onUnregisterHooks []RegistryHook
}

// ToolImpl pairs a tool's schema with its execution function and runtime metadata.
type ToolImpl struct {
	Info              *schema.ToolInfo
	Execute           func(input string) (string, error)
	ExecuteCtx        func(ctx context.Context, input string) (string, error) // optional, takes precedence when set
	IsConcurrencySafe func(input map[string]any) bool
	SkipResultBudget  bool     // if true, results from this tool are never truncated
	Aliases           []string // alternative names this tool can be looked up by

	// Contract fields mirroring Tool.ts behavioral metadata.
	IsReadOnly               bool                             // safe in plan mode; does not modify state
	IsPlanModeTransition     bool                             // changes plan mode and may pass the plan-mode write guard
	NeedsPermissions         bool                             // requires permission check before execution
	DefaultPermissionAllowed bool                             // skips interactive permission by default after explicit rules
	IsHidden                 bool                             // not exposed to the model in tool list
	IsDestructive            bool                             // destructive action (rm, drop, force-push)
	ValidateInput            func(input map[string]any) error // pre-execution input validation
	// InterruptBehavior is "cancel" or "block" (default "block").
	// "cancel" tools are aborted on user interrupt; "block" tools complete naturally.
	// Mirrors Tool.ts interruptBehavior().
	InterruptBehavior string
	// Prompt returns tool-specific system prompt content injected into model context.
	// Reference: each tool directory has prompt.ts that contributes to the system prompt.
	Prompt func() string
}

const unavailableWorktreeToolReason = "top-level session worktree switching is unavailable; use Agent with isolation=\"worktree\""

// UnavailableBuiltinToolReason reports whether name is permanently reserved by
// a built-in compatibility boundary and cannot be registered or executed.
func UnavailableBuiltinToolReason(name string) (string, bool) {
	switch name {
	case "EnterWorktree", "ExitWorktree":
		return unavailableWorktreeToolReason, true
	default:
		return "", false
	}
}

// NewRegistry creates an empty tool registry.
func NewRegistry() *Registry {
	return &Registry{
		tools:    make(map[string]ToolImpl),
		disabled: make(map[string]bool),
		metadata: make(map[string]*ToolMetadata),
	}
}

// OnRegister adds a hook that fires after a tool is registered.
func (r *Registry) OnRegister(hook RegistryHook) {
	if r == nil || hook == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onRegisterHooks = append(r.onRegisterHooks, hook)
}

// OnUnregister adds a hook that fires after a tool is unregistered.
func (r *Registry) OnUnregister(hook RegistryHook) {
	if r == nil || hook == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onUnregisterHooks = append(r.onUnregisterHooks, hook)
}

// Register adds a tool implementation to the registry.
func (r *Registry) Register(impl ToolImpl) {
	if r == nil || impl.Info == nil || impl.Info.Name == "" {
		return
	}
	if _, unavailable := UnavailableBuiltinToolReason(impl.Info.Name); unavailable {
		return
	}
	for _, alias := range impl.Aliases {
		if _, unavailable := UnavailableBuiltinToolReason(alias); unavailable {
			return
		}
	}
	r.mu.Lock()
	name := impl.Info.Name
	if _, exists := r.tools[name]; !exists {
		r.order = append(r.order, name)
	}
	r.tools[name] = impl
	// Register aliases pointing to the same tool.
	for _, alias := range impl.Aliases {
		if alias != "" && alias != name {
			r.tools[alias] = impl
		}
	}
	// Initialize metadata for this tool.
	if _, exists := r.metadata[name]; !exists {
		r.metadata[name] = &ToolMetadata{
			Name:         name,
			RegisteredAt: time.Now(),
			Enabled:      true,
		}
	}
	// Copy hooks before releasing the lock.
	hooks := make([]RegistryHook, len(r.onRegisterHooks))
	copy(hooks, r.onRegisterHooks)
	r.mu.Unlock()

	// Fire register hooks outside the lock to avoid deadlocks.
	for _, hook := range hooks {
		hook(name, impl)
	}
}

// Unregister removes a tool from the registry by name.
func (r *Registry) Unregister(name string) {
	if r == nil || name == "" {
		return
	}
	r.mu.Lock()
	impl, ok := r.tools[name]
	if !ok {
		r.mu.Unlock()
		return
	}
	delete(r.tools, name)
	delete(r.disabled, name)
	delete(r.metadata, name)
	// Remove aliases.
	for _, alias := range impl.Aliases {
		if alias != "" && alias != name {
			delete(r.tools, alias)
		}
	}
	// Remove from order slice.
	for i, n := range r.order {
		if n == name {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	// Copy hooks before releasing the lock.
	hooks := make([]RegistryHook, len(r.onUnregisterHooks))
	copy(hooks, r.onUnregisterHooks)
	r.mu.Unlock()

	// Fire unregister hooks outside the lock.
	for _, hook := range hooks {
		hook(name, impl)
	}
}

// Enable re-enables a previously disabled tool.
func (r *Registry) Enable(name string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.disabled, name)
	if meta, ok := r.metadata[name]; ok {
		meta.Enabled = true
	}
}

// Disable temporarily disables a tool without removing it from the registry.
// Disabled tools are not returned by Get or List.
func (r *Registry) Disable(name string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.tools[name]; exists {
		r.disabled[name] = true
		if meta, ok := r.metadata[name]; ok {
			meta.Enabled = false
		}
	}
}

// IsEnabled returns whether a tool is currently enabled.
func (r *Registry) IsEnabled(name string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, exists := r.tools[name]
	if !exists {
		return false
	}
	return !r.disabled[name]
}

// GetMetadata returns runtime metadata for a tool, or nil if not found.
func (r *Registry) GetMetadata(name string) *ToolMetadata {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.metadata[name]
}

// RecordCall records a tool execution for metadata tracking.
func (r *Registry) RecordCall(name string, duration time.Duration, err error) {
	if r == nil {
		return
	}
	r.mu.RLock()
	meta, ok := r.metadata[name]
	r.mu.RUnlock()
	if !ok {
		return
	}
	atomic.AddInt64(&meta.CallCount, 1)
	atomic.AddInt64(&meta.TotalDurationNs, int64(duration))
	if err != nil {
		r.mu.Lock()
		meta.LastError = err.Error()
		meta.LastErrorAt = time.Now()
		r.mu.Unlock()
	}
}

// Get returns a tool implementation by name. Returns false for disabled tools.
func (r *Registry) Get(name string) (ToolImpl, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.disabled[name] {
		return ToolImpl{}, false
	}
	t, ok := r.tools[name]
	return t, ok
}

// GetIncludeDisabled returns a tool implementation by name regardless of its enabled state.
func (r *Registry) GetIncludeDisabled(name string) (ToolImpl, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// Update replaces the implementation of an already-registered tool.
// Does nothing if the tool is not registered.
func (r *Registry) Update(name string, impl ToolImpl) {
	if r == nil || name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.tools[name]; !exists {
		return
	}
	r.tools[name] = impl
}

// RegisterDefaults registers all built-in tools on the registry.
func RegisterDefaults(r *Registry) {
	for _, impl := range []ToolImpl{
		AgentTool(),
		TaskOutputTool(),
		withPrompt(BashTool(), bashToolPrompt),
		withPrompt(GrepTool(), grepToolPrompt),
		GlobTool(),
		withPrompt(ReadTool(), readToolPrompt),
		withPrompt(EditTool(), editToolPrompt),
		withPrompt(WriteTool(), writeToolPromptSection),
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
		ConfigTool(),
		McpAuthTool(),
	} {
		r.Register(impl)
	}
	applyToolContracts(r)
	DefaultRegistry = r
}

// GetToolPrompts returns all non-empty tool prompt sections for system context.
func (r *Registry) GetToolPrompts() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make(map[string]string)
	for name, impl := range r.tools {
		if impl.Prompt != nil {
			if p := impl.Prompt(); p != "" {
				result[name] = p
			}
		}
	}
	return result
}

// readOnlyTools lists tools that only read state and are safe in plan mode.
var readOnlyTools = map[string]bool{
	"Grep":             true,
	"Glob":             true,
	"Read":             true,
	"WebFetch":         true,
	"WebSearch":        true,
	"AskUserQuestion":  true,
	"TaskGet":          true,
	"TaskList":         true,
	"TaskOutput":       true,
	"ToolSearch":       true,
	"Monitor":          true,
	"Sleep":            true,
	"Skill":            true,
	"Brief":            true,
	"ListMcpResources": true,
	"ReadMcpResource":  true,
	"LSP":              true,
	"EnterPlanMode":    true,
	"ScheduleWakeup":   true,
}

var planModeTransitionTools = map[string]bool{
	"EnterPlanMode": true,
	"ExitPlanMode":  true,
}

// defaultPermissionAllowedTools mutate only process-local session state and do
// not require an interactive prompt. Explicit deny and ask rules still win.
var defaultPermissionAllowedTools = map[string]bool{
	"TodoWrite": true,
}

// permissionRequiredTools lists tools that require permission checks.
var permissionRequiredTools = map[string]bool{
	"Bash":         true,
	"BashOutput":   true,
	"KillShell":    true,
	"Edit":         true,
	"Write":        true,
	"NotebookEdit": true,
	"MCP":          true,
	"McpAuth":      true,
	"ScheduleCron": true,
	"Agent":        true,
	"Task":         true,
	"TaskCreate":   true,
	"TaskUpdate":   true,
	"TaskStop":     true,
	"TeamCreate":   true,
	"TeamDelete":   true,
	"SendMessage":  true,
	"Config":       true,
	"ExitPlanMode": true,
}

// destructiveTools lists tools that perform irreversible actions.
var destructiveTools = map[string]bool{
	"Bash":      true,
	"KillShell": true,
	"Write":     true,
}

// applyToolContracts sets behavioral metadata on all registered tools based on
// the classification maps above.
// Must be called under write lock or during single-threaded init.
func applyToolContracts(r *Registry) {
	for _, name := range r.order {
		impl, ok := r.tools[name]
		if !ok {
			continue
		}
		if readOnlyTools[name] {
			impl.IsReadOnly = true
		}
		if planModeTransitionTools[name] {
			impl.IsPlanModeTransition = true
		}
		if defaultPermissionAllowedTools[name] {
			impl.DefaultPermissionAllowed = true
		}
		if permissionRequiredTools[name] {
			impl.NeedsPermissions = true
		}
		if destructiveTools[name] {
			impl.IsDestructive = true
		}
		r.tools[name] = impl
	}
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

type attachmentKeyType struct{}

type mediaSupportKeyType struct{}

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

// WithAttachmentFn lets a tool add model-visible messages after its textual
// tool result without widening the ToolExecutor signature.
func WithAttachmentFn(ctx context.Context, fn func(*schema.Message)) context.Context {
	return context.WithValue(ctx, attachmentKeyType{}, fn)
}

// EmitAttachment queues one supplemental tool message when the engine owns an
// attachment collector. It reports whether the message can be delivered.
func EmitAttachment(ctx context.Context, message *schema.Message) bool {
	if message == nil {
		return false
	}
	if fn, ok := ctx.Value(attachmentKeyType{}).(func(*schema.Message)); ok && fn != nil {
		fn(message)
		return true
	}
	return false
}

// WithMediaSupport records whether the active model accepts image inputs.
func WithMediaSupport(ctx context.Context, supported bool) context.Context {
	return context.WithValue(ctx, mediaSupportKeyType{}, supported)
}

// MediaSupported returns the active model's image-input capability.
func MediaSupported(ctx context.Context) bool {
	supported, _ := ctx.Value(mediaSupportKeyType{}).(bool)
	return supported
}

// List returns all registered and enabled tool infos in registration order.
func (r *Registry) List() []*schema.ToolInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	infos := make([]*schema.ToolInfo, 0, len(r.order))
	for _, name := range r.order {
		if r.disabled[name] {
			continue
		}
		if tool, ok := r.tools[name]; ok && tool.Info != nil {
			infos = append(infos, tool.Info)
		}
	}
	if len(infos) == 0 && len(r.tools) > 0 {
		keys := make([]string, 0, len(r.tools))
		for name := range r.tools {
			if !r.disabled[name] {
				keys = append(keys, name)
			}
		}
		sort.Strings(keys)
		for _, name := range keys {
			infos = append(infos, r.tools[name].Info)
		}
	}
	return infos
}

// Names returns the names of all registered (including disabled) tools in registration order.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

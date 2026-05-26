package tools

import "github.com/cloudwego/eino/schema"

// Registry maps tool names to their implementations.
type Registry struct {
	tools map[string]ToolImpl
}

// ToolImpl pairs a tool's schema with its execution function.
type ToolImpl struct {
	Info    *schema.ToolInfo
	Execute func(input string) (string, error)
}

// NewRegistry creates an empty tool registry.
func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]ToolImpl)}
}

// Register adds a tool implementation to the registry.
func (r *Registry) Register(impl ToolImpl) {
	r.tools[impl.Info.Name] = impl
}

// Get returns a tool implementation by name.
func (r *Registry) Get(name string) (ToolImpl, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// RegisterDefaults registers all built-in tools on the registry.
func RegisterDefaults(r *Registry) {
	r.Register(ReadTool())
	r.Register(WriteTool())
	r.Register(BashTool())
	r.Register(EditTool())
	r.Register(AgentTool())
	r.Register(TaskTool())
}

// List returns all registered tool infos.
func (r *Registry) List() []*schema.ToolInfo {
	infos := make([]*schema.ToolInfo, 0, len(r.tools))
	for _, t := range r.tools {
		infos = append(infos, t.Info)
	}
	return infos
}

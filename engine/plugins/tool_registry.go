package plugins

import (
	"errors"
	"fmt"

	"github.com/abietic/yhc/tools"
)

// HasToolContributions lets registry-free embeddings keep that behavior unless
// their profile explicitly supplies tool implementations.
func (p *RuntimeProfile) HasToolContributions() bool {
	profile := p.compiled()
	for _, module := range profile.modules {
		if profile.active[module.Name] && module.Tools != nil {
			return true
		}
	}
	return false
}

// NewToolRegistry builds the host baseline and publishes the selected tool
// modules as one batch. MCP connections subsequently publish into this registry.
func (p *RuntimeProfile) NewToolRegistry() (*tools.Registry, error) {
	registry := p.Factories().NewTools()
	if registry == nil {
		return nil, errors.New("tool registry factory returned nil")
	}
	profile := p.compiled()
	var additions []tools.ToolImpl
	for _, module := range profile.modules {
		if !profile.active[module.Name] || module.Tools == nil {
			continue
		}
		for _, impl := range module.Tools() {
			tool, err := tools.BindModuleTool(module.Name, impl)
			if err != nil {
				return nil, fmt.Errorf("tool module %q: %w", module.Name, err)
			}
			additions = append(additions, tool)
		}
	}
	if len(additions) > 0 {
		if _, err := registry.ReplaceOwnedTools(registry.Generation(), nil, additions); err != nil {
			return nil, fmt.Errorf("assemble tool modules: %w", err)
		}
	}
	return registry, nil
}

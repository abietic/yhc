package tools

import "strings"

// ToolPreset identifies a predefined set of tools.
// Reference: src/tools.ts:165-187
type ToolPreset string

const (
	PresetDefault ToolPreset = "default"
)

var validPresets = map[ToolPreset]bool{
	PresetDefault: true,
}

// ParseToolPreset validates and returns a tool preset, or empty string if invalid.
func ParseToolPreset(preset string) ToolPreset {
	p := ToolPreset(strings.ToLower(strings.TrimSpace(preset)))
	if validPresets[p] {
		return p
	}
	return ""
}

// GetToolsForPreset returns tool names for the given preset.
// For "default", returns all enabled (non-hidden) tools from the registry.
func GetToolsForPreset(r *Registry, preset ToolPreset) []string {
	if preset == "" {
		preset = PresetDefault //nolint:ineffassign,wastedassign // currently only one preset
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	var names []string
	for _, name := range r.order {
		impl, ok := r.tools[name]
		if !ok {
			continue
		}
		if impl.IsHidden {
			continue
		}
		if r.disabled[name] {
			continue
		}
		names = append(names, name)
	}
	return names
}

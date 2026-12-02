package engine

import "github.com/cloudwego/eino/schema"

// Keep order and schema identity. A nil refresh means "reuse the prior list",
// whereas a non-nil empty refresh must clear every previously advertised tool.
func visibleToolInfos(infos []*schema.ToolInfo, visible func(string) bool) []*schema.ToolInfo {
	if infos == nil || visible == nil {
		return infos
	}
	selected := make([]*schema.ToolInfo, 0, len(infos))
	for _, info := range infos {
		if info != nil && visible(info.Name) {
			selected = append(selected, info)
		}
	}
	return selected
}

// Direct Query accepts caller-owned schemas and a refresh callback. Keep both
// projections private to this invocation. QueryEngine assembles its own scope.
func installDirectToolVisibility(params *QueryParams) {
	visible := params.RuntimeProfile.ToolVisibilityProvider()
	if visible == nil || params.ToolUseContext == nil || params.ToolUseContext.Options == nil {
		return
	}
	toolCtx := *params.ToolUseContext
	opts := *toolCtx.Options
	opts.Tools = visibleToolInfos(opts.Tools, visible)
	if refresh := opts.RefreshTools; refresh != nil {
		opts.RefreshTools = func() []*schema.ToolInfo {
			return visibleToolInfos(refresh(), visible)
		}
	}
	toolCtx.Options = &opts
	params.ToolUseContext = &toolCtx
}

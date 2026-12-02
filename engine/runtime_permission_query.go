package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
)

// installRuntimeProfilePermission makes direct Query callers obey the same
// host-compiled narrowing policy as QueryEngine. The provider runs before any
// caller callback, and it accepts only a registry-resolved tool identity.
func installRuntimeProfilePermission(params *QueryParams) {
	if params == nil {
		return
	}
	provider := params.RuntimeProfile.PermissionProvider()
	if provider == nil {
		return
	}
	inner := params.CanUseTool
	registry := params.ToolRegistry
	params.CanUseTool = func(
		ctx context.Context,
		toolName string,
		input map[string]any,
		toolCtx *ToolUseContext,
	) (bool, string) {
		action, err := directQueryPermissionAction(registry, toolName)
		if err != nil {
			return false, err.Error()
		}
		if err := provider(ctx, action); err != nil {
			return false, fmt.Sprintf("runtime permission provider denied tool use: %v", err)
		}
		if inner == nil {
			return true, ""
		}
		return inner(ctx, toolName, input, toolCtx)
	}
}

func directQueryPermissionAction(registry *tools.Registry, requestedToolName string) (plugins.PermissionAction, error) {
	requestedToolName = strings.TrimSpace(requestedToolName)
	if requestedToolName == "" || registry == nil {
		return plugins.PermissionAction{}, fmt.Errorf("runtime permission action has no registered tool")
	}
	resolution := registry.Resolve(requestedToolName)
	if !resolution.Registered || !resolution.Enabled ||
		resolution.Implementation.Info == nil ||
		strings.TrimSpace(resolution.CanonicalName) == "" {
		return plugins.PermissionAction{}, fmt.Errorf("runtime permission action %q is not registered", requestedToolName)
	}
	return plugins.PermissionAction{
		Tool:     resolution.CanonicalName,
		ReadOnly: resolution.Implementation.Capabilities.Declared && resolution.Implementation.IsReadOnly,
	}, nil
}

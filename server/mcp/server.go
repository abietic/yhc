package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/abietic/yhc/tools"
)

// Config holds configuration for the MCP server mode.
type Config struct {
	// CWD is the working directory for tool execution.
	CWD string
}

// Serve starts an MCP server over stdio, exposing all registered tools.
// It blocks until the context is cancelled or the client disconnects.
// Tools execute in the process CWD (cfg.CWD), which provides the session
// context for file operations. Permission checks are not applied because
// MCP server mode assumes a trusted local client.
func Serve(ctx context.Context, cfg Config) error {
	// Build tool registry with all defaults.
	reg := tools.NewRegistry()
	tools.RegisterDefaults(reg)

	server := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "eino-agent",
		Version: "1.0.0",
	}, nil)

	// Register each non-hidden tool from the registry.
	for _, info := range reg.List() {
		impl, ok := reg.Get(info.Name)
		if !ok || impl.IsHidden {
			continue
		}
		// Skip tools that require runtime context (no local executor).
		if impl.Execute == nil && impl.ExecuteCtx == nil {
			continue
		}

		// Build MCP tool definition.
		tool := &sdkmcp.Tool{
			Name:        info.Name,
			Description: info.Desc,
		}

		// Convert InputSchema from ParamsOneOf to map[string]any.
		if info.ParamsOneOf != nil {
			jsonSchema, err := info.ParamsOneOf.ToJSONSchema()
			if err == nil && jsonSchema != nil {
				data, err := json.Marshal(jsonSchema)
				if err == nil {
					var schemaMap map[string]any
					if json.Unmarshal(data, &schemaMap) == nil {
						tool.InputSchema = schemaMap
					}
				}
			}
		}

		// Set annotations.
		if impl.IsReadOnly || impl.IsDestructive {
			tool.Annotations = &sdkmcp.ToolAnnotations{
				ReadOnlyHint: impl.IsReadOnly,
			}
			if impl.IsDestructive {
				destructive := true
				tool.Annotations.DestructiveHint = &destructive
			}
		}

		// Capture impl for closure.
		toolImpl := impl
		server.AddTool(tool, func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			return executeTool(ctx, toolImpl, req)
		})
	}

	return server.Run(ctx, &sdkmcp.StdioTransport{})
}

// executeTool dispatches a CallToolRequest to the appropriate tool implementation.
func executeTool(ctx context.Context, impl tools.ToolImpl, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
	// Marshal arguments back to JSON string for the tool executor.
	var input string
	if req.Params.Arguments != nil {
		input = string(req.Params.Arguments)
	} else {
		input = "{}"
	}

	// Execute the tool.
	var result string
	var err error
	if impl.ExecuteCtx != nil {
		result, err = impl.ExecuteCtx(ctx, input)
	} else if impl.Execute != nil {
		result, err = impl.Execute(input)
	} else {
		return &sdkmcp.CallToolResult{
			IsError: true,
			Content: []sdkmcp.Content{
				&sdkmcp.TextContent{Text: fmt.Sprintf("tool %q has no execute function", req.Params.Name)},
			},
		}, nil
	}

	if err != nil {
		return &sdkmcp.CallToolResult{
			IsError: true,
			Content: []sdkmcp.Content{
				&sdkmcp.TextContent{Text: err.Error()},
			},
		}, nil
	}

	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{
			&sdkmcp.TextContent{Text: result},
		},
	}, nil
}

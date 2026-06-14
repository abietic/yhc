package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/abietic/yhc/tools"
)

// Config holds configuration for the MCP server mode.
type Config struct {
	// CWD is the working directory for tool execution.
	CWD string
}

// permissionPolicy determines tool execution permission behavior.
// "open" (default) allows all tools; "strict" only allows read-only tools.
func permissionPolicy() string {
	if p := os.Getenv("MCP_PERMISSION_MODE"); p != "" {
		return p
	}
	return "open"
}

// Serve starts an MCP server over stdio, exposing all registered tools.
// It blocks until the context is cancelled or the client disconnects.
// Tools execute in the process CWD (cfg.CWD), which provides the session
// context for file operations.
//
// Permission policy is controlled by MCP_PERMISSION_MODE env var:
//   - "open" (default): all tools are allowed
//   - "strict": only read-only tools are allowed; write tools return an error
func Serve(ctx context.Context, cfg Config) error {
	// Build tool registry with all defaults.
	reg := tools.NewRegistry()
	tools.RegisterDefaults(reg)

	policy := permissionPolicy()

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
			jsonSchema, err := info.ToJSONSchema()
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
		toolName := info.Name
		server.AddTool(tool, func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			return executeTool(ctx, toolImpl, toolName, policy, req)
		})
	}

	return server.Run(ctx, &sdkmcp.StdioTransport{})
}

// executeTool dispatches a CallToolRequest to the appropriate tool implementation.
// It enforces the permission policy and logs tool invocations.
func executeTool(ctx context.Context, impl tools.ToolImpl, toolName, policy string, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
	// Enforce permission policy.
	if policy == "strict" && !impl.IsReadOnly {
		log.Printf("[mcp] denied %s (strict mode: write tools not allowed)", toolName)
		return &sdkmcp.CallToolResult{
			IsError: true,
			Content: []sdkmcp.Content{
				&sdkmcp.TextContent{Text: fmt.Sprintf("tool %q is not allowed in strict permission mode (read-only tools only)", toolName)},
			},
		}, nil
	}

	// Log tool execution for audit.
	log.Printf("[mcp] executing %s", toolName)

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

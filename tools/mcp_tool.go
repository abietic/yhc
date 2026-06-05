package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine/mcp"
)

// MCPToolInfo describes a single tool provided by a connected MCP server.
type MCPToolInfo struct {
	// ServerName identifies which MCP server provides this tool.
	ServerName string
	// ToolName is the tool identifier used in tool calls.
	ToolName string
	// Description explains what the tool does.
	Description string
	// InputSchema is the JSON Schema describing the tool's parameters.
	InputSchema map[string]any
}

// MCPToolManager manages connections to MCP servers and provides a unified
// interface for discovering and invoking their tools.
type MCPToolManager struct {
	mu      sync.RWMutex
	clients map[string]*mcp.MCPClient
	tools   map[string]*MCPToolInfo // toolName -> info
}

// DefaultMCPManager is the global MCP tool manager instance used by MCPTool.
var DefaultMCPManager *MCPToolManager

// NewMCPToolManager creates a new MCPToolManager with empty state.
func NewMCPToolManager() *MCPToolManager {
	return &MCPToolManager{
		clients: make(map[string]*mcp.MCPClient),
		tools:   make(map[string]*MCPToolInfo),
	}
}

// ConnectServer creates an MCPClient for the given server configuration,
// connects to the server, discovers its tools, and registers them in the manager.
func (m *MCPToolManager) ConnectServer(ctx context.Context, name string, config *mcp.ServerConfig) error {
	client := mcp.NewMCPClient(*config)

	if err := client.Connect(ctx); err != nil {
		return fmt.Errorf("mcp_tool: failed to connect to server %q: %w", name, err)
	}

	tools, err := client.ListTools(ctx)
	if err != nil {
		_ = client.Disconnect()
		return fmt.Errorf("mcp_tool: failed to list tools from server %q: %w", name, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.clients[name] = client

	for _, t := range tools {
		m.tools[t.Name] = &MCPToolInfo{
			ServerName:  name,
			ToolName:    t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		}
	}

	return nil
}

// DisconnectAll disconnects all connected MCP servers and clears state.
func (m *MCPToolManager) DisconnectAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var errs []string
	for name, client := range m.clients {
		if err := client.Disconnect(); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", name, err))
		}
	}

	m.clients = make(map[string]*mcp.MCPClient)
	m.tools = make(map[string]*MCPToolInfo)

	if len(errs) > 0 {
		return fmt.Errorf("mcp_tool: disconnect errors: %s", strings.Join(errs, "; "))
	}
	return nil
}

// ListAvailableTools returns all tools currently available from connected servers.
func (m *MCPToolManager) ListAvailableTools() []*MCPToolInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]*MCPToolInfo, 0, len(m.tools))
	for _, info := range m.tools {
		result = append(result, info)
	}
	return result
}

// CallTool invokes the named tool on its owning MCP server with the given arguments.
func (m *MCPToolManager) CallTool(ctx context.Context, toolName string, args map[string]any) (string, error) {
	m.mu.RLock()
	info, ok := m.tools[toolName]
	if !ok {
		m.mu.RUnlock()
		return "", fmt.Errorf("mcp_tool: unknown tool %q", toolName)
	}
	client, clientOK := m.clients[info.ServerName]
	m.mu.RUnlock()

	if !clientOK {
		return "", fmt.Errorf("mcp_tool: server %q not connected", info.ServerName)
	}

	result, err := client.CallTool(ctx, toolName, args)
	if err != nil {
		return "", fmt.Errorf("mcp_tool: call %q failed: %w", toolName, err)
	}

	// Assemble text content from response blocks.
	var parts []string
	for _, block := range result.Content {
		if block.Type == "text" && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}

	text := strings.Join(parts, "\n")
	if result.IsError {
		return "", fmt.Errorf("mcp_tool: tool %q returned error: %s", toolName, text)
	}

	return text, nil
}

// MCPTool returns a ToolImpl that allows the agent to invoke tools provided
// by connected MCP servers via DefaultMCPManager.
func MCPTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "mcp_tool",
			Desc: "Invoke a tool provided by a connected MCP server. " +
				"Use ListAvailableTools or tool search to discover available MCP tools, " +
				"then call them by name with the required arguments.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"server":    {Type: schema.String, Desc: "The MCP server name (optional, auto-resolved from tool name)"},
				"tool":      {Type: schema.String, Desc: "The name of the MCP tool to invoke", Required: true},
				"arguments": {Type: schema.Object, Desc: "The arguments to pass to the tool as a JSON object", Required: true},
			}),
		},
		Execute: executeMCPTool,
		IsConcurrencySafe: func(input map[string]any) bool {
			return true
		},
	}
}

func executeMCPTool(input string) (string, error) {
	var params struct {
		Server    string         `json:"server"`
		Tool      string         `json:"tool"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("mcp_tool: invalid params: %w", err)
	}

	if params.Tool == "" {
		return "", fmt.Errorf("mcp_tool: tool parameter is required")
	}
	if params.Arguments == nil {
		params.Arguments = make(map[string]any)
	}

	if DefaultMCPManager == nil {
		return "", fmt.Errorf("mcp_tool: MCP manager not initialized")
	}

	return DefaultMCPManager.CallTool(context.Background(), params.Tool, params.Arguments)
}

// InitMCP loads MCP configuration from the project directory, connects to all
// enabled servers, and makes their tools available via DefaultMCPManager.
func InitMCP(ctx context.Context, projectDir string) error {
	cfg, err := mcp.LoadMCPConfig(projectDir)
	if err != nil {
		return fmt.Errorf("mcp_tool: failed to load config: %w", err)
	}

	if cfg == nil || cfg.IsEmpty() {
		return nil
	}

	manager := NewMCPToolManager()

	enabledServers := cfg.EnabledServers()
	for name, serverCfg := range enabledServers {
		sc := serverCfg.ToServerConfig()
		if err := manager.ConnectServer(ctx, name, &sc); err != nil {
			// Log but don't fail on individual server connection errors.
			// The agent can still use tools from other successfully connected servers.
			continue
		}
	}

	DefaultMCPManager = manager
	return nil
}

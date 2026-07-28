package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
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

// MCPServerSnapshot is a stable read-only view of one manager-owned server.
type MCPServerSnapshot struct {
	Name       string
	Source     string
	Status     string
	Health     string
	Diagnostic string
	Tools      []*MCPToolInfo
}

// MCPInventorySnapshot is committed from one manager lock acquisition.
type MCPInventorySnapshot struct {
	Revision uint64
	Source   string
	Servers  []MCPServerSnapshot
}

// MCPApprovalResponse represents the user's decision on a new MCP server.
type MCPApprovalResponse int

const (
	MCPApprovalAllow       MCPApprovalResponse = iota // Allow for this session
	MCPApprovalAllowAlways                            // Always allow (persist)
	MCPApprovalDeny                                   // Deny connection
)

// MCPApprovalRequest contains information about a server requesting approval.
type MCPApprovalRequest struct {
	ServerName string
	Source     string   // command or URL
	Tools      []string // tool names discovered
}

// MCPToolManager manages connections to MCP servers and provides a unified
// interface for discovering and invoking their tools.
type MCPToolManager struct {
	mu                               sync.RWMutex
	clients                          map[string]*mcp.MCPClient
	tools                            map[string]*MCPToolInfo // toolName -> info
	failures                         map[string]string
	configuredInspection             map[string]bool
	inventorySource                  string
	revision                         uint64
	registry                         *Registry
	serverOwners                     map[string]string
	sessionServers                   map[string]SessionMCPServer
	managerID                        uint64
	beforeOwnedRefreshPublishForTest func()
	beforeSessionReconnectForTest    func([]*mcp.MCPClient)

	// ApprovalFn is called before registering tools from a newly connected server.
	// If nil, all servers are auto-approved.
	ApprovalFn func(req MCPApprovalRequest) MCPApprovalResponse
}

// DefaultMCPManager is the global MCP tool manager instance used by MCPTool.
// Protected by globalMCPMu for safe concurrent engine creation.
var (
	DefaultMCPManager *MCPToolManager
	globalMCPMu       sync.Mutex
)

type mcpManagerCtxKey struct{}

// WithMCPManager returns a context carrying the given MCPToolManager.
func WithMCPManager(ctx context.Context, m *MCPToolManager) context.Context {
	return context.WithValue(ctx, mcpManagerCtxKey{}, m)
}

// MCPManagerFromCtx returns the per-engine MCPToolManager from context,
// falling back to DefaultMCPManager if not set.
func MCPManagerFromCtx(ctx context.Context) *MCPToolManager {
	if m, ok := ctx.Value(mcpManagerCtxKey{}).(*MCPToolManager); ok && m != nil {
		return m
	}
	return DefaultMCPManager
}

// NewMCPToolManager creates a new MCPToolManager with empty state.
func NewMCPToolManager() *MCPToolManager {
	return &MCPToolManager{
		clients:              make(map[string]*mcp.MCPClient),
		tools:                make(map[string]*MCPToolInfo),
		failures:             make(map[string]string),
		configuredInspection: make(map[string]bool),
		inventorySource:      "runtime-manager",
		serverOwners:         make(map[string]string),
		sessionServers:       make(map[string]SessionMCPServer),
		managerID:            nextMCPManagerID(),
	}
}

// NewMCPInspectionManager creates a read-only manager inventory from resolved
// MCP configuration. It records only server names and enabled state; commands,
// URLs, arguments, headers, and environment values are neither retained in the
// snapshot nor connected.
func NewMCPInspectionManager(config *mcp.MCPConfig) *MCPToolManager {
	manager := NewMCPToolManager()
	manager.inventorySource = "configuration"
	if config == nil {
		return manager
	}
	for name, server := range config.Servers {
		if server == nil {
			continue
		}
		manager.configuredInspection[name] = server.Enabled
	}
	if len(manager.configuredInspection) > 0 {
		manager.revision = 1
	}
	return manager
}

// ConnectServer creates an MCPClient for the given server configuration,
// connects to the server, discovers its tools, and registers them in the manager.
// If the server supports tools.listChanged, a notification handler is registered
// to automatically refresh the tool list when the server's tools change.
func (m *MCPToolManager) ConnectServer(ctx context.Context, name string, config *mcp.ServerConfig) error {
	client := mcp.NewMCPClient(*config)

	if err := client.Connect(ctx); err != nil {
		m.recordFailure(name, "connect_failed")
		return fmt.Errorf("mcp_tool: failed to connect to server %q: %w", name, err)
	}

	tools, err := client.ListTools(ctx)
	if err != nil {
		_ = client.Disconnect()
		m.recordFailure(name, "tool_discovery_failed")
		return fmt.Errorf("mcp_tool: failed to list tools from server %q: %w", name, err)
	}

	// Check approval before registering tools.
	if m.ApprovalFn != nil {
		toolNames := make([]string, 0, len(tools))
		for _, t := range tools {
			toolNames = append(toolNames, t.Name)
		}
		req := MCPApprovalRequest{
			ServerName: name,
			Source:     config.Command,
			Tools:      toolNames,
		}
		if config.URL != "" {
			req.Source = config.URL
		}
		response := m.ApprovalFn(req)
		if response == MCPApprovalDeny {
			_ = client.Disconnect()
			m.recordFailure(name, "approval_denied")
			return fmt.Errorf("mcp_tool: server %q denied by user", name)
		}
	}

	m.mu.Lock()
	m.clients[name] = client
	delete(m.failures, name)
	for _, t := range tools {
		m.tools[mcpToolMapKey(name, t.Name)] = &MCPToolInfo{
			ServerName:  name,
			ToolName:    t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		}
	}
	m.revision++
	m.mu.Unlock()

	// Register notification handler for tools/list_changed.
	serverName := name // capture for closure
	client.SetOnToolsChanged(func() {
		m.refreshServerTools(serverName)
	})

	// Register onClose handler to clean up tools when connection drops.
	client.SetOnClose(func() {
		m.handleServerClose(serverName, client)
	})

	return nil
}

func (m *MCPToolManager) recordFailure(name, category string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.failures == nil {
		m.failures = make(map[string]string)
	}
	m.failures[name] = category
	m.revision++
	m.mu.Unlock()
}

// DisconnectAll disconnects all connected MCP servers and clears state.
func (m *MCPToolManager) DisconnectAll() error {
	m.mu.Lock()
	clients := make(map[string]*mcp.MCPClient, len(m.clients))
	for name, client := range m.clients {
		clients[name] = client
	}
	owners := make([]string, 0, len(m.serverOwners))
	for _, owner := range m.serverOwners {
		owners = append(owners, owner)
	}
	if m.registry != nil {
		m.registry.RemoveOwnedTools(owners...)
	}

	m.clients = make(map[string]*mcp.MCPClient)
	m.tools = make(map[string]*MCPToolInfo)
	m.failures = make(map[string]string)
	m.serverOwners = make(map[string]string)
	m.sessionServers = make(map[string]SessionMCPServer)
	m.revision++
	m.mu.Unlock()

	var errs []string
	for name, client := range clients {
		if err := client.Disconnect(); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", name, err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("mcp_tool: disconnect errors: %s", strings.Join(errs, "; "))
	}
	return nil
}

// DisconnectServer disconnects a single MCP server and removes its tools.
func (m *MCPToolManager) DisconnectServer(name string) error {
	m.mu.Lock()
	client, ok := m.clients[name]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("mcp_tool: server %q not found", name)
	}
	if m.registry != nil {
		m.registry.RemoveOwnedTools(m.serverOwners[name])
	}
	delete(m.clients, name)
	delete(m.failures, name)
	delete(m.serverOwners, name)
	delete(m.sessionServers, name)

	// Remove tools belonging to this server.
	for toolName, info := range m.tools {
		if info.ServerName == name {
			delete(m.tools, toolName)
		}
	}
	m.revision++
	m.mu.Unlock()

	return client.Disconnect()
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

// InventorySnapshot returns manager inventory, health and tools under one
// manager generation. Failed configured servers remain inspectable even when
// they never reached the live client map.
func (m *MCPToolManager) InventorySnapshot() MCPInventorySnapshot {
	if m == nil {
		return MCPInventorySnapshot{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make(
		map[string]struct{},
		len(m.clients)+len(m.failures)+len(m.configuredInspection),
	)
	for name := range m.clients {
		names[name] = struct{}{}
	}
	for name := range m.failures {
		names[name] = struct{}{}
	}
	for name := range m.configuredInspection {
		names[name] = struct{}{}
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)

	snapshot := MCPInventorySnapshot{
		Revision: m.revision,
		Source:   m.inventorySource,
		Servers:  make([]MCPServerSnapshot, 0, len(ordered)),
	}
	for _, name := range ordered {
		server := MCPServerSnapshot{
			Name:   name,
			Source: "runtime-manager",
			Status: "failed",
			Health: "unavailable",
		}
		if enabled, configured := m.configuredInspection[name]; configured {
			server.Source = "configuration"
			server.Status = "configured"
			if !enabled {
				server.Status = "disabled"
			}
			server.Health = "unprobed"
			server.Diagnostic = "inspection_only_no_connection"
		}
		if client := m.clients[name]; client != nil {
			server.Source = "runtime-manager"
			server.Status = string(client.Status())
			if client.IsConnected() {
				server.Health = "healthy"
			}
		}
		if failure := m.failures[name]; failure != "" {
			server.Source = "runtime-manager"
			server.Diagnostic = failure
			if server.Health == "healthy" {
				server.Health = "degraded"
			} else {
				server.Status = "failed"
				server.Health = "unavailable"
			}
		}
		for _, info := range m.tools {
			if info.ServerName != name {
				continue
			}
			cloned := *info
			cloned.InputSchema = cloneMCPInputSchema(info.InputSchema)
			server.Tools = append(server.Tools, &cloned)
		}
		sort.Slice(server.Tools, func(i, j int) bool {
			return server.Tools[i].ToolName < server.Tools[j].ToolName
		})
		snapshot.Servers = append(snapshot.Servers, server)
	}
	return snapshot
}

func cloneMCPInputSchema(schema map[string]any) map[string]any {
	if schema == nil {
		return nil
	}
	cloned := make(map[string]any, len(schema))
	for key, value := range schema {
		cloned[key] = cloneMCPInputValue(value)
	}
	return cloned
}

func cloneMCPInputValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneMCPInputSchema(typed)
	case []any:
		cloned := make([]any, len(typed))
		for i := range typed {
			cloned[i] = cloneMCPInputValue(typed[i])
		}
		return cloned
	default:
		return value
	}
}

// CallTool invokes the named tool on its owning MCP server with the given arguments.
func (m *MCPToolManager) CallTool(ctx context.Context, toolName string, args map[string]any) (string, error) {
	return m.CallServerTool(ctx, "", toolName, args)
}

// CallServerTool invokes one tool, optionally requiring an exact server name.
// Raw tool names that are supplied by more than one server are ambiguous
// unless the caller provides serverName.
func (m *MCPToolManager) CallServerTool(
	ctx context.Context,
	serverName string,
	toolName string,
	args map[string]any,
) (string, error) {
	m.mu.RLock()
	var info *MCPToolInfo
	for _, candidate := range m.tools {
		if candidate.ToolName != toolName ||
			serverName != "" && candidate.ServerName != serverName {
			continue
		}
		if info != nil {
			m.mu.RUnlock()
			return "", fmt.Errorf("mcp_tool: tool %q is ambiguous", toolName)
		}
		info = candidate
	}
	if info == nil {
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

// ListResources returns resources from all connected servers, optionally filtered by server name.
func (m *MCPToolManager) ListResources(ctx context.Context, serverFilter string) ([]mcp.MCPResource, error) {
	m.mu.RLock()
	clients := make(map[string]*mcp.MCPClient, len(m.clients))
	for k, v := range m.clients {
		clients[k] = v
	}
	m.mu.RUnlock()

	var all []mcp.MCPResource
	for name, client := range clients {
		if serverFilter != "" && name != serverFilter {
			continue
		}
		resources, err := client.ListResources(ctx)
		if err != nil {
			continue // individual server failures are non-fatal
		}
		all = append(all, resources...)
	}
	return all, nil
}

// ReadResource reads a resource from the named server.
func (m *MCPToolManager) ReadResource(ctx context.Context, serverName, uri string) ([]mcp.ResourceContent, error) {
	m.mu.RLock()
	client, ok := m.clients[serverName]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("mcp: server %q not connected", serverName)
	}
	return client.ReadResource(ctx, uri)
}

// ListResourceTemplates returns resource templates from all connected servers, optionally filtered by server name.
func (m *MCPToolManager) ListResourceTemplates(ctx context.Context, serverFilter string) ([]mcp.MCPResourceTemplate, error) {
	m.mu.RLock()
	clients := make(map[string]*mcp.MCPClient, len(m.clients))
	for k, v := range m.clients {
		clients[k] = v
	}
	m.mu.RUnlock()

	var all []mcp.MCPResourceTemplate
	for name, client := range clients {
		if serverFilter != "" && name != serverFilter {
			continue
		}
		templates, err := client.ListResourceTemplates(ctx)
		if err != nil {
			continue
		}
		all = append(all, templates...)
	}
	return all, nil
}

// ListPrompts returns prompts from all connected servers, optionally filtered by server name.
func (m *MCPToolManager) ListPrompts(ctx context.Context, serverFilter string) ([]mcp.MCPPrompt, error) {
	m.mu.RLock()
	clients := make(map[string]*mcp.MCPClient, len(m.clients))
	for k, v := range m.clients {
		clients[k] = v
	}
	m.mu.RUnlock()

	var all []mcp.MCPPrompt
	for name, client := range clients {
		if serverFilter != "" && name != serverFilter {
			continue
		}
		prompts, err := client.ListPrompts(ctx)
		if err != nil {
			continue
		}
		all = append(all, prompts...)
	}
	return all, nil
}

// GetPrompt retrieves a specific prompt from the named server.
func (m *MCPToolManager) GetPrompt(ctx context.Context, serverName, promptName string, args map[string]string) (*mcp.MCPPromptResult, error) {
	m.mu.RLock()
	client, ok := m.clients[serverName]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("mcp: server %q not connected", serverName)
	}
	return client.GetPrompt(ctx, promptName, args)
}

// refreshServerTools re-fetches tools from the named server and updates the
// manager's tool map. Called by the tools/list_changed notification handler.
func (m *MCPToolManager) refreshServerTools(name string) {
	if m.refreshServerToolsOwned(name) {
		return
	}
	m.mu.RLock()
	client, ok := m.clients[name]
	m.mu.RUnlock()
	if !ok {
		return
	}

	tools, err := client.ListTools(context.Background())
	if err != nil {
		m.recordFailure(name, "tool_refresh_failed")
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Remove old tools from this server.
	for toolName, info := range m.tools {
		if info.ServerName == name {
			delete(m.tools, toolName)
		}
	}
	// Add refreshed tools.
	for _, t := range tools {
		m.tools[mcpToolMapKey(name, t.Name)] = &MCPToolInfo{
			ServerName:  name,
			ToolName:    t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		}
	}
	delete(m.failures, name)
	m.revision++
}

// ReconnectServer disconnects and reconnects a named server, re-discovering
// its tools. Useful for manual reconnection (e.g. /mcp restart <name>).
func (m *MCPToolManager) ReconnectServer(ctx context.Context, name string) error {
	m.mu.RLock()
	client, ok := m.clients[name]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("mcp_tool: server %q not found", name)
	}

	if err := client.Reconnect(ctx); err != nil {
		m.recordFailure(name, "reconnect_failed")
		return fmt.Errorf("mcp_tool: failed to reconnect to server %q: %w", name, err)
	}

	// Re-discover tools.
	tools, err := client.ListTools(ctx)
	if err != nil {
		m.recordFailure(name, "tool_discovery_failed")
		return fmt.Errorf("mcp_tool: failed to list tools after reconnect %q: %w", name, err)
	}

	m.mu.Lock()
	// Remove old tools from this server.
	for toolName, info := range m.tools {
		if info.ServerName == name {
			delete(m.tools, toolName)
		}
	}
	// Add new tools.
	for _, t := range tools {
		m.tools[mcpToolMapKey(name, t.Name)] = &MCPToolInfo{
			ServerName:  name,
			ToolName:    t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		}
	}
	delete(m.failures, name)
	m.revision++
	m.mu.Unlock()

	// Re-register tools changed handler.
	serverName := name // capture for closure
	client.SetOnToolsChanged(func() {
		m.refreshServerTools(serverName)
	})

	return nil
}

// ServerStatus returns the connection status of a named server.
func (m *MCPToolManager) ServerStatus(name string) (mcp.ServerStatus, error) {
	m.mu.RLock()
	client, ok := m.clients[name]
	m.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("mcp_tool: server %q not found", name)
	}
	return client.Status(), nil
}

// ListConnectedServerNames returns the names of all servers tracked by the manager.
func (m *MCPToolManager) ListConnectedServerNames() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.clients))
	for name := range m.clients {
		names = append(names, name)
	}
	return names
}

// ServerToolCount returns the number of tools provided by the named server.
func (m *MCPToolManager) ServerToolCount(name string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	count := 0
	for _, info := range m.tools {
		if info.ServerName == name {
			count++
		}
	}
	return count
}

// ServerTools returns all tools provided by the named server.
func (m *MCPToolManager) ServerTools(name string) []*MCPToolInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*MCPToolInfo
	for _, info := range m.tools {
		if info.ServerName == name {
			result = append(result, info)
		}
	}
	return result
}

// ListMcpResourcesTool returns a tool that lists resources from connected MCP servers.
// Mirrors reference ListMcpResourcesTool.
func ListMcpResourcesTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "ListMcpResourcesTool",
			Desc: "Lists available resources from configured MCP servers.\n" +
				"Each resource object includes a 'server' field indicating which server it's from.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"server": {Type: schema.String, Desc: "Optional server name to filter resources by"},
			}),
		},
		Execute: func(input string) (string, error) {
			return executeListMCPResources(context.Background(), input, DefaultMCPManager)
		},
		ExecuteCtx: func(ctx context.Context, input string) (string, error) {
			return executeListMCPResources(ctx, input, MCPManagerFromCtx(ctx))
		},
		IsConcurrencySafe: func(input map[string]any) bool { return true },
	}
}

func executeListMCPResources(ctx context.Context, input string, manager *MCPToolManager) (string, error) {
	var params struct {
		Server string `json:"server"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("invalid params: %w", err)
	}
	if manager == nil {
		return "[]", nil
	}
	resources, err := manager.ListResources(ctx, params.Server)
	if err != nil {
		return "", err
	}
	if len(resources) == 0 {
		return "No resources found from connected MCP servers.", nil
	}
	out, err := json.Marshal(resources)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ReadMcpResourceTool returns a tool that reads a specific MCP resource.
// Mirrors reference ReadMcpResourceTool.
func ReadMcpResourceTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "ReadMcpResourceTool",
			Desc: "Reads a specific resource from an MCP server.\n" +
				"- server: The name of the MCP server to read from\n" +
				"- uri: The URI of the resource to read",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"server": {Type: schema.String, Desc: "The MCP server name", Required: true},
				"uri":    {Type: schema.String, Desc: "The resource URI to read", Required: true},
			}),
		},
		Execute: func(input string) (string, error) {
			return executeReadMCPResource(context.Background(), input, DefaultMCPManager)
		},
		ExecuteCtx: func(ctx context.Context, input string) (string, error) {
			return executeReadMCPResource(ctx, input, MCPManagerFromCtx(ctx))
		},
		IsConcurrencySafe: func(input map[string]any) bool { return true },
	}
}

func executeReadMCPResource(ctx context.Context, input string, manager *MCPToolManager) (string, error) {
	var params struct {
		Server string `json:"server"`
		URI    string `json:"uri"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("invalid params: %w", err)
	}
	if params.Server == "" {
		return "", fmt.Errorf("server parameter is required")
	}
	if params.URI == "" {
		return "", fmt.Errorf("uri parameter is required")
	}
	if manager == nil {
		return "", fmt.Errorf("MCP manager not initialized")
	}
	contents, err := manager.ReadResource(ctx, params.Server, params.URI)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(map[string]any{"contents": contents})
	if err != nil {
		return "", err
	}
	return string(out), nil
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
		ExecuteCtx: func(ctx context.Context, input string) (string, error) {
			return executeMCPToolWithManager(ctx, input, MCPManagerFromCtx(ctx))
		},
		IsConcurrencySafe: func(input map[string]any) bool {
			return true
		},
	}
}

func executeMCPTool(input string) (string, error) {
	return executeMCPToolWithManager(context.Background(), input, DefaultMCPManager)
}

func executeMCPToolWithManager(ctx context.Context, input string, manager *MCPToolManager) (string, error) {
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

	if manager == nil {
		return "", fmt.Errorf("mcp_tool: MCP manager not initialized")
	}

	return manager.CallServerTool(ctx, params.Server, params.Tool, params.Arguments)
}

// RegisterToolsInRegistry registers all discovered MCP tools as first-class
// tools in the given Registry with `mcp__server__tool` naming convention.
// This ensures MCP tools go through the same permission check path as
// built-in tools. Mirrors the reference's MCP tool registration into the
// main tool surface.
func (m *MCPToolManager) RegisterToolsInRegistry(registry *Registry) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, info := range m.tools {
		registeredName := fmt.Sprintf("mcp__%s__%s", mcp.NormalizeNameForMCP(info.ServerName), mcp.NormalizeNameForMCP(info.ToolName))
		toolInfo := info // capture for closure
		impl := ToolImpl{
			Info: &schema.ToolInfo{
				Name: registeredName,
				Desc: toolInfo.Description,
			},
			Execute: func(input string) (string, error) {
				return executeRegisteredMCPTool(context.Background(), input, registeredName, toolInfo, m)
			},
			ExecuteCtx: func(ctx context.Context, input string) (string, error) {
				manager := MCPManagerFromCtx(ctx)
				if manager == nil {
					manager = m
				}
				return executeRegisteredMCPTool(ctx, input, registeredName, toolInfo, manager)
			},
			IsConcurrencySafe: func(input map[string]any) bool {
				return true
			},
			Capabilities: ToolCapabilities{
				Declared:   true,
				Origin:     ToolOriginMCP,
				ActionKind: ToolActionDynamic,
				Network:    true,
				Dynamic:    true,
			},
		}

		// Build ParamsOneOf from the tool's InputSchema if available
		if toolInfo.InputSchema != nil {
			if props, ok := toolInfo.InputSchema["properties"].(map[string]any); ok {
				params := make(map[string]*schema.ParameterInfo)
				for paramName, paramVal := range props {
					pi := &schema.ParameterInfo{}
					if pm, ok := paramVal.(map[string]any); ok {
						if desc, ok := pm["description"].(string); ok {
							pi.Desc = desc
						}
						if t, ok := pm["type"].(string); ok {
							switch t {
							case "string":
								pi.Type = schema.String
							case "number":
								pi.Type = schema.Number
							case "integer":
								pi.Type = schema.Integer
							case "boolean":
								pi.Type = schema.Boolean
							case "array":
								pi.Type = schema.Array
							case "object":
								pi.Type = schema.Object
							}
						}
					}
					params[paramName] = pi
				}
				// Mark required params
				if reqList, ok := toolInfo.InputSchema["required"].([]any); ok {
					for _, r := range reqList {
						if rName, ok := r.(string); ok {
							if p, exists := params[rName]; exists {
								p.Required = true
							}
						}
					}
				}
				impl.Info.ParamsOneOf = schema.NewParamsOneOfByParams(params)
			}
		}

		registry.Register(impl)
	}
}

func executeRegisteredMCPTool(ctx context.Context, input, registeredName string, toolInfo *MCPToolInfo, manager *MCPToolManager) (string, error) {
	var args map[string]any
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", fmt.Errorf("mcp tool %s: invalid input: %w", registeredName, err)
	}
	if manager == nil {
		return "", fmt.Errorf("mcp tool %s: MCP manager not initialized", registeredName)
	}
	return manager.CallServerTool(
		ctx,
		toolInfo.ServerName,
		toolInfo.ToolName,
		args,
	)
}

// InitMCP loads MCP configuration from the project directory, connects to all
// enabled servers, and makes their tools available via DefaultMCPManager.
// If registry is non-nil, discovered tools are also registered as first-class
// entries with mcp__server__tool naming so they go through normal permission checks.
func InitMCP(ctx context.Context, projectDir string, registry *Registry) error {
	manager, err := InitMCPManager(ctx, projectDir, registry)
	if err != nil {
		return err
	}
	globalMCPMu.Lock()
	DefaultMCPManager = manager
	globalMCPMu.Unlock()
	return nil
}

// InitMCPManager initializes an engine-scoped MCP manager without mutating the
// process-wide compatibility singleton.
func InitMCPManager(ctx context.Context, projectDir string, registry *Registry) (*MCPToolManager, error) {
	manager := NewMCPToolManager()
	cfg, err := mcp.LoadMCPConfig(projectDir)
	if err != nil {
		return manager, fmt.Errorf("mcp_tool: failed to load config: %w", err)
	}

	if cfg == nil || cfg.IsEmpty() {
		return manager, nil
	}

	enabledServers := cfg.EnabledServers()
	for name, serverCfg := range enabledServers {
		sc := serverCfg.ToServerConfig()
		if err := manager.ConnectServer(ctx, name, &sc); err != nil {
			// Log but don't fail on individual server connection errors.
			// The agent can still use tools from other successfully connected servers.
			continue
		}
	}

	// Register MCP tools as first-class registry entries so they go through
	// the normal permission check path in tool_execution.go.
	if registry != nil {
		manager.RegisterToolsInRegistry(registry)
	}

	return manager, nil
}

// McpAuthTool returns a pseudo-tool surfaced when an MCP server needs OAuth
// authentication. Triggering this tool starts the auth flow so the server's
// real tools become available. Mirrors the reference McpAuthTool.
func McpAuthTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "McpAuth",
			Desc: "Authenticate with an MCP server that requires OAuth or API key credentials. " +
				"Use this when an MCP server's tools are unavailable due to missing authentication. " +
				"After successful auth, the server's tools will become available.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"server_name": {Type: schema.String, Desc: "Name of the MCP server to authenticate with", Required: true},
				"auth_type":   {Type: schema.String, Desc: "Authentication type: 'oauth' or 'api_key'", Required: true},
				"credentials": {Type: schema.String, Desc: "API key value (for api_key auth type) or empty for OAuth flow"},
			}),
		},
		Execute: executeMcpAuth,
		ExecuteCtx: func(ctx context.Context, input string) (string, error) {
			return executeMcpAuthWithManager(input, MCPManagerFromCtx(ctx))
		},
	}
}

func executeMcpAuth(input string) (string, error) {
	return executeMcpAuthWithManager(input, DefaultMCPManager)
}

func executeMcpAuthWithManager(input string, manager *MCPToolManager) (string, error) {
	var params struct {
		ServerName  string `json:"server_name"`
		AuthType    string `json:"auth_type"`
		Credentials string `json:"credentials"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("invalid McpAuth input: %w", err)
	}
	if params.ServerName == "" {
		return "", fmt.Errorf("server_name is required")
	}
	if params.AuthType != "oauth" && params.AuthType != "api_key" {
		return "", fmt.Errorf("auth_type must be 'oauth' or 'api_key'")
	}

	if manager == nil {
		return "", fmt.Errorf("MCP manager not initialized")
	}

	manager.mu.RLock()
	client, exists := manager.clients[params.ServerName]
	manager.mu.RUnlock()

	if !exists {
		return "", fmt.Errorf("MCP server %q not found", params.ServerName)
	}

	switch params.AuthType {
	case "api_key":
		if params.Credentials == "" {
			return "", fmt.Errorf("credentials (API key) required for api_key auth type")
		}
		// Store credential and reconnect
		if err := client.SetAPIKey(params.Credentials); err != nil {
			return "", fmt.Errorf("failed to set API key: %w", err)
		}
		return fmt.Sprintf("API key set for MCP server %q. Tools should now be available.", params.ServerName), nil

	case "oauth":
		// Initiate OAuth flow — returns the authorization URL for the user to visit
		authURL, err := client.InitiateOAuth() //nolint:staticcheck
		if err != nil {                        //nolint:staticcheck // InitiateOAuth is a stub that always errors
			return "", fmt.Errorf("failed to initiate OAuth for %q: %w", params.ServerName, err)
		}
		if authURL == "" { //nolint:staticcheck // InitiateOAuth is a stub; will be meaningful once implemented
			return fmt.Sprintf("OAuth flow initiated for %q but no URL returned. The server may complete auth automatically.", params.ServerName), nil
		}
		return fmt.Sprintf("Please visit this URL to authorize MCP server %q:\n%s\n\nAfter authorization, the server's tools will become available.", params.ServerName, authURL), nil

	default:
		return "", fmt.Errorf("unsupported auth_type: %s", params.AuthType)
	}
}

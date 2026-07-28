package tools

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/mcp"
)

const sessionMCPLaunchConcurrency = 4

var mcpManagerSequence atomic.Uint64

var (
	errMCPToolIdentityInvalid = errors.New("MCP tool registration identity is invalid")
	errMCPToolNameCollision   = errors.New("MCP tool registration identity collides")
)

// SessionMCPServer is one already-validated, transient ACP stdio descriptor.
// DescriptorIndex is the only request identity admitted into setup errors.
type SessionMCPServer struct {
	DescriptorIndex int
	Name            string
	Config          mcp.ServerConfig
}

// SessionMCPSetupError is deliberately bounded so command, arguments,
// environment values, and project configuration facts cannot reach ACP errors.
type SessionMCPSetupError struct {
	DescriptorIndex int
	Reason          string
}

func (e *SessionMCPSetupError) Error() string {
	if e == nil {
		return "session MCP setup failed"
	}
	return fmt.Sprintf(
		"session MCP descriptor %d failed: %s",
		e.DescriptorIndex,
		e.Reason,
	)
}

func nextMCPManagerID() uint64 {
	return mcpManagerSequence.Add(1)
}

func mcpToolMapKey(serverName, toolName string) string {
	return serverName + "\x00" + toolName
}

func mcpRegisteredToolName(serverName, toolName string) string {
	return fmt.Sprintf(
		"mcp__%s__%s",
		mcp.NormalizeNameForMCP(serverName),
		mcp.NormalizeNameForMCP(toolName),
	)
}

func (m *MCPToolManager) ownerForServerLocked(name string) string {
	if owner := m.serverOwners[name]; owner != "" {
		return owner
	}
	owner := fmt.Sprintf("mcp-manager-%d-server-%d", m.managerID, len(m.serverOwners)+1)
	m.serverOwners[name] = owner
	return owner
}

type preparedSessionMCPClient struct {
	spec   SessionMCPServer
	client *mcp.MCPClient
	tools  []mcp.MCPTool
}

// PrepareSessionMCPManager creates one unpublished combined project/client
// manager, prepares all client descriptors with bounded concurrency, and
// publishes one collision-free registry generation. The caller owns the
// returned manager and must DisconnectAll on abort.
func PrepareSessionMCPManager(
	ctx context.Context,
	projectDir string,
	registry *Registry,
	servers []SessionMCPServer,
) (*MCPToolManager, error) {
	if len(servers) == 0 {
		return nil, errors.New("session MCP setup requires at least one descriptor")
	}
	if registry == nil {
		return nil, &SessionMCPSetupError{
			DescriptorIndex: servers[0].DescriptorIndex,
			Reason:          "registry_unavailable",
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	projectConfig, err := mcp.LoadMCPConfig(projectDir)
	if err != nil {
		return nil, &SessionMCPSetupError{
			DescriptorIndex: servers[0].DescriptorIndex,
			Reason:          "project_config_invalid",
		}
	}
	if conflict := sessionMCPSourceConflict(projectConfig, servers); conflict >= 0 {
		return nil, &SessionMCPSetupError{
			DescriptorIndex: conflict,
			Reason:          "server_name_conflict",
		}
	}

	manager := NewMCPToolManager()
	expectedGeneration := registry.Generation()
	if projectConfig != nil {
		projectNames := make([]string, 0, len(projectConfig.EnabledServers()))
		for name := range projectConfig.EnabledServers() {
			projectNames = append(projectNames, name)
		}
		sort.Strings(projectNames)
		for _, name := range projectNames {
			config := projectConfig.EnabledServers()[name].ToServerConfig()
			// Generic project configuration retains its tolerant failure policy.
			_ = manager.ConnectServer(ctx, name, &config)
		}
	}

	prepared, setupErr := prepareSessionMCPClients(ctx, servers)
	if setupErr != nil {
		_ = manager.DisconnectAll()
		return nil, setupErr
	}

	manager.mu.Lock()
	sessionDescriptorIndexes := make(map[string]int, len(prepared))
	for _, result := range prepared {
		manager.clients[result.spec.Name] = result.client
		manager.sessionServers[result.spec.Name] = cloneSessionMCPServer(result.spec)
		sessionDescriptorIndexes[result.spec.Name] = result.spec.DescriptorIndex
		manager.ownerForServerLocked(result.spec.Name)
		for _, tool := range result.tools {
			manager.tools[mcpToolMapKey(result.spec.Name, tool.Name)] = &MCPToolInfo{
				ServerName:  result.spec.Name,
				ToolName:    tool.Name,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
			}
		}
	}
	for name, client := range manager.clients {
		manager.ownerForServerLocked(name)
		manager.installSessionCallbacks(name, client)
		if !client.IsConnected() {
			for key, info := range manager.tools {
				if info.ServerName == name {
					delete(manager.tools, key)
				}
			}
			delete(manager.clients, name)
			manager.failures[name] = "connection_closed"
			descriptorIndex, required := sessionDescriptorIndexes[name]
			if !required {
				// Project configuration keeps its established tolerant policy:
				// a project server that closes during combined setup is omitted
				// without aborting the client-supplied descriptor set.
				continue
			}
			manager.mu.Unlock()
			_ = manager.DisconnectAll()
			return nil, &SessionMCPSetupError{
				DescriptorIndex: descriptorIndex,
				Reason:          "connection_closed",
			}
		}
	}
	additions, buildErr := manager.registryToolImplementationsLocked()
	if buildErr != nil {
		manager.mu.Unlock()
		_ = manager.DisconnectAll()
		reason := "tool_name_invalid"
		if errors.Is(buildErr, errMCPToolNameCollision) {
			reason = "tool_name_collision"
		}
		return nil, &SessionMCPSetupError{
			DescriptorIndex: servers[0].DescriptorIndex,
			Reason:          reason,
		}
	}
	manager.registry = registry
	if _, err := registry.ReplaceOwnedTools(
		expectedGeneration,
		nil,
		additions,
	); err != nil {
		manager.registry = nil
		manager.mu.Unlock()
		_ = manager.DisconnectAll()
		reason := "registry_changed"
		if errors.Is(err, ErrRegistryNameCollision) {
			reason = "tool_name_collision"
		}
		return nil, &SessionMCPSetupError{
			DescriptorIndex: servers[0].DescriptorIndex,
			Reason:          reason,
		}
	}
	manager.revision++
	manager.mu.Unlock()
	return manager, nil
}

func sessionMCPSourceConflict(
	projectConfig *mcp.MCPConfig,
	servers []SessionMCPServer,
) int {
	raw := make(map[string]struct{})
	normalized := make(map[string]struct{})
	if projectConfig != nil {
		for name := range projectConfig.EnabledServers() {
			raw[name] = struct{}{}
			normalized[mcp.NormalizeNameForMCP(name)] = struct{}{}
		}
	}
	for _, server := range servers {
		if _, exists := raw[server.Name]; exists {
			return server.DescriptorIndex
		}
		if _, exists := normalized[mcp.NormalizeNameForMCP(server.Name)]; exists {
			return server.DescriptorIndex
		}
		raw[server.Name] = struct{}{}
		normalized[mcp.NormalizeNameForMCP(server.Name)] = struct{}{}
	}
	return -1
}

func prepareSessionMCPClients(
	ctx context.Context,
	servers []SessionMCPServer,
) ([]preparedSessionMCPClient, error) {
	results := make([]preparedSessionMCPClient, len(servers))
	reasons := make([]string, len(servers))
	launchSlots := make(chan struct{}, sessionMCPLaunchConcurrency)
	var wait sync.WaitGroup
	for index := range servers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			select {
			case launchSlots <- struct{}{}:
				defer func() { <-launchSlots }()
			case <-ctx.Done():
				reasons[index] = sessionMCPContextReason(ctx)
				return
			}
			if err := ctx.Err(); err != nil {
				reasons[index] = sessionMCPContextReason(ctx)
				return
			}
			spec := cloneSessionMCPServer(servers[index])
			client := mcp.NewMCPClient(spec.Config)
			if err := client.Connect(ctx); err != nil {
				reasons[index] = sessionMCPConnectReason(ctx)
				return
			}
			tools, err := client.ListTools(ctx)
			if err != nil {
				_ = client.Disconnect()
				reasons[index] = sessionMCPDiscoveryReason(ctx)
				return
			}
			results[index] = preparedSessionMCPClient{
				spec:   spec,
				client: client,
				tools:  tools,
			}
		}()
	}
	wait.Wait()

	for index, reason := range reasons {
		if reason == "" {
			continue
		}
		for _, result := range results {
			if result.client != nil {
				_ = result.client.Disconnect()
			}
		}
		return nil, &SessionMCPSetupError{
			DescriptorIndex: servers[index].DescriptorIndex,
			Reason:          reason,
		}
	}
	return results, nil
}

func sessionMCPContextReason(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "setup_timeout"
	}
	return "setup_canceled"
}

func sessionMCPConnectReason(ctx context.Context) string {
	if ctx.Err() != nil {
		return sessionMCPContextReason(ctx)
	}
	return "connect_failed"
}

func sessionMCPDiscoveryReason(ctx context.Context) string {
	if ctx.Err() != nil {
		return sessionMCPContextReason(ctx)
	}
	return "tool_discovery_failed"
}

func cloneSessionMCPServer(server SessionMCPServer) SessionMCPServer {
	cloned := server
	cloned.Config.Args = append([]string(nil), server.Config.Args...)
	if server.Config.Env != nil {
		cloned.Config.Env = make(map[string]string, len(server.Config.Env))
		for name, value := range server.Config.Env {
			cloned.Config.Env[name] = value
		}
	}
	return cloned
}

func (m *MCPToolManager) installSessionCallbacks(
	serverName string,
	client *mcp.MCPClient,
) {
	if m == nil || client == nil {
		return
	}
	client.SetOnToolsChanged(func() {
		m.refreshServerTools(serverName)
	})
	client.SetOnClose(func() {
		m.handleServerClose(serverName, client)
	})
}

func (m *MCPToolManager) handleServerClose(
	serverName string,
	client *mcp.MCPClient,
) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.clients[serverName] != client {
		m.mu.Unlock()
		return
	}
	if m.registry != nil {
		m.registry.RemoveOwnedTools(m.serverOwners[serverName])
	}
	for key, info := range m.tools {
		if info.ServerName == serverName {
			delete(m.tools, key)
		}
	}
	if m.failures == nil {
		m.failures = make(map[string]string)
	}
	m.failures[serverName] = "connection_closed"
	m.revision++
	m.mu.Unlock()
}

func (m *MCPToolManager) registryToolImplementationsLocked() ([]ToolImpl, error) {
	infos := make([]*MCPToolInfo, 0, len(m.tools))
	for _, info := range m.tools {
		infos = append(infos, info)
	}
	if err := validateMCPToolInfos(infos); err != nil {
		return nil, err
	}
	sort.Slice(infos, func(i, j int) bool {
		return mcpRegisteredToolName(
			infos[i].ServerName,
			infos[i].ToolName,
		) < mcpRegisteredToolName(
			infos[j].ServerName,
			infos[j].ToolName,
		)
	})
	additions := make([]ToolImpl, 0, len(infos))
	for _, info := range infos {
		owner := m.serverOwners[info.ServerName]
		if owner == "" {
			return nil, errMCPToolIdentityInvalid
		}
		additions = append(
			additions,
			registeredMCPToolImpl(m, info, owner),
		)
	}
	return additions, nil
}

func validateMCPToolInfos(infos []*MCPToolInfo) error {
	names := make(map[string]struct{}, len(infos))
	for _, info := range infos {
		if info == nil ||
			info.ServerName == "" ||
			info.ToolName == "" ||
			mcp.NormalizeNameForMCP(info.ToolName) == "" {
			return errMCPToolIdentityInvalid
		}
		name := mcpRegisteredToolName(info.ServerName, info.ToolName)
		if _, duplicate := names[name]; duplicate {
			return errMCPToolNameCollision
		}
		names[name] = struct{}{}
	}
	return nil
}

func registeredMCPToolImpl(
	manager *MCPToolManager,
	toolInfo *MCPToolInfo,
	owner string,
) ToolImpl {
	registeredName := mcpRegisteredToolName(
		toolInfo.ServerName,
		toolInfo.ToolName,
	)
	impl := ToolImpl{
		Info: &schema.ToolInfo{
			Name: registeredName,
			Desc: toolInfo.Description,
		},
		Execute: func(input string) (string, error) {
			return executeRegisteredMCPTool(
				context.Background(),
				input,
				registeredName,
				toolInfo,
				manager,
			)
		},
		ExecuteCtx: func(ctx context.Context, input string) (string, error) {
			active := MCPManagerFromCtx(ctx)
			if active == nil {
				active = manager
			}
			return executeRegisteredMCPTool(
				ctx,
				input,
				registeredName,
				toolInfo,
				active,
			)
		},
		IsConcurrencySafe: func(map[string]any) bool {
			return true
		},
		Capabilities: ToolCapabilities{
			Declared:   true,
			Origin:     ToolOriginMCP,
			ActionKind: ToolActionDynamic,
			Network:    true,
			Dynamic:    true,
		},
		RegistrationOwner: owner,
	}
	if toolInfo.InputSchema == nil {
		return impl
	}
	properties, ok := toolInfo.InputSchema["properties"].(map[string]any)
	if !ok {
		return impl
	}
	params := make(map[string]*schema.ParameterInfo)
	for name, value := range properties {
		parameter := &schema.ParameterInfo{}
		if definition, ok := value.(map[string]any); ok {
			if description, ok := definition["description"].(string); ok {
				parameter.Desc = description
			}
			switch definition["type"] {
			case "string":
				parameter.Type = schema.String
			case "number":
				parameter.Type = schema.Number
			case "integer":
				parameter.Type = schema.Integer
			case "boolean":
				parameter.Type = schema.Boolean
			case "array":
				parameter.Type = schema.Array
			case "object":
				parameter.Type = schema.Object
			}
		}
		params[name] = parameter
	}
	if required, ok := toolInfo.InputSchema["required"].([]any); ok {
		for _, value := range required {
			name, ok := value.(string)
			if !ok {
				continue
			}
			if parameter := params[name]; parameter != nil {
				parameter.Required = true
			}
		}
	}
	impl.Info.ParamsOneOf = schema.NewParamsOneOfByParams(params)
	return impl
}

// EnsureSessionServers reconnects only missing members of the exact
// process-local descriptor set. Every new child is prepared before one atomic
// registry publication, so a failed reconnect cannot expose a partial set.
func (m *MCPToolManager) EnsureSessionServers(ctx context.Context) error {
	if m == nil {
		return errors.New("session MCP manager is unavailable")
	}
	m.mu.RLock()
	var missing []SessionMCPServer
	for name, spec := range m.sessionServers {
		client := m.clients[name]
		if client == nil || !client.IsConnected() {
			missing = append(missing, cloneSessionMCPServer(spec))
		}
	}
	registry := m.registry
	m.mu.RUnlock()
	if len(missing) == 0 {
		return nil
	}
	sort.Slice(missing, func(i, j int) bool {
		return missing[i].DescriptorIndex < missing[j].DescriptorIndex
	})
	if registry == nil {
		return &SessionMCPSetupError{
			DescriptorIndex: missing[0].DescriptorIndex,
			Reason:          "registry_unavailable",
		}
	}

	expectedGeneration := registry.Generation()
	prepared, err := prepareSessionMCPClients(ctx, missing)
	if err != nil {
		return err
	}
	for _, result := range prepared {
		m.installSessionCallbacks(result.spec.Name, result.client)
	}
	m.mu.RLock()
	beforePublish := m.beforeSessionReconnectForTest
	m.mu.RUnlock()
	if beforePublish != nil {
		clients := make([]*mcp.MCPClient, 0, len(prepared))
		for _, result := range prepared {
			clients = append(clients, result.client)
		}
		beforePublish(clients)
	}

	m.mu.Lock()
	owners := make([]string, 0, len(prepared))
	additions := make([]ToolImpl, 0)
	for _, result := range prepared {
		owner := m.ownerForServerLocked(result.spec.Name)
		owners = append(owners, owner)
		// Stage the prepared client while holding the manager lock before the
		// liveness check. If it closes after the check, its callback blocks on
		// this lock and removes any generation published below.
		m.clients[result.spec.Name] = result.client
		serverInfos := make([]*MCPToolInfo, 0, len(result.tools))
		for _, tool := range result.tools {
			info := &MCPToolInfo{
				ServerName:  result.spec.Name,
				ToolName:    tool.Name,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
			}
			serverInfos = append(serverInfos, info)
			additions = append(
				additions,
				registeredMCPToolImpl(m, info, owner),
			)
		}
		if err := validateMCPToolInfos(serverInfos); err != nil {
			reason := "tool_name_invalid"
			if errors.Is(err, errMCPToolNameCollision) {
				reason = "tool_name_collision"
			}
			m.failPreparedSessionReconnectLocked(
				prepared,
				owners,
				"reconnect_failed",
			)
			m.mu.Unlock()
			disconnectPreparedSessionClients(prepared)
			return &SessionMCPSetupError{
				DescriptorIndex: result.spec.DescriptorIndex,
				Reason:          reason,
			}
		}
	}
	for _, result := range prepared {
		if result.client.IsConnected() {
			continue
		}
		m.failPreparedSessionReconnectLocked(
			prepared,
			owners,
			"connection_closed",
		)
		m.mu.Unlock()
		disconnectPreparedSessionClients(prepared)
		return &SessionMCPSetupError{
			DescriptorIndex: result.spec.DescriptorIndex,
			Reason:          "connection_closed",
		}
	}
	if _, replaceErr := registry.ReplaceOwnedTools(
		expectedGeneration,
		owners,
		additions,
	); replaceErr != nil {
		m.failPreparedSessionReconnectLocked(
			prepared,
			owners,
			"reconnect_failed",
		)
		m.mu.Unlock()
		disconnectPreparedSessionClients(prepared)
		reason := "registry_changed"
		if errors.Is(replaceErr, ErrRegistryNameCollision) {
			reason = "tool_name_collision"
		}
		return &SessionMCPSetupError{
			DescriptorIndex: missing[0].DescriptorIndex,
			Reason:          reason,
		}
	}
	for _, result := range prepared {
		m.clients[result.spec.Name] = result.client
		delete(m.failures, result.spec.Name)
		for _, tool := range result.tools {
			m.tools[mcpToolMapKey(result.spec.Name, tool.Name)] = &MCPToolInfo{
				ServerName:  result.spec.Name,
				ToolName:    tool.Name,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
			}
		}
	}
	m.revision++
	m.mu.Unlock()
	return nil
}

func (m *MCPToolManager) failPreparedSessionReconnectLocked(
	prepared []preparedSessionMCPClient,
	owners []string,
	failure string,
) {
	if m.registry != nil {
		m.registry.RemoveOwnedTools(owners...)
	}
	for _, result := range prepared {
		for key, info := range m.tools {
			if info.ServerName == result.spec.Name {
				delete(m.tools, key)
			}
		}
		if m.clients[result.spec.Name] == result.client {
			delete(m.clients, result.spec.Name)
		}
		m.failures[result.spec.Name] = failure
	}
	m.revision++
}

func disconnectPreparedSessionClients(prepared []preparedSessionMCPClient) {
	for _, result := range prepared {
		_ = result.client.Disconnect()
	}
}

func (m *MCPToolManager) refreshServerToolsOwned(name string) bool {
	m.mu.RLock()
	client := m.clients[name]
	registry := m.registry
	owner := m.serverOwners[name]
	m.mu.RUnlock()
	if client == nil || registry == nil || owner == "" {
		return false
	}

	expectedGeneration := registry.Generation()
	discovered, err := client.ListTools(context.Background())
	if err != nil {
		m.failOwnedServer(name, client, owner, "tool_refresh_failed")
		return true
	}
	infos := make([]*MCPToolInfo, 0, len(discovered))
	additions := make([]ToolImpl, 0, len(discovered))
	for _, tool := range discovered {
		info := &MCPToolInfo{
			ServerName:  name,
			ToolName:    tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
		}
		infos = append(infos, info)
		additions = append(
			additions,
			registeredMCPToolImpl(m, info, owner),
		)
	}
	if err := validateMCPToolInfos(infos); err != nil {
		m.failOwnedServer(name, client, owner, "tool_refresh_failed")
		return true
	}
	m.mu.RLock()
	beforePublish := m.beforeOwnedRefreshPublishForTest
	m.mu.RUnlock()
	if beforePublish != nil {
		beforePublish()
	}

	m.mu.Lock()
	if m.clients[name] != client || m.serverOwners[name] != owner {
		m.mu.Unlock()
		return true
	}
	if _, err := registry.ReplaceOwnedTools(
		expectedGeneration,
		[]string{owner},
		additions,
	); err != nil {
		registry.RemoveOwnedTools(owner)
		for key, info := range m.tools {
			if info.ServerName == name {
				delete(m.tools, key)
			}
		}
		delete(m.clients, name)
		m.failures[name] = "tool_refresh_failed"
		m.revision++
		m.mu.Unlock()
		disconnectMCPClientAsync(client)
		return true
	}
	for key, info := range m.tools {
		if info.ServerName == name {
			delete(m.tools, key)
		}
	}
	for _, info := range infos {
		m.tools[mcpToolMapKey(name, info.ToolName)] = info
	}
	delete(m.failures, name)
	m.revision++
	m.mu.Unlock()
	return true
}

func (m *MCPToolManager) failOwnedServer(
	name string,
	client *mcp.MCPClient,
	owner string,
	category string,
) {
	m.mu.Lock()
	if m.clients[name] != client || m.serverOwners[name] != owner {
		m.mu.Unlock()
		return
	}
	if m.registry != nil {
		m.registry.RemoveOwnedTools(owner)
	}
	for key, info := range m.tools {
		if info.ServerName == name {
			delete(m.tools, key)
		}
	}
	delete(m.clients, name)
	m.failures[name] = category
	m.revision++
	m.mu.Unlock()
	disconnectMCPClientAsync(client)
}

func disconnectMCPClientAsync(client *mcp.MCPClient) {
	if client == nil {
		return
	}
	go func() {
		_ = client.Disconnect()
	}()
}

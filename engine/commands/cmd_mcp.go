package commands

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/tools"
)

// executeMCP implements /mcp — list connected MCP servers and manage them.
// Mirrors reference commands/mcp.tsx.
//
// Usage:
//
//	/mcp                              → list all servers and tools
//	/mcp <server>                     → show tools from a specific server
//	/mcp add <name> <cmd> [args...]   → add server to .mcp.json and connect
//	/mcp remove <name>                → disconnect and remove from .mcp.json
//	/mcp restart <name>               → reconnect a server
func executeMCP(ctx *CommandContext, args string) (*CommandResult, error) {
	args = strings.TrimSpace(args)

	// Parse subcommand.
	parts := strings.Fields(args)
	if len(parts) > 0 {
		switch parts[0] {
		case "add":
			return executeMCPAdd(ctx, parts[1:])
		case "remove":
			return executeMCPRemove(ctx, parts[1:])
		case "restart":
			return executeMCPRestart(ctx, parts[1:])
		}
	}

	// Default: list servers and tools.
	return executeMCPList(ctx, args)
}

// executeMCPAdd handles "/mcp add <name> <command> [args...]".
func executeMCPAdd(ctx *CommandContext, parts []string) (*CommandResult, error) {
	if len(parts) < 2 {
		return &CommandResult{Output: "Usage: /mcp add <name> <command> [args...]\n\nExample: /mcp add myserver npx -y @modelcontextprotocol/server-filesystem /tmp"}, nil
	}

	name := parts[0]
	command := parts[1]
	var cmdArgs []string
	if len(parts) > 2 {
		cmdArgs = parts[2:]
	}

	// Validate name.
	if err := mcp.ValidateServerName(name); err != nil {
		return &CommandResult{Output: fmt.Sprintf("Error: %v", err)}, nil
	}

	// Persist to .mcp.json.
	projectDir := ctx.CWD
	if err := mcp.AddServerToProjectConfig(projectDir, name, command, cmdArgs, nil); err != nil {
		return &CommandResult{Output: fmt.Sprintf("Error: %v", err)}, nil
	}

	// Try to connect immediately.
	mgr := getMCPManager(ctx)
	if mgr != nil {
		cfg := &mcp.ServerConfig{
			Name:    name,
			Command: command,
			Args:    cmdArgs,
			CWD:     projectDir,
		}
		if err := mgr.ConnectServer(context.Background(), name, cfg); err != nil {
			return &CommandResult{
				Output: fmt.Sprintf("Added %q to .mcp.json but failed to connect: %v\n\nServer will be available on next restart.", name, err),
			}, nil
		}
	}

	return &CommandResult{Output: fmt.Sprintf("Added and connected MCP server %q.", name)}, nil
}

// executeMCPRemove handles "/mcp remove <name>".
func executeMCPRemove(ctx *CommandContext, parts []string) (*CommandResult, error) {
	if len(parts) < 1 {
		return &CommandResult{Output: "Usage: /mcp remove <name>"}, nil
	}

	name := parts[0]

	// Disconnect if currently connected.
	mgr := getMCPManager(ctx)
	if mgr != nil {
		_ = mgr.DisconnectServer(name) // ignore error if not connected
	}

	// Remove from .mcp.json.
	projectDir := ctx.CWD
	if err := mcp.RemoveServerFromProjectConfig(projectDir, name); err != nil {
		return &CommandResult{Output: fmt.Sprintf("Error: %v", err)}, nil
	}

	return &CommandResult{Output: fmt.Sprintf("Removed MCP server %q.", name)}, nil
}

// executeMCPRestart handles "/mcp restart <name>".
func executeMCPRestart(ctx *CommandContext, parts []string) (*CommandResult, error) {
	if len(parts) < 1 {
		return &CommandResult{Output: "Usage: /mcp restart <name>"}, nil
	}

	name := parts[0]
	mgr := getMCPManager(ctx)
	if mgr == nil {
		return &CommandResult{Output: "No MCP tool manager available."}, nil
	}

	if err := mgr.ReconnectServer(context.Background(), name); err != nil {
		return &CommandResult{Output: fmt.Sprintf("Failed to restart %q: %v", name, err)}, nil
	}

	return &CommandResult{Output: fmt.Sprintf("Restarted MCP server %q.", name)}, nil
}

// executeMCPList lists connected servers and tools.
func executeMCPList(ctx *CommandContext, filter string) (*CommandResult, error) {
	mgr := getMCPManager(ctx)
	if mgr == nil {
		return &CommandResult{Output: "No MCP tool manager available.\n\nConfigure MCP servers in .mcp.json."}, nil
	}

	allTools := mgr.ListAvailableTools()
	if len(allTools) == 0 {
		return &CommandResult{Output: "No MCP servers connected.\n\nConfigure MCP servers in .mcp.json or use /mcp add."}, nil
	}

	// Group tools by server.
	byServer := make(map[string][]*tools.MCPToolInfo)
	for _, t := range allTools {
		byServer[t.ServerName] = append(byServer[t.ServerName], t)
	}

	// Sort server names.
	servers := make([]string, 0, len(byServer))
	for s := range byServer {
		servers = append(servers, s)
	}
	sort.Strings(servers)

	// Filter by server name if specified.
	if filter != "" {
		serverName := strings.TrimSpace(filter)
		found := false
		for _, s := range servers {
			if strings.EqualFold(s, serverName) {
				servers = []string{s}
				found = true
				break
			}
		}
		if !found {
			return &CommandResult{
				Output: fmt.Sprintf("No MCP server %q found.\n\nConnected servers: %s", serverName, strings.Join(servers, ", ")),
			}, nil
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("MCP Servers (%d connected, %d tools total):\n\n", len(byServer), len(allTools)))

	for _, server := range servers {
		serverTools := byServer[server]
		sort.Slice(serverTools, func(i, j int) bool {
			return serverTools[i].ToolName < serverTools[j].ToolName
		})

		sb.WriteString(fmt.Sprintf("  %s (%d tools):\n", server, len(serverTools)))
		for _, t := range serverTools {
			desc := t.Description
			if len(desc) > 60 {
				desc = desc[:57] + "..."
			}
			sb.WriteString(fmt.Sprintf("    %-30s %s\n", t.ToolName, desc))
		}
		sb.WriteString("\n")
	}

	return &CommandResult{Output: strings.TrimRight(sb.String(), "\n")}, nil
}

// getMCPManager retrieves the MCP tool manager from the engine context or the global default.
func getMCPManager(ctx *CommandContext) *tools.MCPToolManager {
	if ctx.Engine != nil {
		if eng, ok := ctx.Engine.(interface{ GetMCPManager() *tools.MCPToolManager }); ok {
			if m := eng.GetMCPManager(); m != nil {
				return m
			}
		}
	}
	// Fallback to global default.
	return tools.DefaultMCPManager
}

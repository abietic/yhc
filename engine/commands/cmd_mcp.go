package commands

import (
	"fmt"
	"sort"
	"strings"

	"github.com/abietic/yhc/tools"
)

// executeMCP implements /mcp — list connected MCP servers and their tools.
// Mirrors reference commands/mcp.tsx.
//
// Usage:
//
//	/mcp               → list all servers and tools
//	/mcp <server>      → show tools from a specific server
func executeMCP(ctx *CommandContext, args string) (*CommandResult, error) {
	mgr := getMCPManager(ctx)
	if mgr == nil {
		return &CommandResult{Output: "No MCP tool manager available.\n\nConfigure MCP servers in .claude/mcp.json."}, nil
	}

	allTools := mgr.ListAvailableTools()
	if len(allTools) == 0 {
		return &CommandResult{Output: "No MCP servers connected.\n\nConfigure MCP servers in .claude/mcp.json."}, nil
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
	if args != "" {
		serverName := strings.TrimSpace(args)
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
		// Sort tools within server.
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

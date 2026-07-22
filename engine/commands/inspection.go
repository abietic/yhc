package commands

import (
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
)

// RuntimeInspectionSnapshot is the single engine-owned read model for
// orchestration and extension inspection commands.
type RuntimeInspectionSnapshot struct {
	Tasks            tools.RuntimeTaskSnapshot
	AgentDefinitions map[string]AgentInfo
	AgentDiagnostic  string
	Skills           skills.Snapshot
	MCP              tools.MCPInventorySnapshot
	Hooks            *hooks.ShellHookConfig
	PromptCommands   PromptCommandGenerationSnapshot
}

// RuntimeInspectionProvider is implemented by the runtime that owns the
// inspected state. Commands never fall back to package-global managers.
type RuntimeInspectionProvider interface {
	RuntimeInspectionSnapshot() RuntimeInspectionSnapshot
}

func runtimeInspectionSnapshot(
	ctx *CommandContext,
) (RuntimeInspectionSnapshot, bool) {
	if ctx == nil || ctx.Engine == nil {
		return RuntimeInspectionSnapshot{}, false
	}
	provider, ok := ctx.Engine.(RuntimeInspectionProvider)
	if !ok || provider == nil {
		return RuntimeInspectionSnapshot{}, false
	}
	return provider.RuntimeInspectionSnapshot(), true
}

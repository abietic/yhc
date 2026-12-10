package engine

import (
	"context"
	"fmt"

	"github.com/abietic/yhc/engine/mcp"
	"github.com/abietic/yhc/tools"
)

type sessionMCPBinding struct {
	mcpManager     *tools.MCPToolManager
	ownsMCPManager bool
}

func (b sessionMCPBinding) retire() {
	if b.ownsMCPManager && b.mcpManager != nil {
		_ = b.mcpManager.DisconnectAll()
	}
}

type restoredSessionMCP struct {
	config    *mcp.MCPConfig
	preparing bool // protected by the engine mutex during descriptor setup
	prepared  *tools.MCPToolManager
}

// Staging may receive extra client descriptors. Its combined generation is
// prepared before replay, or a project-only configuration is admitted at commit.
func (e *QueryEngine) prepareProjectMCP(cwd string, staged bool, target *restoredSessionMCP) error {
	if staged || !e.currentSessionMCP().ownsMCPManager || e.toolRegistry == nil {
		if err := e.config.RuntimeProfile.ValidateInstalledMCP(cwd); err != nil {
			return fmt.Errorf("restore installed MCP servers: %w", err)
		}
		return nil
	}
	cfg, err := e.config.RuntimeProfile.LoadMCPConfig(cwd)
	if err != nil {
		return fmt.Errorf("restore MCP configuration: %w", err)
	}
	target.config = cfg
	return nil
}

func (e *QueryEngine) activateProjectMCP(ctx context.Context, cwd string, target *restoredSessionMCP) {
	current := e.currentSessionMCP()
	if target.prepared == nil && current.ownsMCPManager && e.toolRegistry != nil {
		// Identical server names must be released before registering B's tools.
		// All fallible configuration reads already finished during admission.
		current.retire()
		manager, _ := tools.InitMCPManagerWithConfigLoader(ctx, cwd, e.toolRegistry, e.executionBindings.StdioMCP(), func(string) (*mcp.MCPConfig, error) { return target.config, nil })
		e.publishSessionMCP(sessionMCPBinding{mcpManager: manager, ownsMCPManager: true})
		return
	}
	// Prepared descriptors are already published for replay. Borrowed handles
	// stay with their caller. In both cases publish B's skills to the child too.
	e.publishSessionMCP(current)
}

func (e *QueryEngine) publishSessionMCP(binding sessionMCPBinding) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sessionMCPBinding = binding
	if e.subagentExecutor != nil {
		e.subagentExecutor.bindProjectResources(e.skillRegistry, binding.mcpManager)
	}
}

func (e *QueryEngine) currentSessionMCP() sessionMCPBinding {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sessionMCPBinding
}

func (e *QueryEngine) stopMCPManager() { e.currentSessionMCP().retire() }

func (e *QueryEngine) initializeMCP(construction queryEngineConstructionOptions) {
	config := &e.config
	mcpManager := config.MCPManager
	e.ownsMCPManager = mcpManager == nil || config.OwnsMCPManager
	stdioMCPBinding := config.ExecutionBindings.StdioMCP()
	if mcpManager == nil {
		if construction.administration || construction.restoreStaging {
			mcpManager = tools.NewMCPToolManager()
		} else {
			mcpManager, _ = tools.InitMCPManagerWithConfigLoader(context.Background(), config.CWD, config.ToolRegistry, stdioMCPBinding, config.RuntimeProfile.LoadMCPConfig)
		}
	}
	if mcpManager == nil {
		mcpManager = tools.NewMCPToolManager()
	}
	e.mcpManager = mcpManager
	if digest := mcpManager.ExecutionBindingDigest(); digest == "" {
		if policyDigest := mcpManager.ExecutionPolicyDigest(); policyDigest != "" && policyDigest != stdioMCPBinding.PolicyDigest() {
			panic("engine: stdio MCP binding replacement rejected")
		}
		if err := mcpManager.BindExecutionBinding(stdioMCPBinding); err != nil {
			panic(fmt.Sprintf("engine: bind stdio MCP identity: %v", err))
		}
	} else if digest != stdioMCPBinding.Digest() {
		panic("engine: stdio MCP binding replacement rejected")
	}
}

// PrepareRestoreSessionMCP binds one already-restored staging engine to a
// combined project/client MCP generation before any ACP replay or command
// delivery. Commit adopts this exact manager; abort closes it without
// persistence or stale registry rows.
func (e *QueryEngine) PrepareRestoreSessionMCP(
	ctx context.Context,
	servers []tools.SessionMCPServer,
) error {
	if e == nil || e.restoreStaging == nil {
		return fmt.Errorf(
			"%w: MCP setup requires a restore staging owner",
			ErrRestoreStagingTransition,
		)
	}
	if len(servers) == 0 {
		return nil
	}

	lifecycle := e.restoreStaging
	lifecycle.mu.RLock()
	defer lifecycle.mu.RUnlock()
	if lifecycle.state != restoreStagingStateStaged ||
		lifecycle.closeDecisionSet {
		return fmt.Errorf(
			"%w: restore staging owner is not available",
			ErrRestoreStagingTransition,
		)
	}

	e.mu.Lock()
	activation := e.pendingRestoreActivation
	if activation == nil {
		e.mu.Unlock()
		return fmt.Errorf(
			"%w: no restored session is ready for MCP setup",
			ErrRestoreStagingTransition,
		)
	}
	if activation.rebind.mcp.preparing || activation.rebind.mcp.prepared != nil {
		e.mu.Unlock()
		return fmt.Errorf(
			"%w: restored session MCP setup is already prepared",
			ErrRestoreStagingTransition,
		)
	}
	activation.rebind.mcp.preparing = true
	defer func() {
		e.mu.Lock()
		activation.rebind.mcp.preparing = false
		e.mu.Unlock()
	}()
	cwd := activation.rebind.cwd
	registry := e.toolRegistry
	e.mu.Unlock()

	manager, err := tools.PrepareSessionMCPManagerWithConfigLoader(
		ctx,
		cwd,
		registry,
		servers,
		e.executionBindings.StdioMCP(), e.config.RuntimeProfile.LoadMCPConfig,
	)
	if err != nil {
		return err
	}

	e.mu.Lock()
	old := e.sessionMCPBinding
	activation.rebind.mcp.prepared = manager
	e.mu.Unlock()
	e.publishSessionMCP(sessionMCPBinding{mcpManager: manager, ownsMCPManager: true})
	old.retire()
	return nil
}

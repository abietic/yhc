package engine

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/abietic/yhc/engine/commands"
	enginecfg "github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/internal/identity"
	"github.com/abietic/yhc/tools"
)

// InspectionAdministrationConfig contains only the local, side-effect-free
// owners needed by diagnostics and extension CLI projections.
type InspectionAdministrationConfig struct {
	RuntimeProfile          *plugins.RuntimeProfile
	CWD                     string
	TranscriptDir           string
	Model                   string
	FallbackModel           string
	ModelResolver           ModelResolver
	PermissionMode          permission.Mode
	ToolRegistry            *tools.Registry
	MCPManager              *tools.MCPToolManager
	PluginDirs              []string
	DisableBundledWorkflows bool
	Clock                   func() time.Time
}

// NewInspectionAdministrationEngine creates a provider-free, connection-free
// QueryEngine host for the existing diagnostic, MCP inventory, and prompt
// command generation services. It loads one local prompt-command generation,
// but skips provider construction, MCP connection, skills, hooks, settings
// watchers, worktree recovery, Graph compilation, and long-lived services.
func NewInspectionAdministrationEngine(config InspectionAdministrationConfig) *QueryEngine {
	eng, err := OpenInspectionAdministrationEngine(config)
	if err != nil {
		panic(err)
	}
	return eng
}

// OpenInspectionAdministrationEngine returns tool composition errors before
// starting inspection. It never establishes an MCP connection.
func OpenInspectionAdministrationEngine(config InspectionAdministrationConfig) (*QueryEngine, error) {
	clock := config.Clock
	if clock == nil {
		clock = time.Now
	}
	transcriptDir := config.TranscriptDir
	if transcriptDir == "" {
		transcriptDir = filepath.Join(config.CWD, identity.ProjectDirName, "transcripts")
	}
	toolRegistry := config.ToolRegistry
	if toolRegistry == nil {
		var err error
		toolRegistry, err = config.RuntimeProfile.NewToolRegistry()
		if err != nil {
			return nil, err
		}
	}
	mcpManager := config.MCPManager
	ownsMCPManager := mcpManager == nil
	if mcpManager == nil {
		mcpManager = tools.NewMCPToolManager()
	}

	eng := &QueryEngine{
		config: QueryEngineConfig{
			RuntimeProfile:          config.RuntimeProfile,
			SessionID:               "inspection",
			ThreadID:                "inspection",
			RootSessionID:           "inspection",
			CWD:                     config.CWD,
			TranscriptDir:           transcriptDir,
			MemoryProjectRoot:       config.CWD,
			PermissionProjectRoot:   config.CWD,
			Model:                   config.Model,
			FallbackModel:           config.FallbackModel,
			ModelResolver:           config.ModelResolver,
			PermissionMode:          config.PermissionMode,
			ToolRegistry:            toolRegistry,
			MCPManager:              mcpManager,
			PluginDirs:              append([]string(nil), config.PluginDirs...),
			DisableBundledWorkflows: config.DisableBundledWorkflows,
			Clock:                   clock,
			CommandEntrypoint:       commands.EntrypointAdministration,
		},
		toolRegistry:       toolRegistry,
		sessionMCPBinding:  sessionMCPBinding{mcpManager: mcpManager, ownsMCPManager: ownsMCPManager},
		pluginDirs:         resolvePromptCommandDirs(config.PluginDirs, config.CWD),
		sessionStartedAt:   clock().UTC(),
		sessionStatus:      "inspection",
		asyncHookEvents:    make(chan QueryEvent, 64),
		asyncHookDone:      make(chan struct{}),
		administrationOnly: true,
	}
	module := eng.lifetime.module
	scope, err := plugins.OpenScope(
		module("inspection", nil, nil, sessionEffect{closeIngress, eng.quiesceSession}, sessionEffect{closeHooks, eng.stopSessionHooks}, sessionEffect{closeMCP, eng.stopMCPManager}),
		module("commands", []string{"inspection"}, func() { eng.ensureCommandRegistry(); _, _ = eng.ReloadPromptCommands() }),
	)
	if err != nil {
		return nil, err
	}
	eng.lifetime.scope = scope
	return eng, nil
}

func resolvePromptCommandDirs(configured []string, cwd string) []string {
	dirs := append([]string(nil), configured...)
	if len(dirs) != 0 {
		return dirs
	}
	dirs = plugins.DefaultPluginDirs(enginecfg.UserConfigDir(), cwd)
	projectPluginDir := filepath.Join(cwd, ".claude", "plugins")
	if !slices.Contains(dirs, projectPluginDir) {
		dirs = append(dirs, projectPluginDir)
	}
	return dirs
}

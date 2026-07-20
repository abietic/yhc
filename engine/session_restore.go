package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	enginecfg "github.com/abietic/yhc/engine/config"
	"github.com/abietic/yhc/engine/hooks"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/skills"
	"github.com/abietic/yhc/tools"
)

type resumedExecutionContext struct {
	cwd            string
	worktreePath   string
	worktreeBranch string
	additionalDirs []string
	warnings       []string
}

func (e *QueryEngine) resolveResumedExecutionContext(opts session.ResumeOptions, resumed *session.ResumedSession) resumedExecutionContext {
	e.mu.Lock()
	currentCWD := e.config.CWD
	e.mu.Unlock()
	metadata := resumed.Metadata
	resolved := resumedExecutionContext{
		cwd:            firstSessionValue(metadata.CWD, opts.ProjectDir, currentCWD),
		worktreePath:   strings.TrimSpace(metadata.WorktreePath),
		worktreeBranch: metadata.WorktreeBranch,
	}
	if resolved.worktreePath != "" {
		if isExistingSessionDirectory(resolved.worktreePath) {
			resolved.cwd = resolved.worktreePath
		} else {
			resolved.warnings = append(resolved.warnings, fmt.Sprintf(
				"worktree %s is unavailable; restored the original working directory instead", resolved.worktreePath,
			))
			resolved.worktreePath = ""
			resolved.worktreeBranch = ""
		}
	}
	if !isExistingSessionDirectory(resolved.cwd) {
		resolved.warnings = append(resolved.warnings, fmt.Sprintf(
			"working directory %s is unavailable; kept %s", resolved.cwd, currentCWD,
		))
		resolved.cwd = currentCWD
		resolved.worktreePath = ""
		resolved.worktreeBranch = ""
	}
	seen := map[string]struct{}{canonicalSessionDirectory(resolved.cwd): {}}
	for _, dir := range metadata.AdditionalDirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if !isExistingSessionDirectory(dir) {
			resolved.warnings = append(resolved.warnings, "ignored unavailable additional working directory "+dir)
			continue
		}
		key := canonicalSessionDirectory(dir)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		resolved.additionalDirs = append(resolved.additionalDirs, dir)
	}
	if metadata.PermissionMode != "" && !isPersistedPermissionMode(metadata.PermissionMode) {
		resolved.warnings = append(resolved.warnings, fmt.Sprintf(
			"unknown persisted permission mode %q; restored default mode", metadata.PermissionMode,
		))
	}
	return resolved
}

func isExistingSessionDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isPersistedPermissionMode(value string) bool {
	switch permission.Mode(value) {
	case permission.ModeDefault, permission.ModePlan, permission.ModeAcceptEdits,
		permission.ModeBypassPermissions, permission.ModeDontAsk, permission.ModeAuto,
		permission.ModeBubble:
		return true
	default:
		return false
	}
}

func (e *QueryEngine) reloadResumedExecutionContext(
	ctx context.Context,
	cwd string,
	shellHooks *hooks.ShellHookConfig,
) {
	if e == nil {
		return
	}
	if e.config.HookExecutor != nil {
		// RegisterShellHooks replaces the complete project shell-hook
		// generation. An empty config deliberately clears the host project's
		// hooks when the resumed project has none.
		e.config.HookExecutor.RegisterShellHooks(shellHooks)
	}
	rules, _ := permission.LoadPermissionRules(cwd)
	rules = append(
		rules,
		toolSelectionDenyRules(e.toolRegistry, e.config.ToolSelection)...,
	)
	registry, _ := skills.LoadDefaultSkills(cwd)
	definitions, _ := LoadAgentDefinitions(cwd)
	var reloadedMCP *tools.MCPToolManager
	if e.ownsMCPManager && e.toolRegistry != nil {
		reloadedMCP, _ = tools.InitMCPManager(ctx, cwd, e.toolRegistry)
	}

	e.mu.Lock()
	oldWatcher := e.settingsWatcher
	oldMCP := e.mcpManager
	e.permissionRules = permission.NewRulesEngine(rules)
	if registry != nil {
		e.skillRegistry = registry
		if e.toolRegistry != nil {
			e.toolRegistry.Register(tools.SkillToolForRegistry(registry))
		}
	}
	if reloadedMCP != nil {
		e.mcpManager = reloadedMCP
	}
	if e.subagentExecutor != nil {
		e.subagentExecutor.AgentDefinitions = definitions
		e.subagentExecutor.ParentApprovals = e.approvalTracker
		e.subagentExecutor.SkillRegistry = e.skillRegistry
		e.subagentExecutor.TaskManager = e.taskManager
		e.subagentExecutor.MCPManager = e.mcpManager
		e.subagentExecutor.ParentFileState = e.fileStateCache
	}
	watcher := enginecfg.NewSettingsWatcher(cwd, 0, func(*enginecfg.Settings) {
		current := e.GetCWD()
		updated, _ := permission.LoadPermissionRules(current)
		e.mu.Lock()
		updated = append(
			updated,
			toolSelectionDenyRules(
				e.toolRegistry,
				e.config.ToolSelection,
			)...,
		)
		e.permissionRules = permission.NewRulesEngine(updated)
		e.mu.Unlock()
	})
	e.settingsWatcher = watcher
	catalogPath := e.config.SessionCatalogPath
	transcriptDir := e.config.TranscriptDir
	clock := e.config.Clock
	e.mu.Unlock()

	if oldWatcher != nil {
		oldWatcher.Stop()
	}
	if reloadedMCP != nil && oldMCP != nil && oldMCP != reloadedMCP {
		_ = oldMCP.DisconnectAll()
	}
	watcher.Start()
	e.approvalTracker.RevokeAll()
	_ = e.approvalTracker.LoadFrom(filepath.Join(cwd, ".eino-agent", "approvals.json"))
	_ = session.RegisterSessionRoot(catalogPath, cwd, transcriptDir, clock())
}

func (e *QueryEngine) restoreSessionAgents(sessionID string, agentIDs []string) ([]session.RestoredAgent, []string) {
	if e == nil || e.agentRunner == nil || e.runtimeState == nil || len(agentIDs) == 0 {
		return nil, nil
	}
	restored := make([]session.RestoredAgent, 0, len(agentIDs))
	warnings := make([]string, 0)
	seen := make(map[string]struct{}, len(agentIDs))
	for _, agentID := range agentIDs {
		agentID = strings.TrimSpace(agentID)
		if agentID == "" {
			continue
		}
		if _, duplicate := seen[agentID]; duplicate {
			continue
		}
		seen[agentID] = struct{}{}

		running, found := e.agentRunner.GetAgentSnapshot(agentID)
		live := found && running.Status == "running"
		if !found {
			var err error
			running, err = e.agentRunner.LoadPersistedAgentSnapshot(agentID)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("Agent %s replay is unavailable: %v", agentID, err))
				continue
			}
		}
		snapshot := runtimeAgentSnapshotFromRunner(running)
		if snapshot.ParentSessionID == "" {
			snapshot.ParentSessionID = sessionID
		}
		if err := e.runtimeState.RestoreAgentSnapshot(snapshot, running.Messages, live); err != nil {
			warnings = append(warnings, fmt.Sprintf("Agent %s restore failed: %v", agentID, err))
			continue
		}
		mode := string(ThreadModeReplayOnly)
		if live {
			mode = string(ThreadModeLiveAttach)
		}
		if restoredSnapshot, _, _, ok := e.runtimeState.AgentThreadSnapshot(agentID); ok {
			snapshot = restoredSnapshot
		}
		restored = append(restored, session.RestoredAgent{
			AgentID: agentID, ThreadID: snapshot.ThreadID, Mode: mode, Status: snapshot.Status,
		})
	}
	return restored, warnings
}

func runtimeAgentSnapshotFromRunner(agent tools.RunningAgent) RuntimeAgentSnapshot {
	updatedAt := agent.CompletedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	errorText := ""
	if agent.Error != nil {
		errorText = agent.Error.Error()
	}
	activities := make([]RuntimeAgentActivitySnapshot, 0, len(agent.Progress.RecentActivities))
	for _, activity := range agent.Progress.RecentActivities {
		activities = append(activities, RuntimeAgentActivitySnapshot{
			ToolName: activity.ToolName, Description: activity.ActivityDescription,
			IsSearch: activity.IsSearch, IsRead: activity.IsRead,
		})
	}
	return RuntimeAgentSnapshot{
		AgentID:         agent.ID,
		SessionID:       firstSessionValue(agent.SessionID, agent.ID),
		ThreadID:        firstSessionValue(agent.ThreadID, agent.ID),
		ParentSessionID: agent.ParentSessionID,
		ParentThreadID:  agent.ParentThreadID,
		ParentAgentID:   agent.ParentAgentID,
		ParentToolUseID: agent.ToolUseID,
		Name:            agent.Name,
		Task:            agent.Task,
		AgentType:       agent.Options.SubagentType,
		Model:           agent.Options.Model,
		PermissionMode:  firstSessionValue(agent.Options.Mode, agent.Options.InheritedPermissionMode),
		Isolation:       agent.Options.Isolation,
		CWD:             agent.Options.CWD,
		WorktreePath:    agent.WorktreePath,
		WorktreeBranch:  agent.WorktreeBranch,
		TranscriptPath:  agent.TranscriptPath,
		OutputFile:      agent.OutputFile,
		Description:     agent.Description,
		Status:          agent.Status,
		Error:           errorText,
		Progress: RuntimeAgentProgressSnapshot{
			ToolUses: agent.Progress.ToolUseCount, TotalTokens: agent.Progress.TokenCount,
			Summary: agent.Progress.DisplaySummary(), RecentActivities: activities,
		},
		StartedAt: agent.StartedAt, UpdatedAt: updatedAt, CompletedAt: agent.CompletedAt,
	}
}

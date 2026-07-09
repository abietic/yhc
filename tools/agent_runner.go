package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"github.com/abietic/yhc/engine/transcript"
)

// AgentExecutor is the interface that decouples the agent tool from the engine.
// An implementation spawns an isolated sub-agent query loop and returns the result.
type AgentExecutor interface {
	ExecuteAgent(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error)
}

// AgentExecOptions holds the parameters for spawning a sub-agent execution.
type AgentExecOptions struct {
	Task                    string   // The prompt/task description for the sub-agent
	Description             string   // Short human-readable lifecycle description
	Model                   string   // Model override (empty uses default)
	MaxTurns                int      // Maximum conversation turns (0 is unlimited)
	AllowedTools            []string // Scoped tool list (nil means all available)
	SystemPromptSuffix      string   // Additional text appended to the system prompt
	ParentSessionID         string   // Links to the spawning session for tracking
	ToolUseID               string   // Tool use ID that spawned this agent, if available
	SubagentType            string   // The type of specialized agent (e.g., "Explore", "Plan")
	AgentID                 string   // Runtime-assigned local/background agent ID
	Name                    string   // Addressable name for SendMessage
	TeamName                string   // Team context for spawning
	Mode                    string   // Permission mode (e.g., "plan")
	InheritedPermissionMode string   // Effective permission mode inherited from the spawning parent turn
	Isolation               string   // Isolation mode (e.g., "worktree")
	CWD                     string   // Working directory override
	ResumeMessages          []*schema.Message
}

type inheritedPermissionModeContextKey struct{}

// WithInheritedPermissionMode carries the effective parent turn permission mode
// through context-aware Agent tool execution.
func WithInheritedPermissionMode(ctx context.Context, mode string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, inheritedPermissionModeContextKey{}, mode)
}

// InheritedPermissionModeFromContext returns the effective parent turn mode.
func InheritedPermissionModeFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	mode, _ := ctx.Value(inheritedPermissionModeContextKey{}).(string)
	return mode
}

// AgentExecResult holds the output of a sub-agent execution.
type AgentExecResult struct {
	Result         string   // Final assistant response
	TurnCount      int      // Number of turns consumed
	TokensUsed     int      // Approximate token usage
	ToolsUsed      []string // Names of tools invoked during execution
	Messages       []*schema.Message
	WorktreePath   string
	WorktreeBranch string
}

// ToolActivity describes the most recent visible activity from a background
// sub-agent. It mirrors the reference LocalAgentTask progress shape in a
// bounded Go-friendly form.
type ToolActivity struct {
	ToolName            string
	Input               map[string]any
	ActivityDescription string
	IsSearch            bool
	IsRead              bool
}

// AgentProgress is the pollable progress state for a running or terminal
// background agent.
type AgentProgress struct {
	ToolUseCount     int
	TokenCount       int
	LastActivity     *ToolActivity
	RecentActivities []ToolActivity
	Summary          string
}

// AgentNotification is a terminal lifecycle update surfaced to callers that
// poll background agents. Message intentionally follows the reference
// <task-notification> envelope.
type AgentNotification struct {
	AgentID     string
	ToolUseID   string
	Status      string
	Description string
	OutputFile  string
	Message     string
	CreatedAt   time.Time
}

// AgentProgressUsage carries reference-shaped usage counters for a running
// local/background agent task_progress event.
type AgentProgressUsage struct {
	TotalTokens int   `json:"total_tokens"`
	ToolUses    int   `json:"tool_uses"`
	DurationMS  int64 `json:"duration_ms"`
}

// AgentProgressEvent is the SDK/runtime-visible non-terminal progress event
// shape for a running local/background agent.
type AgentProgressEvent struct {
	Type         string             `json:"type"`
	Subtype      string             `json:"subtype"`
	TaskID       string             `json:"task_id"`
	ToolUseID    string             `json:"tool_use_id,omitempty"`
	Description  string             `json:"description"`
	Usage        AgentProgressUsage `json:"usage"`
	LastToolName string             `json:"last_tool_name,omitempty"`
	Summary      string             `json:"summary,omitempty"`
}

// RunningAgent tracks a sub-agent that is currently executing or has completed.
type RunningAgent struct {
	ID          string            // Unique identifier
	Type        string            // Reference-shaped task type, currently "local_agent"
	Task        string            // The prompt/task description
	Description string            // Short human-readable lifecycle description
	Name        string            // Optional addressable name for SendMessage
	ToolUseID   string            // Tool use ID that spawned this agent, if available
	Status      string            // "running", "completed", "failed", "aborted"
	Messages    []*schema.Message // Conversation history
	Result      string            // Final result once completed
	Error       error             // Error if status is "failed"
	Progress    AgentProgress     // Pollable progress/summary state
	// PendingMessages holds SendMessage payloads queued while the agent is running.
	PendingMessages     []MessagePayload
	PendingMessageCount int
	StartedAt           time.Time // When execution began
	CompletedAt         time.Time // When execution finished
	OutputFile          string    // Path where final output is persisted
	OutputOffset        int64     // Current persisted output byte offset
	Notified            bool      // Whether completion has been surfaced to the model/user
	Options             AgentExecOptions
	WorktreePath        string
	WorktreeBranch      string
	cancel              context.CancelFunc
	runGeneration       int64
	worktreeManager     *WorktreeManager
	mu                  *sync.Mutex
}

type persistedAgentMetadata struct {
	AgentID        string           `json:"agent_id"`
	Name           string           `json:"name,omitempty"`
	Description    string           `json:"description,omitempty"`
	Task           string           `json:"task,omitempty"`
	ToolUseID      string           `json:"tool_use_id,omitempty"`
	Status         string           `json:"status,omitempty"`
	StartedAt      time.Time        `json:"started_at,omitempty"`
	CompletedAt    time.Time        `json:"completed_at,omitempty"`
	OutputFile     string           `json:"output_file,omitempty"`
	WorktreePath   string           `json:"worktree_path,omitempty"`
	WorktreeBranch string           `json:"worktree_branch,omitempty"`
	TranscriptDir  string           `json:"transcript_dir"`
	SessionID      string           `json:"session_id"`
	Options        AgentExecOptions `json:"options"`
}

// AgentRunner manages the lifecycle of sub-agent executions.
// It acts as a singleton within the tools package, gating execution
// through a registered AgentExecutor.
type AgentRunner struct {
	executor                 AgentExecutor
	activeAgents             map[string]*RunningAgent
	nameRegistry             map[string]string
	evictedAgents            map[string]string
	mu                       sync.RWMutex
	maxAgents                int
	outputDir                string
	afterResumeLookupForTest func()
	worktreeManager          *WorktreeManager
}

// NewAgentRunner creates an AgentRunner with the specified concurrency limit.
func NewAgentRunner(maxAgents int) *AgentRunner {
	if maxAgents <= 0 {
		maxAgents = 4
	}
	return &AgentRunner{
		activeAgents:    make(map[string]*RunningAgent),
		nameRegistry:    make(map[string]string),
		evictedAgents:   make(map[string]string),
		maxAgents:       maxAgents,
		outputDir:       defaultAgentOutputDir(),
		worktreeManager: NewWorktreeManager(),
	}
}

// defaultAgentOutputDir uses the user cache namespace instead of
// /tmp/eino-agent. The latter is also a common path for a locally built binary;
// when it is a file, creating /tmp/eino-agent/agent-output fails with ENOTDIR.
// A stable cache path also keeps persisted agent metadata available for resume.
func defaultAgentOutputDir() string {
	root := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME"))
	if root == "" {
		var err error
		root, err = os.UserCacheDir()
		if err != nil || strings.TrimSpace(root) == "" {
			root = os.TempDir()
		}
	}
	return filepath.Join(root, "eino-agent", "agent-output")
}

// SetOutputDir overrides where agent lifecycle output files are persisted.
// Tests use this to keep output deterministic and session-local.
func (r *AgentRunner) SetOutputDir(dir string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outputDir = dir
}

// SetExecutor registers an AgentExecutor implementation that powers sub-agent
// query loops. Without this, the agent tool will fall back to a not-available message.
func (r *AgentRunner) SetExecutor(executor AgentExecutor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.executor = executor
}

func (r *AgentRunner) SetWorktreeManager(manager *WorktreeManager) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.worktreeManager = manager
}

func prepareAgentWorktree(manager *WorktreeManager, opts AgentExecOptions, agentID string) (string, string, error) {
	if strings.TrimSpace(opts.Isolation) != "worktree" {
		return "", "", nil
	}
	if manager == nil {
		return "", "", fmt.Errorf("agent_runner: worktree isolation requested but no worktree manager is configured")
	}
	cwd := strings.TrimSpace(opts.CWD)
	if cwd == "" {
		if current, err := os.Getwd(); err == nil {
			cwd = current
		}
	}
	slug := firstNonEmpty(opts.Name, opts.Description, agentID)
	slug = sanitizeWorktreeSlug(slug, agentID)
	info, err := manager.CreateForAgent(cwd, agentID, slug)
	if err != nil {
		return "", "", fmt.Errorf("agent_runner: create worktree isolation: %w", err)
	}
	return info.WorktreePath, info.WorktreeBranch, nil
}

func sanitizeWorktreeSlug(raw, fallback string) string {
	var b strings.Builder
	lastSlash := false
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9',
			r == '.', r == '_', r == '-':
			b.WriteRune(r)
			lastSlash = false
		case r == '/' || r == '\\':
			if b.Len() > 0 && !lastSlash {
				b.WriteByte('/')
				lastSlash = true
			}
		case r == ' ':
			if b.Len() > 0 && !lastSlash {
				b.WriteByte('-')
				lastSlash = false
			}
		default:
			if b.Len() > 0 && !lastSlash {
				b.WriteByte('-')
				lastSlash = false
			}
		}
	}
	slug := strings.Trim(b.String(), "/-.")
	if slug == "" {
		slug = fallback
	}
	if len(slug) > maxWorktreeSlugLength {
		slug = strings.Trim(slug[:maxWorktreeSlugLength], "/-.")
	}
	if slug == "" {
		return fallback
	}
	return slug
}

// HasExecutor reports whether an executor has been registered.
func (r *AgentRunner) HasExecutor() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.executor != nil
}

// GetAgent retrieves a running or completed agent by ID.
func (r *AgentRunner) GetAgent(id string) (*RunningAgent, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	agent, ok := r.activeAgents[id]
	return agent, ok
}

// GetAgentSnapshot retrieves a copy of a running or completed agent by ID.
// Callers should prefer this over GetAgent when they only need to inspect
// lifecycle metadata because the returned value is safe to read without
// holding the agent's internal mutex.
func (r *AgentRunner) GetAgentSnapshot(id string) (RunningAgent, bool) {
	r.mu.RLock()
	agent, ok := r.activeAgents[id]
	r.mu.RUnlock()
	if !ok {
		return RunningAgent{}, false
	}

	agent.mu.Lock()
	defer agent.mu.Unlock()
	snapshot := *agent
	snapshot.Messages = append([]*schema.Message(nil), agent.Messages...)
	snapshot.Progress = cloneAgentProgress(agent.Progress)
	snapshot.PendingMessages = cloneMessagePayloads(agent.PendingMessages)
	snapshot.PendingMessageCount = len(snapshot.PendingMessages)
	snapshot.cancel = nil
	snapshot.mu = nil
	return snapshot, true
}

// ActiveCount returns the number of currently running agents.
func (r *AgentRunner) ActiveCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.activeCountLocked()
}

func (r *AgentRunner) activeCountLocked() int {
	count := 0
	for _, a := range r.activeAgents {
		a.mu.Lock()
		if a.Status == "running" {
			count++
		}
		a.mu.Unlock()
	}
	return count
}

func (r *AgentRunner) activeCountLockedWithAgentStatus(lockedAgent *RunningAgent, lockedStatus string) int {
	count := 0
	for _, a := range r.activeAgents {
		if a == lockedAgent {
			if lockedStatus == "running" {
				count++
			}
			continue
		}
		a.mu.Lock()
		if a.Status == "running" {
			count++
		}
		a.mu.Unlock()
	}
	return count
}

// RunAgent spawns a sub-agent, tracks its lifecycle, and returns the result.
// It creates a RunningAgent entry, calls the AgentExecutor interface, tracks
// completion, and returns the result. The execution is synchronous within
// the caller's goroutine (the parent tool call blocks until the sub-agent finishes).
func RunAgent(ctx context.Context, runner *AgentRunner, opts AgentExecOptions) (*AgentExecResult, error) {
	running, executor, agentCtx, cancel, execOpts, err := runner.launchAgent(ctx, opts)
	if err != nil {
		return nil, err
	}
	running.mu.Lock()
	generation := running.runGeneration
	running.mu.Unlock()
	result, err := executor.ExecuteAgent(agentCtx, execOpts)
	return finishAgentExecution(agentCtx, running, generation, cancel, result, err)
}

// RunAgentBackground registers a sub-agent lifecycle entry, starts execution in
// a goroutine, and returns the registered lifecycle metadata immediately.
func RunAgentBackground(ctx context.Context, runner *AgentRunner, opts AgentExecOptions) (RunningAgent, error) {
	running, executor, agentCtx, cancel, execOpts, err := runner.launchAgent(ctx, opts)
	if err != nil {
		return RunningAgent{}, err
	}
	running.mu.Lock()
	generation := running.runGeneration
	running.mu.Unlock()
	snapshot, _ := runner.GetAgentSnapshot(running.ID)

	go func() {
		result, execErr := executor.ExecuteAgent(agentCtx, execOpts)
		_, _ = finishAgentExecution(agentCtx, running, generation, cancel, result, execErr)
	}()

	return snapshot, nil
}

func (r *AgentRunner) launchAgent(ctx context.Context, opts AgentExecOptions) (*RunningAgent, AgentExecutor, context.Context, context.CancelFunc, AgentExecOptions, error) {
	if r == nil {
		return nil, nil, nil, nil, AgentExecOptions{}, fmt.Errorf("agent_runner: runner is nil")
	}

	r.mu.Lock()
	executor := r.executor
	if executor == nil {
		r.mu.Unlock()
		return nil, nil, nil, nil, AgentExecOptions{}, fmt.Errorf("agent_runner: no executor registered")
	}

	if r.activeCountLocked() >= r.maxAgents {
		r.mu.Unlock()
		return nil, nil, nil, nil, AgentExecOptions{}, fmt.Errorf("agent_runner: max concurrent agents reached (%d)", r.maxAgents)
	}
	if err := os.MkdirAll(r.outputDir, 0o700); err != nil {
		r.mu.Unlock()
		return nil, nil, nil, nil, AgentExecOptions{}, fmt.Errorf("agent_runner: prepare output dir: %w", err)
	}

	agentCtx, cancel := context.WithCancel(ctx)
	agentID := opts.AgentID
	if agentID == "" {
		agentID = uuid.New().String()
	}
	worktreeManager := r.worktreeManager
	worktreePath, worktreeBranch, err := prepareAgentWorktree(worktreeManager, opts, agentID)
	if err != nil {
		cancel()
		r.mu.Unlock()
		return nil, nil, nil, nil, AgentExecOptions{}, err
	}
	if worktreePath != "" {
		opts.CWD = worktreePath
	}
	initialMessages := append([]*schema.Message(nil), opts.ResumeMessages...)
	initialMessages = append(initialMessages, &schema.Message{
		Role:    schema.User,
		Content: opts.Task,
	})
	storedOpts := cloneAgentExecOptions(opts)
	storedOpts.AgentID = agentID
	storedOpts.ResumeMessages = nil
	running := &RunningAgent{
		ID:              agentID,
		Type:            "local_agent",
		Task:            opts.Task,
		Description:     firstNonEmpty(opts.Description, opts.Task),
		Name:            opts.Name,
		ToolUseID:       opts.ToolUseID,
		Status:          "running",
		Messages:        initialMessages,
		StartedAt:       time.Now(),
		OutputFile:      filepath.Join(r.outputDir, agentID+".out"),
		Options:         storedOpts,
		WorktreePath:    worktreePath,
		WorktreeBranch:  worktreeBranch,
		cancel:          cancel,
		runGeneration:   1,
		worktreeManager: worktreeManager,
		mu:              &sync.Mutex{},
	}

	r.activeAgents[agentID] = running
	delete(r.evictedAgents, agentID)
	if running.Name != "" {
		r.nameRegistry[running.Name] = agentID
	}
	r.mu.Unlock()

	execOpts := cloneAgentExecOptions(opts)
	execOpts.AgentID = agentID
	return running, executor, agentCtx, cancel, execOpts, nil
}

func finishAgentExecution(agentCtx context.Context, running *RunningAgent, generation int64, cancel context.CancelFunc, result *AgentExecResult, err error) (*AgentExecResult, error) {
	running.mu.Lock()
	if generation != running.runGeneration {
		running.mu.Unlock()
		cancel()
		if err != nil {
			return nil, fmt.Errorf("agent_runner: sub-agent execution failed: %w", err)
		}
		return result, nil
	}
	wasAborted := running.Status == "aborted"
	running.CompletedAt = time.Now()
	if wasAborted && err == nil {
		err = context.Canceled
	}
	if err != nil {
		running.Status = "failed"
		running.Error = err
		// Check if it was a context cancellation (abort).
		if agentCtx.Err() != nil || wasAborted {
			running.Status = "aborted"
		}
		finalizeAgentWorktreeLocked(running, result)
	} else {
		if result == nil {
			err = fmt.Errorf("agent_runner: sub-agent returned nil result")
			running.Status = "failed"
			running.Error = err
		} else if writeErr := running.persistOutput(result.Result); writeErr != nil {
			err = writeErr
			running.Status = "failed"
			running.Error = writeErr
		} else {
			running.Status = "completed"
			running.Result = result.Result
			mergeResultProgress(&running.Progress, result)
			if len(result.Messages) > 0 {
				running.Messages = cloneSchemaMessages(result.Messages)
			} else {
				// Record the final assistant message in conversation history.
				running.Messages = append(running.Messages, &schema.Message{
					Role:    schema.Assistant,
					Content: result.Result,
				})
			}
			finalizeAgentWorktreeLocked(running, result)
			if persistErr := running.persistDurableState(); persistErr != nil {
				err = persistErr
				running.Status = "failed"
				running.Error = persistErr
			}
		}
	}
	running.mu.Unlock()

	// Release the cancel func (no longer needed).
	cancel()

	if err != nil {
		return nil, fmt.Errorf("agent_runner: sub-agent execution failed: %w", err)
	}
	return result, nil
}

func finalizeAgentWorktreeLocked(running *RunningAgent, result *AgentExecResult) {
	if running == nil || running.worktreeManager == nil || running.WorktreePath == "" {
		return
	}
	info, err := running.worktreeManager.CleanupForAgent(running.ID)
	if err != nil {
		if result != nil {
			result.WorktreePath = running.WorktreePath
			result.WorktreeBranch = running.WorktreeBranch
		}
		return
	}
	if info != nil && info.HasChanges {
		running.WorktreePath = info.WorktreePath
		running.WorktreeBranch = info.WorktreeBranch
		if result != nil {
			result.WorktreePath = info.WorktreePath
			result.WorktreeBranch = info.WorktreeBranch
		}
		return
	}
	running.WorktreePath = ""
	running.WorktreeBranch = ""
	if result != nil {
		result.WorktreePath = ""
		result.WorktreeBranch = ""
	}
}

// UpdateAgentProgress updates the pollable progress state for a running agent.
// It preserves an existing summary when the caller only provides activity/counts,
// matching the reference behavior that background summaries are not clobbered by
// assistant-message progress updates.
func (r *AgentRunner) UpdateAgentProgress(id string, progress AgentProgress) error {
	agent, err := r.lookupAgent(id)
	if err != nil {
		return err
	}
	agent.mu.Lock()
	defer agent.mu.Unlock()
	if agent.Status != "running" {
		return fmt.Errorf("agent_runner: agent %q is not running (status: %s)", id, agent.Status)
	}
	if progress.Summary == "" {
		progress.Summary = agent.Progress.Summary
	}
	agent.Progress = cloneAgentProgress(progress)
	return nil
}

// PollAgentNotifications returns terminal lifecycle notifications that have not
// yet been surfaced and marks them delivered. This gives background agents a
// reference-shaped observable notification channel without requiring the full
// AppState/message-queue port.
func (r *AgentRunner) PollAgentNotifications() []AgentNotification {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	agents := make([]*RunningAgent, 0, len(r.activeAgents))
	for _, agent := range r.activeAgents {
		agents = append(agents, agent)
	}
	r.mu.RUnlock()

	notifications := make([]AgentNotification, 0)
	for _, agent := range agents {
		agent.mu.Lock()
		if !isTerminalAgentStatus(agent.Status) || agent.Notified {
			agent.mu.Unlock()
			continue
		}
		agent.Notified = true
		notification := buildAgentNotificationLocked(agent)
		agent.mu.Unlock()
		notifications = append(notifications, notification)
	}
	return notifications
}

// PollAgentProgress returns non-terminal reference-shaped progress snapshots
// for running agents. Unlike terminal notification polling, this is read-only:
// it never marks an agent as notified and never consumes terminal delivery.
func (r *AgentRunner) PollAgentProgress() []AgentProgressEvent {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	agents := make([]*RunningAgent, 0, len(r.activeAgents))
	for _, agent := range r.activeAgents {
		agents = append(agents, agent)
	}
	r.mu.RUnlock()

	type progressEntry struct {
		started time.Time
		id      string
		event   AgentProgressEvent
	}
	now := time.Now()
	entries := make([]progressEntry, 0, len(agents))
	for _, agent := range agents {
		agent.mu.Lock()
		if agent.Status != "running" || !hasAgentProgressLocked(agent.Progress) {
			agent.mu.Unlock()
			continue
		}
		entry := progressEntry{
			started: agent.StartedAt,
			id:      agent.ID,
			event:   buildAgentProgressEventLocked(agent, now),
		}
		agent.mu.Unlock()
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].started.Equal(entries[j].started) {
			return entries[i].id < entries[j].id
		}
		return entries[i].started.Before(entries[j].started)
	})

	progress := make([]AgentProgressEvent, 0, len(entries))
	for _, entry := range entries {
		progress = append(progress, entry.event)
	}
	return progress
}

// QueueAgentMessage queues a SendMessage payload for a running background agent,
// resolved either by ID or by addressable name.
func (r *AgentRunner) QueueAgentMessage(recipient string, msg MessagePayload) (string, error) {
	agent, err := r.lookupAgent(recipient)
	if err != nil {
		return "", err
	}
	agent.mu.Lock()
	defer agent.mu.Unlock()
	if agent.Status != "running" {
		return "", fmt.Errorf("agent_runner: agent %q is not running (status: %s)", recipient, agent.Status)
	}
	msg.To = agent.ID
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	}
	agent.PendingMessages = append(agent.PendingMessages, msg)
	agent.PendingMessageCount = len(agent.PendingMessages)
	return agent.ID, nil
}

// SendOrResumeAgentMessage queues a SendMessage payload to a running agent or
// auto-resumes a stopped local agent with the message as its next prompt. When
// a known local agent has been evicted from memory, the runner reconstructs the
// bounded resume boundary from persisted agent metadata and transcript history.
func (r *AgentRunner) SendOrResumeAgentMessage(recipient string, msg MessagePayload) (string, string, error) {
	agent, evictedID, err := r.lookupAgentForResume(recipient)
	if err != nil {
		return "", "", err
	}
	if evictedID != "" {
		return r.resumeEvictedAgentMessage(recipient, evictedID, msg)
	}
	if r.afterResumeLookupForTest != nil {
		r.afterResumeLookupForTest()
	}
	r.mu.Lock()
	agent.mu.Lock()
	status := agent.Status
	agentID := agent.ID
	if registered, ok := r.activeAgents[agentID]; !ok || registered == agent {
		r.activeAgents[agentID] = agent
		delete(r.evictedAgents, agentID)
		if agent.Name != "" {
			r.nameRegistry[agent.Name] = agentID
		}
	}
	executor := r.executor
	activeCount := r.activeCountLockedWithAgentStatus(agent, status)
	if status == "running" {
		msg.To = agentID
		if msg.Timestamp.IsZero() {
			msg.Timestamp = time.Now().UTC()
		}
		agent.PendingMessages = append(agent.PendingMessages, msg)
		agent.PendingMessageCount = len(agent.PendingMessages)
		agent.mu.Unlock()
		r.mu.Unlock()
		return agentID, "queued", nil
	}
	if !isTerminalAgentStatus(status) {
		agent.mu.Unlock()
		r.mu.Unlock()
		return "", "", fmt.Errorf("agent_runner: agent %q is not running (status: %s)", recipient, status)
	}
	if strings.TrimSpace(msg.Content) == "" {
		agent.mu.Unlock()
		r.mu.Unlock()
		return "", "", fmt.Errorf("agent_runner: cannot resume agent %q with empty message", recipient)
	}
	if executor == nil {
		agent.mu.Unlock()
		r.mu.Unlock()
		return "", "", fmt.Errorf("agent_runner: no executor registered")
	}
	if activeCount >= r.maxAgents {
		agent.mu.Unlock()
		r.mu.Unlock()
		return "", "", fmt.Errorf("agent_runner: max concurrent agents reached (%d)", r.maxAgents)
	}
	resumeMessages := cloneSchemaMessages(agent.Messages)
	resumeOpts := cloneAgentExecOptions(agent.Options)
	if resumeOpts.AgentID == "" {
		resumeOpts.AgentID = agentID
	}
	resumeOpts.Task = msg.Content
	resumeOpts.ResumeMessages = resumeMessages
	if resumeOpts.Description == "" {
		resumeOpts.Description = agent.Description
	}
	if resumeOpts.Name == "" {
		resumeOpts.Name = agent.Name
	}
	agentCtx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	agent.Status = "running"
	agent.Task = resumeOpts.Task
	agent.Description = firstNonEmpty(resumeOpts.Description, agent.Description, resumeOpts.Task)
	agent.Name = resumeOpts.Name
	agent.StartedAt = now
	agent.CompletedAt = time.Time{}
	agent.Result = ""
	agent.Error = nil
	agent.Notified = false
	agent.PendingMessages = nil
	agent.PendingMessageCount = 0
	agent.runGeneration++
	generation := agent.runGeneration
	agent.Messages = append(cloneSchemaMessages(resumeMessages), &schema.Message{
		Role:    schema.User,
		Content: resumeOpts.Task,
	})
	storedOpts := cloneAgentExecOptions(resumeOpts)
	storedOpts.ResumeMessages = nil
	agent.Options = storedOpts
	agent.cancel = cancel
	agent.mu.Unlock()
	r.mu.Unlock()

	go func() {
		result, execErr := executor.ExecuteAgent(agentCtx, resumeOpts)
		_, _ = finishAgentExecution(agentCtx, agent, generation, cancel, result, execErr)
	}()
	return resumeOpts.AgentID, "resumed", nil
}

func (r *AgentRunner) resumeEvictedAgentMessage(recipient, agentID string, msg MessagePayload) (string, string, error) {
	if strings.TrimSpace(msg.Content) == "" {
		return "", "", fmt.Errorf("agent_runner: cannot resume evicted local agent %q (%s): empty message", recipient, agentID)
	}

	r.mu.Lock()
	if agent, ok := r.activeAgents[agentID]; ok {
		agent.mu.Lock()
		if agent.Status == "running" {
			msg.To = agentID
			if msg.Timestamp.IsZero() {
				msg.Timestamp = time.Now().UTC()
			}
			agent.PendingMessages = append(agent.PendingMessages, msg)
			agent.PendingMessageCount = len(agent.PendingMessages)
			agent.mu.Unlock()
			r.mu.Unlock()
			return agentID, "queued", nil
		}
		agent.mu.Unlock()
		r.mu.Unlock()
		return r.SendOrResumeAgentMessage(agentID, msg)
	}
	executor := r.executor
	if executor == nil {
		r.mu.Unlock()
		return "", "", fmt.Errorf("agent_runner: no executor registered")
	}
	if r.activeCountLocked() >= r.maxAgents {
		r.mu.Unlock()
		return "", "", fmt.Errorf("agent_runner: max concurrent agents reached (%d)", r.maxAgents)
	}

	metadata, resumeMessages, err := r.loadEvictedAgentStateLocked(agentID)
	if err != nil {
		r.mu.Unlock()
		return "", "", fmt.Errorf("agent_runner: cannot resume evicted local agent %q (%s): %w", recipient, agentID, err)
	}
	resumeOpts := cloneAgentExecOptions(metadata.Options)
	resumeOpts.AgentID = agentID
	resumeOpts.Task = msg.Content
	resumeOpts.ResumeMessages = cloneSchemaMessages(resumeMessages)
	if resumeOpts.Description == "" {
		resumeOpts.Description = metadata.Description
	}
	if resumeOpts.Name == "" {
		resumeOpts.Name = metadata.Name
	}

	agentCtx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	storedOpts := cloneAgentExecOptions(resumeOpts)
	storedOpts.ResumeMessages = nil
	running := &RunningAgent{
		ID:             agentID,
		Type:           "local_agent",
		Task:           resumeOpts.Task,
		Description:    firstNonEmpty(resumeOpts.Description, metadata.Description, resumeOpts.Task),
		Name:           resumeOpts.Name,
		ToolUseID:      firstNonEmpty(resumeOpts.ToolUseID, metadata.ToolUseID),
		Status:         "running",
		Messages:       append(cloneSchemaMessages(resumeMessages), &schema.Message{Role: schema.User, Content: resumeOpts.Task}),
		StartedAt:      now,
		OutputFile:     firstNonEmpty(metadata.OutputFile, r.agentOutputPathLocked(agentID)),
		Options:        storedOpts,
		WorktreePath:   metadata.WorktreePath,
		WorktreeBranch: metadata.WorktreeBranch,
		cancel:         cancel,
		runGeneration:  1,
		mu:             &sync.Mutex{},
	}
	r.activeAgents[agentID] = running
	delete(r.evictedAgents, agentID)
	if running.Name != "" {
		r.nameRegistry[running.Name] = agentID
	}
	generation := running.runGeneration
	r.mu.Unlock()

	go func() {
		result, execErr := executor.ExecuteAgent(agentCtx, resumeOpts)
		_, _ = finishAgentExecution(agentCtx, running, generation, cancel, result, execErr)
	}()
	return agentID, "resumed", nil
}

// DrainAgentMessages atomically drains messages queued for a running agent.
// Sub-agent continuation can call this at tool-round boundaries to mirror the
// reference pendingMessages handoff.
func (r *AgentRunner) DrainAgentMessages(id string) ([]MessagePayload, error) {
	agent, err := r.lookupAgent(id)
	if err != nil {
		return nil, err
	}
	agent.mu.Lock()
	defer agent.mu.Unlock()
	msgs := cloneMessagePayloads(agent.PendingMessages)
	agent.PendingMessages = nil
	agent.PendingMessageCount = 0
	return msgs, nil
}

// AbortAgent cancels a running sub-agent by ID.
func (r *AgentRunner) AbortAgent(id string) error {
	agent, err := r.lookupAgent(id)
	if err != nil {
		return err
	}

	agent.mu.Lock()
	defer agent.mu.Unlock()

	if agent.Status != "running" {
		return fmt.Errorf("agent_runner: agent %q is not running (status: %s)", id, agent.Status)
	}

	agent.cancel()
	agent.Status = "aborted"
	agent.CompletedAt = time.Now()
	return nil
}

func (r *AgentRunner) lookupAgent(idOrName string) (*RunningAgent, error) {
	if r == nil {
		return nil, fmt.Errorf("agent_runner: runner is nil")
	}
	r.mu.RLock()
	if agent, ok := r.activeAgents[idOrName]; ok {
		r.mu.RUnlock()
		return agent, nil
	}
	if agentID, ok := r.nameRegistry[idOrName]; ok {
		agent, exists := r.activeAgents[agentID]
		r.mu.RUnlock()
		if exists {
			return agent, nil
		}
		return nil, fmt.Errorf("agent_runner: agent %q not found", idOrName)
	}
	agents := make([]*RunningAgent, 0, len(r.activeAgents))
	for _, agent := range r.activeAgents {
		agents = append(agents, agent)
	}
	r.mu.RUnlock()
	for _, agent := range agents {
		agent.mu.Lock()
		matches := agent.Name != "" && agent.Name == idOrName
		agent.mu.Unlock()
		if matches {
			return agent, nil
		}
	}
	return nil, fmt.Errorf("agent_runner: agent %q not found", idOrName)
}

func (r *AgentRunner) lookupAgentForResume(idOrName string) (*RunningAgent, string, error) {
	if r == nil {
		return nil, "", fmt.Errorf("agent_runner: runner is nil")
	}
	r.mu.RLock()
	if agent, ok := r.activeAgents[idOrName]; ok {
		r.mu.RUnlock()
		return agent, "", nil
	}
	if agentID, ok := r.nameRegistry[idOrName]; ok {
		agent, exists := r.activeAgents[agentID]
		r.mu.RUnlock()
		if exists {
			return agent, "", nil
		}
		return nil, agentID, nil
	}
	if _, ok := r.evictedAgents[idOrName]; ok {
		r.mu.RUnlock()
		return nil, idOrName, nil
	}
	agents := make([]*RunningAgent, 0, len(r.activeAgents))
	for _, agent := range r.activeAgents {
		agents = append(agents, agent)
	}
	r.mu.RUnlock()
	for _, agent := range agents {
		agent.mu.Lock()
		matches := agent.Name != "" && agent.Name == idOrName
		agent.mu.Unlock()
		if matches {
			return agent, "", nil
		}
	}
	return nil, "", fmt.Errorf("agent_runner: agent %q not found", idOrName)
}

// Cleanup removes completed/errored/aborted agents older than maxAge from tracking.
func (r *AgentRunner) Cleanup(maxAge time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	for id, agent := range r.activeAgents {
		agent.mu.Lock()
		status := agent.Status
		completedAt := agent.CompletedAt
		agent.mu.Unlock()

		if status == "completed" || status == "failed" || status == "errored" || status == "aborted" {
			if !completedAt.IsZero() && now.Sub(completedAt) > maxAge {
				r.evictedAgents[id] = agent.Name
				delete(r.activeAgents, id)
			}
		}
	}
}

func (r *AgentRunner) agentOutputPathLocked(agentID string) string {
	return filepath.Join(r.outputDir, agentID+".out")
}

func (r *AgentRunner) agentMetadataPathLocked(agentID string) string {
	return filepath.Join(r.outputDir, "agents", agentID+".json")
}

func (r *AgentRunner) agentTranscriptDirLocked() string {
	return filepath.Join(r.outputDir, "transcripts")
}

func (r *AgentRunner) loadEvictedAgentStateLocked(agentID string) (persistedAgentMetadata, []*schema.Message, error) {
	metadataPath := r.agentMetadataPathLocked(agentID)
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return persistedAgentMetadata{}, nil, fmt.Errorf("missing persisted metadata")
		}
		return persistedAgentMetadata{}, nil, fmt.Errorf("read persisted metadata: %w", err)
	}
	var metadata persistedAgentMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return persistedAgentMetadata{}, nil, fmt.Errorf("corrupt persisted metadata: %w", err)
	}
	if metadata.AgentID != "" && metadata.AgentID != agentID {
		return persistedAgentMetadata{}, nil, fmt.Errorf("corrupt persisted metadata: agent id mismatch")
	}
	if metadata.SessionID == "" {
		metadata.SessionID = agentID
	}
	if metadata.TranscriptDir == "" {
		metadata.TranscriptDir = r.agentTranscriptDirLocked()
	}
	recorder := transcript.NewRecorder(metadata.SessionID, metadata.TranscriptDir)
	if _, err := os.Stat(recorder.Path()); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return persistedAgentMetadata{}, nil, fmt.Errorf("missing persisted transcript")
		}
		return persistedAgentMetadata{}, nil, fmt.Errorf("read persisted transcript: %w", err)
	}
	loaded, err := recorder.LoadFull()
	if err != nil {
		return persistedAgentMetadata{}, nil, fmt.Errorf("corrupt persisted transcript: %w", err)
	}
	if len(loaded.Messages) == 0 {
		return persistedAgentMetadata{}, nil, fmt.Errorf("missing persisted transcript messages")
	}
	return metadata, cloneSchemaMessages(loaded.Messages), nil
}

func (a *RunningAgent) persistOutput(output string) error {
	if a.OutputFile == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(a.OutputFile), 0o755); err != nil {
		return fmt.Errorf("persist agent output: create output dir: %w", err)
	}
	data := []byte(output)
	if err := os.WriteFile(a.OutputFile, data, 0o644); err != nil {
		return fmt.Errorf("persist agent output: write output file: %w", err)
	}
	a.OutputOffset = int64(len(data))
	return nil
}

func (a *RunningAgent) persistDurableState() error {
	if a == nil || a.OutputFile == "" || a.ID == "" {
		return nil
	}
	outputDir := filepath.Dir(a.OutputFile)
	metadataDir := filepath.Join(outputDir, "agents")
	transcriptDir := filepath.Join(outputDir, "transcripts")
	if err := os.MkdirAll(metadataDir, 0o755); err != nil {
		return fmt.Errorf("persist agent metadata: create metadata dir: %w", err)
	}
	recorder := transcript.NewRecorder(a.ID, transcriptDir)
	if err := recorder.Replace(cloneSchemaMessages(a.Messages)); err != nil {
		return fmt.Errorf("persist agent transcript: %w", err)
	}
	if err := recorder.Flush(); err != nil {
		return fmt.Errorf("persist agent transcript: flush: %w", err)
	}
	metadata := persistedAgentMetadata{
		AgentID:        a.ID,
		Name:           a.Name,
		Description:    a.Description,
		Task:           a.Task,
		ToolUseID:      a.ToolUseID,
		Status:         a.Status,
		StartedAt:      a.StartedAt,
		CompletedAt:    a.CompletedAt,
		OutputFile:     a.OutputFile,
		WorktreePath:   a.WorktreePath,
		WorktreeBranch: a.WorktreeBranch,
		TranscriptDir:  transcriptDir,
		SessionID:      a.ID,
		Options:        cloneAgentExecOptions(a.Options),
	}
	metadata.Options.ResumeMessages = nil
	data, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return fmt.Errorf("persist agent metadata: marshal: %w", err)
	}
	if err := os.WriteFile(filepath.Join(metadataDir, a.ID+".json"), data, 0o644); err != nil {
		return fmt.Errorf("persist agent metadata: write: %w", err)
	}
	return nil
}

func mergeResultProgress(progress *AgentProgress, result *AgentExecResult) {
	if result == nil {
		return
	}
	if result.TokensUsed > 0 {
		progress.TokenCount = result.TokensUsed
	}
	if len(result.ToolsUsed) > 0 {
		progress.ToolUseCount = len(result.ToolsUsed)
	}
}

func hasAgentProgressLocked(progress AgentProgress) bool {
	return progress.TokenCount > 0 ||
		progress.ToolUseCount > 0 ||
		progress.LastActivity != nil ||
		len(progress.RecentActivities) > 0 ||
		strings.TrimSpace(progress.Summary) != ""
}

func buildAgentProgressEventLocked(agent *RunningAgent, now time.Time) AgentProgressEvent {
	progress := agent.Progress
	durationMs := int64(0)
	if !agent.StartedAt.IsZero() {
		if now.Before(agent.StartedAt) {
			durationMs = 0
		} else {
			durationMs = now.Sub(agent.StartedAt).Milliseconds()
		}
	}
	lastToolName := ""
	if progress.LastActivity != nil {
		lastToolName = progress.LastActivity.ToolName
	}
	return AgentProgressEvent{
		Type:        "system",
		Subtype:     "task_progress",
		TaskID:      agent.ID,
		ToolUseID:   agent.ToolUseID,
		Description: agent.Description,
		Usage: AgentProgressUsage{
			TotalTokens: progress.TokenCount,
			ToolUses:    progress.ToolUseCount,
			DurationMS:  durationMs,
		},
		LastToolName: lastToolName,
		Summary:      progress.Summary,
	}
}

func buildAgentNotificationLocked(agent *RunningAgent) AgentNotification {
	status := notificationStatus(agent.Status)
	summary := fmt.Sprintf("Agent %q completed", agent.Description)
	if status == "failed" { //nolint:staticcheck
		errorText := "Unknown error"
		if agent.Error != nil {
			errorText = agent.Error.Error()
		}
		summary = fmt.Sprintf("Agent %q failed: %s", agent.Description, errorText)
	} else if status == "killed" {
		summary = fmt.Sprintf("Agent %q was stopped", agent.Description)
	}

	var sb strings.Builder
	sb.WriteString("<task-notification>\n")
	fmt.Fprintf(&sb, "<task-id>%s</task-id>\n", agent.ID)
	if agent.ToolUseID != "" {
		fmt.Fprintf(&sb, "<tool-use-id>%s</tool-use-id>\n", agent.ToolUseID)
	}
	fmt.Fprintf(&sb, "<output-file>%s</output-file>\n", agent.OutputFile)
	fmt.Fprintf(&sb, "<status>%s</status>\n", status)
	fmt.Fprintf(&sb, "<summary>%s</summary>", summary)
	if agent.Result != "" {
		fmt.Fprintf(&sb, "\n<result>%s</result>", agent.Result)
	}
	if agent.Progress.TokenCount > 0 || agent.Progress.ToolUseCount > 0 || !agent.StartedAt.IsZero() {
		durationMs := int64(0)
		if !agent.StartedAt.IsZero() && !agent.CompletedAt.IsZero() {
			durationMs = agent.CompletedAt.Sub(agent.StartedAt).Milliseconds()
		}
		fmt.Fprintf(&sb, "\n<usage><total_tokens>%d</total_tokens><tool_uses>%d</tool_uses><duration_ms>%d</duration_ms></usage>", agent.Progress.TokenCount, agent.Progress.ToolUseCount, durationMs)
	}
	sb.WriteString("\n</task-notification>")

	return AgentNotification{
		AgentID:     agent.ID,
		ToolUseID:   agent.ToolUseID,
		Status:      status,
		Description: agent.Description,
		OutputFile:  agent.OutputFile,
		Message:     sb.String(),
		CreatedAt:   time.Now().UTC(),
	}
}

func notificationStatus(status string) string {
	if status == "aborted" {
		return "killed"
	}
	return status
}

func isTerminalAgentStatus(status string) bool {
	return status == "completed" || status == "failed" || status == "aborted"
}

func cloneAgentProgress(in AgentProgress) AgentProgress {
	out := in
	if in.LastActivity != nil {
		activity := cloneToolActivity(*in.LastActivity)
		out.LastActivity = &activity
	}
	out.RecentActivities = make([]ToolActivity, len(in.RecentActivities))
	for i, activity := range in.RecentActivities {
		out.RecentActivities[i] = cloneToolActivity(activity)
	}
	return out
}

func cloneToolActivity(in ToolActivity) ToolActivity {
	out := in
	if in.Input != nil {
		out.Input = make(map[string]any, len(in.Input))
		for k, v := range in.Input {
			out.Input[k] = v
		}
	}
	return out
}

func cloneMessagePayloads(in []MessagePayload) []MessagePayload {
	if len(in) == 0 {
		return nil
	}
	out := make([]MessagePayload, len(in))
	for i, msg := range in {
		out[i] = msg
		if msg.Metadata != nil {
			out[i].Metadata = make(map[string]any, len(msg.Metadata))
			for k, v := range msg.Metadata {
				out[i].Metadata[k] = v
			}
		}
	}
	return out
}

func cloneAgentExecOptions(in AgentExecOptions) AgentExecOptions {
	out := in
	out.AllowedTools = append([]string(nil), in.AllowedTools...)
	out.ResumeMessages = cloneSchemaMessages(in.ResumeMessages)
	return out
}

func cloneSchemaMessages(in []*schema.Message) []*schema.Message {
	if len(in) == 0 {
		return nil
	}
	out := make([]*schema.Message, len(in))
	for i, msg := range in {
		if msg == nil {
			continue
		}
		cloned := *msg
		if msg.ToolCalls != nil {
			cloned.ToolCalls = append([]schema.ToolCall(nil), msg.ToolCalls...)
		}
		if msg.Extra != nil {
			cloned.Extra = make(map[string]any, len(msg.Extra))
			for k, v := range msg.Extra {
				cloned.Extra[k] = v
			}
		}
		out[i] = &cloned
	}
	return out
}

// DefaultAgentRunner is the package-level singleton used by the Agent tool.
// Protected by globalRunnerMu for safe concurrent engine creation.
var (
	DefaultAgentRunner *AgentRunner
	globalRunnerMu     sync.Mutex
)

type agentRunnerCtxKey struct{}

// WithAgentRunner returns a context carrying the given AgentRunner.
func WithAgentRunner(ctx context.Context, r *AgentRunner) context.Context {
	return context.WithValue(ctx, agentRunnerCtxKey{}, r)
}

// AgentRunnerFromCtx returns the per-engine AgentRunner from context,
// falling back to DefaultAgentRunner if not set.
func AgentRunnerFromCtx(ctx context.Context) *AgentRunner {
	if r, ok := ctx.Value(agentRunnerCtxKey{}).(*AgentRunner); ok && r != nil {
		return r
	}
	return DefaultAgentRunner
}

// RegisterAgentExecutor registers an executor on the default runner, enabling
// the Agent tool to spawn real sub-agent query loops.
// Thread-safe: protected by globalRunnerMu.
func RegisterAgentExecutor(executor AgentExecutor) {
	globalRunnerMu.Lock()
	defer globalRunnerMu.Unlock()
	if DefaultAgentRunner == nil {
		return
	}
	DefaultAgentRunner.SetExecutor(executor)
}

func init() {
	DefaultAgentRunner = NewAgentRunner(4)
}

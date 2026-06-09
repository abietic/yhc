package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
)

// AgentExecutor is the interface that decouples the agent tool from the engine.
// An implementation spawns an isolated sub-agent query loop and returns the result.
type AgentExecutor interface {
	ExecuteAgent(ctx context.Context, opts AgentExecOptions) (*AgentExecResult, error)
}

// AgentExecOptions holds the parameters for spawning a sub-agent execution.
type AgentExecOptions struct {
	Task               string   // The prompt/task description for the sub-agent
	Description        string   // Short human-readable lifecycle description
	Model              string   // Model override (empty uses default)
	MaxTurns           int      // Maximum conversation turns (0 uses default)
	AllowedTools       []string // Scoped tool list (nil means all available)
	SystemPromptSuffix string   // Additional text appended to the system prompt
	ParentSessionID    string   // Links to the spawning session for tracking
	ToolUseID          string   // Tool use ID that spawned this agent, if available
	SubagentType       string   // The type of specialized agent (e.g., "Explore", "Plan")
	Name               string   // Addressable name for SendMessage
	TeamName           string   // Team context for spawning
	Mode               string   // Permission mode (e.g., "plan")
	Isolation          string   // Isolation mode (e.g., "worktree")
	CWD                string   // Working directory override
}

// AgentExecResult holds the output of a sub-agent execution.
type AgentExecResult struct {
	Result     string   // Final assistant response
	TurnCount  int      // Number of turns consumed
	TokensUsed int      // Approximate token usage
	ToolsUsed  []string // Names of tools invoked during execution
}

// RunningAgent tracks a sub-agent that is currently executing or has completed.
type RunningAgent struct {
	ID           string            // Unique identifier
	Type         string            // Reference-shaped task type, currently "local_agent"
	Task         string            // The prompt/task description
	Description  string            // Short human-readable lifecycle description
	ToolUseID    string            // Tool use ID that spawned this agent, if available
	Status       string            // "running", "completed", "failed", "aborted"
	Messages     []*schema.Message // Conversation history
	Result       string            // Final result once completed
	Error        error             // Error if status is "failed"
	StartedAt    time.Time         // When execution began
	CompletedAt  time.Time         // When execution finished
	OutputFile   string            // Path where final output is persisted
	OutputOffset int64             // Current persisted output byte offset
	Notified     bool              // Whether completion has been surfaced to the model/user
	cancel       context.CancelFunc
	mu           sync.Mutex
}

// AgentRunner manages the lifecycle of sub-agent executions.
// It acts as a singleton within the tools package, gating execution
// through a registered AgentExecutor.
type AgentRunner struct {
	executor     AgentExecutor
	activeAgents map[string]*RunningAgent
	mu           sync.RWMutex
	maxAgents    int
	outputDir    string
}

// NewAgentRunner creates an AgentRunner with the specified concurrency limit.
func NewAgentRunner(maxAgents int) *AgentRunner {
	if maxAgents <= 0 {
		maxAgents = 4
	}
	return &AgentRunner{
		activeAgents: make(map[string]*RunningAgent),
		maxAgents:    maxAgents,
		outputDir:    filepath.Join(os.TempDir(), "eino-agent", "agent-output"),
	}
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
	snapshot.cancel = nil
	snapshot.mu = sync.Mutex{}
	return snapshot, true
}

// ActiveCount returns the number of currently running agents.
func (r *AgentRunner) ActiveCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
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

// RunAgent spawns a sub-agent, tracks its lifecycle, and returns the result.
// It creates a RunningAgent entry, calls the AgentExecutor interface, tracks
// completion, and returns the result. The execution is synchronous within
// the caller's goroutine (the parent tool call blocks until the sub-agent finishes).
func RunAgent(ctx context.Context, runner *AgentRunner, opts AgentExecOptions) (*AgentExecResult, error) {
	running, executor, agentCtx, cancel, err := runner.launchAgent(ctx, opts)
	if err != nil {
		return nil, err
	}
	result, err := executor.ExecuteAgent(agentCtx, opts)
	return finishAgentExecution(running, agentCtx, cancel, result, err)
}

// RunAgentBackground registers a sub-agent lifecycle entry, starts execution in
// a goroutine, and returns the registered lifecycle metadata immediately.
func RunAgentBackground(ctx context.Context, runner *AgentRunner, opts AgentExecOptions) (RunningAgent, error) {
	running, executor, agentCtx, cancel, err := runner.launchAgent(ctx, opts)
	if err != nil {
		return RunningAgent{}, err
	}
	snapshot, _ := runner.GetAgentSnapshot(running.ID)

	go func() {
		result, execErr := executor.ExecuteAgent(agentCtx, opts)
		_, _ = finishAgentExecution(running, agentCtx, cancel, result, execErr)
	}()

	return snapshot, nil
}

func (r *AgentRunner) launchAgent(ctx context.Context, opts AgentExecOptions) (*RunningAgent, AgentExecutor, context.Context, context.CancelFunc, error) {
	if r == nil {
		return nil, nil, nil, nil, fmt.Errorf("agent_runner: runner is nil")
	}

	r.mu.RLock()
	executor := r.executor
	r.mu.RUnlock()
	if executor == nil {
		return nil, nil, nil, nil, fmt.Errorf("agent_runner: no executor registered")
	}

	if r.ActiveCount() >= r.maxAgents {
		return nil, nil, nil, nil, fmt.Errorf("agent_runner: max concurrent agents reached (%d)", r.maxAgents)
	}

	agentCtx, cancel := context.WithCancel(ctx)
	agentID := uuid.New().String()
	running := &RunningAgent{
		ID:          agentID,
		Type:        "local_agent",
		Task:        opts.Task,
		Description: firstNonEmpty(opts.Description, opts.Task),
		ToolUseID:   opts.ToolUseID,
		Status:      "running",
		Messages: []*schema.Message{{
			Role:    schema.User,
			Content: opts.Task,
		}},
		StartedAt:  time.Now(),
		OutputFile: r.agentOutputPath(agentID),
		cancel:     cancel,
	}

	r.mu.Lock()
	r.activeAgents[agentID] = running
	r.mu.Unlock()

	return running, executor, agentCtx, cancel, nil
}

func finishAgentExecution(running *RunningAgent, agentCtx context.Context, cancel context.CancelFunc, result *AgentExecResult, err error) (*AgentExecResult, error) {
	running.mu.Lock()
	wasAborted := running.Status == "aborted"
	running.CompletedAt = time.Now()
	if err != nil {
		running.Status = "failed"
		running.Error = err
		// Check if it was a context cancellation (abort).
		if agentCtx.Err() != nil || wasAborted {
			running.Status = "aborted"
		}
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
			// Record the final assistant message in conversation history.
			running.Messages = append(running.Messages, &schema.Message{
				Role:    schema.Assistant,
				Content: result.Result,
			})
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

// AbortAgent cancels a running sub-agent by ID.
func (r *AgentRunner) AbortAgent(id string) error {
	r.mu.RLock()
	agent, ok := r.activeAgents[id]
	r.mu.RUnlock()

	if !ok {
		return fmt.Errorf("agent_runner: agent %q not found", id)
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
				delete(r.activeAgents, id)
			}
		}
	}
}

func (r *AgentRunner) agentOutputPath(agentID string) string {
	r.mu.RLock()
	outputDir := r.outputDir
	r.mu.RUnlock()
	return filepath.Join(outputDir, agentID+".out")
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

// DefaultAgentRunner is the package-level singleton used by the Agent tool.
var DefaultAgentRunner *AgentRunner

// RegisterAgentExecutor registers an executor on the default runner, enabling
// the Agent tool to spawn real sub-agent query loops.
func RegisterAgentExecutor(executor AgentExecutor) {
	if DefaultAgentRunner == nil {
		return
	}
	DefaultAgentRunner.SetExecutor(executor)
}

func init() {
	DefaultAgentRunner = NewAgentRunner(4)
}

package tools

import (
	"context"
	"fmt"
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
	Model              string   // Model override (empty uses default)
	MaxTurns           int      // Maximum conversation turns (0 uses default)
	AllowedTools       []string // Scoped tool list (nil means all available)
	SystemPromptSuffix string   // Additional text appended to the system prompt
	ParentSessionID    string   // Links to the spawning session for tracking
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
	ID          string           // Unique identifier
	Task        string           // The prompt/task description
	Status      string           // "running", "completed", "errored", "aborted"
	Messages    []*schema.Message // Conversation history
	Result      string           // Final result once completed
	Error       error            // Error if status is "errored"
	StartedAt   time.Time        // When execution began
	CompletedAt time.Time        // When execution finished
	cancel      context.CancelFunc
	mu          sync.Mutex
}

// AgentRunner manages the lifecycle of sub-agent executions.
// It acts as a singleton within the tools package, gating execution
// through a registered AgentExecutor.
type AgentRunner struct {
	executor    AgentExecutor
	activeAgents map[string]*RunningAgent
	mu          sync.RWMutex
	maxAgents   int
}

// NewAgentRunner creates an AgentRunner with the specified concurrency limit.
func NewAgentRunner(maxAgents int) *AgentRunner {
	if maxAgents <= 0 {
		maxAgents = 4
	}
	return &AgentRunner{
		activeAgents: make(map[string]*RunningAgent),
		maxAgents:    maxAgents,
	}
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
	if runner == nil {
		return nil, fmt.Errorf("agent_runner: runner is nil")
	}

	// Retrieve the executor under read lock.
	runner.mu.RLock()
	executor := runner.executor
	runner.mu.RUnlock()

	if executor == nil {
		return nil, fmt.Errorf("agent_runner: no executor registered")
	}

	// Check concurrency limit.
	if runner.ActiveCount() >= runner.maxAgents {
		return nil, fmt.Errorf("agent_runner: max concurrent agents reached (%d)", runner.maxAgents)
	}

	// Create a cancellable context for this sub-agent.
	agentCtx, cancel := context.WithCancel(ctx)

	// Build the RunningAgent entry.
	agentID := uuid.New().String()
	running := &RunningAgent{
		ID:        agentID,
		Task:      opts.Task,
		Status:    "running",
		Messages:  make([]*schema.Message, 0),
		StartedAt: time.Now(),
		cancel:    cancel,
	}

	// Register in the active map.
	runner.mu.Lock()
	runner.activeAgents[agentID] = running
	runner.mu.Unlock()

	// Add the initial user message to the conversation history.
	running.mu.Lock()
	running.Messages = append(running.Messages, &schema.Message{
		Role:    schema.User,
		Content: opts.Task,
	})
	running.mu.Unlock()

	// Execute the sub-agent query loop.
	result, err := executor.ExecuteAgent(agentCtx, opts)

	// Update the running agent state based on outcome.
	running.mu.Lock()
	running.CompletedAt = time.Now()
	if err != nil {
		running.Status = "errored"
		running.Error = err
		// Check if it was a context cancellation (abort).
		if ctx.Err() != nil {
			running.Status = "aborted"
		}
	} else {
		running.Status = "completed"
		running.Result = result.Result
		// Record the final assistant message in conversation history.
		running.Messages = append(running.Messages, &schema.Message{
			Role:    schema.Assistant,
			Content: result.Result,
		})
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

		if status == "completed" || status == "errored" || status == "aborted" {
			if !completedAt.IsZero() && now.Sub(completedAt) > maxAge {
				delete(r.activeAgents, id)
			}
		}
	}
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

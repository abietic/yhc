// Package tasks implements the task execution framework with typed task runners.
// This is a partial port of the reference implementation's src/tasks/ directory,
// providing the core task lifecycle (pending → running → completed/failed/cancelled),
// typed task runners (DreamTask, ShellTask, AgentTask), and a TaskManager for
// concurrent task management.
//
// Current status: structural port with working ShellTask execution.
// DreamTask and AgentTask Start() methods are placeholders awaiting model/executor wiring.
package tasks

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TaskType identifies the kind of task being executed.
// Mirrors the reference implementation's task type discriminators.
type TaskType string

const (
	TaskTypeDream    TaskType = "dream"
	TaskTypeAgent    TaskType = "agent"
	TaskTypeShell    TaskType = "shell"
	TaskTypeTeammate TaskType = "teammate"
	TaskTypeRemote   TaskType = "remote"
)

// TaskStatus represents the lifecycle state of a task.
type TaskStatus string

const (
	TaskStatusPending   TaskStatus = "pending"
	TaskStatusRunning   TaskStatus = "running"
	TaskStatusCompleted TaskStatus = "completed"
	TaskStatusFailed    TaskStatus = "failed"
	TaskStatusCancelled TaskStatus = "cancelled"
)

// Task is the interface all task types must implement.
// It provides lifecycle management (Start/Cancel/Wait) and status inspection.
type Task interface {
	ID() string
	Type() TaskType
	Status() TaskStatus
	Start(ctx context.Context) error
	Cancel() error
	Result() *TaskResult
	Wait(ctx context.Context) (*TaskResult, error)
}

// TaskResult holds the outcome of a completed task.
type TaskResult struct {
	Output   string
	Error    error
	ExitCode int
	Duration time.Duration
	Metadata map[string]any
}

// BaseTask provides shared state and lifecycle primitives embedded by all
// concrete task types. It implements the common parts of the Task interface.
type BaseTask struct {
	id        string
	taskType  TaskType
	status    TaskStatus
	mu        sync.Mutex
	cancel    context.CancelFunc
	result    *TaskResult
	done      chan struct{}
	startedAt time.Time
}

func newBaseTask(taskType TaskType) BaseTask {
	return BaseTask{
		id:       uuid.New().String(),
		taskType: taskType,
		status:   TaskStatusPending,
		done:     make(chan struct{}),
	}
}

func (t *BaseTask) ID() string {
	return t.id
}

func (t *BaseTask) Type() TaskType {
	return t.taskType
}

func (t *BaseTask) Status() TaskStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

func (t *BaseTask) Result() *TaskResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.result
}

func (t *BaseTask) Wait(ctx context.Context) (*TaskResult, error) {
	select {
	case <-t.done:
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (t *BaseTask) Cancel() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.status != TaskStatusRunning && t.status != TaskStatusPending {
		return fmt.Errorf("task %s cannot be cancelled (status: %s)", t.id, t.status)
	}
	t.status = TaskStatusCancelled
	if t.cancel != nil {
		t.cancel()
	}
	t.result = &TaskResult{
		Error:    context.Canceled,
		ExitCode: -1,
		Duration: time.Since(t.startedAt),
	}
	select {
	case <-t.done:
	default:
		close(t.done)
	}
	return nil
}

// complete is a helper to transition the task to a terminal state.
func (t *BaseTask) complete(output string, err error, exitCode int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.status == TaskStatusCancelled {
		return
	}
	if err != nil {
		t.status = TaskStatusFailed
	} else {
		t.status = TaskStatusCompleted
	}
	t.result = &TaskResult{
		Output:   output,
		Error:    err,
		ExitCode: exitCode,
		Duration: time.Since(t.startedAt),
	}
	select {
	case <-t.done:
	default:
		close(t.done)
	}
}

// DreamTask represents a background analysis/thinking task.
// In the reference implementation, this corresponds to auto-dream
// (memory consolidation subagent). Currently a placeholder pending
// model call wiring.
type DreamTask struct {
	BaseTask
	Prompt string
	Model  string
}

// NewDreamTask creates a new dream (background thinking) task.
func NewDreamTask(prompt string, model string) *DreamTask {
	return &DreamTask{
		BaseTask: newBaseTask(TaskTypeDream),
		Prompt:   prompt,
		Model:    model,
	}
}

// Start begins dream task execution. Currently a placeholder that completes
// immediately — real implementation requires model call integration.
func (t *DreamTask) Start(ctx context.Context) error {
	t.mu.Lock()
	if t.status != TaskStatusPending {
		t.mu.Unlock()
		return fmt.Errorf("dream task %s already started (status: %s)", t.id, t.status)
	}
	ctx, cancel := context.WithCancel(ctx)
	t.cancel = cancel
	t.status = TaskStatusRunning
	t.startedAt = time.Now()
	t.mu.Unlock()

	go func() {
		defer cancel()
		select {
		case <-ctx.Done():
			t.mu.Lock()
			if t.status == TaskStatusRunning {
				t.status = TaskStatusCancelled
				t.result = &TaskResult{
					Error:    ctx.Err(),
					ExitCode: -1,
					Duration: time.Since(t.startedAt),
				}
				select {
				case <-t.done:
				default:
					close(t.done)
				}
			}
			t.mu.Unlock()
			return
		default:
		}
		// TODO: Wire model call for dream/consolidation execution.
		// For now, complete with a placeholder indicating the dream task ran.
		t.complete(
			fmt.Sprintf("[dream] prompt=%q model=%s (placeholder — model call not yet wired)", t.Prompt, t.Model),
			nil,
			0,
		)
	}()
	return nil
}

// ShellTask represents a shell command execution task.
// This mirrors LocalShellTask from the reference implementation.
type ShellTask struct {
	BaseTask
	Command string
	WorkDir string
	Env     map[string]string
	Timeout time.Duration
}

// NewShellTask creates a new shell command task.
func NewShellTask(command string, workDir string) *ShellTask {
	return &ShellTask{
		BaseTask: newBaseTask(TaskTypeShell),
		Command:  command,
		WorkDir:  workDir,
	}
}

// Start begins shell command execution in a background goroutine.
func (t *ShellTask) Start(ctx context.Context) error {
	t.mu.Lock()
	if t.status != TaskStatusPending {
		t.mu.Unlock()
		return fmt.Errorf("shell task %s already started (status: %s)", t.id, t.status)
	}
	t.status = TaskStatusRunning
	t.startedAt = time.Now()
	t.mu.Unlock()

	go func() {
		execCtx := ctx
		var cancelTimeout context.CancelFunc
		if t.Timeout > 0 {
			execCtx, cancelTimeout = context.WithTimeout(ctx, t.Timeout)
		} else {
			execCtx, cancelTimeout = context.WithCancel(ctx)
		}

		t.mu.Lock()
		t.cancel = cancelTimeout
		t.mu.Unlock()

		defer cancelTimeout()

		cmd := exec.CommandContext(execCtx, "sh", "-c", t.Command)
		if t.WorkDir != "" {
			cmd.Dir = t.WorkDir
		}
		if len(t.Env) > 0 {
			cmd.Env = append(cmd.Environ(), mapToEnvSlice(t.Env)...)
		}

		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		err := cmd.Run()
		exitCode := 0
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = -1
			}
		}

		output := stdout.String()
		if stderr.Len() > 0 {
			if output != "" {
				output += "\n"
			}
			output += stderr.String()
		}

		if err != nil && execCtx.Err() == context.Canceled {
			// Task was cancelled via context
			t.mu.Lock()
			if t.status == TaskStatusRunning {
				t.status = TaskStatusCancelled
				t.result = &TaskResult{
					Output:   output,
					Error:    context.Canceled,
					ExitCode: -1,
					Duration: time.Since(t.startedAt),
				}
				select {
				case <-t.done:
				default:
					close(t.done)
				}
			}
			t.mu.Unlock()
			return
		}

		var resultErr error
		if exitCode != 0 {
			resultErr = fmt.Errorf("command exited with code %d", exitCode)
		}
		t.complete(output, resultErr, exitCode)
	}()
	return nil
}

// AgentTask represents a sub-agent execution task.
// This mirrors LocalAgentTask from the reference implementation.
// Currently a placeholder pending sub-agent executor wiring.
type AgentTask struct {
	BaseTask
	AgentPrompt  string
	MaxTurns     int
	AllowedTools []string
	Model        string
}

// NewAgentTask creates a new sub-agent task.
func NewAgentTask(prompt string, model string) *AgentTask {
	return &AgentTask{
		BaseTask:    newBaseTask(TaskTypeAgent),
		AgentPrompt: prompt,
		Model:       model,
		MaxTurns:    10,
	}
}

// Start begins agent task execution. Currently a placeholder that completes
// immediately — real implementation requires sub-agent executor integration.
func (t *AgentTask) Start(ctx context.Context) error {
	t.mu.Lock()
	if t.status != TaskStatusPending {
		t.mu.Unlock()
		return fmt.Errorf("agent task %s already started (status: %s)", t.id, t.status)
	}
	ctx, cancel := context.WithCancel(ctx)
	t.cancel = cancel
	t.status = TaskStatusRunning
	t.startedAt = time.Now()
	t.mu.Unlock()

	go func() {
		defer cancel()
		select {
		case <-ctx.Done():
			t.mu.Lock()
			if t.status == TaskStatusRunning {
				t.status = TaskStatusCancelled
				t.result = &TaskResult{
					Error:    ctx.Err(),
					ExitCode: -1,
					Duration: time.Since(t.startedAt),
				}
				select {
				case <-t.done:
				default:
					close(t.done)
				}
			}
			t.mu.Unlock()
			return
		default:
		}
		// TODO: Wire sub-agent executor for real agent task execution.
		// For now, complete with a placeholder indicating the agent task ran.
		t.complete(
			fmt.Sprintf("[agent] prompt=%q model=%s maxTurns=%d tools=%v (placeholder — executor not yet wired)",
				t.AgentPrompt, t.Model, t.MaxTurns, t.AllowedTools),
			nil,
			0,
		)
	}()
	return nil
}

// TaskManager manages concurrent task execution with a configurable
// concurrency limit. It provides Submit/Get/Cancel/List/WaitAll operations.
type TaskManager struct {
	tasks         map[string]Task
	mu            sync.RWMutex
	maxConcurrent int
	running       int
}

// NewTaskManager creates a TaskManager with the specified maximum concurrent tasks.
func NewTaskManager(maxConcurrent int) *TaskManager {
	if maxConcurrent <= 0 {
		maxConcurrent = 8
	}
	return &TaskManager{
		tasks:         make(map[string]Task),
		maxConcurrent: maxConcurrent,
	}
}

// Submit registers a task and starts it if the concurrency limit allows.
func (m *TaskManager) Submit(task Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running >= m.maxConcurrent {
		return fmt.Errorf("task manager: max concurrent tasks reached (%d)", m.maxConcurrent)
	}

	m.tasks[task.ID()] = task
	m.running++

	go func() {
		ctx := context.Background()
		_ = task.Start(ctx)
		// Wait for completion to decrement running count.
		_, _ = task.Wait(context.Background())
		m.mu.Lock()
		m.running--
		m.mu.Unlock()
	}()

	return nil
}

// Get returns a task by ID.
func (m *TaskManager) Get(id string) (Task, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tasks[id]
	return t, ok
}

// Cancel cancels a task by ID.
func (m *TaskManager) Cancel(id string) error {
	m.mu.RLock()
	task, ok := m.tasks[id]
	m.mu.RUnlock()

	if !ok {
		return fmt.Errorf("task manager: task %q not found", id)
	}
	return task.Cancel()
}

// CancelAll cancels all running or pending tasks.
func (m *TaskManager) CancelAll() error {
	m.mu.RLock()
	tasks := make([]Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.RUnlock()

	var errs []string
	for _, t := range tasks {
		status := t.Status()
		if status == TaskStatusRunning || status == TaskStatusPending {
			if err := t.Cancel(); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("task manager: cancel errors: %s", strings.Join(errs, "; "))
	}
	return nil
}

// List returns all registered tasks.
func (m *TaskManager) List() []Task {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		result = append(result, t)
	}
	return result
}

// WaitAll blocks until all tasks have completed or the context is cancelled.
func (m *TaskManager) WaitAll(ctx context.Context) error {
	m.mu.RLock()
	tasks := make([]Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.RUnlock()

	for _, t := range tasks {
		if _, err := t.Wait(ctx); err != nil {
			return err
		}
	}
	return nil
}

// mapToEnvSlice converts a map to KEY=VALUE environment variable slice.
func mapToEnvSlice(env map[string]string) []string {
	result := make([]string, 0, len(env))
	for k, v := range env {
		result = append(result, k+"="+v)
	}
	return result
}

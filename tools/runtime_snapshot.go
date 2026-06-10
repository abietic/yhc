package tools

import (
	"sort"
	"time"
)

// RuntimeTaskSnapshot is the bounded read-only task state visible to the
// current runtime. It intentionally contains listing metadata only: callers can
// render /tasks without gaining mutation or foreground/background controls.
type RuntimeTaskSnapshot struct {
	Agents     []RuntimeAgentSnapshot
	LocalTasks []LocalTaskSnapshot
}

// RuntimeAgentSnapshot carries the bounded state needed to list local/background
// Agent runtime entries.
type RuntimeAgentSnapshot struct {
	ID                  string
	Type                string
	Task                string
	Description         string
	Name                string
	ToolUseID           string
	Status              string
	StartedAt           time.Time
	CompletedAt         time.Time
	OutputFile          string
	PendingMessageCount int
	ToolUseCount        int
	TokenCount          int
	LastToolName        string
	Summary             string
}

// LocalTaskSnapshot carries the bounded state needed to list local
// TaskCreate/TaskUpdate/TaskStop records.
type LocalTaskSnapshot struct {
	ID          string
	Subject     string
	Description string
	ActiveForm  string
	Status      TaskStatus
	Owner       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// RuntimeTaskSnapshotFrom returns a stable, read-only snapshot of the runtime
// visible background agents and local task-list records. It does not drain
// lifecycle events or terminal notifications.
func RuntimeTaskSnapshotFrom(runner *AgentRunner, manager *TaskManager) RuntimeTaskSnapshot {
	return RuntimeTaskSnapshot{
		Agents:     runtimeAgentSnapshots(runner),
		LocalTasks: localTaskSnapshots(manager),
	}
}

// RuntimeTaskSnapshot returns the package default snapshot used by /tasks when
// no engine-specific snapshot provider is available.
func RuntimeTaskSnapshotCurrent() RuntimeTaskSnapshot {
	return RuntimeTaskSnapshotFrom(DefaultAgentRunner, DefaultTaskManager())
}

func runtimeAgentSnapshots(runner *AgentRunner) []RuntimeAgentSnapshot {
	if runner == nil {
		return nil
	}
	runner.mu.RLock()
	agents := make([]*RunningAgent, 0, len(runner.activeAgents))
	for _, agent := range runner.activeAgents {
		agents = append(agents, agent)
	}
	runner.mu.RUnlock()

	snapshots := make([]RuntimeAgentSnapshot, 0, len(agents))
	for _, agent := range agents {
		agent.mu.Lock()
		lastToolName := ""
		if agent.Progress.LastActivity != nil {
			lastToolName = agent.Progress.LastActivity.ToolName
		}
		snapshot := RuntimeAgentSnapshot{
			ID:                  agent.ID,
			Type:                agent.Type,
			Task:                agent.Task,
			Description:         agent.Description,
			Name:                agent.Name,
			ToolUseID:           agent.ToolUseID,
			Status:              agent.Status,
			StartedAt:           agent.StartedAt,
			CompletedAt:         agent.CompletedAt,
			OutputFile:          agent.OutputFile,
			PendingMessageCount: agent.PendingMessageCount,
			ToolUseCount:        agent.Progress.ToolUseCount,
			TokenCount:          agent.Progress.TokenCount,
			LastToolName:        lastToolName,
			Summary:             agent.Progress.Summary,
		}
		agent.mu.Unlock()
		snapshots = append(snapshots, snapshot)
	}

	sort.SliceStable(snapshots, func(i, j int) bool {
		if snapshots[i].StartedAt.Equal(snapshots[j].StartedAt) {
			return snapshots[i].ID < snapshots[j].ID
		}
		return snapshots[i].StartedAt.Before(snapshots[j].StartedAt)
	})
	return snapshots
}

func localTaskSnapshots(manager *TaskManager) []LocalTaskSnapshot {
	if manager == nil {
		return nil
	}
	records := manager.List()
	snapshots := make([]LocalTaskSnapshot, 0, len(records))
	for _, record := range records {
		if record == nil {
			continue
		}
		snapshots = append(snapshots, LocalTaskSnapshot{
			ID:          record.ID,
			Subject:     record.Subject,
			Description: record.Description,
			ActiveForm:  record.ActiveForm,
			Status:      record.Status,
			Owner:       record.Owner,
			CreatedAt:   record.CreatedAt,
			UpdatedAt:   record.UpdatedAt,
		})
	}
	return snapshots
}

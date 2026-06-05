package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/cloudwego/eino/schema"
)

// TodoItem represents a single item in a structured todo list.
type TodoItem struct {
	ID       string `json:"id"`
	Content  string `json:"content"`
	Status   string `json:"status"`   // "pending", "in_progress", "completed"
	Priority string `json:"priority"` // "high", "medium", "low"
}

var (
	todoLists = make(map[string][]TodoItem) // keyed by session
	todoMu    sync.RWMutex
)

// GetTodoList returns the current todo list for a session.
func GetTodoList(sessionID string) []TodoItem {
	todoMu.RLock()
	defer todoMu.RUnlock()
	items := todoLists[sessionID]
	if items == nil {
		return nil
	}
	result := make([]TodoItem, len(items))
	copy(result, items)
	return result
}

// SetTodoList replaces the todo list for a session.
func SetTodoList(sessionID string, items []TodoItem) {
	todoMu.Lock()
	defer todoMu.Unlock()
	stored := make([]TodoItem, len(items))
	copy(stored, items)
	todoLists[sessionID] = stored
}

// FormatTodoList renders the todo list as readable text.
func FormatTodoList(items []TodoItem) string {
	if len(items) == 0 {
		return "Todo list is empty."
	}

	var inProgress, pending, completed []TodoItem
	for _, item := range items {
		switch item.Status {
		case "in_progress":
			inProgress = append(inProgress, item)
		case "completed":
			completed = append(completed, item)
		default:
			pending = append(pending, item)
		}
	}

	var sb strings.Builder
	sb.WriteString("Todo List:\n")

	if len(inProgress) > 0 {
		sb.WriteString("\n## In Progress\n")
		for _, item := range inProgress {
			sb.WriteString(fmt.Sprintf("  [~] %s (id: %s, priority: %s)\n", item.Content, item.ID, item.Priority))
		}
	}

	if len(pending) > 0 {
		sb.WriteString("\n## Pending\n")
		for _, item := range pending {
			sb.WriteString(fmt.Sprintf("  [ ] %s (id: %s, priority: %s)\n", item.Content, item.ID, item.Priority))
		}
	}

	if len(completed) > 0 {
		sb.WriteString("\n## Completed\n")
		for _, item := range completed {
			sb.WriteString(fmt.Sprintf("  [x] %s (id: %s, priority: %s)\n", item.Content, item.ID, item.Priority))
		}
	}

	total := len(items)
	doneCount := len(completed)
	sb.WriteString(fmt.Sprintf("\nProgress: %d/%d completed", doneCount, total))

	return sb.String()
}

// TodoWriteTool creates a tool for writing and managing a structured todo list.
func TodoWriteTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "TodoWrite",
			Desc: "Write and manage a structured todo list for tracking progress on complex tasks. Use this to keep track of what you need to do, what you're doing, and what you've completed.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"todos": {
					Type:     "array",
					Desc:     "The complete todo list to write. Each item has: id (string), content (string), status (pending|in_progress|completed), priority (high|medium|low)",
					Required: true,
				},
			}),
		},
		Execute: executeTodoWrite,
	}
}

func executeTodoWrite(input string) (string, error) {
	var params struct {
		Todos     []TodoItem `json:"todos"`
		SessionID string     `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("todo write: invalid params: %w", err)
	}

	if params.Todos == nil {
		return "", fmt.Errorf("todo write: todos is required")
	}

	validStatuses := map[string]bool{
		"pending":     true,
		"in_progress": true,
		"completed":   true,
	}
	validPriorities := map[string]bool{
		"high":   true,
		"medium": true,
		"low":    true,
	}

	for i, item := range params.Todos {
		if strings.TrimSpace(item.ID) == "" {
			return "", fmt.Errorf("todo write: item %d missing id", i)
		}
		if strings.TrimSpace(item.Content) == "" {
			return "", fmt.Errorf("todo write: item %d (id=%s) missing content", i, item.ID)
		}
		if !validStatuses[item.Status] {
			return "", fmt.Errorf("todo write: item %d (id=%s) invalid status %q, must be pending|in_progress|completed", i, item.ID, item.Status)
		}
		if !validPriorities[item.Priority] {
			return "", fmt.Errorf("todo write: item %d (id=%s) invalid priority %q, must be high|medium|low", i, item.ID, item.Priority)
		}
	}

	sessionID := params.SessionID
	if sessionID == "" {
		sessionID = "default"
	}

	SetTodoList(sessionID, params.Todos)

	return FormatTodoList(params.Todos), nil
}

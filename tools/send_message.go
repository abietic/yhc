package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"
)

// MessagePayload represents a message sent between agents or tasks.
type MessagePayload struct {
	From      string         `json:"from"`
	To        string         `json:"to"`
	Content   string         `json:"content"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	Timestamp time.Time      `json:"timestamp"`
}

// Message queue infrastructure for inter-agent communication.
var (
	messageQueues = make(map[string][]MessagePayload)
	mqMu          sync.RWMutex
)

// EnqueueMessage appends a message to the recipient's queue.
func EnqueueMessage(recipient string, msg MessagePayload) {
	mqMu.Lock()
	defer mqMu.Unlock()
	messageQueues[recipient] = append(messageQueues[recipient], msg)
}

// DequeueMessages removes and returns all messages for the given recipient.
func DequeueMessages(recipient string) []MessagePayload {
	mqMu.Lock()
	defer mqMu.Unlock()
	msgs := messageQueues[recipient]
	if len(msgs) == 0 {
		return nil
	}
	delete(messageQueues, recipient)
	return msgs
}

// PeekMessages returns all messages for the given recipient without removing them.
func PeekMessages(recipient string) []MessagePayload {
	mqMu.RLock()
	defer mqMu.RUnlock()
	msgs := messageQueues[recipient]
	if len(msgs) == 0 {
		return nil
	}
	out := make([]MessagePayload, len(msgs))
	copy(out, msgs)
	return out
}

// SendMessageTool returns a tool that sends messages to other agents or tasks
// for inter-agent communication in multi-agent workflows.
func SendMessageTool() ToolImpl {
	return ToolImpl{
		Info: &schema.ToolInfo{
			Name: "SendMessage",
			Desc: "Sends a message to another agent or task. Use for inter-agent communication in multi-agent workflows. The recipient must be a valid task ID or agent name.",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"recipient": {Type: "string", Desc: "The task ID or agent name to send the message to", Required: true},
				"content":   {Type: "string", Desc: "The message content to send", Required: true},
				"metadata":  {Type: "object", Desc: "Optional metadata to attach to the message"},
			}),
		},
		Execute: executeSendMessage,
	}
}

func executeSendMessage(input string) (string, error) {
	var params struct {
		Recipient string         `json:"recipient"`
		Content   string         `json:"content"`
		Metadata  map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return "", fmt.Errorf("send_message: invalid params: %w", err)
	}

	recipient := strings.TrimSpace(params.Recipient)
	if recipient == "" {
		return "", fmt.Errorf("send_message: recipient is required")
	}

	content := strings.TrimSpace(params.Content)
	if content == "" {
		return "", fmt.Errorf("send_message: content is required")
	}

	msg := MessagePayload{
		From:      "current_agent",
		To:        recipient,
		Content:   content,
		Metadata:  params.Metadata,
		Timestamp: time.Now().UTC(),
	}

	if DefaultAgentRunner != nil {
		if agentID, disposition, err := DefaultAgentRunner.SendOrResumeAgentMessage(recipient, msg); err == nil {
			if disposition == "resumed" {
				return fmt.Sprintf("Agent %q was stopped; resumed %q in the background with your message.", recipient, agentID), nil
			}
			return fmt.Sprintf("Message delivered to %q successfully.", agentID), nil
		} else if !isAgentNotFoundError(err) {
			return "", fmt.Errorf("send_message: %w", err)
		}
	}

	// Check if the recipient exists as a task in the task store.
	_, found := DefaultTaskManager().Get(recipient)
	if !found {
		return "", fmt.Errorf("send_message: recipient %q not found as a task ID or agent name", recipient)
	}

	EnqueueMessage(recipient, msg)

	return fmt.Sprintf("Message delivered to %q successfully.", recipient), nil
}

func isAgentNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	errText := err.Error()
	return strings.HasPrefix(errText, "agent_runner: agent ") && strings.HasSuffix(errText, " not found")
}

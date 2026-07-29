// Package session — export.go implements session export in markdown and JSON formats.
// Provides consistent output regardless of entrypoint (TUI/headless/ACP).
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/abietic/yhc/engine/transcript"
)

// ErrMediaExportUnsupported prevents presentation export from claiming a
// portable result while private media bytes cannot be represented.
var ErrMediaExportUnsupported = errors.New("media_export_unsupported")

// ExportFormat specifies the output format for session export.
type ExportFormat int

const (
	// ExportMarkdown exports as a human-readable markdown conversation.
	ExportMarkdown ExportFormat = iota
	// ExportJSON exports as structured JSON with full metadata.
	ExportJSON
)

// ExportOptions configures session export behavior.
type ExportOptions struct {
	// SessionID is the session to export.
	SessionID string
	// Dir is the session storage directory. If empty, uses GetSessionDir with ProjectDir.
	Dir string
	// ProjectDir is used to resolve Dir when Dir is empty.
	ProjectDir string
	// Format specifies the output format (markdown or JSON).
	Format ExportFormat
	// IncludeToolCalls controls whether tool call/result messages are included.
	// When false, only user and assistant text messages are exported.
	IncludeToolCalls bool
	// IncludeMetadata controls whether session metadata is included in the export.
	// For markdown, it appears as a YAML-like header. For JSON, as a top-level field.
	IncludeMetadata bool
}

// ExportResult holds the exported session content.
type ExportResult struct {
	// Content is the formatted export string (markdown or JSON).
	Content string
	// Format is the format that was used.
	Format ExportFormat
	// MessageCount is the number of messages included in the export.
	MessageCount int
	// SessionID is the session that was exported.
	SessionID string
}

// ExportedSession is the JSON export structure for a session.
type ExportedSession struct {
	// SessionID is the unique session identifier.
	SessionID string `json:"session_id"`
	// Metadata contains session-level metadata (present when IncludeMetadata is true).
	Metadata *ExportedMetadata `json:"metadata,omitempty"`
	// Messages is the list of conversation messages.
	Messages []ExportedMessage `json:"messages"`
	// ExportedAt is when the export was generated.
	ExportedAt time.Time `json:"exported_at"`
}

// ExportedMetadata holds session metadata in the JSON export format.
type ExportedMetadata struct {
	CreatedAt       time.Time `json:"created_at,omitempty"`
	LastActiveAt    time.Time `json:"last_active_at,omitempty"`
	Model           string    `json:"model,omitempty"`
	Provider        string    `json:"provider,omitempty"`
	GitBranch       string    `json:"git_branch,omitempty"`
	CWD             string    `json:"cwd,omitempty"`
	ParentSessionID string    `json:"parent_session_id,omitempty"`
	BranchPoint     int       `json:"branch_point,omitempty"`
	MessageCount    int       `json:"message_count"`
	TurnCount       int       `json:"turn_count"`
}

// ExportedMessage is a single message in the JSON export format.
type ExportedMessage struct {
	Role       string `json:"role"`
	Content    string `json:"content,omitempty"`
	ToolCallID string `json:"tool_call_id,omitempty"`
	// ToolCalls is present for assistant messages that invoke tools.
	ToolCalls []ExportedToolCall `json:"tool_calls,omitempty"`
}

// ExportedToolCall represents a tool invocation in the export format.
type ExportedToolCall struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Argument string `json:"argument,omitempty"`
}

// ExportSession exports a session in the requested format.
// The output is consistent regardless of the calling context (TUI, headless, ACP).
func ExportSession(opts ExportOptions) (*ExportResult, error) {
	if opts.SessionID == "" {
		return nil, errors.New("session ID must not be empty")
	}

	dir := opts.Dir
	if dir == "" {
		dir = GetSessionDir(opts.ProjectDir)
	}

	// Load the full session transcript.
	rec := transcript.NewRecorder(opts.SessionID, dir)
	loadResult, err := rec.LoadFull()
	if err != nil {
		return nil, fmt.Errorf("load session: %w", err)
	}
	if loadResult.HasMediaRefs {
		return nil, ErrMediaExportUnsupported
	}
	if len(loadResult.Messages) == 0 {
		return nil, fmt.Errorf("session %s has no messages", opts.SessionID)
	}

	// Filter messages based on options.
	messages := filterMessagesForExport(loadResult.Messages, opts.IncludeToolCalls)

	// Build metadata from the load result.
	var metadata *ExportedMetadata
	if opts.IncludeMetadata {
		metadata = buildExportMetadata(loadResult, messages)
	}

	var content string
	switch opts.Format {
	case ExportJSON:
		content, err = formatJSON(opts.SessionID, metadata, messages, opts.IncludeToolCalls)
	default: // ExportMarkdown
		content = formatMarkdown(opts.SessionID, metadata, messages, opts.IncludeToolCalls)
	}
	if err != nil {
		return nil, err
	}

	return &ExportResult{
		Content:      content,
		Format:       opts.Format,
		MessageCount: len(messages),
		SessionID:    opts.SessionID,
	}, nil
}

// filterMessagesForExport filters messages based on export options.
func filterMessagesForExport(messages []*schema.Message, includeToolCalls bool) []*schema.Message {
	if includeToolCalls {
		// Return all non-nil messages.
		var result []*schema.Message
		for _, msg := range messages {
			if msg != nil {
				result = append(result, msg)
			}
		}
		return result
	}

	// Filter out tool-related messages and system messages.
	var result []*schema.Message
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		switch msg.Role {
		case schema.User, schema.Assistant:
			// Include user and assistant messages, but skip assistant messages
			// that only contain tool calls with no text content.
			if msg.Role == schema.Assistant && msg.Content == "" && len(msg.ToolCalls) > 0 {
				continue
			}
			result = append(result, msg)
		case schema.System:
			// Skip system messages (compact boundaries, etc).
			continue
		case schema.Tool:
			// Skip tool result messages.
			continue
		}
	}
	return result
}

// buildExportMetadata constructs export metadata from a load result.
func buildExportMetadata(loadResult *transcript.LoadResult, messages []*schema.Message) *ExportedMetadata {
	meta := &ExportedMetadata{
		MessageCount: len(messages),
	}

	// Count turns.
	for _, msg := range messages {
		if msg != nil && msg.Role == schema.User {
			meta.TurnCount++
		}
	}

	// Extract from transcript metadata entries.
	for _, m := range loadResult.Metadata {
		switch m.Key {
		case "parent_session_id":
			meta.ParentSessionID = m.Value
		case "branch_point":
			_, _ = fmt.Sscanf(m.Value, "%d", &meta.BranchPoint)
		case "git_branch":
			meta.GitBranch = m.Value
		case "cwd":
			meta.CWD = m.Value
		}
		// Use earliest metadata timestamp as created_at approximation.
		if meta.CreatedAt.IsZero() && !m.Timestamp.IsZero() {
			meta.CreatedAt = m.Timestamp
		}
	}

	// Try full metadata.
	if full := ReadSessionMetadataFull(loadResult); full != nil {
		if meta.Model == "" {
			meta.Model = full.Model
		}
		if meta.Provider == "" {
			meta.Provider = full.Provider
		}
		if meta.GitBranch == "" {
			meta.GitBranch = full.GitBranch
		}
		if meta.CWD == "" {
			meta.CWD = full.CWD
		}
		if !full.CreatedAt.IsZero() {
			meta.CreatedAt = full.CreatedAt
		}
		if !full.UpdatedAt.IsZero() {
			meta.LastActiveAt = full.UpdatedAt
		}
		if meta.ParentSessionID == "" {
			meta.ParentSessionID = full.ParentSessionID
		}
		if meta.BranchPoint == 0 {
			meta.BranchPoint = full.BranchPoint
		}
	}

	// Try to extract model/provider from message extras.
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg == nil || msg.Extra == nil {
			continue
		}
		if meta.Model == "" {
			if m, ok := msg.Extra["model"]; ok {
				if s, ok := m.(string); ok && s != "" {
					meta.Model = s
				}
			}
		}
		if meta.Provider == "" {
			if p, ok := msg.Extra["provider"]; ok {
				if s, ok := p.(string); ok && s != "" {
					meta.Provider = s
				}
			}
		}
		if meta.Model != "" && meta.Provider != "" {
			break
		}
	}

	return meta
}

// formatMarkdown formats the session as a markdown conversation.
func formatMarkdown(sessionID string, metadata *ExportedMetadata, messages []*schema.Message, includeToolCalls bool) string {
	var sb strings.Builder

	// Header.
	sb.WriteString("# Session: ")
	sb.WriteString(sessionID)
	sb.WriteString("\n\n")

	// Metadata block.
	if metadata != nil {
		sb.WriteString("---\n")
		if !metadata.CreatedAt.IsZero() {
			sb.WriteString("created: ")
			sb.WriteString(metadata.CreatedAt.Format(time.RFC3339))
			sb.WriteString("\n")
		}
		if metadata.Model != "" {
			sb.WriteString("model: ")
			sb.WriteString(metadata.Model)
			sb.WriteString("\n")
		}
		if metadata.Provider != "" {
			sb.WriteString("provider: ")
			sb.WriteString(metadata.Provider)
			sb.WriteString("\n")
		}
		if metadata.GitBranch != "" {
			sb.WriteString("git_branch: ")
			sb.WriteString(metadata.GitBranch)
			sb.WriteString("\n")
		}
		if metadata.CWD != "" {
			sb.WriteString("cwd: ")
			sb.WriteString(metadata.CWD)
			sb.WriteString("\n")
		}
		if metadata.ParentSessionID != "" {
			sb.WriteString("parent_session: ")
			sb.WriteString(metadata.ParentSessionID)
			sb.WriteString("\n")
		}
		fmt.Fprintf(&sb, "messages: %d\n", metadata.MessageCount)
		fmt.Fprintf(&sb, "turns: %d\n", metadata.TurnCount)
		sb.WriteString("---\n\n")
	}

	// Messages.
	for _, msg := range messages {
		if msg == nil {
			continue
		}

		switch msg.Role {
		case schema.User:
			sb.WriteString("## User\n\n")
			sb.WriteString(msg.Content)
			sb.WriteString("\n\n")
		case schema.Assistant:
			sb.WriteString("## Assistant\n\n")
			if msg.Content != "" {
				sb.WriteString(msg.Content)
				sb.WriteString("\n\n")
			}
			// Include tool calls if present and requested.
			if includeToolCalls {
				for _, tc := range msg.ToolCalls {
					fmt.Fprintf(&sb, "**Tool Call:** `%s`", tc.Function.Name)
					if tc.ID != "" {
						fmt.Fprintf(&sb, " (id: %s)", tc.ID)
					}
					sb.WriteString("\n")
					if tc.Function.Arguments != "" {
						sb.WriteString("```\n")
						sb.WriteString(tc.Function.Arguments)
						sb.WriteString("\n```\n")
					}
					sb.WriteString("\n")
				}
			}
		case schema.Tool:
			sb.WriteString("## Tool Result")
			if msg.ToolCallID != "" {
				fmt.Fprintf(&sb, " (for: %s)", msg.ToolCallID)
			}
			sb.WriteString("\n\n")
			if msg.Content != "" {
				sb.WriteString("```\n")
				sb.WriteString(msg.Content)
				sb.WriteString("\n```\n\n")
			}
		case schema.System:
			sb.WriteString("## System\n\n")
			if msg.Content != "" {
				sb.WriteString("> ")
				sb.WriteString(strings.ReplaceAll(msg.Content, "\n", "\n> "))
				sb.WriteString("\n\n")
			}
		}
	}

	return sb.String()
}

// formatJSON formats the session as structured JSON.
func formatJSON(sessionID string, metadata *ExportedMetadata, messages []*schema.Message, includeToolCalls bool) (string, error) {
	exported := ExportedSession{
		SessionID:  sessionID,
		Metadata:   metadata,
		ExportedAt: time.Now().UTC(),
	}

	for _, msg := range messages {
		if msg == nil {
			continue
		}

		em := ExportedMessage{
			Role:       string(msg.Role),
			Content:    msg.Content,
			ToolCallID: msg.ToolCallID,
		}

		if includeToolCalls {
			for _, tc := range msg.ToolCalls {
				em.ToolCalls = append(em.ToolCalls, ExportedToolCall{
					ID:       tc.ID,
					Name:     tc.Function.Name,
					Argument: tc.Function.Arguments,
				})
			}
		}

		exported.Messages = append(exported.Messages, em)
	}

	data, err := json.MarshalIndent(exported, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal export: %w", err)
	}

	return string(data), nil
}

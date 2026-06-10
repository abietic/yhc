package commands

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// executeFiles lists all files referenced in the conversation via tool calls.
// Mirrors reference commands/files/index.ts.
func executeFiles(ctx *CommandContext, args string) (*CommandResult, error) {
	if ctx.Messages == nil || len(ctx.Messages) == 0 {
		return &CommandResult{Output: "No files in context."}, nil
	}

	files := extractFilePaths(ctx.Messages)
	if len(files) == 0 {
		return &CommandResult{Output: "No files referenced in this conversation."}, nil
	}

	sort.Strings(files)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Files in context (%d):\n", len(files)))
	for _, f := range files {
		sb.WriteString(fmt.Sprintf("  %s\n", f))
	}
	return &CommandResult{Output: sb.String()}, nil
}

// extractFilePaths scans tool calls in messages for file path arguments.
func extractFilePaths(messages []*schema.Message) []string {
	seen := make(map[string]bool)

	for _, msg := range messages {
		if msg.Role != schema.Assistant {
			continue
		}
		for _, tc := range msg.ToolCalls {
			paths := extractPathsFromToolCall(tc.Function.Name, tc.Function.Arguments)
			for _, p := range paths {
				if p != "" && !seen[p] {
					seen[p] = true
				}
			}
		}
	}

	result := make([]string, 0, len(seen))
	for p := range seen {
		result = append(result, p)
	}
	return result
}

// extractPathsFromToolCall extracts file paths from a tool call's arguments.
func extractPathsFromToolCall(toolName, argsJSON string) []string {
	if argsJSON == "" {
		return nil
	}

	var args map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return nil
	}

	var paths []string

	// Known path fields by tool
	switch toolName {
	case "Read", "read":
		if p, ok := args["file_path"].(string); ok {
			paths = append(paths, p)
		}
	case "Write", "write":
		if p, ok := args["file_path"].(string); ok {
			paths = append(paths, p)
		}
	case "Edit", "edit":
		if p, ok := args["file_path"].(string); ok {
			paths = append(paths, p)
		}
	case "Glob", "glob":
		if p, ok := args["path"].(string); ok {
			paths = append(paths, p)
		}
	case "Grep", "grep":
		if p, ok := args["path"].(string); ok {
			paths = append(paths, p)
		}
	case "LS", "ls":
		if p, ok := args["path"].(string); ok {
			paths = append(paths, p)
		}
	default:
		// Generic: look for common path field names
		for _, key := range []string{"file_path", "path", "filename"} {
			if p, ok := args[key].(string); ok && p != "" {
				paths = append(paths, p)
			}
		}
	}

	return paths
}

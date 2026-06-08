package tui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// renderToolHeader renders a Claude-Code-like tool invocation row.
func renderToolHeader(styles Styles, name string, status ToolStatus, input string, spinnerCount int) string {
	icon := toolIcon(styles, status, spinnerCount)
	call := formatToolCall(name, input)
	return fmt.Sprintf("%s %s", icon, call)
}

func toolIcon(styles Styles, status ToolStatus, spinnerCount int) string {
	switch status {
	case ToolRunning:
		return styles.ToolRunning.Render(spinnerFrame(spinnerCount))
	case ToolSuccess:
		return styles.ToolSuccess.Render("⏺")
	case ToolError:
		return styles.ToolError.Render("⏺")
	default:
		return styles.Subtle.Render("⏺")
	}
}

func formatToolCall(toolName, input string) string {
	if input == "" || input == "{}" {
		return toolName
	}
	var params map[string]any
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return fmt.Sprintf("%s(%s)", toolName, truncate(input, 80))
	}
	args := orderedToolArgs(toolName, params)
	if len(args) == 0 {
		return toolName
	}
	parts := make([]string, 0, len(args))
	for _, key := range args {
		value, ok := params[key]
		if !ok || value == nil {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %s", key, formatArgValue(value)))
	}
	if len(parts) == 0 {
		return toolName
	}
	return fmt.Sprintf("%s(%s)", toolName, strings.Join(parts, ", "))
}

func orderedToolArgs(toolName string, params map[string]any) []string {
	preferred := map[string][]string{
		"Read":  {"file_path", "limit", "offset", "line"},
		"Write": {"file_path"},
		"Edit":  {"file_path", "old_string", "new_string"},
		"Bash":  {"command", "description"},
		"Grep":  {"pattern", "path", "glob", "output_mode", "head_limit"},
		"Glob":  {"pattern", "path"},
		"Agent": {"agent_type", "description", "prompt"},
	}
	seen := make(map[string]bool, len(params))
	var out []string
	for _, key := range preferred[toolName] {
		if _, ok := params[key]; ok {
			out = append(out, key)
			seen[key] = true
		}
	}
	var rest []string
	for key := range params {
		if !seen[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	out = append(out, rest...)
	return out
}

func formatArgValue(value any) string {
	switch v := value.(type) {
	case string:
		return strconv.Quote(truncateSingleLine(v, 96))
	case float64:
		if v == float64(int64(v)) {
			return fmt.Sprintf("%d", int64(v))
		}
		return fmt.Sprintf("%g", v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return truncateSingleLine(string(encoded), 96)
	}
}

func truncateSingleLine(s string, max int) string {
	s = strings.ReplaceAll(s, "\n", "\\n")
	return truncate(s, max)
}

// renderToolBody renders a compact output preview with a Claude-Code-like gutter.
func renderToolBody(styles Styles, name, output string, expanded bool, width int) string {
	if output == "" {
		return ""
	}
	bodyWidth := width - 4
	if bodyWidth < 10 {
		bodyWidth = 10
	}
	formatted := formatToolOutput(name, output, expanded, bodyWidth)
	return renderIndentedResult(styles, formatted, bodyWidth)
}

func renderIndentedResult(styles Styles, content string, width int) string {
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		prefix := "  "
		if i == 0 {
			prefix += styles.Subtle.Render("⎿ ")
		} else {
			prefix += styles.Subtle.Render("  ")
		}
		if ansi.StringWidth(line) > width {
			line = ansi.Truncate(line, width, "")
		}
		out = append(out, prefix+styles.Subtle.Render(line))
	}
	return strings.Join(out, "\n")
}

// formatToolOutput formats tool output based on tool type.
func formatToolOutput(toolName, output string, expanded bool, width int) string {
	switch toolName {
	case "Bash":
		return formatCollapsedLines(output, expanded, 10, "line(s)")
	case "Read":
		return formatCollapsedLines(output, expanded, 8, "line(s)")
	case "Glob":
		return formatCollapsedLines(strings.TrimSpace(output), expanded, 10, "file(s)")
	case "Grep":
		return formatCollapsedLines(strings.TrimSpace(output), expanded, 10, "match line(s)")
	case "Agent", "Explore", "Plan":
		return formatAgentOutput(output, expanded)
	default:
		if !expanded && len(output) > 500 {
			return truncate(output, 500) + "\n... (truncated, ctrl+o to expand)"
		}
		return formatCollapsedLines(output, expanded, 8, "line(s)")
	}
}

func formatCollapsedLines(output string, expanded bool, maxLines int, unit string) string {
	lines := splitOutputLines(output)
	if expanded || len(lines) <= maxLines {
		return strings.Join(lines, "\n")
	}
	visible := append([]string(nil), lines[:maxLines]...)
	hidden := len(lines) - maxLines
	visible = append(visible, fmt.Sprintf("... (+%d %s) (ctrl+o to expand)", hidden, unit))
	return strings.Join(visible, "\n")
}

func splitOutputLines(output string) []string {
	output = strings.TrimRight(output, "\n")
	if output == "" {
		return []string{"Done"}
	}
	return strings.Split(output, "\n")
}

func formatAgentOutput(output string, expanded bool) string {
	if expanded {
		return output
	}
	lines := splitOutputLines(output)
	toolUses := countToolUseMentions(output)
	bytes := humanBytes(len(output))
	if toolUses > 0 {
		return fmt.Sprintf("Done (%d tool uses, ↓ %s) (ctrl+o to expand)", toolUses, bytes)
	}
	if len(lines) > 4 {
		return fmt.Sprintf("Done (↓ %s) (ctrl+o to expand)", bytes)
	}
	return strings.Join(lines, "\n")
}

func countToolUseMentions(output string) int {
	return strings.Count(output, "⏺") + strings.Count(output, "Tool:") + strings.Count(output, "tool_use")
}

func humanBytes(n int) string {
	if n >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
	if n >= 1024 {
		return fmt.Sprintf("%.1f kB", float64(n)/1024)
	}
	return fmt.Sprintf("%d B", n)
}

// getToolDescription is retained for compatibility with existing ToolMessage state.
func getToolDescription(toolName, input string, status ToolStatus) string {
	return ""
}

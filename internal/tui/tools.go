package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// renderToolHeader renders the header line for a tool message.
// desc is the pre-cached description string (parsed once at tool creation).
// spinnerCount is used to animate the running spinner icon.
func renderToolHeader(styles Styles, name string, status ToolStatus, desc string, spinnerCount int) string {
	var icon string
	var nameStyle lipgloss.Style
	switch status {
	case ToolRunning:
		icon = styles.ToolRunning.Render(spinnerFrame(spinnerCount))
		nameStyle = styles.ToolRunning
	case ToolSuccess:
		icon = styles.ToolSuccess.Render("✓")
		nameStyle = styles.ToolSuccess
	case ToolError:
		icon = styles.ToolError.Render("✗")
		nameStyle = styles.ToolError
	default:
		icon = styles.Subtle.Render("○")
		nameStyle = styles.Subtle
	}

	header := fmt.Sprintf("  %s %s", icon, nameStyle.Render(name))
	if desc != "" {
		header += " " + styles.Subtle.Render(desc)
	}

	return header
}

// getToolDescription extracts a brief description from tool input.
func getToolDescription(toolName, input string, status ToolStatus) string {
	if input == "" {
		return ""
	}

	var params map[string]interface{}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return truncate(input, 50)
	}

	switch toolName {
	case "Bash":
		if cmd, ok := params["command"].(string); ok {
			// Show first line of command
			lines := strings.SplitN(cmd, "\n", 2)
			return truncate(lines[0], 60)
		}
	case "Read":
		if path, ok := params["file_path"].(string); ok {
			return path
		}
	case "Write":
		if path, ok := params["file_path"].(string); ok {
			return path
		}
	case "Edit":
		if path, ok := params["file_path"].(string); ok {
			return path
		}
	case "Glob":
		if pattern, ok := params["pattern"].(string); ok {
			return pattern
		}
	case "Grep":
		if pattern, ok := params["pattern"].(string); ok {
			path := ""
			if p, ok := params["path"].(string); ok {
				path = " in " + p
			}
			return pattern + path
		}
	case "Agent":
		if prompt, ok := params["prompt"].(string); ok {
			return truncate(prompt, 50)
		}
	}

	return ""
}

// renderToolBody renders the body (output) of a tool message.
func renderToolBody(styles Styles, name, output string, expanded bool, width int) string {
	if output == "" {
		return ""
	}

	bodyWidth := width - 6
	if bodyWidth < 10 {
		bodyWidth = 10
	}
	formatted := formatToolOutput(name, output, expanded, bodyWidth)
	return styles.ToolBody.Width(bodyWidth).Render(formatted)
}

// formatToolOutput formats tool output based on tool type.
func formatToolOutput(toolName, output string, expanded bool, width int) string {
	switch toolName {
	case "Bash":
		return formatBashOutput(output, expanded)
	case "Read":
		return formatReadOutput(output, expanded)
	case "Glob":
		return formatListOutput(output, expanded, "files")
	case "Grep":
		return formatListOutput(output, expanded, "matches")
	default:
		return formatGenericOutput(output, expanded)
	}
}

func formatBashOutput(output string, expanded bool) string {
	lines := strings.Split(output, "\n")
	if !expanded && len(lines) > 10 {
		result := strings.Join(lines[:10], "\n")
		result += fmt.Sprintf("\n... (%d more lines)", len(lines)-10)
		return result
	}
	if !expanded && len(output) > 1000 {
		return output[:1000] + "\n... (truncated)"
	}
	return output
}

func formatReadOutput(output string, expanded bool) string {
	lines := strings.Split(output, "\n")
	if !expanded && len(lines) > 15 {
		result := strings.Join(lines[:10], "\n")
		result += fmt.Sprintf("\n... (%d lines total)", len(lines))
		return result
	}
	return output
}

func formatListOutput(output string, expanded bool, itemType string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if !expanded && len(lines) > 10 {
		result := strings.Join(lines[:10], "\n")
		result += fmt.Sprintf("\n... (%d %s total)", len(lines), itemType)
		return result
	}
	return output
}

func formatGenericOutput(output string, expanded bool) string {
	if !expanded && len(output) > 500 {
		return output[:500] + "\n... (truncated, press 'e' to expand)"
	}
	lines := strings.Split(output, "\n")
	if !expanded && len(lines) > 8 {
		result := strings.Join(lines[:8], "\n")
		result += fmt.Sprintf("\n... (%d more lines, press 'e' to expand)", len(lines)-8)
		return result
	}
	return output
}

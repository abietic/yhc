package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// renderToolHeader renders a Claude-Code-like tool invocation row.
func renderToolHeader(styles Styles, name string, status ToolStatus, input string, spinnerCount int) string {
	icon := toolIcon(styles, status, spinnerCount)
	styledName := toolNameStyled(styles, name)
	args := formatToolArgs(name, input)
	if args == "" {
		return fmt.Sprintf("%s %s", icon, styledName)
	}
	return fmt.Sprintf("%s %s (%s)", icon, styledName, args)
}

// toolNameStyled renders the tool name with a category-specific background color
// matching the reference per-tool badge styling.
func toolNameStyled(styles Styles, name string) string {
	bg := toolCategoryBg(name)
	if bg == "" {
		return styles.ToolName.Render(name)
	}
	return styles.ToolName.Background(lipgloss.Color(bg)).Render(name)
}

// toolCategoryBg returns a background color for the tool name badge.
// Reference: each tool category gets a distinct dark bg color for its badge.
func toolCategoryBg(name string) string {
	switch name {
	case "Bash":
		return "#3B2E2A" // warm brown-tinted
	case "Read", "Write", "Edit":
		return "#2A3B2E" // green-tinted
	case "Grep", "Glob", "LS":
		return "#2A2E3B" // blue-tinted
	case "Agent":
		return "#3B2A3B" // purple-tinted
	case "WebFetch", "WebSearch":
		return "#2A3B3B" // teal-tinted
	default:
		return "" // no background for unknown tools
	}
}

func toolIcon(styles Styles, status ToolStatus, spinnerCount int) string {
	switch status {
	case ToolRunning:
		// Reference: blinking dot — alternate between ● and space
		if spinnerCount%2 == 0 {
			return styles.ToolRunning.Render("●")
		}
		return " "
	case ToolSuccess:
		return styles.ToolSuccess.Render("●")
	case ToolError:
		return styles.ToolError.Render("●")
	default:
		return styles.Subtle.Render("●")
	}
}

func formatToolArgs(toolName, input string) string {
	if input == "" || input == "{}" {
		return ""
	}
	var params map[string]any
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return truncate(input, 80)
	}

	switch toolName {
	case "Bash":
		if cmd, ok := params["command"].(string); ok {
			return truncateBashCommand(cmd, 160)
		}
	case "Read":
		if fp, ok := params["file_path"].(string); ok {
			return shortenPath(fp)
		}
	case "Write":
		if fp, ok := params["file_path"].(string); ok {
			return shortenPath(fp)
		}
	case "Edit":
		if fp, ok := params["file_path"].(string); ok {
			return shortenPath(fp)
		}
	case "Agent":
		if desc, ok := params["description"].(string); ok {
			return truncate(desc, 80)
		}
		if prompt, ok := params["prompt"].(string); ok {
			return truncate(prompt, 80)
		}
	case "Grep":
		return formatSearchArgs(params, "pattern", "path")
	case "Glob":
		return formatSearchArgs(params, "pattern", "path")
	}

	// Fallback: key-value format for unknown tools
	return formatKeyValueArgs(toolName, params)
}

func truncateBashCommand(cmd string, max int) string {
	cmd = strings.TrimSpace(cmd)
	lines := strings.Split(cmd, "\n")
	if len(lines) > 2 {
		cmd = strings.Join(lines[:2], " && ") + "…"
	} else if len(lines) == 2 {
		cmd = strings.Join(lines, " && ")
	}
	cmd = strings.ReplaceAll(cmd, "\t", " ")
	if len(cmd) > max {
		return cmd[:max-1] + "…"
	}
	return cmd
}

func shortenPath(fp string) string {
	// Show last 2 path components for brevity
	parts := strings.Split(fp, "/")
	if len(parts) <= 3 {
		return fileHyperlink(fp, fp)
	}
	display := "…/" + strings.Join(parts[len(parts)-2:], "/")
	return fileHyperlink(fp, display)
}

// fileHyperlink wraps text in an OSC 8 terminal hyperlink pointing to a file path.
// Terminals that support OSC 8 (iTerm2, WezTerm, etc.) make it clickable.
func fileHyperlink(path, text string) string {
	if path == "" || text == "" {
		return text
	}
	// Only create hyperlinks for absolute paths
	if !strings.HasPrefix(path, "/") {
		return text
	}
	return fmt.Sprintf("\x1b]8;;file://%s\x1b\\%s\x1b]8;;\x1b\\", path, text)
}

func formatSearchArgs(params map[string]any, patternKey, pathKey string) string {
	var parts []string
	if p, ok := params[patternKey].(string); ok && p != "" {
		parts = append(parts, fmt.Sprintf("pattern: %q", truncate(p, 40)))
	}
	if p, ok := params[pathKey].(string); ok && p != "" {
		parts = append(parts, fmt.Sprintf("path: %q", shortenPath(p)))
	}
	return strings.Join(parts, ", ")
}

func formatKeyValueArgs(toolName string, params map[string]any) string {
	args := orderedToolArgs(toolName, params)
	if len(args) == 0 {
		return ""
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
		return ""
	}
	result := strings.Join(parts, ", ")
	if len(result) > 120 {
		return result[:117] + "…"
	}
	return result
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
func renderToolBody(styles Styles, name, output string, expanded bool, status ToolStatus, width int) string {
	if output == "" {
		return ""
	}
	bodyWidth := width - 6 // account for "  ⎿  " prefix (5 visible chars + margin)
	if bodyWidth < 10 {
		bodyWidth = 10
	}
	formatted := formatToolOutput(name, output, expanded, bodyWidth)
	return renderIndentedResult(styles, formatted, bodyWidth, status)
}

func renderIndentedResult(styles Styles, content string, width int, status ToolStatus) string {
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	gutter := styles.Subtle.Render("  ⎿  ")
	indent := "     " // 5 spaces to match gutter width
	for i, line := range lines {
		if ansi.StringWidth(line) > width {
			line = ansi.Truncate(line, width, "")
		}
		var styledLine string
		if status == ToolError {
			styledLine = styles.Error.Render(line)
		} else {
			styledLine = styles.Subtle.Render(line)
		}
		if i == 0 {
			out = append(out, gutter+styledLine)
		} else {
			out = append(out, indent+styledLine)
		}
	}
	return strings.Join(out, "\n")
}

// formatToolOutput formats tool output based on tool type.
func formatToolOutput(toolName, output string, expanded bool, width int) string {
	switch toolName {
	case "Bash":
		return formatCollapsedLines(output, expanded, 10, "line(s)")
	case "Read":
		return formatReadOutput(output, expanded)
	case "Write":
		return formatWriteOutput(output, expanded, width)
	case "Glob":
		return formatSearchOutput(strings.TrimSpace(output), expanded, "file(s)")
	case "Grep":
		return formatSearchOutput(strings.TrimSpace(output), expanded, "line(s)")
	case "Agent", "Explore", "Plan":
		return formatAgentOutput(output, expanded)
	default:
		if !expanded && len(output) > 500 {
			return truncate(output, 500) + "\n... (truncated, ctrl+o to expand)"
		}
		return formatCollapsedLines(output, expanded, 8, "line(s)")
	}
}

func formatReadOutput(output string, expanded bool) string {
	lines := splitOutputLines(output)
	n := len(lines)
	if expanded || n <= 8 {
		return strings.Join(lines, "\n")
	}
	label := "lines"
	if n == 1 {
		label = "line"
	}
	return fmt.Sprintf("Read %d %s (ctrl+o to expand)", n, label)
}

func formatWriteOutput(output string, expanded bool, width int) string {
	lines := splitOutputLines(output)
	n := len(lines)
	if expanded {
		return strings.Join(lines, "\n")
	}
	if n <= 10 {
		return strings.Join(lines, "\n")
	}
	// Show first 10 lines + overflow
	visible := append([]string(nil), lines[:10]...)
	plusLines := n - 10
	label := "lines"
	if plusLines == 1 {
		label = "line"
	}
	visible = append(visible, fmt.Sprintf("… +%d %s (ctrl+o to expand)", plusLines, label))
	return strings.Join(visible, "\n")
}

func formatSearchOutput(output string, expanded bool, unit string) string {
	lines := splitOutputLines(output)
	n := len(lines)
	if expanded || n <= 10 {
		return strings.Join(lines, "\n")
	}
	// Singular/plural
	label := unit
	if n == 1 {
		if strings.HasSuffix(label, "(s)") {
			label = strings.TrimSuffix(label, "(s)")
		}
	} else {
		label = strings.Replace(label, "(s)", "s", 1)
	}
	return fmt.Sprintf("Found %d %s (ctrl+o to expand)", n, label)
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
	return strings.Count(output, "●") + strings.Count(output, "Tool:") + strings.Count(output, "tool_use")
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

func humanTokens(n int) string {
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fM tokens", float64(n)/1_000_000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.1fk tokens", float64(n)/1000)
	}
	return fmt.Sprintf("%d tokens", n)
}

// highlightCode applies syntax highlighting using chroma.
// Returns the highlighted string or empty if highlighting fails/not applicable.
func highlightCode(code, filename string) string {
	lexer := lexers.Match(filename)
	if lexer == nil {
		lexer = lexers.Analyse(code)
	}
	if lexer == nil {
		return ""
	}
	lexer = chroma.Coalesce(lexer)
	style := styles.Get("monokai")
	formatter := formatters.Get("terminal256")
	if formatter == nil || style == nil {
		return ""
	}
	iterator, err := lexer.Tokenise(nil, code)
	if err != nil {
		return ""
	}
	var buf bytes.Buffer
	if err := formatter.Format(&buf, style, iterator); err != nil {
		return ""
	}
	return strings.TrimRight(buf.String(), "\n")
}

// renderHighlightedRead renders Read tool output with syntax highlighting.
// Returns empty string if highlighting is not applicable.
func renderHighlightedRead(tStyles Styles, input, output string, expanded bool, width int) string {
	// Parse file_path from input
	var params struct {
		FilePath string `json:"file_path"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil || params.FilePath == "" {
		return ""
	}

	// Check if output should be shown (not collapsed)
	lines := splitOutputLines(output)
	if !expanded && len(lines) > 8 {
		return "" // collapsed — use default summary
	}

	// Try to highlight
	ext := filepath.Ext(params.FilePath)
	if ext == "" {
		return ""
	}
	highlighted := highlightCode(strings.Join(lines, "\n"), params.FilePath)
	if highlighted == "" {
		return ""
	}

	// Render with gutter (like renderIndentedResult but pre-styled)
	bodyWidth := width - 6
	if bodyWidth < 10 {
		bodyWidth = 10
	}
	hLines := strings.Split(highlighted, "\n")
	out := make([]string, 0, len(hLines))
	gutter := tStyles.Subtle.Render("  ⎿  ")
	indent := "     "
	for i, line := range hLines {
		if ansi.StringWidth(line) > bodyWidth {
			line = ansi.Truncate(line, bodyWidth, "")
		}
		if i == 0 {
			out = append(out, gutter+line)
		} else {
			out = append(out, indent+line)
		}
	}
	return strings.Join(out, "\n")
}

// getToolDescription is retained for compatibility with existing ToolMessage state.
func getToolDescription(toolName, input string, status ToolStatus) string {
	return formatToolArgs(toolName, input)
}

// --- Edit tool diff rendering ---

type diffKind int

const (
	diffEqual  diffKind = iota
	diffRemove
	diffAdd
)

type diffOp struct {
	kind diffKind
	text string
}

// renderEditDiff renders a colored line-level diff for Edit tool input.
// Returns empty string if input cannot be parsed or has no old/new strings.
func renderEditDiff(styles Styles, input string, width int) string {
	var params struct {
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
	}
	if err := json.Unmarshal([]byte(input), &params); err != nil {
		return ""
	}
	if params.OldString == "" && params.NewString == "" {
		return ""
	}

	oldLines := strings.Split(params.OldString, "\n")
	newLines := strings.Split(params.NewString, "\n")
	ops := diffLines(oldLines, newLines)

	bodyWidth := width - 6
	if bodyWidth < 10 {
		bodyWidth = 10
	}

	out := make([]string, 0, len(ops))
	gutter := styles.Subtle.Render("  ⎿  ")
	indent := "     "

	for i, op := range ops {
		line := op.text
		// Reserve 2 chars for the +/- prefix
		if ansi.StringWidth(line) > bodyWidth-2 {
			line = ansi.Truncate(line, bodyWidth-2, "")
		}

		var styled string
		switch op.kind {
		case diffRemove:
			styled = styles.DiffRemoved.Render("- " + line)
		case diffAdd:
			styled = styles.DiffAdded.Render("+ " + line)
		case diffEqual:
			styled = styles.Subtle.Render("  " + line)
		}

		if i == 0 {
			out = append(out, gutter+styled)
		} else {
			out = append(out, indent+styled)
		}
	}

	return strings.Join(out, "\n")
}

// diffLines computes a line-level diff between old and new using LCS.
func diffLines(old, new []string) []diffOp {
	m, n := len(old), len(new)

	// Build LCS table
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := 1; i <= m; i++ {
		for j := 1; j <= n; j++ {
			if old[i-1] == new[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else if dp[i-1][j] >= dp[i][j-1] {
				dp[i][j] = dp[i-1][j]
			} else {
				dp[i][j] = dp[i][j-1]
			}
		}
	}

	// Backtrack to produce diff ops
	var ops []diffOp
	i, j := m, n
	for i > 0 || j > 0 {
		if i > 0 && j > 0 && old[i-1] == new[j-1] {
			ops = append(ops, diffOp{diffEqual, old[i-1]})
			i--
			j--
		} else if j > 0 && (i == 0 || dp[i][j-1] >= dp[i-1][j]) {
			ops = append(ops, diffOp{diffAdd, new[j-1]})
			j--
		} else {
			ops = append(ops, diffOp{diffRemove, old[i-1]})
			i--
		}
	}

	// Reverse (built backwards)
	for l, r := 0, len(ops)-1; l < r; l, r = l+1, r-1 {
		ops[l], ops[r] = ops[r], ops[l]
	}

	return ops
}

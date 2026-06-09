package tui

import "github.com/charmbracelet/lipgloss"

// Styles holds all the lipgloss styles for the TUI.
type Styles struct {
	// Layout
	Header    lipgloss.Style
	StatusBar lipgloss.Style

	// Messages
	UserPrefix      lipgloss.Style
	UserContent     lipgloss.Style
	AssistantPrefix lipgloss.Style
	AssistantContent lipgloss.Style
	SystemMessage   lipgloss.Style

	// Tools
	ToolHeader  lipgloss.Style
	ToolBody    lipgloss.Style
	ToolSuccess lipgloss.Style
	ToolError   lipgloss.Style
	ToolRunning lipgloss.Style
	ToolName    lipgloss.Style

	// Editor
	EditorBorder lipgloss.Style
	EditorPrompt lipgloss.Style

	// Dialog
	DialogBorder lipgloss.Style
	DialogTitle  lipgloss.Style
	DialogHelp   lipgloss.Style

	// General
	Subtle lipgloss.Style
	Dim    lipgloss.Style // secondary/faint text (lighter than Subtle)
	Bold   lipgloss.Style
	Error  lipgloss.Style
}

func defaultStyles() Styles {
	// Reference: claude-code-ripe/src/utils/theme.ts (dark theme)
	claude := lipgloss.Color("#D77757")       // rgb(215,119,87) — brand orange
	permission := lipgloss.Color("#B1B9F9")   // rgb(177,185,249) — permission blue-purple
	promptBorder := lipgloss.Color("#888888") // rgb(136,136,136)
	green := lipgloss.Color("#67C27E")        // rgb(103,194,126) — success
	red := lipgloss.Color("#ED6971")          // rgb(237,105,113) — error
	warning := lipgloss.Color("#E4B35C")      // rgb(228,179,92) — warning/amber
	subtle := lipgloss.Color("#646464")       // rgb(100,100,100) — subtle
	inactive := lipgloss.Color("#999999")     // rgb(153,153,153) — inactive

	return Styles{
		Header: lipgloss.NewStyle().
			Bold(true).
			Foreground(claude).
			PaddingLeft(1),
		StatusBar: lipgloss.NewStyle().
			Foreground(inactive).
			PaddingLeft(1),

		UserPrefix: lipgloss.NewStyle().
			Bold(true).
			Foreground(claude),
		UserContent: lipgloss.NewStyle().
			PaddingLeft(2),
		AssistantPrefix: lipgloss.NewStyle().
			Bold(true).
			Foreground(claude),
		AssistantContent: lipgloss.NewStyle().
			PaddingLeft(2),
		SystemMessage: lipgloss.NewStyle().
			Foreground(inactive).
			Italic(true).
			PaddingLeft(2),

		ToolHeader: lipgloss.NewStyle().
			PaddingLeft(2),
		ToolBody: lipgloss.NewStyle().
			Foreground(subtle).
			PaddingLeft(4),
		ToolSuccess: lipgloss.NewStyle().
			Foreground(green),
		ToolError: lipgloss.NewStyle().
			Foreground(red),
		ToolRunning: lipgloss.NewStyle().
			Foreground(warning),
		ToolName: lipgloss.NewStyle().
			Bold(true),

		EditorBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(promptBorder).
			Padding(0, 1),
		EditorPrompt: lipgloss.NewStyle().
			Bold(true).
			Foreground(claude),

		DialogBorder: lipgloss.NewStyle().
			Border(lipgloss.Border{Top: "─"}).
			BorderForeground(permission).
			Padding(0, 1),
		DialogTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(permission),
		DialogHelp: lipgloss.NewStyle().
			Foreground(inactive),

		Subtle: lipgloss.NewStyle().Foreground(subtle),
		Dim:    lipgloss.NewStyle().Foreground(inactive).Faint(true),
		Bold:   lipgloss.NewStyle().Bold(true),
		Error:  lipgloss.NewStyle().Foreground(red),
	}
}

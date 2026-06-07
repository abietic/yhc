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
	Bold   lipgloss.Style
	Error  lipgloss.Style
}

func defaultStyles() Styles {
	purple := lipgloss.Color("#7C3AED")
	cyan := lipgloss.Color("#06B6D4")
	amber := lipgloss.Color("#F59E0B")
	green := lipgloss.Color("#10B981")
	red := lipgloss.Color("#EF4444")
	subtle := lipgloss.Color("#6B7280")
	border := lipgloss.Color("#525252")

	return Styles{
		Header: lipgloss.NewStyle().
			Bold(true).
			Foreground(purple).
			PaddingLeft(1),
		StatusBar: lipgloss.NewStyle().
			Foreground(subtle).
			PaddingLeft(1),

		UserPrefix: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#E5E5E5")),
		UserContent: lipgloss.NewStyle().
			PaddingLeft(2),
		AssistantPrefix: lipgloss.NewStyle().
			Bold(true).
			Foreground(purple),
		AssistantContent: lipgloss.NewStyle().
			PaddingLeft(2),
		SystemMessage: lipgloss.NewStyle().
			Foreground(subtle).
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
			Foreground(amber),
		ToolName: lipgloss.NewStyle().
			Foreground(cyan).
			Bold(true),

		EditorBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(border).
			Padding(0, 1),
		EditorPrompt: lipgloss.NewStyle().
			Foreground(purple),

		DialogBorder: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(amber).
			Padding(1, 2),
		DialogTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(amber),
		DialogHelp: lipgloss.NewStyle().
			Foreground(subtle),

		Subtle: lipgloss.NewStyle().Foreground(subtle),
		Bold:   lipgloss.NewStyle().Bold(true),
		Error:  lipgloss.NewStyle().Foreground(red),
	}
}

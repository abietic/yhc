package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/abietic/yhc/engine/commands"
)

// helpCategory groups keybindings or commands by logical section.
type helpCategory struct {
	title   string
	entries []helpEntry
}

// helpEntry is a single row in the help overlay (key/command + description).
type helpEntry struct {
	key  string
	desc string
}

// HelpOverlay renders a modal help screen showing keybindings and commands.
// Inspired by the reference HelpV2 component with General + Commands tabs.
type HelpOverlay struct {
	visible    bool
	styles     Styles
	lines      []string // pre-rendered content lines
	offset     int      // scroll offset
	totalLines int
}

// NewHelpOverlay creates a new help overlay.
func NewHelpOverlay(styles Styles) *HelpOverlay {
	return &HelpOverlay{styles: styles}
}

// Show makes the help overlay visible and builds its content.
func (h *HelpOverlay) Show(registry *commands.Registry) {
	h.visible = true
	h.offset = 0
	h.lines = h.buildContent(registry)
	h.totalLines = len(h.lines)
}

// Close hides the help overlay.
func (h *HelpOverlay) Close() {
	h.visible = false
}

// Visible returns whether the overlay is currently shown.
func (h *HelpOverlay) Visible() bool {
	return h.visible
}

// HandleKey processes key events for the help overlay.
// Returns true if the overlay consumed the key (and should close on dismiss keys).
func (h *HelpOverlay) HandleKey(msg tea.KeyMsg, viewHeight int) (dismissed bool) {
	maxOffset := h.totalLines - viewHeight + 4 // +4 for chrome (title, footer, borders)
	if maxOffset < 0 {
		maxOffset = 0
	}

	switch msg.String() {
	case "esc", "q", "?":
		h.Close()
		return true
	case "up", "k":
		h.offset--
		if h.offset < 0 {
			h.offset = 0
		}
	case "down", "j":
		h.offset++
		if h.offset > maxOffset {
			h.offset = maxOffset
		}
	case "pgup":
		h.offset -= viewHeight - 2
		if h.offset < 0 {
			h.offset = 0
		}
	case "pgdown":
		h.offset += viewHeight - 2
		if h.offset > maxOffset {
			h.offset = maxOffset
		}
	case "home", "g":
		h.offset = 0
	case "end", "G":
		h.offset = maxOffset
	}
	return false
}

// Overlay renders the help dialog on top of the base view.
func (h *HelpOverlay) Overlay(base string, width, height int) string {
	if !h.visible {
		return base
	}

	dialogWidth := width - 6
	if dialogWidth > 80 {
		dialogWidth = 80
	}
	if dialogWidth < 40 {
		dialogWidth = 40
	}

	// Compute visible area height
	maxContentHeight := height - 8 // leave room for title, footer, borders
	if maxContentHeight < 5 {
		maxContentHeight = 5
	}

	// Slice visible lines from offset
	end := h.offset + maxContentHeight
	if end > h.totalLines {
		end = h.totalLines
	}
	start := h.offset
	if start > h.totalLines {
		start = h.totalLines
	}
	visibleLines := h.lines[start:end]

	// Build dialog content
	var parts []string

	// Title
	title := h.styles.DialogTitle.Render("  Eino Agent Help")
	parts = append(parts, title)
	parts = append(parts, "")

	// Content lines
	parts = append(parts, visibleLines...)

	// Scroll indicator
	scrollInfo := ""
	if h.totalLines > maxContentHeight {
		pct := 0
		if h.totalLines-maxContentHeight > 0 {
			pct = (h.offset * 100) / (h.totalLines - maxContentHeight)
		}
		scrollInfo = fmt.Sprintf(" (%d%%)", pct)
	}

	parts = append(parts, "")
	parts = append(parts, strings.Repeat("─", dialogWidth-4))
	helpText := h.styles.DialogHelp.Render(
		"  esc/q dismiss  j/k scroll  PgUp/PgDn page" + scrollInfo,
	)
	parts = append(parts, helpText)

	dialog := h.styles.DialogBorder.Width(dialogWidth).Render(strings.Join(parts, "\n"))
	return overlayCentered(base, dialog, width, height)
}

// buildContent generates the pre-rendered content lines for the help overlay.
func (h *HelpOverlay) buildContent(registry *commands.Registry) []string {
	var lines []string

	// Section 1: General keybindings
	categories := h.keybindingCategories()
	for _, cat := range categories {
		lines = append(lines, h.renderCategory(cat)...)
		lines = append(lines, "") // blank line between categories
	}

	// Section 2: Slash commands
	lines = append(lines, h.styles.Bold.Render("  Commands"))
	lines = append(lines, h.styles.Subtle.Render("  Type / followed by a command name"))
	lines = append(lines, "")

	if registry != nil {
		cmdList := registry.List()
		if len(cmdList) > 0 {
			// Find longest command name for alignment
			maxName := 0
			for _, cmd := range cmdList {
				name := "/" + cmd.Name
				if len(name) > maxName {
					maxName = len(name)
				}
			}
			if maxName > 20 {
				maxName = 20
			}

			for _, cmd := range cmdList {
				name := "/" + cmd.Name
				padding := maxName - len(name) + 2
				if padding < 2 {
					padding = 2
				}
				line := "  " + h.styles.Highlight.Render(name) + strings.Repeat(" ", padding) + h.styles.Subtle.Render(cmd.Description)
				lines = append(lines, line)
			}
		}
	} else {
		lines = append(lines, h.styles.Subtle.Render("  No commands registered"))
	}

	return lines
}

// keybindingCategories returns the categorized keybinding entries.
func (h *HelpOverlay) keybindingCategories() []helpCategory {
	return []helpCategory{
		{
			title: "Input",
			entries: []helpEntry{
				{key: "enter", desc: "Send message"},
				{key: "shift+enter", desc: "Insert newline"},
				{key: "/", desc: "Enter command mode"},
				{key: "!", desc: "Enter shell mode"},
				{key: "esc", desc: "Cancel / clear input"},
				{key: "ctrl+p", desc: "Previous history"},
				{key: "ctrl+n", desc: "Next history"},
			},
		},
		{
			title: "Navigation",
			entries: []helpEntry{
				{key: "PgUp / PgDn", desc: "Scroll chat by page"},
				{key: "ctrl+o", desc: "Expand / verbose view"},
				{key: "ctrl+t", desc: "Task panel"},
				{key: "ctrl+f", desc: "Search conversation"},
				{key: "ctrl+k", desc: "Command palette"},
			},
		},
		{
			title: "Mode & Control",
			entries: []helpEntry{
				{key: "shift+tab", desc: "Cycle permission mode"},
				{key: "ctrl+c", desc: "Interrupt / double to quit"},
				{key: "ctrl+d", desc: "Quit"},
			},
		},
		{
			title: "Permission Dialog",
			entries: []helpEntry{
				{key: "up / down", desc: "Navigate options"},
				{key: "enter", desc: "Select option"},
				{key: "a / y", desc: "Allow"},
				{key: "d / n", desc: "Deny"},
				{key: "s", desc: "Allow for session"},
				{key: "A", desc: "Always allow (persist)"},
				{key: "tab", desc: "Toggle feedback input"},
				{key: "esc", desc: "Deny and dismiss"},
			},
		},
		{
			title: "Expand View (ctrl+o)",
			entries: []helpEntry{
				{key: "↑/↓ or j/k", desc: "Scroll line by line"},
				{key: "PgUp / PgDn", desc: "Scroll by page"},
				{key: "ctrl+f", desc: "Search within expanded content"},
				{key: "esc", desc: "Close search / exit expand view"},
				{key: "q", desc: "Exit expand view"},
			},
		},
	}
}

// renderCategory renders a single category with title and entries.
func (h *HelpOverlay) renderCategory(cat helpCategory) []string {
	var lines []string
	lines = append(lines, h.styles.Bold.Render("  "+cat.title))

	// Find longest key for alignment
	maxKey := 0
	for _, e := range cat.entries {
		if len(e.key) > maxKey {
			maxKey = len(e.key)
		}
	}
	if maxKey > 18 {
		maxKey = 18
	}

	keyStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#B1B9F9")). // permission blue to match dialog aesthetic
		Bold(true)

	for _, e := range cat.entries {
		padding := maxKey - len(e.key) + 2
		if padding < 2 {
			padding = 2
		}
		line := "    " + keyStyle.Render(e.key) + strings.Repeat(" ", padding) + h.styles.Subtle.Render(e.desc)
		lines = append(lines, line)
	}

	return lines
}

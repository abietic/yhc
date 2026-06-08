package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// PermissionResponse represents the user's decision on a permission request.
type PermissionResponse int

const (
	PermissionAllow PermissionResponse = iota
	PermissionDeny
	PermissionAllowSession
	PermissionAllowAlways
)

// PermissionDialog renders a permission prompt overlay.
type PermissionDialog struct {
	visible      bool
	toolName     string
	toolInput    string
	sessionScope string
	responseCh   chan<- PermissionResponse
	styles       Styles
	keyMap       KeyMap
}

func NewPermissionDialog(styles Styles) *PermissionDialog {
	return &PermissionDialog{
		styles: styles,
		keyMap: defaultKeyMap(),
	}
}

// Show displays the permission dialog.
func (d *PermissionDialog) Show(toolName, toolInput, sessionScope string, responseCh chan<- PermissionResponse) {
	d.visible = true
	d.toolName = toolName
	d.toolInput = toolInput
	d.sessionScope = sessionScope
	d.responseCh = responseCh
}

// HandleKey processes key events for the dialog.
// Returns (done, cmd) where done means the dialog should close.
func (d *PermissionDialog) HandleKey(msg tea.KeyMsg) (bool, tea.Cmd) {
	switch {
	case key.Matches(msg, d.keyMap.PermAllow):
		d.respond(PermissionAllow)
		return true, nil
	case key.Matches(msg, d.keyMap.PermDeny):
		d.respond(PermissionDeny)
		return true, nil
	case key.Matches(msg, d.keyMap.PermAllowSession):
		d.respond(PermissionAllowSession)
		return true, nil
	case key.Matches(msg, d.keyMap.PermAllowAlways):
		d.respond(PermissionAllowAlways)
		return true, nil
	}
	return false, nil
}

// ForceClose dismisses the dialog with a deny response.
// Used when ctrl+c interrupts a permission prompt.
func (d *PermissionDialog) ForceClose() {
	d.respond(PermissionDeny)
}

func (d *PermissionDialog) respond(resp PermissionResponse) {
	if d.responseCh != nil {
		d.responseCh <- resp
		d.responseCh = nil
	}
	d.visible = false
}

// Overlay renders the dialog on top of the existing view.
func (d *PermissionDialog) Overlay(base string, width, height int) string {
	if !d.visible {
		return base
	}

	// Build dialog content
	title := d.styles.DialogTitle.Render("  Permission Required")
	separator := d.styles.Subtle.Render(strings.Repeat("─", 40))

	toolLine := fmt.Sprintf("  Tool: %s", d.styles.ToolName.Render(d.toolName))

	inputPreview := d.toolInput
	if len(inputPreview) > 200 {
		inputPreview = inputPreview[:200] + "..."
	}
	inputLines := strings.Split(inputPreview, "\n")
	if len(inputLines) > 8 {
		inputLines = inputLines[:8]
		inputLines = append(inputLines, "  ...")
	}
	inputSection := "  Input:\n" + d.styles.Subtle.Render("  "+strings.Join(inputLines, "\n  "))
	scopeSection := "  Session scope:\n" + d.styles.Subtle.Render("  "+d.sessionScope)

	help := d.styles.DialogHelp.Render("  [a]llow  [s]ession  [A]lways  [d]eny/esc")

	content := strings.Join([]string{
		"",
		title,
		separator,
		toolLine,
		"",
		inputSection,
		"",
		scopeSection,
		"",
		separator,
		help,
		"",
	}, "\n")

	dialog := d.styles.DialogBorder.Width(50).Render(content)

	// Center the dialog over the base view
	dialogLines := strings.Split(dialog, "\n")
	baseLines := strings.Split(base, "\n")

	// Pad base to full height
	for len(baseLines) < height {
		baseLines = append(baseLines, "")
	}

	// Calculate vertical position (center)
	startY := (height - len(dialogLines)) / 2
	if startY < 0 {
		startY = 0
	}

	// Calculate horizontal position (center)
	startX := (width - 54) / 2 // 50 + 4 for border
	if startX < 0 {
		startX = 0
	}

	// Overlay dialog lines onto base
	for i, dialogLine := range dialogLines {
		y := startY + i
		if y >= len(baseLines) {
			break
		}
		baseLine := baseLines[y]
		baseLines[y] = overlayLine(baseLine, dialogLine, startX)
	}

	return strings.Join(baseLines[:height], "\n")
}

// overlayLine places overlay on top of base at the given x position.
func overlayLine(base, overlay string, x int) string {
	// Use lipgloss.Place for simpler overlay
	_ = base
	return lipgloss.PlaceHorizontal(x+lipgloss.Width(overlay)+2, lipgloss.Left,
		strings.Repeat(" ", x)+overlay)
}

package tui

import (
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// condensedWelcomeThreshold is the terminal width below which we use the condensed version.
const condensedWelcomeThreshold = 60

// getVersion returns the version string from build info or the linker-set Version variable.
func getVersion() string {
	if Version != "" && Version != "dev" {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			return bi.Main.Version
		}
	}
	return "dev"
}

// logo is the ASCII art for eino-agent (compact, 6 lines tall).
var logo = []string{
	`███████╗██╗███╗   ██╗ ██████╗        █████╗  ██████╗ ███████╗███╗   ██╗████████╗`,
	`██╔════╝██║████╗  ██║██╔═══██╗      ██╔══██╗██╔════╝ ██╔════╝████╗  ██║╚══██╔══╝`,
	`█████╗  ██║██╔██╗ ██║██║   ██║█████╗███████║██║  ███╗█████╗  ██╔██╗ ██║   ██║   `,
	`██╔══╝  ██║██║╚██╗██║██║   ██║╚════╝██╔══██║██║   ██║██╔══╝  ██║╚██╗██║   ██║   `,
	`███████╗██║██║ ╚████║╚██████╔╝      ██║  ██║╚██████╔╝███████╗██║ ╚████║   ██║   `,
	`╚══════╝╚═╝╚═╝  ╚═══╝ ╚═════╝       ╚═╝  ╚═╝ ╚═════╝ ╚══════╝╚═╝  ╚═══╝   ╚═╝   `,
}

// condensedLogo is a shorter version for narrow terminals.
var condensedLogo = []string{
	`█████ ███ █   █  ███         ███   ████ █████ █   █ █████`,
	`█      █  ██  █ █   █       █   █ █     █     ██  █   █`,
	`████   █  █ █ █ █   █ █████ █████ █ ███ ████  █ █ █   █`,
	`█      █  █  ██ █   █       █   █ █   █ █     █  ██   █`,
	`█      █  █   █ █   █       █   █ █   █ █     █   █   █`,
	`█████ ███ █   █  ███        █   █  ████ █████ █   █   █`,
}

// usageTips are the helpful tips shown on the welcome screen.
var usageTips = []string{
	"Type your question or task to get started",
	"Use /commands for available slash commands",
	"Press ? for keybinding help",
	"Press Esc to interrupt a running query",
	"Use Ctrl+C twice to exit",
}

// renderWelcome renders the welcome/logo screen for a fresh session.
// It uses the full logo if the terminal is wide enough, otherwise the condensed version.
func (a *App) renderWelcome() string {
	width := a.width
	if width == 0 {
		width = 80
	}

	ver := getVersion()

	var sb strings.Builder

	// Choose logo based on terminal width
	selectedLogo := logo
	if width < condensedWelcomeThreshold {
		selectedLogo = condensedLogo
	}

	// Top padding
	sb.WriteString("\n")

	// Render logo centered with brand color
	logoStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("")).Bold(true)
	for _, line := range selectedLogo {
		rendered := logoStyle.Render(line)
		centered := centerString(rendered, line, width)
		sb.WriteString(centered)
		sb.WriteString("\n")
	}

	sb.WriteString("\n")

	// Title + version line
	titleLine := a.styles.Header.Render("Eino Agent") + " " + a.styles.Dim.Render("v"+ver)
	sb.WriteString(centerStringStyled(titleLine, len("Eino Agent v"+ver), width))
	sb.WriteString("\n\n")

	// Separator
	sepWidth := 40
	if width < 50 {
		sepWidth = width - 10
	}
	if sepWidth < 10 {
		sepWidth = 10
	}
	sep := a.styles.Dim.Render(strings.Repeat("─", sepWidth))
	sb.WriteString(centerStringStyled(sep, sepWidth, width))
	sb.WriteString("\n\n")

	// Usage tips
	bulletStyle := a.styles.Subtle
	for _, tip := range usageTips {
		bullet := bulletStyle.Render("  → ") + tip
		sb.WriteString(centerString(bullet, "  → "+tip, width))
		sb.WriteString("\n")
	}

	sb.WriteString("\n")

	// Bottom separator
	sb.WriteString(centerStringStyled(sep, sepWidth, width))
	sb.WriteString("\n\n")

	// CWD info
	cwdInfo := a.styles.Dim.Render(fmt.Sprintf("cwd: %s", a.cwdShort()))
	sb.WriteString(centerStringStyled(cwdInfo, len(fmt.Sprintf("cwd: %s", a.cwdShort())), width))
	sb.WriteString("\n")

	// Model info
	if a.model != "" {
		modelInfo := a.styles.Dim.Render(fmt.Sprintf("model: %s", a.model))
		sb.WriteString(centerStringStyled(modelInfo, len(fmt.Sprintf("model: %s", a.model)), width))
		sb.WriteString("\n")
	}

	return sb.String()
}

// cwdShort returns a shortened CWD with ~ for home directory.
func (a *App) cwdShort() string {
	dir := a.cwd()
	if dir == "" {
		return "."
	}
	return dir
}

// centerString centers a rendered string (with ANSI codes) using lipgloss.Width for measurement.
func centerString(rendered string, _ string, totalWidth int) string {
	visibleLen := lipgloss.Width(rendered)
	if visibleLen >= totalWidth {
		return rendered
	}
	pad := (totalWidth - visibleLen) / 2
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat(" ", pad) + rendered
}

// centerStringStyled centers a styled string given the approximate visual width.
func centerStringStyled(styled string, visualWidth int, totalWidth int) string {
	if visualWidth >= totalWidth {
		return styled
	}
	pad := (totalWidth - visualWidth) / 2
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat(" ", pad) + styled
}

// renderWelcomeView renders the full welcome screen with the editor at the bottom.
// This combines the welcome content with the input editor so users see where to type.
func (a *App) renderWelcomeView() string {
	var sections []string

	// Welcome content
	sections = append(sections, a.renderWelcome())

	if hints := a.renderHintSection(); hints != "" {
		sections = append(sections, hints)
	}

	// Editor (same as normal view)
	sections = append(sections, a.renderEditor())

	// Status bar
	sections = append(sections, a.renderStatus())

	return strings.Join(sections, "\n")
}

package tui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/abietic/yhc/engine/session"
)

type ResumeDialog struct {
	visible       bool
	loading       bool
	err           string
	query         string
	selected      int
	sessions      []session.SessionInfo
	filtered      []session.SessionInfo
	currentID     string
	styles        Styles
	branchFilter  bool   // Ctrl+B toggle: filter to current git branch
	currentBranch string // cached current git branch name
}

func NewResumeDialog(styles Styles) *ResumeDialog { return &ResumeDialog{styles: styles} }

func (d *ResumeDialog) Show(currentID string) {
	d.visible, d.loading = true, true
	d.err, d.query, d.currentID = "", "", currentID
	d.selected, d.sessions, d.filtered = 0, nil, nil
	d.branchFilter = false
	d.currentBranch = detectGitBranch()
}

func (d *ResumeDialog) SetSessions(sessions []session.SessionInfo, err error) {
	d.loading = false
	if err != nil {
		d.err = err.Error()
		return
	}
	d.sessions = append([]session.SessionInfo(nil), sessions...)
	d.applyFilter()
}

func (d *ResumeDialog) Close() { d.visible = false }

func (d *ResumeDialog) HandleKey(msg tea.KeyMsg) (string, bool, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		d.Close()
		return "", true, nil
	}
	if d.loading {
		return "", false, nil
	}
	switch msg.String() {
	case "up", "k":
		if len(d.filtered) > 0 {
			d.selected--
			if d.selected < 0 {
				d.selected = len(d.filtered) - 1
			}
		}
	case "down", "j":
		if len(d.filtered) > 0 {
			d.selected = (d.selected + 1) % len(d.filtered)
		}
	case "pgup":
		d.move(-8)
	case "pgdown":
		d.move(8)
	case "ctrl+b":
		if d.currentBranch != "" {
			d.branchFilter = !d.branchFilter
			d.applyFilter()
		}
	case "enter":
		if d.selected >= 0 && d.selected < len(d.filtered) {
			id := d.filtered[d.selected].SessionID
			d.Close()
			return id, true, nil
		}
	case "backspace":
		if d.query != "" {
			runes := []rune(d.query)
			d.query = string(runes[:len(runes)-1])
			d.applyFilter()
		}
	default:
		if msg.Type == tea.KeyRunes && len(msg.Runes) > 0 {
			d.query += string(msg.Runes)
			d.applyFilter()
		}
	}
	return "", false, nil
}

func (d *ResumeDialog) move(delta int) {
	if len(d.filtered) == 0 {
		return
	}
	d.selected += delta
	if d.selected < 0 {
		d.selected = 0
	} else if d.selected >= len(d.filtered) {
		d.selected = len(d.filtered) - 1
	}
}

func (d *ResumeDialog) applyFilter() {
	query := strings.ToLower(strings.TrimSpace(d.query))
	d.filtered = d.filtered[:0]
	for _, info := range d.sessions {
		if info.SessionID == d.currentID {
			continue
		}
		// Branch filter: only show sessions matching current git branch
		if d.branchFilter && d.currentBranch != "" {
			if info.GitBranch != d.currentBranch {
				continue
			}
		}
		haystack := strings.ToLower(strings.Join([]string{info.SessionID, info.Summary, info.CustomTitle, info.FirstPrompt, info.GitBranch, info.CWD, info.Tag, info.BranchName, info.ParentSessionID}, " "))
		if query == "" || strings.Contains(haystack, query) {
			d.filtered = append(d.filtered, info)
		}
	}
	if len(d.filtered) == 0 {
		d.selected = 0
	} else if d.selected >= len(d.filtered) {
		d.selected = len(d.filtered) - 1
	}
}

func (d *ResumeDialog) Overlay(base string, width, height int) string {
	if !d.visible {
		return base
	}
	dialogWidth := width - 10
	if dialogWidth > 90 {
		dialogWidth = 90
	}
	if dialogWidth < 48 {
		dialogWidth = 48
	}
	maxRows := height - 12
	if maxRows > 12 {
		maxRows = 12
	}
	if maxRows < 3 {
		maxRows = 3
	}
	// Each entry may take 2 lines (summary + preview), halve visible count
	maxEntries := maxRows / 2
	if maxEntries < 3 {
		maxEntries = 3
	}
	lines := []string{d.renderDialogTitle(), d.styles.Subtle.Render("Search: ") + d.query + "█", strings.Repeat("─", dialogWidth-4)}
	if d.loading {
		lines = append(lines, "Loading saved sessions...")
	} else if d.err != "" {
		lines = append(lines, d.styles.Error.Render("Unable to list sessions: "+d.err))
	} else if len(d.filtered) == 0 {
		lines = append(lines, d.styles.Subtle.Render("No matching saved sessions."))
	} else {
		start := d.selected - maxEntries/2
		if start < 0 {
			start = 0
		}
		end := start + maxEntries
		if end > len(d.filtered) {
			end = len(d.filtered)
			start = end - maxEntries
			if start < 0 {
				start = 0
			}
		}
		for i := start; i < end; i++ {
			info := d.filtered[i]
			summary := strings.Join(strings.Fields(info.Summary), " ")
			if summary == "" {
				summary = info.SessionID
			}
			age := formatRelativeTime(info.LastModified, time.Now())
			// Branch indicator: show tree prefix for branched sessions
			branchPrefix := ""
			if info.ParentSessionID != "" {
				branchPrefix = "↳ "
				if info.BranchName != "" {
					branchPrefix = "↳ [" + info.BranchName + "] "
				}
			}
			// Git branch indicator suffix
			branchTag := ""
			if info.GitBranch != "" && !d.branchFilter {
				branchTag = " ⎇ " + info.GitBranch
			}
			available := dialogWidth - len(age) - len(branchTag) - len(branchPrefix) - 9
			if available < 12 {
				available = 12
			}
			summary = truncateRunes(summary, available)
			line := fmt.Sprintf("  %s%-*s%s  %s", branchPrefix, available, summary, d.styles.Subtle.Render(branchTag), age)
			if i == d.selected {
				line = d.styles.Selected.Render("> " + strings.TrimPrefix(line, "  "))
			}
			lines = append(lines, line)
			// Show first prompt preview as dim second line
			if info.FirstPrompt != "" {
				preview := strings.Join(strings.Fields(info.FirstPrompt), " ")
				previewAvail := available + len(branchPrefix) - 2
				if previewAvail < 12 {
					previewAvail = 12
				}
				preview = truncateRunes(preview, previewAvail)
				previewLine := "    " + d.styles.Subtle.Render(preview)
				lines = append(lines, previewLine)
			}
		}
	}
	helpText := "↑/↓ navigate  type to filter  Ctrl+B branch filter  Enter resume  Esc cancel"
	// Session detail panel: show metadata for the focused session
	if !d.loading && d.err == "" && d.selected >= 0 && d.selected < len(d.filtered) {
		lines = append(lines, strings.Repeat("─", dialogWidth-4))
		detailLines := d.renderSessionDetail(d.filtered[d.selected], dialogWidth)
		lines = append(lines, detailLines...)
	}
	lines = append(lines, strings.Repeat("─", dialogWidth-4), d.styles.DialogHelp.Render(helpText))
	dialog := d.styles.DialogBorder.Width(dialogWidth).Render(strings.Join(lines, "\n"))
	return overlayCentered(base, dialog, width, height)
}

func overlayCentered(base, overlay string, width, height int) string {
	overlayLines, baseLines := strings.Split(overlay, "\n"), strings.Split(base, "\n")
	for len(baseLines) < height {
		baseLines = append(baseLines, "")
	}
	startY := (height - len(overlayLines)) / 2
	if startY < 0 {
		startY = 0
	}
	startX := (width - lipgloss.Width(overlay)) / 2
	if startX < 0 {
		startX = 0
	}
	for i, line := range overlayLines {
		y := startY + i
		if y >= len(baseLines) {
			break
		}
		baseLines[y] = lipgloss.PlaceHorizontal(width, lipgloss.Left, strings.Repeat(" ", startX)+line)
	}
	if len(baseLines) > height {
		baseLines = baseLines[:height]
	}
	return strings.Join(baseLines, "\n")
}

func formatRelativeTime(then, now time.Time) string {
	if then.IsZero() {
		return "unknown"
	}
	delta := now.Sub(then)
	if delta < 0 {
		delta = 0
	}
	switch {
	case delta < time.Minute:
		return "just now"
	case delta < time.Hour:
		return fmt.Sprintf("%dm ago", int(delta.Minutes()))
	case delta < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(delta.Hours()))
	case delta < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(delta.Hours()/24))
	default:
		return then.Format("2006-01-02")
	}
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	if limit <= 1 {
		return "…"
	}
	return string(runes[:limit-1]) + "…"
}

// renderDialogTitle shows the title with an optional branch filter indicator.
func (d *ResumeDialog) renderDialogTitle() string {
	title := d.styles.DialogTitle.Render("Resume a session")
	if d.branchFilter && d.currentBranch != "" {
		title += "  " + d.styles.Subtle.Render("⎇ "+d.currentBranch)
	}
	return title
}

// renderSessionDetail renders a compact detail panel for the focused session.
func (d *ResumeDialog) renderSessionDetail(info session.SessionInfo, _ int) []string {
	var details []string

	// Row 1: session ID (truncated) + created time
	idStr := info.SessionID
	if len(idStr) > 12 {
		idStr = idStr[:12] + "…"
	}
	var row1Parts []string
	row1Parts = append(row1Parts, d.styles.Subtle.Render("ID: ")+idStr)
	if !info.CreatedAt.IsZero() {
		row1Parts = append(row1Parts, d.styles.Subtle.Render("Created: ")+info.CreatedAt.Format("2006-01-02 15:04"))
	}
	// Duration (if we have both created and last modified)
	if !info.CreatedAt.IsZero() && !info.LastModified.IsZero() {
		dur := info.LastModified.Sub(info.CreatedAt)
		if dur > 0 {
			row1Parts = append(row1Parts, d.styles.Subtle.Render("Duration: ")+formatDuration(dur))
		}
	}
	details = append(details, "  "+strings.Join(row1Parts, "  "))

	// Row 2: branch + CWD + tag
	var row2Parts []string
	if info.GitBranch != "" {
		row2Parts = append(row2Parts, d.styles.Subtle.Render("⎇ ")+info.GitBranch)
	}
	if info.CWD != "" {
		cwd := info.CWD
		if len(cwd) > 30 {
			cwd = "…" + cwd[len(cwd)-29:]
		}
		row2Parts = append(row2Parts, d.styles.Subtle.Render("Dir: ")+cwd)
	}
	if info.Tag != "" {
		row2Parts = append(row2Parts, d.styles.Subtle.Render("#")+info.Tag)
	}
	if len(row2Parts) > 0 {
		details = append(details, "  "+strings.Join(row2Parts, "  "))
	}

	// Row 3: file size as rough message count indicator
	if info.FileSize > 0 {
		// Rough estimate: ~500 bytes per message entry average
		msgEstimate := info.FileSize / 500
		if msgEstimate < 1 {
			msgEstimate = 1
		}
		details = append(details, "  "+d.styles.Subtle.Render(fmt.Sprintf("~%d messages  (%s)", msgEstimate, formatFileSize(info.FileSize))))
	}

	return details
}

// formatDuration formats a duration as a human-readable string.
func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return "<1m"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	hours := int(d.Hours())
	mins := int(d.Minutes()) - hours*60
	if hours < 24 {
		if mins > 0 {
			return fmt.Sprintf("%dh%dm", hours, mins)
		}
		return fmt.Sprintf("%dh", hours)
	}
	days := hours / 24
	return fmt.Sprintf("%dd%dh", days, hours-days*24)
}

// formatFileSize formats bytes into a human-readable size.
func formatFileSize(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%dB", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1fKB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.1fMB", float64(bytes)/(1024*1024))
}

// detectGitBranch returns the current git branch name, or empty string on failure.
func detectGitBranch() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "branch", "--show-current")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

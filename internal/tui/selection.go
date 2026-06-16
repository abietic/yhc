package tui

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	xansi "github.com/charmbracelet/x/ansi"
)

// Selection tracks mouse text selection state for copy-on-select.
// Implements a simplified version of the reference's selection.ts:
// tracks anchor/focus points during mouse drag, extracts text from
// rendered screen content, and copies to clipboard via OSC 52.
type Selection struct {
	anchor     *selPoint
	focus      *selPoint
	isDragging bool
}

type selPoint struct {
	col, row int
}

// HasSelection returns true if there is a non-empty selection.
func (s *Selection) HasSelection() bool {
	return s.anchor != nil && s.focus != nil && *s.anchor != *s.focus
}

// HandleMouse processes mouse events for text selection.
// Returns true if the event was consumed (caller should not process further).
// Shift+click/drag is NOT intercepted — it's passed through to the terminal
// for native text selection in terminals that support it.
func (s *Selection) HandleMouse(msg tea.MouseMsg) bool {
	// Let Shift+mouse through for native terminal selection bypass.
	if msg.Shift {
		return false
	}

	switch {
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		s.startSelection(msg.X, msg.Y)
		return false // don't consume press — let scroll position work
	case msg.Action == tea.MouseActionMotion && s.isDragging:
		s.updateSelection(msg.X, msg.Y)
		return true
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionRelease:
		if s.isDragging {
			s.finishSelection(msg.X, msg.Y)
			return true
		}
	}
	return false
}

func (s *Selection) startSelection(col, row int) {
	s.anchor = &selPoint{col: col, row: row}
	s.focus = nil
	s.isDragging = true
}

func (s *Selection) updateSelection(col, row int) {
	if s.anchor == nil {
		return
	}
	// Tremor filter: ignore first motion at same cell as anchor
	if s.focus == nil && col == s.anchor.col && row == s.anchor.row {
		return
	}
	s.focus = &selPoint{col: col, row: row}
}

func (s *Selection) finishSelection(col, row int) {
	s.isDragging = false
	if s.focus == nil {
		// No drag happened — just a click, clear selection
		s.anchor = nil
		return
	}
	s.focus = &selPoint{col: col, row: row}
}

// Clear removes the selection.
func (s *Selection) Clear() {
	s.anchor = nil
	s.focus = nil
	s.isDragging = false
}

// SelPoint represents a position in the screen buffer.
type SelPoint struct {
	Col, Row int
}

// GetBounds returns normalized selection bounds (start <= end in reading order).
func (s *Selection) GetBounds() (start, end SelPoint) {
	if s.anchor == nil || s.focus == nil {
		return SelPoint{}, SelPoint{}
	}
	a, f := *s.anchor, *s.focus
	if a.row < f.row || (a.row == f.row && a.col <= f.col) {
		return SelPoint{a.col, a.row}, SelPoint{f.col, f.row}
	}
	return SelPoint{f.col, f.row}, SelPoint{a.col, a.row}
}

// ExtractText extracts selected text from rendered screen lines.
func (s *Selection) ExtractText(screenLines []string) string {
	if !s.HasSelection() {
		return ""
	}
	start, end := s.GetBounds()

	if start.Row < 0 {
		start.Row = 0
	}
	if end.Row >= len(screenLines) {
		end.Row = len(screenLines) - 1
	}

	var result strings.Builder
	for row := start.Row; row <= end.Row; row++ {
		if row >= len(screenLines) {
			break
		}
		line := screenLines[row]
		plain := xansi.Strip(line)

		colStart := 0
		colEnd := len(plain)
		if row == start.Row {
			colStart = start.Col
		}
		if row == end.Row {
			colEnd = end.Col
		}

		if colStart < 0 {
			colStart = 0
		}
		if colEnd > len(plain) {
			colEnd = len(plain)
		}
		if colStart > colEnd {
			colStart = colEnd
		}

		extracted := plain[colStart:colEnd]
		if row > start.Row {
			result.WriteByte('\n')
		}
		result.WriteString(strings.TrimRight(extracted, " \t"))
	}
	return result.String()
}

// CopyToClipboard copies text to system clipboard via OSC 52 and native tools.
func CopyToClipboard(text string) {
	if text == "" {
		return
	}
	// OSC 52: write to system clipboard via terminal
	writeOSC52(text)
	// Native clipboard as fallback/supplement
	writeNativeClipboard(text)
}

// writeOSC52 writes text to clipboard using OSC 52 escape sequence.
// Works in most modern terminals (iTerm2, Ghostty, WezTerm, Kitty, etc).
func writeOSC52(text string) {
	encoded := base64.StdEncoding.EncodeToString([]byte(text))

	// Build sequence: ESC ] 52 ; c ; <base64> BEL
	var seq strings.Builder
	seq.WriteString("\x1b]52;c;")
	seq.WriteString(encoded)
	seq.WriteByte('\x07') // BEL terminator

	// If inside tmux, wrap with DCS passthrough
	if os.Getenv("TMUX") != "" {
		wrapped := tmuxWrapOSC52(seq.String())
		fmt.Fprint(os.Stdout, wrapped)
	} else {
		fmt.Fprint(os.Stdout, seq.String())
	}
}

// tmuxWrapOSC52 wraps an OSC 52 sequence in tmux DCS passthrough.
func tmuxWrapOSC52(osc string) string {
	// tmux DCS: ESC P tmux; <payload-with-doubled-ESC> ESC \
	escaped := strings.ReplaceAll(osc, "\x1b", "\x1b\x1b")
	return "\x1bPtmux;" + escaped + "\x1b\\"
}

// writeNativeClipboard writes to clipboard using platform-native tools.
func writeNativeClipboard(text string) {
	// Skip if over SSH (native clipboard won't work)
	if os.Getenv("SSH_CONNECTION") != "" {
		return
	}

	var cmd *exec.Cmd
	switch {
	case commandExists("pbcopy"):
		cmd = exec.Command("pbcopy")
	case commandExists("wl-copy"):
		cmd = exec.Command("wl-copy")
	case commandExists("xclip"):
		cmd = exec.Command("xclip", "-selection", "clipboard")
	case commandExists("xsel"):
		cmd = exec.Command("xsel", "--clipboard", "--input")
	default:
		return
	}

	cmd.Stdin = strings.NewReader(text)
	_ = cmd.Run()
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

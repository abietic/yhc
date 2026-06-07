package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// spinnerTickMsg triggers a spinner frame update.
type spinnerTickMsg struct{}

// spinnerFrames are the animation frames for the activity spinner.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// spinnerTick returns a Cmd that sends a tick after a short delay.
// 150ms (6.6fps) is visually smooth while halving render load vs 80ms.
func spinnerTick() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg {
		return spinnerTickMsg{}
	})
}

// spinnerFrame returns the current frame based on a counter.
func spinnerFrame(counter int) string {
	n := len(spinnerFrames)
	idx := counter % n
	if idx < 0 {
		idx += n
	}
	return spinnerFrames[idx]
}

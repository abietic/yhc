package tui

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// spinnerTickMsg triggers a spinner frame update.
type spinnerTickMsg struct{}

// spinnerFrames are the shimmer animation frames matching the reference
// (claude-code-ripe/src/components/Spinner/utils.ts — Linux variant).
var spinnerFrames = []string{"·", "✢", "*", "✶", "✻", "✽"}

// spinnerTick returns a Cmd that sends a tick after a short delay.
// 200ms matches the reference responding/tool-use shimmer speed.
func spinnerTick() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg {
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

// SpinnerMode represents the current phase of model activity.
type SpinnerMode int

const (
	SpinnerThinking   SpinnerMode = iota // Before first token
	SpinnerResponding                    // After first token, streaming
	SpinnerToolUse                       // During tool execution
)

// SpinnerState tracks contextual spinner information matching the reference
// SpinnerWithVerb component (verb text + elapsed time).
type SpinnerState struct {
	Mode          SpinnerMode
	StartTime     time.Time
	ToolName      string    // populated when Mode == SpinnerToolUse
	LastEventTime time.Time // last streaming event; zero means use StartTime
}

// stallThreshold is the duration after which spinner indicates inactivity.
const stallThreshold = 30 * time.Second

// RecordEvent updates the last event timestamp (call on each streaming delta or tool result).
func (s *SpinnerState) RecordEvent() {
	s.LastEventTime = time.Now()
}

// IsStalled returns true if no events have been received for stallThreshold.
func (s *SpinnerState) IsStalled() bool {
	ref := s.LastEventTime
	if ref.IsZero() {
		ref = s.StartTime
	}
	if ref.IsZero() {
		return false
	}
	return time.Since(ref) >= stallThreshold
}

// Text returns the contextual verb string for the current mode.
func (s *SpinnerState) Text() string {
	switch s.Mode {
	case SpinnerThinking:
		return "Thinking…"
	case SpinnerResponding:
		return "Responding…"
	case SpinnerToolUse:
		if s.ToolName != "" {
			return s.ToolName + "…"
		}
		return "Running tool…"
	}
	return "Working…"
}

// Duration returns a human-readable elapsed time string.
// Returns empty string if less than 1 second has passed.
func (s *SpinnerState) Duration() string {
	d := time.Since(s.StartTime)
	if d < time.Second {
		return ""
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

package tui

import (
	"fmt"
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// spinnerTickMsg triggers a spinner frame update.
type spinnerTickMsg struct{}

// spinnerBaseFrames are the glyph characters matching the reference
// (claude-code-ripe/src/components/Spinner/utils.ts — Linux variant).
var spinnerBaseFrames = []string{"·", "✢", "*", "✶", "✻", "✽"}

// spinnerFrames is the forward + reverse sequence (12 frames total),
// matching reference: SPINNER_FRAMES = [...chars, ...chars.reverse()]
var spinnerFrames = func() []string {
	fwd := spinnerBaseFrames
	rev := make([]string, len(fwd))
	for i, s := range fwd {
		rev[len(fwd)-1-i] = s
	}
	return append(append([]string{}, fwd...), rev...)
}()

// spinnerTick returns a Cmd that sends a tick after a short delay.
// 120ms matches the reference frame duration (SpinnerAnimationRow.tsx:131).
func spinnerTick() tea.Cmd {
	return spinnerTickAfter(120 * time.Millisecond)
}

func spinnerTickAfter(delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return spinnerTickMsg{}
	})
}

type scrollAnimTickMsg struct{}

func scrollAnimTick() tea.Cmd {
	return tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg {
		return scrollAnimTickMsg{}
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
// Spinner verb rotation lists (reference: src/constants/spinnerVerbs.ts)
var (
	thinkingVerbs   = []string{"Thinking", "Analyzing", "Reasoning", "Considering", "Evaluating"}
	respondingVerbs = []string{"Responding", "Writing", "Composing", "Crafting", "Generating"}
)

func (s *SpinnerState) Text() string {
	switch s.Mode {
	case SpinnerThinking:
		idx := int(time.Since(s.StartTime).Seconds()/6) % len(thinkingVerbs)
		return thinkingVerbs[idx] + "…"
	case SpinnerResponding:
		idx := int(time.Since(s.StartTime).Seconds()/5) % len(respondingVerbs)
		return respondingVerbs[idx] + "…"
	case SpinnerToolUse:
		if s.ToolName != "" {
			return s.ToolName + "…"
		}
		return "Running tool…"
	}
	return "Working…"
}

// StaticText returns a non-rotating activity label for reduced-motion mode.
func (s *SpinnerState) StaticText() string {
	switch s.Mode {
	case SpinnerThinking:
		return "Thinking..."
	case SpinnerResponding:
		return "Responding..."
	case SpinnerToolUse:
		if s.ToolName != "" {
			return s.ToolName + "..."
		}
		return "Running tool..."
	default:
		return "Working..."
	}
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

// ShimmerPhase returns a 0..1 sine-wave value for color interpolation.
// The period depends on mode: tool-use flashes at 1s (reference: sin(time/1000*π)),
// responding/thinking pulses at 2s.
// Thinking has a 3s delay before shimmer starts (reference: THINKING_DELAY_MS = 3000).
func (s *SpinnerState) ShimmerPhase() float64 {
	elapsed := time.Since(s.StartTime).Seconds()
	if s.Mode == SpinnerThinking && elapsed < 3.0 {
		return 0 // no shimmer for first 3s of thinking
	}
	period := 2.0
	if s.Mode == SpinnerToolUse {
		period = 1.0
	}
	return (math.Sin(elapsed*math.Pi*2/period) + 1) / 2
}

// StallIntensity returns 0..1 representing how stalled the spinner is.
// Ramps linearly from 0 to 1 over 2 seconds after stallThreshold.
// Reference: useStalledAnimation.ts — linear ramp after 3s (we use 30s threshold).
func (s *SpinnerState) StallIntensity() float64 {
	ref := s.LastEventTime
	if ref.IsZero() {
		ref = s.StartTime
	}
	if ref.IsZero() {
		return 0
	}
	since := time.Since(ref)
	if since < stallThreshold {
		return 0
	}
	extra := (since - stallThreshold).Seconds()
	if extra > 2.0 {
		return 1.0
	}
	return extra / 2.0
}

// shimmerColorHex are the two endpoint colors for the shimmer gradient.
// Base: warning/amber (#E4B35C), Peak: shimmer orange (#FFA078).
var (
	shimmerColorBase = [3]uint8{228, 179, 92}  // #E4B35C
	shimmerColorPeak = [3]uint8{255, 160, 120} // #FFA078
)

// ShimmerColor returns an interpolated lipgloss.Color between base (amber) and
// peak (shimmer orange) based on the current ShimmerPhase (0..1).
// This provides a smooth gradient instead of a binary color swap.
func (s *SpinnerState) ShimmerColor() lipgloss.Color {
	t := s.ShimmerPhase()
	r := shimmerColorBase[0] + uint8(float64(int(shimmerColorPeak[0])-int(shimmerColorBase[0]))*t)
	g := shimmerColorBase[1] + uint8(float64(int(shimmerColorPeak[1])-int(shimmerColorBase[1]))*t)
	b := shimmerColorBase[2] + uint8(float64(int(shimmerColorPeak[2])-int(shimmerColorBase[2]))*t)
	return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", r, g, b))
}

// computeGlimmerIndex computes which character position the glimmer highlight
// is at for the given tick and message width.
// Mirrors src/bridge/bridgeStatusUtil.ts computeGlimmerIndex.
// The glimmer sweeps from right to left across the text and wraps.
func computeGlimmerIndex(tick, messageWidth int) int {
	cycleLength := messageWidth + 20
	if cycleLength <= 0 {
		return -1
	}
	return messageWidth + 10 - (tick % cycleLength)
}

// ShimmerSegments holds the three segments of text split by the glimmer position.
type ShimmerSegments struct {
	Before  string
	Shimmer string
	After   string
}

// ComputeShimmerSegments splits text into before/shimmer/after segments
// based on a glimmer index. The shimmer is a 3-character-wide highlight.
// Mirrors src/bridge/bridgeStatusUtil.ts computeShimmerSegments.
func ComputeShimmerSegments(text string, glimmerIndex int) ShimmerSegments {
	runes := []rune(text)
	messageWidth := len(runes)
	shimmerStart := glimmerIndex - 1
	shimmerEnd := glimmerIndex + 1

	// When shimmer is offscreen, return all text as "before"
	if shimmerStart >= messageWidth || shimmerEnd < 0 {
		return ShimmerSegments{Before: text}
	}

	clampedStart := shimmerStart
	if clampedStart < 0 {
		clampedStart = 0
	}

	var before, shimmer, after []rune
	for i, r := range runes {
		if i < clampedStart {
			before = append(before, r)
		} else if i > shimmerEnd {
			after = append(after, r)
		} else {
			shimmer = append(shimmer, r)
		}
	}

	return ShimmerSegments{
		Before:  string(before),
		Shimmer: string(shimmer),
		After:   string(after),
	}
}

// RenderShimmerText renders text with a per-character glimmer highlight.
// The glimmer position is determined by the tick counter.
// messageColor is the base color, shimmerColor is the highlight.
func RenderShimmerText(text string, tick int, messageColor, shimmerColor lipgloss.Color) string {
	runes := []rune(text)
	glimmerIdx := computeGlimmerIndex(tick, len(runes))
	segments := ComputeShimmerSegments(text, glimmerIdx)

	baseStyle := lipgloss.NewStyle().Foreground(messageColor)
	highlightStyle := lipgloss.NewStyle().Foreground(shimmerColor)

	result := ""
	if segments.Before != "" {
		result += baseStyle.Render(segments.Before)
	}
	if segments.Shimmer != "" {
		result += highlightStyle.Render(segments.Shimmer)
	}
	if segments.After != "" {
		result += baseStyle.Render(segments.After)
	}
	return result
}

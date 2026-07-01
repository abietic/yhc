package tui

import (
	"strings"

	"github.com/rivo/uniseg"
)

// layout calculates the vertical split of the terminal into regions.
type layout struct {
	headerHeight  int // 1 for condensed logo line
	chatHeight    int
	editorHeight  int // includes border (top+bottom = +2)
	hintHeight    int // command hints below the editor
	spinnerHeight int // 1 when spinner is visible, 0 otherwise
	statusHeight  int
	width         int
}

const (
	headerLines = 0 // no header; info shown in status bar
	statusLines = 1 // compact single-line footer
	editorMin   = 3 // 1 content + 2 border

	// Minimum terminal dimensions below which the "window too small" screen is shown.
	minTermWidth  = 40
	minTermHeight = 12
)

func calculateLayout(totalWidth, totalHeight, editorContentLines, hintLines int, spinnerVisible, editorVisible bool) layout {
	// Guard: clamp minimum terminal dimensions to prevent layout breakage.
	if totalWidth < 30 {
		totalWidth = 30
	}
	if totalHeight < 10 {
		totalHeight = 10
	}

	// Editor height = content + 2 (for top/bottom border).
	// Dynamic: grows with content, capped at a window-proportional maximum.
	//   - Small terminals (< 30 rows): max 1/3 of height
	//   - Medium terminals (30-50 rows): max 40% of height, up to 12 lines
	//   - Large terminals (> 50 rows): max 40% of height, up to 16 lines
	maxEditor := totalHeight * 2 / 5
	switch {
	case totalHeight < 30:
		if maxEditor > totalHeight/3 {
			maxEditor = totalHeight / 3
		}
	case totalHeight <= 50:
		if maxEditor > 12 {
			maxEditor = 12
		}
	default:
		if maxEditor > 16 {
			maxEditor = 16
		}
	}
	if maxEditor < editorMin {
		maxEditor = editorMin
	}

	var editorH int
	if editorVisible {
		editorH = editorContentLines + 2
		if editorH < editorMin {
			editorH = editorMin
		}
		if editorH > maxEditor {
			editorH = maxEditor
		}
	}

	spinnerH := 0
	if spinnerVisible {
		spinnerH = 1
	}

	fixed := headerLines + statusLines + editorH + hintLines + spinnerH
	chatH := totalHeight - fixed
	if chatH < 3 {
		chatH = 3
	}

	return layout{
		headerHeight:  headerLines,
		chatHeight:    chatH,
		editorHeight:  editorH,
		hintHeight:    hintLines,
		spinnerHeight: spinnerH,
		statusHeight:  statusLines,
		width:         totalWidth,
	}
}

// countVisualLines returns the number of visual lines the text will
// occupy when word-wrapped at the given width, matching the textarea's
// internal wrapping algorithm (which uses uniseg.StringWidth for grapheme
// cluster widths and wraps at word boundaries).
func countVisualLines(text string, width int) int {
	if width <= 0 {
		width = 80
	}
	if text == "" {
		return 1
	}
	total := 0
	for _, line := range strings.Split(text, "\n") {
		total += countWrappedLines(line, width)
	}
	if total == 0 {
		total = 1
	}
	return total
}

// countWrappedLines counts display lines for a single logical line when
// word-wrapped at the given width. Uses uniseg.StringWidth to match the
// textarea component's grapheme-aware width calculations.
func countWrappedLines(line string, width int) int {
	if line == "" {
		return 1
	}
	lineWidth := uniseg.StringWidth(line)
	if lineWidth <= width {
		return 1
	}
	// Word-wrap simulation: walk runes, accumulate width, break at boundaries
	lines := 1
	currentWidth := 0
	wordWidth := 0
	inWord := false

	for _, r := range line {
		rw := uniseg.StringWidth(string(r))
		isSpace := r == ' ' || r == '\t'

		if isSpace {
			if inWord {
				// End of word: commit word to current line
				if currentWidth+wordWidth > width && currentWidth > 0 {
					lines++
					currentWidth = wordWidth
				} else {
					currentWidth += wordWidth
				}
				wordWidth = 0
				inWord = false
			}
			currentWidth += rw
			if currentWidth > width {
				lines++
				currentWidth = rw
			}
		} else {
			inWord = true
			wordWidth += rw
			// If a single word exceeds width, force-break it
			if wordWidth > width {
				if currentWidth > 0 {
					lines++
				}
				// Break the overlong word at width boundary
				lines += (wordWidth - 1) / width
				currentWidth = wordWidth % width
				if currentWidth == 0 {
					currentWidth = width
				}
				wordWidth = 0
				inWord = false
			}
		}
	}
	// Flush remaining word
	if wordWidth > 0 {
		if currentWidth+wordWidth > width && currentWidth > 0 {
			lines++
		}
	}
	return lines
}

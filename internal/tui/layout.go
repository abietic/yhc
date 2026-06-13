package tui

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
	headerLines = 3 // CondensedLogo: 3-line header with mascot icon
	statusLines = 1 // compact single-line footer
	editorMin   = 3 // 1 content + 2 border
	editorMax   = 10

	// Minimum terminal dimensions below which the "window too small" screen is shown.
	minTermWidth  = 40
	minTermHeight = 12
)

func calculateLayout(totalWidth, totalHeight, editorContentLines, hintLines int, spinnerVisible bool) layout {
	// Guard: clamp minimum terminal dimensions to prevent layout breakage.
	if totalWidth < 30 {
		totalWidth = 30
	}
	if totalHeight < 10 {
		totalHeight = 10
	}

	// Editor height = content + 2 (for top/bottom border)
	// Cap at 50% of terminal height (reference: bottom area never exceeds half).
	editorCap := totalHeight / 2
	if editorCap < editorMin {
		editorCap = editorMin
	}
	if editorCap > editorMax {
		editorCap = editorMax
	}

	editorH := editorContentLines + 2
	if editorH < editorMin {
		editorH = editorMin
	}
	if editorH > editorCap {
		editorH = editorCap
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

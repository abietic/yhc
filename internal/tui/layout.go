package tui

// layout calculates the vertical split of the terminal into regions.
type layout struct {
	headerHeight int
	chatHeight   int
	editorHeight int
	statusHeight int
	width        int
}

const (
	headerLines = 2 // model name + separator
	statusLines = 1 // help text
	editorMin   = 3
	editorMax   = 10
)

func calculateLayout(totalWidth, totalHeight, editorContentLines int) layout {
	editorH := editorContentLines + 2 // +2 for border top/bottom
	if editorH < editorMin {
		editorH = editorMin
	}
	if editorH > editorMax {
		editorH = editorMax
	}

	fixed := headerLines + statusLines + editorH
	chatH := totalHeight - fixed
	if chatH < 3 {
		chatH = 3
	}

	return layout{
		headerHeight: headerLines,
		chatHeight:   chatH,
		editorHeight: editorH,
		statusHeight: statusLines,
		width:        totalWidth,
	}
}

package tui

// layout calculates the vertical split of the terminal into regions.
type layout struct {
	headerHeight int
	chatHeight   int
	editorHeight int
	hintHeight   int // command hints below the editor
	statusHeight int
	width        int
}

const (
	headerLines = 2 // model name + separator
	statusLines = 2 // help/mode footer
	editorMin   = 3
	editorMax   = 10
)

func calculateLayout(totalWidth, totalHeight, editorContentLines, hintLines int) layout {
	editorH := editorContentLines + 2 // +2 for border top/bottom
	if editorH < editorMin {
		editorH = editorMin
	}
	if editorH > editorMax {
		editorH = editorMax
	}

	fixed := headerLines + statusLines + editorH + hintLines
	chatH := totalHeight - fixed
	if chatH < 3 {
		chatH = 3
	}

	return layout{
		headerHeight: headerLines,
		chatHeight:   chatH,
		editorHeight: editorH,
		hintHeight:   hintLines,
		statusHeight: statusLines,
		width:        totalWidth,
	}
}

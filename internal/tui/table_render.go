package tui

import (
	"fmt"
	"strings"

	xansi "github.com/charmbracelet/x/ansi"
)

const (
	tableMinColWidth = 3
	tableMaxRowLines = 4
	tableSafeMargin  = 4
)

type tableCell struct {
	raw   string // original markdown cell content (trimmed)
	width int    // visual width of raw content
}

type parsedTable struct {
	headers []tableCell
	aligns  []string // "left", "center", "right" per column
	rows    [][]tableCell
}

// renderTable renders a parsed markdown table with content-proportional column
// widths, multi-line cell wrapping, and a vertical fallback for narrow terminals.
// Mirrors MarkdownTable.tsx from the reference implementation.
func renderTable(tbl *parsedTable, termWidth int) string {
	numCols := len(tbl.headers)
	if numCols == 0 {
		return ""
	}

	// Step 1: Calculate min (longest word) and ideal (full content) widths per column.
	minWidths := make([]int, numCols)
	idealWidths := make([]int, numCols)
	for col := 0; col < numCols; col++ {
		minWidths[col] = cellMinWidth(tbl.headers[col].raw)
		idealWidths[col] = maxInt(xansi.StringWidth(tbl.headers[col].raw), tableMinColWidth)
		for _, row := range tbl.rows {
			if col < len(row) {
				minWidths[col] = maxInt(minWidths[col], cellMinWidth(row[col].raw))
				idealWidths[col] = maxInt(idealWidths[col], maxInt(xansi.StringWidth(row[col].raw), tableMinColWidth))
			}
		}
	}

	// Step 2: Available width after borders and margin.
	// Border: │ content │ content │ = 1 + (2 padding + 1 border) per column
	borderOverhead := 1 + numCols*3
	availableWidth := maxInt(termWidth-borderOverhead-tableSafeMargin, numCols*tableMinColWidth)

	// Step 3: Distribute widths.
	totalMin := sumInts(minWidths)
	totalIdeal := sumInts(idealWidths)
	needsHardWrap := false
	var colWidths []int

	switch {
	case totalIdeal <= availableWidth:
		colWidths = idealWidths
	case totalMin <= availableWidth:
		extra := availableWidth - totalMin
		overflows := make([]int, numCols)
		totalOverflow := 0
		for i := range overflows {
			overflows[i] = idealWidths[i] - minWidths[i]
			totalOverflow += overflows[i]
		}
		colWidths = make([]int, numCols)
		for i := range colWidths {
			bonus := 0
			if totalOverflow > 0 {
				bonus = overflows[i] * extra / totalOverflow
			}
			colWidths[i] = minWidths[i] + bonus
		}
	default:
		needsHardWrap = true
		scaleFactor := float64(availableWidth) / float64(totalMin)
		colWidths = make([]int, numCols)
		for i := range colWidths {
			colWidths[i] = maxInt(int(float64(minWidths[i])*scaleFactor), tableMinColWidth)
		}
	}

	// Step 4: Check if vertical format is needed.
	maxLines := calcMaxRowLines(tbl, colWidths, needsHardWrap)
	if maxLines > tableMaxRowLines {
		return renderVerticalTable(tbl, termWidth)
	}

	// Step 5: Render horizontal table.
	var lines []string
	lines = append(lines, renderBorder(colWidths, "top"))
	lines = append(lines, renderRow(tbl.headers, colWidths, tbl.aligns, needsHardWrap, true)...)
	lines = append(lines, renderBorder(colWidths, "middle"))
	for i, row := range tbl.rows {
		lines = append(lines, renderRow(row, colWidths, tbl.aligns, needsHardWrap, false)...)
		if i < len(tbl.rows)-1 {
			lines = append(lines, renderBorder(colWidths, "middle"))
		}
	}
	lines = append(lines, renderBorder(colWidths, "bottom"))

	// Safety: if any line exceeds terminal width, fall back to vertical.
	for _, line := range lines {
		if xansi.StringWidth(line) > termWidth-tableSafeMargin {
			return renderVerticalTable(tbl, termWidth)
		}
	}

	return strings.Join(lines, "\n")
}

// renderRow renders a single table row, handling multi-line cell wrapping.
func renderRow(cells []tableCell, colWidths []int, aligns []string, hardWrap, isHeader bool) []string {
	numCols := len(colWidths)
	cellLines := make([][]string, numCols)
	maxHeight := 1

	for col := 0; col < numCols; col++ {
		content := ""
		if col < len(cells) {
			content = cells[col].raw
		}
		wrapped := wrapCell(content, colWidths[col], hardWrap)
		cellLines[col] = wrapped
		if len(wrapped) > maxHeight {
			maxHeight = len(wrapped)
		}
	}

	var result []string
	for lineIdx := 0; lineIdx < maxHeight; lineIdx++ {
		var sb strings.Builder
		sb.WriteByte('\xe2') // │ = U+2502 (3 bytes)
		sb.WriteByte('\x94')
		sb.WriteByte('\x82')
		for col := 0; col < numCols; col++ {
			text := ""
			if lineIdx < len(cellLines[col]) {
				text = cellLines[col][lineIdx]
			}
			w := colWidths[col]
			align := "left"
			if col < len(aligns) {
				align = aligns[col]
			}
			if isHeader {
				align = "center"
			}
			sb.WriteByte(' ')
			sb.WriteString(padAlignedCell(text, w, align))
			sb.WriteString(" │")
		}
		result = append(result, sb.String())
	}
	return result
}

// renderBorder renders a horizontal table border.
func renderBorder(colWidths []int, position string) string {
	var left, mid, cross, right string
	switch position {
	case "top":
		left, mid, cross, right = "┌", "─", "┬", "┐"
	case "middle":
		left, mid, cross, right = "├", "─", "┼", "┤"
	case "bottom":
		left, mid, cross, right = "└", "─", "┴", "┘"
	}
	var sb strings.Builder
	sb.WriteString(left)
	for i, w := range colWidths {
		sb.WriteString(strings.Repeat(mid, w+2))
		if i < len(colWidths)-1 {
			sb.WriteString(cross)
		} else {
			sb.WriteString(right)
		}
	}
	return sb.String()
}

// renderVerticalTable renders a table in key-value format for narrow terminals.
func renderVerticalTable(tbl *parsedTable, termWidth int) string {
	var lines []string
	headers := make([]string, len(tbl.headers))
	for i, h := range tbl.headers {
		headers[i] = h.raw
	}

	sepWidth := minInt(termWidth-1, 40)
	separator := strings.Repeat("─", sepWidth)

	for ri, row := range tbl.rows {
		if ri > 0 {
			lines = append(lines, separator)
		}
		for ci, cell := range row {
			label := ""
			if ci < len(headers) {
				label = headers[ci]
			}
			if label == "" {
				label = "Column"
			}
			value := strings.TrimSpace(cell.raw)
			value = strings.ReplaceAll(value, "\n", " ")

			labelW := xansi.StringWidth(label) + 2 // "Label: "
			contentWidth := termWidth - labelW
			if contentWidth < 10 {
				contentWidth = 10
			}

			wrapped := wrapCell(value, contentWidth, true)
			if len(wrapped) == 0 {
				wrapped = []string{""}
			}
			lines = append(lines, "\x1b[1m"+label+":\x1b[22m "+wrapped[0])
			for li := 1; li < len(wrapped); li++ {
				lines = append(lines, "  "+wrapped[li])
			}
		}
	}
	return strings.Join(lines, "\n")
}

// wrapCell wraps text to fit within width, returning lines.
func wrapCell(text string, width int, hardWrap bool) []string {
	if width <= 0 {
		return []string{text}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return []string{""}
	}

	if xansi.StringWidth(text) <= width {
		return []string{text}
	}

	var wrapped string
	if hardWrap {
		wrapped = xansi.Wrap(text, width, "")
	} else {
		wrapped = xansi.Wordwrap(text, width, "")
	}

	lines := strings.Split(wrapped, "\n")
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// padAlignedCell pads text to the given width with the specified alignment.
func padAlignedCell(text string, width int, align string) string {
	textW := xansi.StringWidth(text)
	if textW >= width {
		return text
	}
	padding := width - textW
	switch align {
	case "center":
		left := padding / 2
		right := padding - left
		return strings.Repeat(" ", left) + text + strings.Repeat(" ", right)
	case "right":
		return strings.Repeat(" ", padding) + text
	default: // left
		return text + strings.Repeat(" ", padding)
	}
}

// cellMinWidth returns the minimum width needed for a cell (longest word).
func cellMinWidth(text string) int {
	words := strings.Fields(text)
	if len(words) == 0 {
		return tableMinColWidth
	}
	max := tableMinColWidth
	for _, w := range words {
		ww := xansi.StringWidth(w)
		if ww > max {
			max = ww
		}
	}
	return max
}

// calcMaxRowLines calculates the maximum number of lines any row would need.
func calcMaxRowLines(tbl *parsedTable, colWidths []int, hardWrap bool) int {
	maxLines := 1
	for col, h := range tbl.headers {
		if col < len(colWidths) {
			lines := wrapCell(h.raw, colWidths[col], hardWrap)
			if len(lines) > maxLines {
				maxLines = len(lines)
			}
		}
	}
	for _, row := range tbl.rows {
		for col, cell := range row {
			if col < len(colWidths) {
				lines := wrapCell(cell.raw, colWidths[col], hardWrap)
				if len(lines) > maxLines {
					maxLines = len(lines)
				}
			}
		}
	}
	return maxLines
}

// --- Markdown table parsing ---

// parseMarkdownTable parses a markdown table block (lines) into a parsedTable.
// Returns nil if the lines don't form a valid table.
func parseMarkdownTable(block string) *parsedTable {
	lines := strings.Split(strings.TrimSpace(block), "\n")
	if len(lines) < 2 {
		return nil
	}

	// Parse header row
	headers := parseTableRow(lines[0])
	if len(headers) == 0 {
		return nil
	}

	// Parse separator row (must be line[1])
	aligns := parseSeparatorRow(lines[1])
	if len(aligns) == 0 {
		return nil
	}

	// Parse data rows
	var rows [][]tableCell
	for i := 2; i < len(lines); i++ {
		row := parseTableRow(lines[i])
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}

	return &parsedTable{
		headers: headers,
		aligns:  aligns,
		rows:    rows,
	}
}

// parseTableRow splits a markdown table row into cells.
func parseTableRow(line string) []tableCell {
	line = strings.TrimSpace(line)
	if !strings.Contains(line, "|") {
		return nil
	}
	// Strip leading/trailing pipes
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")

	parts := strings.Split(line, "|")
	cells := make([]tableCell, len(parts))
	for i, p := range parts {
		raw := strings.TrimSpace(p)
		cells[i] = tableCell{
			raw:   raw,
			width: xansi.StringWidth(raw),
		}
	}
	return cells
}

// parseSeparatorRow validates and parses a table separator row (e.g., |---|:---:|---:|).
// Returns alignment strings or nil if not a valid separator.
func parseSeparatorRow(line string) []string {
	line = strings.TrimSpace(line)
	if !strings.Contains(line, "-") {
		return nil
	}
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")

	parts := strings.Split(line, "|")
	aligns := make([]string, len(parts))
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if len(p) == 0 {
			return nil
		}
		// Must be dashes with optional colons
		leftColon := strings.HasPrefix(p, ":")
		rightColon := strings.HasSuffix(p, ":")
		inner := strings.Trim(p, ":-")
		if inner != "" && strings.TrimLeft(inner, " ") != "" {
			return nil
		}
		switch {
		case leftColon && rightColon:
			aligns[i] = "center"
		case rightColon:
			aligns[i] = "right"
		default:
			aligns[i] = "left"
		}
	}
	return aligns
}

func isTableHeaderLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.Contains(trimmed, "|") && !strings.HasPrefix(trimmed, "```")
}

func isTableSeparator(line string) bool {
	return parseSeparatorRow(line) != nil
}

func isTableDataLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	return strings.Contains(trimmed, "|")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func sumInts(s []int) int {
	total := 0
	for _, v := range s {
		total += v
	}
	return total
}

const tablePlaceholderPrefix = "<!-- EINO_TABLE_"

// stripTables extracts markdown table blocks from content, replaces them with
// unique placeholders, and returns the modified content plus a map of
// placeholder → original table block. This allows glamour to skip tables
// so they can be rendered with the custom table renderer.
func stripTables(content string) (string, map[string]string) {
	lines := strings.Split(content, "\n")
	tables := make(map[string]string)
	var result []string
	tableIdx := 0
	i := 0

	for i < len(lines) {
		if isTableHeaderLine(lines[i]) && i+1 < len(lines) && isTableSeparator(lines[i+1]) {
			start := i
			i += 2
			for i < len(lines) && isTableDataLine(lines[i]) {
				i++
			}
			block := strings.Join(lines[start:i], "\n")
			placeholder := fmt.Sprintf("%s%d -->", tablePlaceholderPrefix, tableIdx)
			tables[placeholder] = block
			result = append(result, placeholder)
			tableIdx++
		} else {
			result = append(result, lines[i])
			i++
		}
	}

	if len(tables) == 0 {
		return content, nil
	}
	return strings.Join(result, "\n"), tables
}

// spliceTables replaces table placeholders in rendered output with
// custom-rendered tables. The placeholders survive glamour rendering as
// HTML comments (glamour passes them through as-is or strips them — we
// search for partial matches to handle both cases).
func spliceTables(rendered string, tables map[string]string, width int) string {
	if len(tables) == 0 {
		return rendered
	}
	for placeholder, block := range tables {
		tbl := parseMarkdownTable(block)
		var replacement string
		if tbl != nil {
			replacement = renderTable(tbl, width)
		} else {
			replacement = block
		}
		// Glamour may render the placeholder on its own line or strip it.
		// Try exact placeholder first; if not found, try the marker text
		// without HTML comment delimiters.
		before := rendered
		rendered = strings.Replace(rendered, placeholder, replacement, 1)
		if rendered == before {
			marker := fmt.Sprintf("EINO_TABLE_%d", extractTableIdx(placeholder))
			rendered = strings.Replace(rendered, marker, replacement, 1)
		}
	}
	return rendered
}

func extractTableIdx(placeholder string) int {
	// placeholder format: "<!-- EINO_TABLE_N -->"
	var idx int
	_, _ = fmt.Sscanf(placeholder, tablePlaceholderPrefix+"%d", &idx)
	return idx
}

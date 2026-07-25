package tui

import (
	"fmt"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	xansi "github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	gast "github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	gtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	tableMinColWidth = 3
	tableMaxRowLines = 4
	tableSafeMargin  = 4
)

type tableCell struct {
	raw  string // plain semantic compatibility projection
	runs []tableRun
}

// tableRun is a terminal-independent semantic inline fragment.
type tableRun struct {
	text                       string
	bold, italic, code, strike bool
	image                      bool
	linkURL                    string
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
	return renderTableWithTheme(tbl, termWidth, markdownThemeForName(ThemePolarNight))
}

func renderTableWithTheme(tbl *parsedTable, termWidth int, theme markdownTheme) string {
	return renderTableWithThemeAndProfile(tbl, termWidth, theme, defaultWidthProfile())
}

func renderTableWithProfile(tbl *parsedTable, termWidth int, profile widthProfile) string {
	return renderTableWithThemeAndProfile(tbl, termWidth, markdownThemeForName(ThemePolarNight), profile)
}

func renderTableWithThemeAndProfile(tbl *parsedTable, termWidth int, theme markdownTheme, profile widthProfile) string {
	numCols := len(tbl.headers)
	if numCols == 0 {
		return ""
	}

	// Step 1: Calculate min (longest word) and ideal (full content) widths per column.
	minWidths := make([]int, numCols)
	idealWidths := make([]int, numCols)
	for col := 0; col < numCols; col++ {
		header := tbl.headers[col].raw
		minWidths[col] = cellMinWidthWithProfile(header, profile)
		idealWidths[col] = maxInt(profile.width(header), tableMinColWidth)
		for _, row := range tbl.rows {
			if col < len(row) {
				text := row[col].raw
				minWidths[col] = maxInt(minWidths[col], cellMinWidthWithProfile(text, profile))
				idealWidths[col] = maxInt(idealWidths[col], maxInt(profile.width(text), tableMinColWidth))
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
	maxLines := calcMaxRowLines(tbl, colWidths, needsHardWrap, theme, profile)
	if maxLines > tableMaxRowLines {
		return renderVerticalTable(tbl, termWidth, theme, profile)
	}

	// Step 5: Render horizontal table.
	var lines []string
	lines = append(lines, renderBorder(colWidths, "top"))
	lines = append(lines, renderRow(tbl.headers, colWidths, tbl.aligns, needsHardWrap, true, theme, profile)...)
	lines = append(lines, renderBorder(colWidths, "middle"))
	for i, row := range tbl.rows {
		lines = append(lines, renderRow(row, colWidths, tbl.aligns, needsHardWrap, false, theme, profile)...)
		if i < len(tbl.rows)-1 {
			lines = append(lines, renderBorder(colWidths, "middle"))
		}
	}
	lines = append(lines, renderBorder(colWidths, "bottom"))

	// Safety: if any line exceeds terminal width, fall back to vertical.
	for _, line := range lines {
		if profile.width(line) > termWidth-tableSafeMargin {
			return renderVerticalTable(tbl, termWidth, theme, profile)
		}
	}

	return strings.Join(lines, "\n")
}

// renderRow renders a single table row, handling multi-line cell wrapping.
func renderRow(cells []tableCell, colWidths []int, aligns []string, hardWrap, isHeader bool, theme markdownTheme, profile widthProfile) []string {
	numCols := len(colWidths)
	cellLines := make([][]string, numCols)
	maxHeight := 1

	for col := 0; col < numCols; col++ {
		content := ""
		if col < len(cells) {
			content = renderTableCell(cells[col], theme)
		}
		wrapped := wrapCell(content, colWidths[col], hardWrap, profile)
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
			sb.WriteString(padAlignedCell(text, w, align, profile))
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
func renderVerticalTable(tbl *parsedTable, termWidth int, theme markdownTheme, profile widthProfile) string {
	var lines []string
	headers := make([]string, len(tbl.headers))
	for i, h := range tbl.headers {
		headers[i] = renderTableCell(h, theme)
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
			value := strings.TrimSpace(renderTableCell(cell, theme))
			value = strings.ReplaceAll(value, "\n", " ")

			labelW := profile.width(label) + 2 // "Label: "
			contentWidth := termWidth - labelW
			if contentWidth < 10 {
				contentWidth = 10
			}

			wrapped := wrapCell(value, contentWidth, true, profile)
			if len(wrapped) == 0 {
				wrapped = []string{""}
			}
			lines = append(lines, "\x1b[1m"+label+":\x1b[0m "+wrapped[0])
			for li := 1; li < len(wrapped); li++ {
				lines = append(lines, "  "+wrapped[li])
			}
		}
	}
	return strings.Join(lines, "\n")
}

// wrapCell wraps text to fit within width, returning lines.
func wrapCell(text string, width int, hardWrap bool, profile widthProfile) []string {
	if width <= 0 {
		return []string{text}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return []string{""}
	}

	return profile.wrap(text, width, hardWrap)
}

// padAlignedCell pads text to the given width with the specified alignment.
func padAlignedCell(text string, width int, align string, profile widthProfile) string {
	textW := profile.width(text)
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
	return cellMinWidthWithProfile(text, defaultWidthProfile())
}

func cellMinWidthWithProfile(text string, profile widthProfile) int {
	words := strings.Fields(text)
	if len(words) == 0 {
		return tableMinColWidth
	}
	max := tableMinColWidth
	for _, w := range words {
		ww := profile.width(w)
		if ww > max {
			max = ww
		}
	}
	return max
}

// calcMaxRowLines calculates the maximum number of lines any row would need.
func calcMaxRowLines(tbl *parsedTable, colWidths []int, hardWrap bool, theme markdownTheme, profile widthProfile) int {
	maxLines := 1
	for col, h := range tbl.headers {
		if col < len(colWidths) {
			lines := wrapCell(renderTableCell(h, theme), colWidths[col], hardWrap, profile)
			if len(lines) > maxLines {
				maxLines = len(lines)
			}
		}
	}
	for _, row := range tbl.rows {
		for col, cell := range row {
			if col < len(colWidths) {
				lines := wrapCell(renderTableCell(cell, theme), colWidths[col], hardWrap, profile)
				if len(lines) > maxLines {
					maxLines = len(lines)
				}
			}
		}
	}
	return maxLines
}

// parseMarkdownTable retains the direct-test helper while Goldmark owns the
// grammar. Production parses the complete prepared source exactly once.
func parseMarkdownTable(block string) *parsedTable {
	_, tables := stripTables(block)
	for _, table := range tables {
		return table
	}
	return nil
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

const tablePlaceholderPrefix = "EINO_TABLE_PLACEHOLDER_"

type tableSourceRange struct {
	start, end int
	table      *parsedTable
}

// stripTables uses Goldmark's GFM AST as the sole table grammar owner. The
// parse view only masks code-span pipes to work around Goldmark v1.7.13's
// table extension bug; it preserves every byte offset used for extraction.
func stripTables(content string) (string, map[string]*parsedTable) {
	parseView := tableParseView(content)
	streamingMarkdownParserMu.Lock()
	doc := streamingMarkdownParser.Parser().Parse(gtext.NewReader(parseView))
	streamingMarkdownParserMu.Unlock()

	ranges := make([]tableSourceRange, 0)
	for node := doc.FirstChild(); node != nil; node = node.NextSibling() {
		table, ok := node.(*extast.Table)
		if !ok {
			continue
		}
		parsed, start, end, ok := semanticTableFromAST(table, []byte(content))
		if !ok {
			return content, nil
		}
		ranges = append(ranges, tableSourceRange{start: start, end: end, table: parsed})
	}
	if len(ranges) == 0 || !validTableRanges(ranges, len(content)) {
		return content, nil
	}

	tables := make(map[string]*parsedTable, len(ranges))
	var out strings.Builder
	last := 0
	placeholderIndex := 0
	for _, r := range ranges {
		out.WriteString(content[last:r.start])
		var placeholder string
		for {
			placeholder = fmt.Sprintf("%s%d", tablePlaceholderPrefix, placeholderIndex)
			placeholderIndex++
			if !strings.Contains(content, placeholder) {
				break
			}
		}
		out.WriteString(placeholder)
		if r.end > r.start && content[r.end-1] == '\n' {
			// Keep the table's terminating line break so the placeholder remains
			// a block and surrounding prose retains its original separation.
			out.WriteByte('\n')
		}
		tables[placeholder] = r.table
		last = r.end
	}
	out.WriteString(content[last:])
	return out.String(), tables
}

// spliceTables replaces table placeholders in rendered output with
// custom-rendered tables. Glamour renders the placeholder as a styled
// paragraph with ANSI codes; we use ANSI-stripped comparison to find it.
func spliceTables(rendered string, tables map[string]*parsedTable, width int, themes ...markdownTheme) string {
	if len(tables) == 0 {
		return rendered
	}
	theme := markdownThemeForName(ThemePolarNight)
	if len(themes) > 0 {
		theme = themes[0]
	}
	for placeholder, tbl := range tables {
		replacement := renderTableWithTheme(tbl, width, theme)
		lines := strings.Split(rendered, "\n")
		for li, line := range lines {
			plain := strings.TrimSpace(xansi.Strip(line))
			if plain == placeholder {
				lines[li] = replacement
				break
			}
		}
		rendered = strings.Join(lines, "\n")
	}
	return rendered
}

func semanticTableFromAST(table *extast.Table, source []byte) (*parsedTable, int, int, bool) {
	parsed := &parsedTable{}
	min, max := len(source), -1
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		cells, ok := semanticTableRow(row, source, &min, &max)
		if !ok {
			return nil, 0, 0, false
		}
		switch row.(type) {
		case *extast.TableHeader:
			parsed.headers = cells
		case *extast.TableRow:
			parsed.rows = append(parsed.rows, cells)
		}
	}
	if len(parsed.headers) == 0 || min > max {
		return nil, 0, 0, false
	}
	for _, alignment := range table.Alignments {
		parsed.aligns = append(parsed.aligns, alignment.String())
	}
	start := lineStart(source, min)
	end := lineEnd(source, max)
	if len(parsed.rows) == 0 { // Cells omit the delimiter; include it explicitly.
		end = lineEnd(source, end)
	}
	return parsed, start, end, start < end && end <= len(source)
}

func semanticTableRow(row gast.Node, source []byte, min, max *int) ([]tableCell, bool) {
	cells := make([]tableCell, 0, row.ChildCount())
	for node := row.FirstChild(); node != nil; node = node.NextSibling() {
		cellNode, ok := node.(*extast.TableCell)
		if !ok {
			return nil, false
		}
		for i := 0; i < cellNode.Lines().Len(); i++ {
			segment := cellNode.Lines().At(i)
			if segment.Start < *min {
				*min = segment.Start
			}
			if segment.Stop > *max {
				*max = segment.Stop
			}
		}
		cells = append(cells, semanticTableCell(cellNode, source))
	}
	return cells, true
}

func semanticTableCell(node gast.Node, source []byte) tableCell {
	runs := semanticRuns(node, source, tableRun{})
	var plain strings.Builder
	for _, run := range runs {
		plain.WriteString(run.text)
	}
	return tableCell{raw: strings.TrimSpace(plain.String()), runs: runs}
}

func semanticRuns(node gast.Node, source []byte, state tableRun) []tableRun {
	var out []tableRun
	var visit func(gast.Node, tableRun)
	visit = func(current gast.Node, style tableRun) {
		switch n := current.(type) {
		case *gast.Text:
			text := string(n.Value(source))
			if !n.IsRaw() {
				text = string(util.UnescapePunctuations([]byte(text)))
			}
			appendTableRun(&out, style, html.UnescapeString(text))
			return
		case *gast.String:
			text := string(n.Value)
			if !n.IsRaw() {
				text = string(util.UnescapePunctuations([]byte(text)))
			}
			appendTableRun(&out, style, html.UnescapeString(text))
			return
		case *gast.Emphasis:
			if n.Level == 1 {
				style.italic = true
			} else {
				style.bold = true
			}
		case *gast.CodeSpan:
			style.code = true
		case *gast.Link:
			style.linkURL = safeTableLink(string(n.Destination))
		case *gast.AutoLink:
			destination := string(n.URL(source))
			if n.AutoLinkType == gast.AutoLinkEmail {
				destination = "mailto:" + destination
			}
			style.linkURL = safeTableLink(destination)
			appendTableRun(&out, style, html.UnescapeString(string(n.Label(source))))
			return
		case *gast.Image:
			style.image = true
			style.linkURL = safeTableLink(string(n.Destination))
		case *extast.Strikethrough:
			style.strike = true
		case *gast.RawHTML:
			appendTableRun(&out, style, html.UnescapeString(string(n.Segments.Value(source))))
			return
		}
		for child := current.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child, style)
		}
	}
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		visit(child, state)
	}
	return out
}

func appendTableRun(runs *[]tableRun, style tableRun, text string) {
	text = sanitizeTableText(text)
	if text == "" {
		return
	}
	style.text = text
	if len(*runs) > 0 {
		last := &(*runs)[len(*runs)-1]
		if last.bold == style.bold && last.italic == style.italic && last.code == style.code &&
			last.strike == style.strike && last.image == style.image && last.linkURL == style.linkURL {
			last.text += text
			return
		}
	}
	*runs = append(*runs, style)
}

// sanitizeTableText prevents Markdown entity decoding or raw source bytes from
// becoming terminal control sequences. Semantic text remains visible, while
// SGR and OSC 8 are introduced only by renderTableCell from trusted metadata.
func sanitizeTableText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return unicode.ReplacementChar
		}
		return r
	}, text)
}

func safeTableLink(destination string) string {
	if !utf8.ValidString(destination) {
		return ""
	}
	for _, r := range destination {
		if unicode.IsControl(r) || r == '\\' { // OSC terminator/control injection.
			return ""
		}
	}
	return destination
}

func renderTableCell(cell tableCell, theme markdownTheme) string {
	if len(cell.runs) == 0 {
		return cell.raw
	}
	var out strings.Builder
	for _, run := range cell.runs {
		text := run.text
		if run.code {
			text = termenv.String(text).Foreground(theme.colorProfile().Color(theme.sky)).Background(theme.colorProfile().Color(theme.element)).String()
		}
		if run.image {
			text = termenv.String(text).Foreground(theme.colorProfile().Color("212")).Underline().String()
		} else if run.linkURL != "" {
			text = termenv.String(text).Foreground(theme.colorProfile().Color("35")).Bold().Underline().String()
		}
		if destination := safeTableLink(run.linkURL); destination != "" {
			text = "\x1b]8;;" + destination + "\x1b\\" + text + "\x1b]8;;\x1b\\"
		}
		if run.bold {
			text = "\x1b[1m" + text + "\x1b[22m"
		}
		if run.italic {
			text = "\x1b[3m" + text + "\x1b[23m"
		}
		if run.strike {
			text = "\x1b[9m" + text + "\x1b[29m"
		}
		out.WriteString(text)
	}
	return out.String()
}

func lineStart(source []byte, offset int) int {
	for offset > 0 && source[offset-1] != '\n' {
		offset--
	}
	return offset
}

func lineEnd(source []byte, offset int) int {
	for offset < len(source) && source[offset] != '\n' {
		offset++
	}
	if offset < len(source) {
		offset++
	}
	return offset
}

func validTableRanges(ranges []tableSourceRange, sourceLen int) bool {
	previous := 0
	for _, r := range ranges {
		if r.start < previous || r.start < 0 || r.end > sourceLen || r.start >= r.end {
			return false
		}
		previous = r.end
	}
	return true
}

func tableParseView(content string) []byte {
	view := []byte(content)
	for lineStart := 0; lineStart < len(view); {
		lineEnd := lineStart
		for lineEnd < len(view) && view[lineEnd] != '\n' {
			lineEnd++
		}
		maskCodeSpanPipes(view, lineStart, lineEnd)
		lineStart = lineEnd + 1
	}
	return view
}

func maskCodeSpanPipes(view []byte, start, end int) {
	for i := start; i < end; {
		if view[i] != '`' || punctuationEscapedAt(view, start, i) {
			i++
			continue
		}
		open := i
		for i < end && view[i] == '`' {
			i++
		}
		run := i - open
		close := -1
		masked := make([]int, 0)
		for j := i; j < end; j++ {
			if view[j] == '|' && !punctuationEscapedAt(view, start, j) {
				view[j] = '!'
				masked = append(masked, j)
			}
			// Backslashes are literal after a code-span delimiter opens, so an
			// equal-length run closes the span even when preceded by '\'.
			if view[j] != '`' {
				continue
			}
			k := j
			for k < end && view[k] == '`' {
				k++
			}
			if k-j == run {
				close = k
				break
			}
			j = k - 1
		}
		if close < 0 { // unmatched: restore this candidate line and leave Goldmark unchanged.
			for _, pos := range masked {
				view[pos] = '|'
			}
			continue
		}
		i = close
	}
}

func punctuationEscapedAt(view []byte, start, index int) bool {
	backslashes := 0
	for index > start && view[index-1] == '\\' {
		backslashes++
		index--
	}
	return backslashes%2 == 1
}

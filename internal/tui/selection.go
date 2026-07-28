package tui

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	doubleClickThreshold = 400 * time.Millisecond
	clickTolerance       = 2
)

// selItemPoint represents a position within a specific chat item.
// This is scroll-independent: survives scrolling and item height changes.
type selItemPoint struct {
	itemIdx    int
	lineInItem int
	col        int
}

// Selection tracks mouse text selection state for copy-on-select.
// Uses item-based coordinates that are stable across scrolling and
// item height mutations (streaming growth, tool collapse).
type Selection struct {
	anchor     *selItemPoint
	focus      *selItemPoint
	isDragging bool

	// Expand-view flat-line selection (separate from item-based)
	expandAnchor *expandSelPoint
	expandFocus  *expandSelPoint

	// Multi-click detection (uses raw viewport coords for timing only)
	lastClickTime time.Time
	lastClickX    int
	lastClickY    int
	clickCount    int
}

// HasSelection returns true if there is a non-empty selection.
func (s *Selection) HasSelection() bool {
	if s.anchor == nil || s.focus == nil {
		return false
	}
	return *s.anchor != *s.focus
}

// IsDragging returns whether a drag is in progress.
func (s *Selection) IsDragging() bool {
	return s.isDragging
}

// Clear removes the selection.
func (s *Selection) Clear() {
	s.anchor = nil
	s.focus = nil
	s.isDragging = false
}

// getItemBounds returns normalized selection bounds in item coordinates
// (start <= end in reading order).
func (s *Selection) getItemBounds() (start, end selItemPoint) {
	if s.anchor == nil || s.focus == nil {
		return selItemPoint{}, selItemPoint{}
	}
	a, f := *s.anchor, *s.focus
	if a.itemIdx < f.itemIdx ||
		(a.itemIdx == f.itemIdx && a.lineInItem < f.lineInItem) ||
		(a.itemIdx == f.itemIdx && a.lineInItem == f.lineInItem && a.col <= f.col) {
		return a, f
	}
	return f, a
}

// HandleMouseForChat processes mouse events for text selection, using the
// ChatView to resolve viewport coordinates to item-based coordinates.
// chatX, chatY are viewport-relative (0,0 = top-left of chat area).
// Returns true if the event was consumed.
func (s *Selection) HandleMouseForChat(msg tea.MouseMsg, chatX, chatY int, chat *ChatView) bool {
	if msg.Shift {
		return false
	}

	switch {
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		s.handlePressForChat(chatX, chatY, chat)
		return false
	case msg.Action == tea.MouseActionMotion && s.isDragging:
		s.updateForChat(chatX, chatY, chat)
		return true
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionRelease:
		if s.isDragging {
			s.finishForChat(chatX, chatY, chat)
			return true
		}
		// Double/triple click selections are complete on press, but their
		// matching release must still consume/copy before business actions.
		return s.HasSelection()
	}
	return false
}

func (s *Selection) handlePressForChat(col, row int, chat *ChatView) {
	now := time.Now()
	if now.Sub(s.lastClickTime) <= doubleClickThreshold &&
		intAbs(col-s.lastClickX) <= clickTolerance &&
		intAbs(row-s.lastClickY) <= clickTolerance {
		s.clickCount++
	} else {
		s.clickCount = 1
	}
	s.lastClickTime = now
	s.lastClickX = col
	s.lastClickY = row

	switch s.clickCount {
	case 2:
		s.selectWordForChat(col, row, chat)
	case 3:
		s.selectLineForChat(row, chat)
		s.clickCount = 0
	default:
		s.startForChat(col, row, chat)
	}
}

func (s *Selection) startForChat(col, row int, chat *ChatView) {
	pt := chat.viewportPosToItemPoint(col, row)
	if pt == nil {
		return
	}
	s.anchor = pt
	s.focus = nil
	s.isDragging = true
}

func (s *Selection) updateForChat(col, row int, chat *ChatView) {
	if s.anchor == nil {
		return
	}
	pt := chat.viewportPosToItemPoint(col, row)
	if pt == nil {
		pt = chat.nearestSelectableViewportPoint(col, row)
		if pt == nil {
			return
		}
	}
	if s.focus == nil && *pt == *s.anchor {
		return
	}
	s.focus = pt
}

func (s *Selection) finishForChat(col, row int, chat *ChatView) {
	s.isDragging = false
	if s.focus == nil {
		s.anchor = nil
		return
	}
	pt := chat.viewportPosToItemPoint(col, row)
	if pt == nil {
		pt = chat.nearestSelectableViewportPoint(col, row)
	}
	if pt != nil {
		s.focus = pt
	}
}

func (s *Selection) selectWordForChat(col, row int, chat *ChatView) {
	pt := chat.viewportPosToItemPoint(col, row)
	if pt == nil {
		return
	}
	line := chat.GetItemLine(pt.itemIdx, pt.lineInItem)
	if line == "" {
		return
	}
	startCol, endCol := selectionWordCellBoundaries(
		chat.environment.normalized().profile,
		line,
		pt.col,
	)
	if startCol == endCol {
		return
	}
	s.anchor = &selItemPoint{itemIdx: pt.itemIdx, lineInItem: pt.lineInItem, col: startCol}
	s.focus = &selItemPoint{itemIdx: pt.itemIdx, lineInItem: pt.lineInItem, col: endCol}
	s.isDragging = false
}

func (s *Selection) selectLineForChat(row int, chat *ChatView) {
	pt := chat.viewportPosToItemPoint(0, row)
	if pt == nil {
		return
	}
	line := chat.GetItemLine(pt.itemIdx, pt.lineInItem)
	profile := chat.environment.normalized().profile
	lineLen := selectionLineCells(profile, strings.TrimRight(line, " \t"))
	s.anchor = &selItemPoint{itemIdx: pt.itemIdx, lineInItem: pt.lineInItem, col: 0}
	s.focus = &selItemPoint{itemIdx: pt.itemIdx, lineInItem: pt.lineInItem, col: lineLen}
	s.isDragging = false
}

// UpdateFocusForEdgeScroll updates the focus point during edge-scroll drag.
func (s *Selection) UpdateFocusForEdgeScroll(col, clampedRow int, chat *ChatView) {
	if s.anchor == nil {
		return
	}
	pt := chat.viewportPosToItemPoint(col, clampedRow)
	if pt == nil {
		pt = chat.nearestSelectableViewportPoint(col, clampedRow)
	}
	if pt != nil {
		s.focus = pt
	}
}

// ExtractTextFromChat extracts selected text using item coordinates.
func (s *Selection) ExtractTextFromChat(chat *ChatView) string {
	if !s.HasSelection() {
		return ""
	}
	start, end := s.getItemBounds()
	return chat.RenderItemRange(start.itemIdx, start.lineInItem, start.col, end.itemIdx, end.lineInItem, end.col)
}

// GetViewportHighlightRange returns the selection bounds translated to
// viewport-relative rows for highlight rendering.
func (s *Selection) GetViewportHighlightRange(chat *ChatView) (startRow, startCol, endRow, endCol int, ok bool) {
	if !s.HasSelection() {
		return 0, 0, 0, 0, false
	}
	start, end := s.getItemBounds()

	sr := chat.ItemPointToViewportRow(start.itemIdx, start.lineInItem)
	er := chat.ItemPointToViewportRow(end.itemIdx, end.lineInItem)

	p := chat.currentViewportProjection()
	if p == nil {
		return 0, 0, 0, 0, false
	}
	height := p.height
	if sr >= height && er >= height {
		return 0, 0, 0, 0, false
	}
	if sr < 0 && er < 0 {
		return 0, 0, 0, 0, false
	}

	sc := start.col
	ec := end.col
	if sr < 0 {
		sr = 0
		sc = 0
	}
	if er >= height {
		er = height - 1
		ec = 9999
	}
	return sr, sc, er, ec, true
}

// --- Helpers ---

func findWordBoundaries(line string, col int) (int, int) {
	runes := []rune(line)
	if len(runes) == 0 || col < 0 || col >= len(runes) {
		return col, col
	}
	if unicode.IsSpace(runes[col]) {
		return col, col
	}
	isWordChar := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
	}
	start := col
	for start > 0 && isWordChar(runes[start-1]) {
		start--
	}
	end := col
	for end < len(runes) && isWordChar(runes[end]) {
		end++
	}
	if start == end {
		start = col
		end = col + 1
	}
	return start, end
}

func intAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// --- Expand View (flat-line) selection support ---
// The expand view uses simple absolute row coordinates since it is a flat
// array of pre-rendered lines (not item-based).

// expandAnchor/expandFocus store flat-line coords for expand view.
type expandSelPoint struct {
	col, row int
}

// HandleExpandMouse processes mouse events for the expand view flat-line selection.
func (s *Selection) HandleExpandMouse(msg tea.MouseMsg, col, row int, lines []string) bool {
	if msg.Shift {
		return false
	}
	switch {
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		s.expandAnchor = &expandSelPoint{col: col, row: row}
		s.expandFocus = nil
		s.isDragging = true
		return false
	case msg.Action == tea.MouseActionMotion && s.isDragging && s.expandAnchor != nil:
		if s.expandFocus == nil && col == s.expandAnchor.col && row == s.expandAnchor.row {
			return true
		}
		s.expandFocus = &expandSelPoint{col: col, row: row}
		return true
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionRelease:
		if s.isDragging && s.expandAnchor != nil {
			s.isDragging = false
			if s.expandFocus == nil {
				s.expandAnchor = nil
			} else {
				s.expandFocus = &expandSelPoint{col: col, row: row}
			}
			return true
		}
	}
	return false
}

// ExtractExpandText extracts selected text from flat expand-view lines.
func (s *Selection) ExtractExpandText(
	lines []string,
	profile DisplayCellProfile,
) string {
	if s.expandAnchor == nil || s.expandFocus == nil {
		return ""
	}
	if *s.expandAnchor == *s.expandFocus {
		return ""
	}
	start, end := s.expandAnchor, s.expandFocus
	if start.row > end.row || (start.row == end.row && start.col > end.col) {
		start, end = end, start
	}
	var result strings.Builder
	for row := start.row; row <= end.row && row < len(lines); row++ {
		if row < 0 {
			continue
		}
		lineCells := selectionLineCells(profile, lines[row])
		cs, ce := 0, lineCells
		if row == start.row {
			cs = start.col
		}
		if row == end.row {
			ce = end.col
		}
		if cs < 0 {
			cs = 0
		}
		if ce > lineCells {
			ce = lineCells
		}
		if cs > ce {
			cs = ce
		}
		if result.Len() > 0 {
			result.WriteByte('\n')
		}
		result.WriteString(selectionSliceCells(profile, lines[row], cs, ce))
	}
	return result.String()
}

// HasExpandSelection returns true if expand-view selection exists.
func (s *Selection) HasExpandSelection() bool {
	return s.expandAnchor != nil && s.expandFocus != nil && *s.expandAnchor != *s.expandFocus
}

// GetExpandBounds returns normalized expand-view selection bounds.
func (s *Selection) GetExpandBounds() (startRow, startCol, endRow, endCol int) {
	if s.expandAnchor == nil || s.expandFocus == nil {
		return 0, 0, 0, 0
	}
	a, f := s.expandAnchor, s.expandFocus
	if a.row < f.row || (a.row == f.row && a.col <= f.col) {
		return a.row, a.col, f.row, f.col
	}
	return f.row, f.col, a.row, a.col
}

// --- Keyboard Selection ---

// ExtendUp extends the focus point one line up (Shift+Up).
// Only works when a selection already exists.
func (s *Selection) ExtendUp(chat *ChatView) {
	if s.focus == nil {
		return
	}
	if s.focus.lineInItem > 0 {
		s.focus.lineInItem--
	} else if s.focus.itemIdx > 0 {
		s.focus.itemIdx--
		rw := chat.renderWidth()
		entry := chat.renderItem(chat.items[s.focus.itemIdx], rw)
		s.focus.lineInItem = entry.height - 1
	}
}

// ExtendDown extends the focus point one line down (Shift+Down).
func (s *Selection) ExtendDown(chat *ChatView) {
	if s.focus == nil {
		return
	}
	rw := chat.renderWidth()
	entry := chat.renderItem(chat.items[s.focus.itemIdx], rw)
	if s.focus.lineInItem < entry.height-1 {
		s.focus.lineInItem++
	} else if s.focus.itemIdx < len(chat.items)-1 {
		s.focus.itemIdx++
		s.focus.lineInItem = 0
	}
}

// --- Clipboard ---

// CopyToClipboard copies text to system clipboard via OSC 52 and native tools.
func CopyToClipboard(text string) {
	if text == "" {
		return
	}
	writeOSC52(text)
	writeNativeClipboard(text)
}

func writeOSC52(text string) {
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	var seq strings.Builder
	seq.WriteString("\x1b]52;c;")
	seq.WriteString(encoded)
	seq.WriteByte('\x07')
	if os.Getenv("TMUX") != "" {
		fmt.Fprint(os.Stdout, tmuxWrapOSC52(seq.String()))
	} else {
		fmt.Fprint(os.Stdout, seq.String())
	}
}

func tmuxWrapOSC52(osc string) string {
	escaped := strings.ReplaceAll(osc, "\x1b", "\x1b\x1b")
	return "\x1bPtmux;" + escaped + "\x1b\\"
}

func writeNativeClipboard(text string) {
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

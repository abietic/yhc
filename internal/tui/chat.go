package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// ChatItem represents a renderable item in the chat.
type ChatItem interface {
	Render(width int, styles Styles) string
	Finished() bool
	Version() uint64     // monotonic mutation counter for cache invalidation
	NoSelectPrefix() int // columns to exclude from selection (gutter, icons)
}

// renderCacheEntry holds a cached render result for one item.
type renderCacheEntry struct {
	version uint64
	width   int
	lines   []string // pre-split for O(1) line access
	height  int      // len(lines)
	frozen  bool     // Finished() items never change again
}

// ChatView manages the scrollable list of chat messages.
type ChatView struct {
	items  []ChatItem
	width  int
	height int
	follow bool // auto-scroll to bottom
	styles Styles

	// Item-index scrolling (replaces flat offset)
	offsetIdx  int // index of first visible item
	offsetLine int // lines already scrolled within that item

	// New messages pill: track item count at scroll-away point
	scrollAwayCount int // item count when user first scrolled away; 0 = not tracking

	// Render cache: keyed by item pointer identity
	renderCache map[ChatItem]*renderCacheEntry

	// Viewport cache — avoids re-assembly when nothing changed between View() calls
	viewDirty bool
	viewCache string

	// For streaming assistant/thinking messages
	currentAssistant *AssistantMessage
	currentThinking  *ThinkingMessage

	// For tool tracking by ID
	toolsByID map[string]*ToolMessage

	// Spinner count passed from app for tool animation
	spinnerCount int

	// Scroll animation state
	scrollRemaining int // lines remaining to scroll in animation
}

// RenderedContent returns the last rendered view content for text extraction.
func (c *ChatView) RenderedContent() string {
	return c.viewCache
}

// ViewportTopRow returns the absolute row offset of the first visible line
// in the full content. Used to convert viewport-relative coordinates to
// absolute content coordinates for selection tracking across scrolls.
func (c *ChatView) ViewportTopRow() int {
	rw := c.renderWidth()
	absRow := 0
	for idx := 0; idx < c.offsetIdx && idx < len(c.items); idx++ {
		entry := c.renderItem(c.items[idx], rw)
		absRow += entry.height + 1 // +1 for gap between items
	}
	absRow += c.offsetLine
	return absRow
}

// RenderAllLines renders all items into a flat line array for full-content
// text extraction. This is used when the selection spans across scrolled
// regions that are no longer visible in the viewport.
func (c *ChatView) RenderAllLines() []string {
	if len(c.items) == 0 {
		return nil
	}
	rw := c.renderWidth()
	var lines []string
	for idx, item := range c.items {
		entry := c.renderItem(item, rw)
		lines = append(lines, entry.lines...)
		if idx < len(c.items)-1 {
			lines = append(lines, "") // gap
		}
	}
	return lines
}

// Height returns the viewport height.
func (c *ChatView) Height() int {
	return c.height
}

// viewportPosToItemPoint converts a viewport-relative (col, row) position
// to an item-based coordinate. Returns nil if the position is outside content.
func (c *ChatView) viewportPosToItemPoint(col, row int) *selItemPoint {
	if len(c.items) == 0 || row < 0 {
		return nil
	}
	// Account for bottom-gravity padding at top of viewport.
	contentH := c.visibleContentHeight()
	if contentH < c.height {
		row -= c.height - contentH
		if row < 0 {
			return nil // clicked on padding area
		}
	}
	rw := c.renderWidth()
	// Walk visible items from offsetIdx, accounting for offsetLine.
	budget := row
	for idx := c.offsetIdx; idx < len(c.items); idx++ {
		entry := c.renderItem(c.items[idx], rw)
		startLine := 0
		if idx == c.offsetIdx {
			startLine = c.offsetLine
		}
		avail := entry.height - startLine
		if budget < avail {
			lineInItem := startLine + budget
			// Clamp col to line length
			plain := ansi.Strip(entry.lines[lineInItem])
			c := col
			if c > len([]rune(plain)) {
				c = len([]rune(plain))
			}
			if c < 0 {
				c = 0
			}
			return &selItemPoint{itemIdx: idx, lineInItem: lineInItem, col: c}
		}
		budget -= avail
		// Account for gap line between items
		if idx < len(c.items)-1 {
			if budget == 0 {
				// On the gap line — attribute to end of current item
				last := entry.height - 1
				plain := ansi.Strip(entry.lines[last])
				return &selItemPoint{itemIdx: idx, lineInItem: last, col: len([]rune(plain))}
			}
			budget--
		}
	}
	// Past end — clamp to last item last line
	if len(c.items) > 0 {
		lastIdx := len(c.items) - 1
		entry := c.renderItem(c.items[lastIdx], rw)
		lastLine := entry.height - 1
		plain := ansi.Strip(entry.lines[lastLine])
		return &selItemPoint{itemIdx: lastIdx, lineInItem: lastLine, col: len([]rune(plain))}
	}
	return nil
}

// ItemPointToViewportRow converts an item-based coordinate to a viewport-relative
// row. Returns negative if above viewport, >= height if below.
func (c *ChatView) ItemPointToViewportRow(itemIdx, lineInItem int) int {
	if itemIdx < c.offsetIdx {
		return -1 // above viewport
	}
	rw := c.renderWidth()
	row := 0
	for idx := c.offsetIdx; idx <= itemIdx && idx < len(c.items); idx++ {
		entry := c.renderItem(c.items[idx], rw)
		startLine := 0
		if idx == c.offsetIdx {
			startLine = c.offsetLine
		}
		if idx == itemIdx {
			row += lineInItem - startLine
			break
		}
		row += entry.height - startLine + 1 // +1 for gap
	}
	// Account for bottom-gravity padding: when content is shorter than
	// the viewport, empty lines are prepended (content shifts down).
	contentHeight := c.visibleContentHeight()
	if contentHeight < c.height {
		row += c.height - contentHeight
	}
	return row
}

// visibleContentHeight returns the number of content lines visible from
// the current scroll position (without padding).
func (c *ChatView) visibleContentHeight() int {
	rw := c.renderWidth()
	total := 0
	for idx := c.offsetIdx; idx < len(c.items); idx++ {
		entry := c.renderItem(c.items[idx], rw)
		startLine := 0
		if idx == c.offsetIdx {
			startLine = c.offsetLine
		}
		total += entry.height - startLine
		if idx < len(c.items)-1 {
			total++ // gap
		}
		if total >= c.height {
			return c.height
		}
	}
	return total
}

// GetItemLine returns a specific rendered line from an item.
func (c *ChatView) GetItemLine(itemIdx, lineInItem int) string {
	if itemIdx < 0 || itemIdx >= len(c.items) {
		return ""
	}
	rw := c.renderWidth()
	entry := c.renderItem(c.items[itemIdx], rw)
	if lineInItem < 0 || lineInItem >= entry.height {
		return ""
	}
	return entry.lines[lineInItem]
}

// RenderItemRange extracts text from the given item range, slicing at the
// specified line/col boundaries.
func (c *ChatView) RenderItemRange(startItem, startLine, startCol, endItem, endLine, endCol int) string {
	if len(c.items) == 0 {
		return ""
	}
	if startItem < 0 {
		startItem = 0
		startLine = 0
		startCol = 0
	}
	if endItem >= len(c.items) {
		endItem = len(c.items) - 1
	}
	rw := c.renderWidth()
	var result strings.Builder
	for idx := startItem; idx <= endItem; idx++ {
		entry := c.renderItem(c.items[idx], rw)
		nsp := c.items[idx].NoSelectPrefix()
		fromLine := 0
		if idx == startItem {
			fromLine = startLine
		}
		toLine := entry.height - 1
		if idx == endItem {
			toLine = endLine
		}
		if fromLine < 0 {
			fromLine = 0
		}
		if toLine >= entry.height {
			toLine = entry.height - 1
		}
		for li := fromLine; li <= toLine; li++ {
			plain := ansi.Strip(entry.lines[li])
			runes := []rune(plain)
			cs := nsp
			ce := len(runes)
			if idx == startItem && li == startLine {
				cs = startCol
				if cs < nsp {
					cs = nsp
				}
			}
			if idx == endItem && li == endLine {
				ce = endCol
			}
			if cs < 0 {
				cs = 0
			}
			if ce > len(runes) {
				ce = len(runes)
			}
			if cs > ce {
				cs = ce
			}
			if result.Len() > 0 {
				result.WriteByte('\n')
			}
			result.WriteString(strings.TrimRight(string(runes[cs:ce]), " \t"))
		}
	}
	return result.String()
}

func NewChatView() *ChatView {
	return &ChatView{
		follow:      true,
		styles:      defaultStyles(),
		toolsByID:   make(map[string]*ToolMessage),
		renderCache: make(map[ChatItem]*renderCacheEntry),
	}
}

func (c *ChatView) SetSize(width, height int) {
	c.width = width
	c.height = height
	c.viewDirty = true
}

// SetSpinnerCount updates the spinner counter for tool animation.
// Only marks view dirty when following (at bottom), since scrolled-away
// views use stale cache and won't show animation changes anyway.
func (c *ChatView) SetSpinnerCount(count int) {
	c.spinnerCount = count
	if c.follow {
		c.viewDirty = true
	}
}

// ResetFollow re-enables auto-follow (snap to bottom on next render).
func (c *ChatView) ResetFollow() {
	if c.follow {
		return
	}
	c.follow = true
	c.scrollAwayCount = 0
	c.viewDirty = true
}

// Reset removes all rendered conversation state while preserving dimensions
// and styles. It is used by /clear and when replacing the view after /resume.
func (c *ChatView) Reset() {
	c.items = nil
	c.offsetIdx = 0
	c.offsetLine = 0
	c.scrollAwayCount = 0
	c.follow = true
	c.currentAssistant = nil
	c.currentThinking = nil
	c.toolsByID = make(map[string]*ToolMessage)
	c.renderCache = make(map[ChatItem]*renderCacheEntry)
	c.viewDirty = true
	c.viewCache = ""
}

// AppendUser adds a user message to the chat.
func (c *ChatView) AppendUser(content string) {
	c.items = append(c.items, &UserMessage{content: content})
	c.retireCurrentAssistant()
	c.viewDirty = true
}

// AppendSystem adds a system/info message.
func (c *ChatView) AppendSystem(content string) {
	c.items = append(c.items, &SystemMessage{content: content})
	c.viewDirty = true
}

// AppendCompactBoundary adds a compact boundary marker with dedicated styling.
func (c *ChatView) AppendCompactBoundary(stats string) {
	c.items = append(c.items, &CompactBoundaryMessage{stats: stats})
	c.viewDirty = true
}

// AppendCompactBoundaryWithStats adds a compact boundary marker with structured metrics.
func (c *ChatView) AppendCompactBoundaryWithStats(messagesCompacted, tokensBefore, tokensAfter, contextPercent int) {
	c.items = append(c.items, &CompactBoundaryMessage{
		messagesCompacted: messagesCompacted,
		tokensBefore:      tokensBefore,
		tokensAfter:       tokensAfter,
		contextPercent:    contextPercent,
	})
	c.viewDirty = true
}

// AppendInterruption adds a styled interruption marker.
func (c *ChatView) AppendInterruption() {
	c.items = append(c.items, &InterruptionMessage{})
	c.viewDirty = true
}

// AppendCompactSummary adds a structured summary message for resumed sessions.
func (c *ChatView) AppendCompactSummary(messageCount int) {
	c.items = append(c.items, &CompactSummaryMessage{messageCount: messageCount})
	c.viewDirty = true
}

// AppendHelp adds a styled help menu to the chat.
func (c *ChatView) AppendHelp(entries []HelpEntry) {
	c.items = append(c.items, &HelpMessage{entries: entries})
	c.viewDirty = true
}

// FinishAssistant marks the current assistant message as finished.
func (c *ChatView) FinishAssistant() {
	if c.currentAssistant != nil {
		c.currentAssistant.finished = true
		c.currentAssistant.version++
		c.viewDirty = true
	}
	c.FinishThinking()
}

// FinishThinking marks the current thinking block as complete and collapsed.
func (c *ChatView) FinishThinking() {
	if c.currentThinking != nil && !c.currentThinking.finished {
		c.currentThinking.finished = true
		c.currentThinking.finishedAt = time.Now()
		c.currentThinking.expanded = false
		c.currentThinking.version++
		c.viewDirty = true
	}
}

// retireCurrentAssistant marks the current assistant as finished (if any)
// and clears the pointer. Called when a non-assistant item follows.
func (c *ChatView) retireCurrentAssistant() {
	c.FinishThinking()
	if c.currentAssistant != nil && c.currentAssistant.content != "" {
		if !c.currentAssistant.finished {
			c.currentAssistant.finished = true
			c.currentAssistant.version++
		}
	}
	c.currentAssistant = nil
}

// AppendOrUpdateAssistant sets the full assistant message content.
func (c *ChatView) AppendOrUpdateAssistant(content string) {
	if c.currentAssistant == nil {
		c.currentAssistant = &AssistantMessage{version: 1}
		c.items = append(c.items, c.currentAssistant)
	}
	c.currentAssistant.content = content
	c.currentAssistant.version++
	c.viewDirty = true
}

// StreamThinkingDelta appends streaming reasoning content to the current thinking message.
func (c *ChatView) StreamThinkingDelta(delta string) {
	if delta == "" {
		return
	}
	if c.currentThinking == nil || c.currentThinking.finished {
		c.currentThinking = &ThinkingMessage{startedAt: time.Now(), expanded: true, version: 1}
		c.items = append(c.items, c.currentThinking)
	}
	c.currentThinking.AppendDelta(delta)
	c.viewDirty = true
}

// StreamAssistantDelta appends streaming content to the current assistant message.
func (c *ChatView) StreamAssistantDelta(delta string) {
	c.FinishThinking()
	if c.currentAssistant == nil {
		c.currentAssistant = &AssistantMessage{version: 1}
		c.items = append(c.items, c.currentAssistant)
	}
	c.currentAssistant.AppendDelta(delta)
	c.viewDirty = true
}

// AppendOrUpdateTool creates or updates a tool item by ID.
// If toolCallID is provided, uses it for deduplication.
// If toolCallID is empty (streaming incremental chunks), updates the last running tool.
func (c *ChatView) AppendOrUpdateTool(toolCallID, toolName, input string) {
	if toolCallID != "" {
		if existing, ok := c.toolsByID[toolCallID]; ok {
			if toolName != "" {
				existing.name = toolName
			}
			if input != "" && input != "{}" {
				existing.input = input
				existing.updateDescription()
			}
			existing.version++
			c.viewDirty = true
			return
		}
	} else {
		// No ID — try to update the last running tool (streaming argument chunks)
		for i := len(c.items) - 1; i >= 0; i-- {
			if t, ok := c.items[i].(*ToolMessage); ok && t.status == ToolRunning {
				if toolName != "" {
					t.name = toolName
				}
				if input != "" && input != "{}" {
					t.input += input // append streaming args
					t.updateDescription()
				}
				t.version++
				c.viewDirty = true
				return
			}
		}
	}

	tool := &ToolMessage{
		toolCallID: toolCallID,
		name:       toolName,
		input:      input,
		status:     ToolRunning,
		version:    1,
	}
	tool.updateDescription()
	c.items = append(c.items, tool)
	if toolCallID != "" {
		c.toolsByID[toolCallID] = tool
	}
	c.retireCurrentAssistant()
	c.viewDirty = true
}

// AppendToolStart adds a new running tool item, tracked by ID.
func (c *ChatView) AppendToolStart(toolCallID, toolName, input string) {
	tool := &ToolMessage{
		toolCallID: toolCallID,
		name:       toolName,
		input:      input,
		status:     ToolRunning,
		version:    1,
	}
	tool.updateDescription()
	c.items = append(c.items, tool)
	if toolCallID != "" {
		c.toolsByID[toolCallID] = tool
	}
	c.retireCurrentAssistant()
	c.viewDirty = true
}

// findTool locates a tool message by ID first, then falls back to last running match by name.
func (c *ChatView) findTool(toolCallID, toolName string) *ToolMessage {
	if toolCallID != "" {
		if t, ok := c.toolsByID[toolCallID]; ok {
			return t
		}
	}
	for i := len(c.items) - 1; i >= 0; i-- {
		if t, ok := c.items[i].(*ToolMessage); ok {
			if t.name == toolName && t.status == ToolRunning {
				return t
			}
		}
	}
	return nil
}

// UpdateToolResult updates a tool with its result.
func (c *ChatView) UpdateToolResult(toolCallID, toolName, result string) {
	tool := c.findTool(toolCallID, toolName)
	if tool != nil {
		tool.output = result
		tool.status = ToolSuccess
		tool.version++
	} else {
		newTool := &ToolMessage{
			toolCallID: toolCallID,
			name:       toolName,
			output:     result,
			status:     ToolSuccess,
			version:    1,
		}
		newTool.updateDescription()
		c.items = append(c.items, newTool)
		if toolCallID != "" {
			c.toolsByID[toolCallID] = newTool
		}
	}
	c.retireCurrentAssistant()
	c.tryCollapseTools()
	c.viewDirty = true
}

// UpdateToolProgress shows streaming progress on a running tool (e.g. Bash stdout).
// Updates the tool's output field temporarily so it renders the live output.
func (c *ChatView) UpdateToolProgress(toolCallID, toolName, content string) {
	tool := c.findTool(toolCallID, toolName)
	if tool != nil && tool.status == ToolRunning {
		tool.output = content
		tool.version++
		c.viewDirty = true
	}
}

// UpdateToolError marks a tool as failed.
func (c *ChatView) UpdateToolError(toolCallID, toolName, errMsg string) {
	tool := c.findTool(toolCallID, toolName)
	if tool != nil {
		tool.output = errMsg
		tool.status = ToolError
		tool.version++
	} else {
		newTool := &ToolMessage{
			toolCallID: toolCallID,
			name:       toolName,
			output:     errMsg,
			status:     ToolError,
			version:    1,
		}
		newTool.updateDescription()
		c.items = append(c.items, newTool)
		if toolCallID != "" {
			c.toolsByID[toolCallID] = newTool
		}
	}
	c.viewDirty = true
}

// tryCollapseTools checks if the last 2+ items are consecutive finished
// collapsible tools (Read, Grep, Glob) and replaces them with a ToolGroupMessage.
// If the previous item is already a ToolGroupMessage, the last tool is absorbed into it.
func (c *ChatView) tryCollapseTools() {
	if len(c.items) < 2 {
		return
	}
	last := c.items[len(c.items)-1]
	lastTool, ok := last.(*ToolMessage)
	if !ok || !lastTool.Finished() || !isCollapsibleTool(lastTool.name) {
		return
	}

	// Check if the item before is already a group — absorb into it
	prev := c.items[len(c.items)-2]
	if group, ok := prev.(*ToolGroupMessage); ok {
		group.tools = append(group.tools, lastTool)
		group.version++
		// Remove old render cache for the group (version changed)
		delete(c.renderCache, group)
		// Remove the last item (absorbed into group)
		c.items = c.items[:len(c.items)-1]
		return
	}

	// Check if the previous item is also a collapsible finished tool
	prevTool, ok := prev.(*ToolMessage)
	if !ok || !prevTool.Finished() || !isCollapsibleTool(prevTool.name) {
		return
	}

	// Create a new group from the last two items
	group := &ToolGroupMessage{
		tools:   []*ToolMessage{prevTool, lastTool},
		version: 1,
	}
	// Remove both individual items, add the group
	c.items = append(c.items[:len(c.items)-2], group)
	// Clean up render cache for replaced items
	delete(c.renderCache, prevTool)
	delete(c.renderCache, lastTool)
}

// --- Scrolling ---

// ScrollUp scrolls the chat up by n lines.
func (c *ChatView) ScrollUp(n int) {
	if c.follow && c.scrollAwayCount == 0 {
		c.scrollAwayCount = len(c.items) // snapshot on first scroll-away
	}
	c.follow = false
	c.viewDirty = true
	for n > 0 {
		if c.offsetLine > 0 {
			step := n
			if step > c.offsetLine {
				step = c.offsetLine
			}
			c.offsetLine -= step
			n -= step
		} else if c.offsetIdx > 0 {
			c.offsetIdx--
			entry := c.renderItem(c.items[c.offsetIdx], c.renderWidth())
			c.offsetLine = entry.height // position at bottom of prev item
			// Don't consume n here — next iteration will subtract from offsetLine
		} else {
			break // at top
		}
	}
}

// ScrollDown scrolls the chat down by n lines.
func (c *ChatView) ScrollDown(n int) {
	// Already following (at bottom) — nothing to do.
	if c.follow {
		return
	}
	c.viewDirty = true
	rw := c.renderWidth()
	for n > 0 {
		if c.offsetIdx >= len(c.items) {
			break
		}
		entry := c.renderItem(c.items[c.offsetIdx], rw)
		remaining := entry.height - c.offsetLine
		if n < remaining {
			c.offsetLine += n
			n = 0
		} else {
			n -= remaining
			c.offsetIdx++
			c.offsetLine = 0
			// Skip the gap line
			if n > 0 && c.offsetIdx < len(c.items) {
				n--
			}
		}
	}
	// If scrolled past end, snap to follow
	if c.offsetIdx >= len(c.items) {
		c.follow = true
		c.offsetIdx = 0
		c.offsetLine = 0
	}
}

// ScrollToTop scrolls to the top.
func (c *ChatView) ScrollToTop() {
	c.follow = false
	c.offsetIdx = 0
	c.offsetLine = 0
	c.viewDirty = true
}

// ScrollToBottom scrolls to the bottom.
func (c *ChatView) ScrollToBottom() {
	if c.follow {
		return // already at bottom
	}
	c.follow = true
	c.scrollAwayCount = 0
	c.viewDirty = true
}

// ScrollAnimated initiates an animated scroll over multiple frames.
// Small scrolls (|n| <= 5) are applied immediately; larger ones animate.
func (c *ChatView) ScrollAnimated(lines int) {
	if lines > -6 && lines < 6 {
		if lines > 0 {
			c.ScrollDown(lines)
		} else {
			c.ScrollUp(-lines)
		}
		c.scrollRemaining = 0
		return
	}
	c.scrollRemaining = lines
}

// AnimateStep advances the scroll animation by one frame step.
// Returns true if animation is still in progress.
func (c *ChatView) AnimateStep() bool {
	if c.scrollRemaining == 0 {
		return false
	}
	// Scroll a fraction per frame (ease-out feel: larger steps first)
	step := c.scrollRemaining / 3
	if step == 0 {
		if c.scrollRemaining > 0 {
			step = 1
		} else {
			step = -1
		}
	}
	if step > 0 {
		c.ScrollDown(step)
	} else {
		c.ScrollUp(-step)
	}
	c.scrollRemaining -= step
	return c.scrollRemaining != 0
}

// ScrollToItem scrolls the view so that the item at the given index is visible.
func (c *ChatView) ScrollToItem(idx int) {
	if idx < 0 || idx >= len(c.items) {
		return
	}
	c.follow = false
	c.offsetIdx = idx
	c.offsetLine = 0
	c.scrollAwayCount = len(c.items)
	c.viewDirty = true
}

// Items returns the chat items slice for external iteration (e.g. search).
func (c *ChatView) Items() []ChatItem {
	return c.items
}

// TruncateFrom removes all items from the given index onward.
// Used by the rewrite feature to truncate the visible conversation.
func (c *ChatView) TruncateFrom(fromIdx int) {
	if fromIdx < 0 || fromIdx >= len(c.items) {
		return
	}
	// Clean up render cache for removed items
	for i := fromIdx; i < len(c.items); i++ {
		delete(c.renderCache, c.items[i])
		// Also remove from toolsByID if it's a tool message
		if tm, ok := c.items[i].(*ToolMessage); ok && tm.toolCallID != "" {
			delete(c.toolsByID, tm.toolCallID)
		}
	}
	c.items = c.items[:fromIdx]
	c.currentAssistant = nil
	c.currentThinking = nil
	c.follow = true
	c.viewDirty = true
}

// ToggleExpand toggles expansion of the last tool item.
func (c *ChatView) ToggleExpand() {
	for i := len(c.items) - 1; i >= 0; i-- {
		switch item := c.items[i].(type) {
		case *ToolMessage:
			item.expanded = !item.expanded
			item.version++
			c.viewDirty = true
			return
		case *ThinkingMessage:
			item.expanded = !item.expanded
			item.version++
			c.viewDirty = true
			return
		}
	}
}

// GetLastExpandableContent returns the full content and title of the last
// tool or thinking item for the dedicated expand view.
func (c *ChatView) GetLastExpandableContent() (title, content string, ok bool) {
	for i := len(c.items) - 1; i >= 0; i-- {
		switch item := c.items[i].(type) {
		case *ToolMessage:
			return "Tool: " + item.name, item.output, true
		case *ThinkingMessage:
			return "Thinking", item.content, true
		}
	}
	return "", "", false
}

// RenderAllExpanded renders the full chat history with all tool results and
// thinking blocks expanded. Used for the dedicated expand view.
func (c *ChatView) RenderAllExpanded(width int) string {
	if len(c.items) == 0 {
		return ""
	}
	rw := width - 2
	if rw < 10 {
		rw = 10
	}
	if rw > 120 {
		rw = 120
	}

	var parts []string
	for _, item := range c.items {
		// Temporarily force expansion on tool/thinking items
		switch m := item.(type) {
		case *ToolMessage:
			old := m.expanded
			m.expanded = true
			parts = append(parts, m.Render(rw, c.styles))
			m.expanded = old
		case *ToolGroupMessage:
			// Expand each tool in the group individually
			for _, t := range m.tools {
				old := t.expanded
				t.expanded = true
				parts = append(parts, t.Render(rw, c.styles))
				t.expanded = old
			}
		case *ThinkingMessage:
			old := m.expanded
			m.expanded = true
			parts = append(parts, m.Render(rw, c.styles))
			m.expanded = old
		default:
			parts = append(parts, item.Render(rw, c.styles))
		}
	}
	return strings.Join(parts, "\n\n")
}

// --- Render Cache ---

func (c *ChatView) renderWidth() int {
	rw := c.width - 2
	if rw < 10 {
		rw = 10
	}
	// Cap content width for readability on wide terminals (crush pattern).
	if rw > 120 {
		rw = 120
	}
	return rw
}

func (c *ChatView) renderItem(item ChatItem, width int) *renderCacheEntry {
	entry, ok := c.renderCache[item]
	if ok && entry.frozen {
		if intAbs(entry.width-width) <= 2 && entry.version == item.Version() {
			return entry // permanent cache hit — tolerate ±2 width jitter
		}
		// Width changed beyond tolerance or explicit version changed — must re-render even frozen items.
	}

	// When user has scrolled away, use stale cache for streaming items.
	// This makes scroll O(1) during active streaming.
	if !c.follow && !item.Finished() && ok && entry.width == width {
		return entry
	}

	ver := item.Version()
	// For running tools, incorporate spinner count to animate
	if tm, isTool := item.(*ToolMessage); isTool && tm.status == ToolRunning {
		ver += uint64(c.spinnerCount)
	}

	if ok && entry.version == ver && entry.width == width {
		return entry // cache hit
	}

	// Cache miss — render
	// Set spinnerCount on tool messages before rendering so they animate
	if tm, isTool := item.(*ToolMessage); isTool {
		tm.spinnerCount = c.spinnerCount
	}
	// Use RenderLines for AssistantMessage to avoid Join→Split roundtrip
	var lines []string
	if am, isAssistant := item.(*AssistantMessage); isAssistant {
		lines = am.RenderLines(width, c.styles)
	} else {
		rendered := item.Render(width, c.styles)
		lines = strings.Split(rendered, "\n")
		// Truncate lines that overflow due to emoji/wide-char width issues.
		for i, line := range lines {
			if emojiAwareWidth(line) > width {
				lines[i] = ansi.Truncate(line, width, "")
			}
		}
	}

	// Only freeze if the item is truly done rendering
	canFreeze := item.Finished()

	entry = &renderCacheEntry{
		version: ver,
		width:   width,
		lines:   lines,
		height:  len(lines),
		frozen:  canFreeze,
	}
	c.renderCache[item] = entry
	return entry
}

// --- O(viewport) Render ---

// Render renders the visible portion of the chat — O(viewport), not O(all items).
func (c *ChatView) Render(width, height int) string {
	if width < 10 {
		width = 10
	}
	if len(c.items) == 0 {
		empty := c.styles.Placeholder.
			Width(width).
			Height(height).
			Align(lipgloss.Center, lipgloss.Center).
			Render("No messages yet. Type a prompt to begin.")
		return empty
	}

	// Viewport cache: if nothing changed since last render, return cached string.
	if !c.viewDirty && c.viewCache != "" {
		return c.viewCache
	}

	renderWidth := c.renderWidth()

	// Sticky prompt header: when scrolled up, show last user prompt at top.
	// Reference: StickyPromptHeader in FullscreenLayout.tsx — 1 fixed line.
	var stickyLine string
	if !c.follow {
		if text := c.findLastUserPromptBefore(c.offsetIdx); text != "" {
			// Truncate to width, collapse whitespace
			text = strings.Join(strings.Fields(text), " ")
			maxW := width - 4 // "❯ " prefix + margin
			if len(text) > maxW && maxW > 3 {
				text = text[:maxW-1] + "…"
			}
			stickyLine = c.styles.UserMessageBlock.Width(width).Render(
				c.styles.Subtle.Render("❯") + " " + c.styles.Subtle.Render(text),
			)
			height-- // sticky header takes 1 line from budget
		}
	}

	// If follow mode, compute offset to show bottom
	if c.follow {
		c.computeFollowOffset(renderWidth, height)
	}

	// Clamp offsetIdx
	if c.offsetIdx >= len(c.items) {
		c.offsetIdx = len(c.items) - 1
		c.offsetLine = 0
	}
	if c.offsetIdx < 0 {
		c.offsetIdx = 0
		c.offsetLine = 0
	}

	// Render only visible items starting from offsetIdx.
	// Pre-allocate to avoid repeated grow.
	budget := height
	lines := make([]string, 0, height)

	for idx := c.offsetIdx; idx < len(c.items) && budget > 0; idx++ {
		entry := c.renderItem(c.items[idx], renderWidth)

		startLine := 0
		if idx == c.offsetIdx {
			startLine = c.offsetLine
			if startLine >= entry.height {
				startLine = 0
			}
		}

		available := entry.lines[startLine:]
		take := len(available)
		if take > budget {
			take = budget
		}
		lines = append(lines, available[:take]...)
		budget -= take

		// Gap between items
		if budget > 0 && idx < len(c.items)-1 {
			lines = append(lines, "")
			budget--
		}
	}

	// Pad remainder — bottom-gravity: empty space goes at the TOP
	if len(lines) < height {
		pad := make([]string, height-len(lines))
		lines = append(pad, lines...)
	}

	// New messages pill: overlay at bottom when scrolled away with new items.
	// Reference: NewMessagesPill in FullscreenLayout.tsx — centered, dimmed bg.
	if !c.follow && c.scrollAwayCount > 0 && len(lines) > 0 {
		newCount := len(c.items) - c.scrollAwayCount
		var pillText string
		if newCount > 1 {
			pillText = fmt.Sprintf(" %d new messages ↓ ", newCount)
		} else if newCount == 1 {
			pillText = " 1 new message ↓ "
		} else {
			pillText = " Jump to bottom ↓ "
		}
		pill := c.styles.UserMessageBlock.Render(c.styles.Dim.Render(pillText))
		// Center the pill on the last line
		pillW := lipgloss.Width(pill)
		pad := (width - pillW) / 2
		if pad < 0 {
			pad = 0
		}
		lines[len(lines)-1] = strings.Repeat(" ", pad) + pill
	}

	result := strings.Join(lines, "\n")
	if stickyLine != "" {
		result = stickyLine + "\n" + result
	}
	c.viewCache = result
	c.viewDirty = false
	return result
}

// findLastUserPromptBefore walks backward from idx to find the most recent
// user message that has been scrolled past. Returns its text or "".
func (c *ChatView) findLastUserPromptBefore(idx int) string {
	for i := idx; i >= 0; i-- {
		if um, ok := c.items[i].(*UserMessage); ok {
			return um.content
		}
	}
	return ""
}

// computeFollowOffset walks from the end to find the scroll position that shows the bottom.
// Since renderItem caches results, repeated calls within the same frame for the same
// version are O(1) map lookups. Only the actively streaming item re-renders.
func (c *ChatView) computeFollowOffset(width, height int) {
	totalNeeded := 0
	for i := len(c.items) - 1; i >= 0; i-- {
		entry := c.renderItem(c.items[i], width)
		itemCost := entry.height
		if i < len(c.items)-1 {
			itemCost++ // gap line between items
		}
		totalNeeded += itemCost
		if totalNeeded >= height {
			c.offsetIdx = i
			c.offsetLine = totalNeeded - height
			return
		}
	}
	c.offsetIdx = 0
	c.offsetLine = 0
}

// --- Message Types ---

// UserMessage represents a user input.
type UserMessage struct {
	content string
}

func (m *UserMessage) Render(width int, styles Styles) string {
	content := m.content
	contentWidth := width - 4
	if contentWidth < 10 {
		contentWidth = 10
	}
	if utf8.RuneCountInString(content) > contentWidth {
		content = wrapText(content, contentWidth)
	}
	lines := strings.Split(content, "\n")
	result := make([]string, 0, len(lines))
	for i, line := range lines {
		if i == 0 {
			result = append(result, styles.UserPrefix.Render("●")+" "+line)
		} else {
			result = append(result, "  "+line)
		}
	}
	inner := strings.Join(result, "\n")
	return styles.UserMessageBlock.Width(width).Render(inner)
}

func (m *UserMessage) Finished() bool  { return true }
func (m *UserMessage) Version() uint64 { return 1 }

// ThinkingMessage represents streamed model reasoning content.
type ThinkingMessage struct {
	builder    strings.Builder
	content    string
	startedAt  time.Time
	finishedAt time.Time
	finished   bool
	expanded   bool
	version    uint64
}

func (m *ThinkingMessage) AppendDelta(delta string) {
	m.builder.WriteString(delta)
	m.content = m.builder.String()
	m.version++
}

func (m *ThinkingMessage) Render(width int, styles Styles) string {
	if m.startedAt.IsZero() {
		m.startedAt = time.Now()
	}
	elapsed := time.Since(m.startedAt)
	if m.finished && !m.finishedAt.IsZero() {
		elapsed = m.finishedAt.Sub(m.startedAt)
	}
	if elapsed < 0 {
		elapsed = 0
	}
	summary := fmt.Sprintf("  Thinking (%s)", formatDurationShort(elapsed))
	if m.finished && !m.expanded {
		return styles.Subtle.Render(summary)
	}

	header := styles.Subtle.Render("  Thinking...")
	contentWidth := width - 4
	if contentWidth < 10 {
		contentWidth = 10
	}
	body := wrapText(strings.TrimSpace(m.content), contentWidth)
	if body == "" {
		return header
	}
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		lines[i] = "    " + styles.Subtle.Render(line)
	}
	if m.finished {
		lines = append(lines, "    "+styles.Subtle.Render("(ctrl+o to expand)"))
	}
	return header + "\n" + strings.Join(lines, "\n")
}

func (m *ThinkingMessage) Finished() bool  { return m.finished }
func (m *ThinkingMessage) Version() uint64 { return m.version }

func formatDurationShort(d time.Duration) string {
	if d < time.Second {
		return "0s"
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

// AssistantMessage represents an AI response (may be streaming).
type AssistantMessage struct {
	builder  strings.Builder // accumulates streaming deltas efficiently
	content  string          // materialized content
	finished bool
	version  uint64

	// Per-message streaming markdown renderer (crush pattern: synchronous
	// prefix-cached glamour). Each message owns its own cache so that
	// streaming flushes only re-render the trailing partial.
	streamingMd StreamingMarkdown
}

// AppendDelta efficiently appends a streaming delta.
func (m *AssistantMessage) AppendDelta(delta string) {
	m.builder.WriteString(delta)
	m.content = m.builder.String()
	m.version++
}

func (m *AssistantMessage) Render(width int, styles Styles) string {
	lines := m.RenderLines(width, styles)
	return strings.Join(lines, "\n")
}

// RenderLines returns pre-split lines to avoid Join→Split roundtrip in renderItem.
// Uses crush's synchronous per-message streamingMarkdown: the prefix cache makes
// re-rendering cheap enough to do in the render path without async glamour.
func (m *AssistantMessage) RenderLines(width int, styles Styles) []string {
	if m.content == "" {
		return []string{"  " + styles.Subtle.Render("...")}
	}

	// Cap content width for readability (crush pattern: cappedMessageWidth)
	contentWidth := width - 4
	if contentWidth > 120 {
		contentWidth = 120
	}
	if contentWidth < 10 {
		contentWidth = 10
	}

	// Synchronous glamour render via per-message streaming cache.
	// During streaming, the prefix cache means only the trailing partial
	// is re-rendered each flush. Once finished, the full result is cached.
	rendered := m.streamingMd.Render(m.content, contentWidth)

	// Format like reference: ● first_line\n  continuation_lines
	renderedLines := strings.Split(rendered, "\n")
	result := make([]string, 0, len(renderedLines))
	for i, line := range renderedLines {
		// Truncate lines that overflow due to emoji/wide-char width miscalculation
		if emojiAwareWidth(line) > contentWidth {
			line = ansi.Truncate(line, contentWidth, "")
		}
		if i == 0 {
			result = append(result, styles.ToolSuccess.Render("●")+" "+line)
		} else {
			result = append(result, "  "+line)
		}
	}
	return result
}

func (m *AssistantMessage) Finished() bool  { return m.finished }
func (m *AssistantMessage) Version() uint64 { return m.version }

// SystemMessage represents an informational message.
type SystemMessage struct {
	content string
}

func (m *SystemMessage) Render(width int, styles Styles) string {
	return styles.SystemMessage.Render("✻ " + m.content)
}

func (m *SystemMessage) Finished() bool  { return true }
func (m *SystemMessage) Version() uint64 { return 1 }

// CompactBoundaryMessage represents a compaction boundary with dedicated styling.
// Renders a visually distinctive summary when context compaction occurs, showing
// key metrics: messages removed, tokens freed, and post-compact context usage.
type CompactBoundaryMessage struct {
	stats string // optional stats string (used for manual /compact command result)

	// Structured compaction metadata (populated by auto-compact events).
	messagesCompacted int // number of messages removed by compaction
	tokensBefore      int // estimated tokens before compaction (0 = unknown)
	tokensAfter       int // estimated tokens after compaction (0 = unknown)
	contextPercent    int // post-compact context usage percentage (0 = unknown)
}

func (m *CompactBoundaryMessage) Render(width int, styles Styles) string {
	// Build the separator line to available width.
	sepWidth := width
	if sepWidth > 50 {
		sepWidth = 50
	}
	if sepWidth < 10 {
		sepWidth = 10
	}
	sep := styles.Dim.Render(strings.Repeat("\u2500", sepWidth))

	// Title line.
	icon := styles.SystemMessage.Render("\u2726")
	title := styles.Bold.Render("Context compacted")
	hint := styles.Subtle.Render("(ctrl+o for history)")
	header := icon + " " + title + " " + hint

	// Build detail line with available metrics.
	var parts []string
	if m.messagesCompacted > 0 {
		parts = append(parts, fmt.Sprintf("%d messages removed", m.messagesCompacted))
	}
	if m.tokensBefore > 0 && m.tokensAfter > 0 {
		freed := m.tokensBefore - m.tokensAfter
		if freed > 0 {
			parts = append(parts, fmt.Sprintf("~%s tokens freed", formatTokensShort(freed)))
		}
	}
	if m.contextPercent > 0 {
		parts = append(parts, fmt.Sprintf("context now %d%%", m.contextPercent))
	}

	// Fallback to the raw stats string if no structured data.
	detail := strings.Join(parts, " \u00b7 ")
	if detail == "" && m.stats != "" {
		detail = m.stats
	}

	var sb strings.Builder
	sb.WriteString(sep)
	sb.WriteByte('\n')
	sb.WriteString(header)
	if detail != "" {
		sb.WriteString("\n  ")
		sb.WriteString(styles.Dim.Render(detail))
	}
	sb.WriteByte('\n')
	sb.WriteString(sep)
	return sb.String()
}

func (m *CompactBoundaryMessage) Finished() bool  { return true }
func (m *CompactBoundaryMessage) Version() uint64 { return 1 }

// formatTokensShort formats a token count compactly for display (e.g., "12k", "1.2M").
func formatTokensShort(n int) string {
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	}
	if n >= 10_000 {
		return fmt.Sprintf("%dk", n/1000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

// InterruptionMessage represents a user-initiated interruption with dedicated styling.
// Rendered as: ⏎ Request interrupted.
type InterruptionMessage struct{}

func (m *InterruptionMessage) Render(width int, styles Styles) string {
	return styles.Warning.Render("⏎") + " " + styles.Subtle.Render("Request interrupted.")
}

func (m *InterruptionMessage) Finished() bool  { return true }
func (m *InterruptionMessage) Version() uint64 { return 1 }

// CompactSummaryMessage renders a structured summary header for resumed sessions.
// Reference: "● Summarized conversation" with metadata.
type CompactSummaryMessage struct {
	messageCount int
}

func (m *CompactSummaryMessage) Render(width int, styles Styles) string {
	icon := styles.ToolSuccess.Render("●")
	title := styles.Bold.Render("Summarized conversation")
	header := icon + " " + title
	detail := fmt.Sprintf("Summarized %d messages up to this point", m.messageCount)
	body := "  ⎿  " + styles.Subtle.Render(detail) + "\n" +
		"     " + styles.Subtle.Render("(ctrl+o expand history)")
	return header + "\n" + body
}

func (m *CompactSummaryMessage) Finished() bool  { return true }
func (m *CompactSummaryMessage) Version() uint64 { return 1 }

// HelpEntry is a single row in the help menu.
type HelpEntry struct {
	Name string
	Desc string
}

// HelpMessage renders a styled help menu with aligned columns.
type HelpMessage struct {
	entries []HelpEntry
}

func (m *HelpMessage) Render(width int, styles Styles) string {
	if len(m.entries) == 0 {
		return styles.SystemMessage.Render("✻ No commands available")
	}
	// Find max name width for alignment
	maxName := 0
	for _, e := range m.entries {
		if len(e.Name) > maxName {
			maxName = len(e.Name)
		}
	}

	var sb strings.Builder
	sb.WriteString(styles.Bold.Render("Available commands:"))
	sb.WriteByte('\n')
	for _, e := range m.entries {
		name := "/" + e.Name
		pad := maxName - len(e.Name) + 2
		if pad < 2 {
			pad = 2
		}
		line := "  " + styles.Bold.Render(name) + strings.Repeat(" ", pad) + styles.Subtle.Render(e.Desc)
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (m *HelpMessage) Finished() bool  { return true }
func (m *HelpMessage) Version() uint64 { return 1 }

// ToolGroupMessage groups consecutive collapsible tool calls (Read, Grep, Glob)
// into a single summary line when collapsed, or shows individual items when expanded.
// Reference: CollapsedReadSearchContent.tsx
type ToolGroupMessage struct {
	tools   []*ToolMessage
	version uint64
}

func (m *ToolGroupMessage) Render(width int, styles Styles) string {
	if len(m.tools) == 0 {
		return ""
	}
	// Build summary: count by tool name
	counts := make(map[string]int)
	for _, t := range m.tools {
		counts[t.name]++
	}
	var parts []string
	// Deterministic order: Read, Grep, Glob, then others
	for _, name := range []string{"Read", "Grep", "Glob"} {
		if n, ok := counts[name]; ok {
			unit := "file"
			if name == "Grep" { //nolint:staticcheck
				unit = "pattern"
			} else if name == "Glob" {
				unit = "pattern"
			}
			if n > 1 {
				unit += "s"
			}
			parts = append(parts, fmt.Sprintf("%s %d %s", name, n, unit))
			delete(counts, name)
		}
	}
	for name, n := range counts {
		parts = append(parts, fmt.Sprintf("%s ×%d", name, n))
	}

	icon := styles.ToolSuccess.Render("●")
	summary := styles.Subtle.Render(strings.Join(parts, ", "))
	return fmt.Sprintf("%s %s", icon, summary)
}

func (m *ToolGroupMessage) Finished() bool  { return true }
func (m *ToolGroupMessage) Version() uint64 { return m.version }

// isCollapsibleTool returns true for tools that can be grouped into a collapsed summary.
func isCollapsibleTool(name string) bool {
	switch name {
	case "Read", "Grep", "Glob":
		return true
	}
	return false
}

// ToolStatus represents the state of a tool execution.
type ToolStatus int

const (
	ToolPending ToolStatus = iota
	ToolRunning
	ToolSuccess
	ToolError
)

// ToolMessage represents a tool invocation and its result.
type ToolMessage struct {
	toolCallID   string
	name         string
	input        string
	output       string
	status       ToolStatus
	expanded     bool
	description  string // cached description (parsed from input JSON once)
	version      uint64
	spinnerCount int // set by ChatView before rendering
}

func (m *ToolMessage) Render(width int, styles Styles) string {
	header := renderToolHeader(styles, m.name, m.status, m.input, m.spinnerCount)
	if m.output == "" {
		return header
	}
	// Edit tool: show structured diff with hunk headers and line numbers on success
	if m.name == "Edit" && m.status == ToolSuccess {
		if diff := renderStructuredEditDiff(styles, m.input, width); diff != "" {
			return header + "\n" + diff
		}
	}
	// Read tool: syntax-highlighted output
	if m.name == "Read" && m.status == ToolSuccess {
		if highlighted := renderHighlightedRead(styles, m.input, m.output, m.expanded, width); highlighted != "" {
			return header + "\n" + highlighted
		}
	}
	body := renderToolBody(styles, m.name, m.output, m.expanded, m.status, width)
	return header + "\n" + body
}

func (m *ToolMessage) Finished() bool {
	return m.status == ToolSuccess || m.status == ToolError
}

func (m *ToolMessage) Version() uint64 {
	return m.version
}

// updateDescription parses tool input JSON once and caches the description.
func (m *ToolMessage) updateDescription() {
	m.description = getToolDescription(m.name, m.input, m.status)
}

// --- Helpers ---

func truncate(s string, max int) string {
	if max <= 3 {
		return "..."
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-3]) + "..."
}

func wrapText(s string, width int) string {
	if width <= 0 {
		return s
	}
	var result strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if utf8.RuneCountInString(line) <= width {
			if result.Len() > 0 {
				result.WriteByte('\n')
			}
			result.WriteString(line)
			continue
		}
		words := strings.Fields(line)
		currentLine := ""
		currentLen := 0
		for _, word := range words {
			wordLen := utf8.RuneCountInString(word)
			if currentLine == "" {
				currentLine = word
				currentLen = wordLen
			} else if currentLen+1+wordLen <= width {
				currentLine += " " + word
				currentLen += 1 + wordLen
			} else {
				if result.Len() > 0 {
					result.WriteByte('\n')
				}
				result.WriteString(currentLine)
				currentLine = word
				currentLen = wordLen
			}
		}
		if currentLine != "" {
			if result.Len() > 0 {
				result.WriteByte('\n')
			}
			result.WriteString(currentLine)
		}
	}
	return result.String()
}

// NoSelectPrefix implementations — tool messages exclude the 5-char gutter.
func (m *UserMessage) NoSelectPrefix() int            { return 0 }
func (m *ThinkingMessage) NoSelectPrefix() int        { return 0 }
func (m *AssistantMessage) NoSelectPrefix() int       { return 0 }
func (m *SystemMessage) NoSelectPrefix() int          { return 0 }
func (m *CompactBoundaryMessage) NoSelectPrefix() int { return 0 }
func (m *InterruptionMessage) NoSelectPrefix() int    { return 0 }
func (m *CompactSummaryMessage) NoSelectPrefix() int  { return 0 }
func (m *HelpMessage) NoSelectPrefix() int            { return 0 }
func (m *ToolGroupMessage) NoSelectPrefix() int       { return 5 }
func (m *ToolMessage) NoSelectPrefix() int            { return 5 }

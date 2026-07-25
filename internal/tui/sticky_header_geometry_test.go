package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	xansi "github.com/charmbracelet/x/ansi"
)

func TestStickyHeaderExcludesVisiblePrompt(t *testing.T) {
	chat := NewChatView(StylesForTheme(ThemePolarNight))
	chat.SetSize(80, 6)
	chat.AppendUser("first prompt")
	chat.appendChatItem(&AssistantMessage{content: "answer one", finished: true})
	chat.AppendUser("second prompt")
	chat.appendChatItem(&AssistantMessage{content: "answer two", finished: true})
	chat.appendChatItem(&AssistantMessage{content: "answer three", finished: true})
	chat.Render(80, 6)

	for i, item := range chat.items {
		if message, ok := item.(*UserMessage); ok && message.content == "second prompt" {
			chat.offsetIdx = i
			break
		}
	}
	chat.follow = false
	chat.viewDirty = true

	lines := strings.Split(stripANSIForTest(chat.Render(80, 6)), "\n")
	if strings.Contains(lines[0], "second prompt") {
		t.Fatalf("visible user message was duplicated in sticky header:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[0], "first prompt") {
		t.Fatalf("sticky header did not show the nearest prompt above the viewport:\n%s", strings.Join(lines, "\n"))
	}
}

func TestStickyHeaderTruncatesUnicodeByDisplayWidth(t *testing.T) {
	chat := NewChatView(StylesForTheme(ThemePolarNight))
	chat.SetSize(24, 6)
	chat.AppendUser("这是一个很长的中文提示，需要按终端显示宽度安全截断")
	chat.appendChatItem(&AssistantMessage{content: "answer", finished: true})
	chat.appendChatItem(&AssistantMessage{content: "another answer", finished: true})
	chat.offsetIdx = 1
	chat.follow = false
	chat.viewDirty = true

	first := strings.Split(stripANSIForTest(chat.Render(24, 6)), "\n")[0]
	if !utf8.ValidString(first) {
		t.Fatalf("sticky header contains invalid UTF-8: %q", first)
	}
	if width := xansi.StringWidth(first); width > 24 {
		t.Fatalf("sticky header width = %d, want <= 24: %q", width, first)
	}
	if !strings.Contains(first, "…") {
		t.Fatalf("long Unicode prompt was not truncated: %q", first)
	}
}

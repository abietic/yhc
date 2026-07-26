package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/cloudwego/eino/schema"
	"github.com/rivo/uniseg"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/session"
)

// g11AEvidenceCells is deliberately test-only. It does not use the production
// width profile, Lip Gloss, or x/ansi: it removes only CSI and OSC 8 controls,
// segments EGCs with uniseg, and applies an explicit frozen fixture map.
var g11AEvidenceCells = map[string]int{
	"🖥": 1, "⚙": 1, "🏷": 2, "✦": 1, "中": 2, "क्ष": 2,
	"❤︎": 1, "❤️": 2, "⚠": 1, "⚠⚠": 2, "⚠️": 2,
	"👩🏽‍💻": 2, "🇺🇸": 2, "🇺": 1, "é": 1,
}

func g11AOracleStripControls(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\x1b' || i+1 >= len(s) {
			out.WriteByte(s[i])
			i++
			continue
		}
		switch s[i+1] {
		case '[': // 7-bit CSI: ESC [ parameters/intermediates final-byte.
			i += 2
			for i < len(s) {
				if s[i] >= 0x40 && s[i] <= 0x7e {
					i++
					break
				}
				i++
			}
		case ']': // OSC 8 (and malformed OSC) terminates at BEL or ST.
			i += 2
			for i < len(s) {
				if s[i] == '\a' {
					i++
					break
				}
				if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
					i += 2
					break
				}
				i++
			}
		default:
			// This fixture oracle intentionally has no terminal parser fallback.
			out.WriteByte(s[i])
			i++
		}
	}
	return out.String()
}

func g11AOracleCells(s string) int {
	plain := g11AOracleStripControls(s)
	width := 0
	for plain != "" {
		fixture, cells := "", 0
		for candidate, candidateCells := range g11AEvidenceCells {
			if strings.HasPrefix(plain, candidate) && len(candidate) > len(fixture) {
				fixture, cells = candidate, candidateCells
			}
		}
		if fixture != "" {
			width += cells
			plain = plain[len(fixture):]
			continue
		}
		clusters := uniseg.NewGraphemes(plain)
		if !clusters.Next() {
			break
		}
		cluster := clusters.Str()
		// Every non-fixture cluster below is ASCII table chrome/text in this test.
		width += utf8.RuneCountInString(cluster)
		plain = plain[len(cluster):]
	}
	return width
}

func g11AOracleColumns(line string, needle rune) []int {
	plain := g11AOracleStripControls(line)
	column := 0
	var columns []int
	for plain != "" {
		fixture, cells := "", 0
		for candidate, candidateCells := range g11AEvidenceCells {
			if strings.HasPrefix(plain, candidate) && len(candidate) > len(fixture) {
				fixture, cells = candidate, candidateCells
			}
		}
		if fixture != "" {
			column += cells
			plain = plain[len(fixture):]
			continue
		}
		clusters := uniseg.NewGraphemes(plain)
		if !clusters.Next() {
			break
		}
		cluster := clusters.Str()
		if cluster == string(needle) {
			columns = append(columns, column)
		}
		column += utf8.RuneCountInString(cluster)
		plain = plain[len(cluster):]
	}
	return columns
}

func TestG11AWidthMethodCurrentMatrix(t *testing.T) {
	tests := []struct {
		row, cluster                  string
		oracle, layout, table, safety int
	}{
		{"desktop", "🖥", 1, 1, 1, 2},
		{"gear", "⚙", 1, 1, 1, 2},
		{"label", "🏷", 2, 1, 2, 2},
		{"sparkle", "✦", 1, 1, 1, 2},
		{"cjk", "中", 2, 2, 2, 2},
		{"indic", "क्ष", 2, 1, 2, 1},
		{"text-heart", "❤︎", 1, 1, 1, 2},
		{"emoji-heart", "❤️", 2, 2, 2, 2},
		{"warning", "⚠", 1, 1, 1, 2},
		{"two-warnings", "⚠⚠", 2, 2, 2, 4},
		{"emoji-warning", "⚠️", 2, 2, 2, 2},
		{"zwj", "👩🏽‍💻", 2, 2, 2, 2},
		{"flag", "🇺🇸", 2, 2, 2, 2},
		{"lone-ri", "🇺", 1, 2, 1, 2},
		{"nfd", "é", 1, 1, 1, 1},
		{"ansi-gear", "\x1b[1m⚙\x1b[22m", 1, 1, 1, 2},
		{"osc8-label", "\x1b]8;;https://example.test\x1b\\🏷\x1b]8;;\x1b\\", 2, 1, 2, 2},
	}
	profile := defaultWidthProfile()
	for _, test := range tests {
		t.Run(test.row, func(t *testing.T) {
			wantOracle := g11AOracleCells(test.cluster)
			if wantOracle != test.oracle {
				t.Fatalf("cluster=%q method/profile=independent-oracle expected=%d actual=%d layout-mode=unit terminal-width=0 row=%s", test.cluster, test.oracle, wantOracle, test.row)
			}
			actual := []struct {
				method    string
				got, want int
			}{
				{"layout-xansi", xansi.StringWidth(test.cluster), test.layout},
				{"table-profile:" + profile.id, profile.width(test.cluster), test.table},
				{"terminal-safety", terminalLayoutSafetyWidth(test.cluster), test.safety},
			}
			for _, method := range actual {
				if method.got != method.want {
					t.Fatalf("cluster=%q method/profile=%s expected=%d actual=%d oracle=%d layout-mode=unit terminal-width=0 row=%s", test.cluster, method.method, method.want, method.got, wantOracle, test.row)
				}
			}
		})
	}
}

func TestG11ATableLifecycleAndResizeCharacterization(t *testing.T) {
	const table = "| `eino-agent` | **Codebase** | Mixed |\n| --- | --- | --- |\n| 🏷 | क्ष | plain **bold** `code` suffix |"
	stream := &StreamingMarkdown{}
	incomplete := stream.Render(table, 72, ThemePolarNight)
	if plain := xansi.Strip(incomplete); strings.Contains(plain, "┌") || !strings.Contains(plain, "| `eino-agent` |") {
		t.Fatalf("cluster=table method/profile=streaming-incomplete expected=literal actual=%q layout-mode=standard terminal-width=72 row=active", plain)
	}
	semanticSource := table + "\n\nfollowing sibling"
	promoted := stream.Render(semanticSource, 72, ThemePolarNight)
	if plain := xansi.Strip(promoted); !strings.Contains(plain, "┌") {
		t.Fatalf("cluster=table method/profile=stable-prefix expected=semantic actual=%q layout-mode=standard terminal-width=72 row=promoted", plain)
	}
	stream.Finalize(semanticSource)
	for _, width := range []int{32, 72} {
		rendered := stream.Render(semanticSource, width, ThemePolarNight)
		plain := xansi.Strip(rendered)
		for _, want := range []string{"eino-agent", "Codebase", "plain", "bold", "code", "suffix"} {
			if !strings.Contains(plain, want) {
				t.Fatalf("cluster=%q method/profile=finalized expected=visible actual=missing layout-mode=standard terminal-width=%d row=final", want, width)
			}
		}
		if strings.Contains(plain, "`eino-agent`") || strings.Contains(plain, "**Codebase**") {
			t.Fatalf("cluster=markdown-marker method/profile=finalized expected=none actual=%q layout-mode=standard terminal-width=%d row=final", plain, width)
		}
	}
	parsed := parseMarkdownTable(table)
	if parsed == nil || len(parsed.rows) != 1 || len(parsed.rows[0][2].runs) < 4 {
		t.Fatalf("cluster=mixed-cell method/profile=Goldmark expected=semantic-runs actual=%#v layout-mode=unit terminal-width=72 row=mixed", parsed)
	}
}

func TestG11ACrossRunEGCControlSplitCharacterization(t *testing.T) {
	theme := markdownThemeForName(ThemePolarNight)
	for _, test := range []struct {
		name string
		run  tableRun
	}{
		{name: "bold", run: tableRun{text: "\u0301", bold: true}},
		{name: "code", run: tableRun{text: "\u0301", code: true}},
		{name: "link", run: tableRun{text: "\u0301", linkURL: "https://example.test"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			rendered := renderTableCell(tableCell{runs: []tableRun{
				{text: "e"},
				test.run,
			}}, theme)
			if got := g11AOracleCells(rendered); got != 1 {
				t.Fatalf("cluster=é method/profile=oracle expected=1 actual=%d layout-mode=unit terminal-width=0 row=%s", got, test.name)
			}
			if plain := g11AOracleStripControls(rendered); plain != "e\u0301" {
				t.Fatalf("cluster=é method/profile=control-strip expected=%q actual=%q layout-mode=unit terminal-width=0 row=%s", "e\u0301", plain, test.name)
			}
			clusters := uniseg.NewGraphemes(g11AOracleStripControls(rendered))
			clusterCount := 0
			for clusters.Next() {
				clusterCount++
			}
			if clusterCount != 1 {
				t.Fatalf("cluster=é method/profile=uniseg expected=1 actual=%d layout-mode=unit terminal-width=0 row=%s", clusterCount, test.name)
			}
			e := strings.Index(rendered, "e")
			mark := strings.Index(rendered, "\u0301")
			if e < 0 || mark <= e || !strings.Contains(rendered[e+1:mark], "\x1b") {
				t.Fatalf("cluster=é method/profile=renderTableCell expected=control-between-scalars actual=%q layout-mode=unit terminal-width=0 row=%s", rendered, test.name)
			}
		})
	}
	plain := renderTableCell(tableCell{runs: []tableRun{{text: "a"}, {text: "b"}}}, theme)
	if plain != "ab" {
		t.Fatalf("cluster=ab method/profile=renderTableCell expected=no-control actual=%q layout-mode=unit terminal-width=0 row=adjacent-plain", plain)
	}
}

func TestG11AWideAppCurrentTableSidebarOffset(t *testing.T) {
	query := responsiveTestEngine(t)
	query.ObserveAppStateEvent(engine.QueryEvent{
		Type: engine.EventTaskProgress,
		TaskProgress: &engine.TaskProgressEvent{
			TaskID: "g11a-agent", Description: "live sidebar row",
			LastToolName: "Read", Usage: engine.TaskProgressUsage{ToolUses: 1},
		},
	})
	app := New(Config{Engine: query, Resumed: true, Model: "test-model"})
	app.chat.AppendOrUpdateAssistant("| `eino-agent` | **Codebase** |\n| --- | --- |\n| 🏷 | क्ष |")
	app.chat.FinishAssistant()
	updateAppSilent(app, tea.WindowSizeMsg{Width: 180, Height: 30})
	view := app.View()
	plain := xansi.Strip(view)
	for _, want := range []string{"eino-agent", "Codebase", "🏷", "क्ष", "WORK", "RUN", "live sidebar row"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("cluster=%q method/profile=wide-app expected=visible actual=missing layout-mode=%s terminal-width=180 row=frame", want, app.layout.mode)
		}
	}
	if app.layout.mode != layoutModeWide || app.layout.sidebarRect.Width == 0 {
		t.Fatalf("cluster=sidebar method/profile=layout expected=wide actual=%#v layout-mode=%s terminal-width=180 row=frame", app.layout.sidebarRect, app.layout.mode)
	}
	// The evidence oracle independently finds the sidebar prefix on the
	// semantic-table row. x/ansi pads the main column two cells too far under
	// the selected profile because it measures both 🏷 and क्ष one cell narrow.
	found := false
	for row, line := range strings.Split(view, "\n") {
		visible := g11AOracleStripControls(line)
		if !strings.Contains(visible, "🏷") || !strings.Contains(visible, "क्ष") {
			continue
		}
		columns := g11AOracleColumns(line, '│')
		if len(columns) == 0 {
			t.Fatalf("cluster=sidebar method/profile=oracle expected=separator actual=none layout-mode=%s terminal-width=180 row=%d", app.layout.mode, row)
		}
		got := columns[len(columns)-1]
		want := app.layout.sidebarRect.X + 2
		if got != want {
			t.Fatalf("cluster=🏷+क्ष method/profile=table-profile-vs-layout-xansi expected=%d actual=%d layout-mode=%s terminal-width=180 row=%d visible=%q", want, got, app.layout.mode, row, visible)
		}
		found = true
	}
	if !found {
		t.Fatal("cluster=sidebar method/profile=oracle expected=live-row actual=absent layout-mode=wide terminal-width=180 row=frame")
	}
}

func TestG11AFollowAndPillCurrentTransitionGrid(t *testing.T) {
	newChat := func(items int) *ChatView {
		chat := NewChatView(defaultStyles())
		chat.SetSize(80, 6)
		for i := 0; i < items; i++ {
			chat.AppendUser(fmt.Sprintf("row %d", i))
		}
		chat.Render(80, 6)
		return chat
	}
	pill := func(chat *ChatView) bool { return strings.Contains(xansi.Strip(chat.Render(80, 6)), "bottom ↓") }
	chat := newChat(12)
	chat.ScrollUp(1)
	if chat.follow || chat.scrollAwayCount != 12 || !pill(chat) {
		t.Fatalf("transition=ScrollUp follow=%v count=%d pill=%v", chat.follow, chat.scrollAwayCount, pill(chat))
	}
	chat.AppendUser("one")
	if chat.scrollAwayCount != 12 || !strings.Contains(xansi.Strip(chat.Render(80, 6)), "1 new message") {
		t.Fatalf("transition=away-append-one count=%d", chat.scrollAwayCount)
	}
	chat.AppendUser("two")
	if !strings.Contains(xansi.Strip(chat.Render(80, 6)), "2 new messages") {
		t.Fatal("transition=away-append-many missing count")
	}
	chat.TruncateFrom(2)
	if !chat.follow || chat.scrollAwayCount != 12 {
		t.Fatalf("transition=truncate follow=%v stale-count=%d", chat.follow, chat.scrollAwayCount)
	}
	chat.Reset()
	if !chat.follow || chat.scrollAwayCount != 0 {
		t.Fatalf("transition=reset follow=%v count=%d", chat.follow, chat.scrollAwayCount)
	}

	top := newChat(12)
	top.ScrollToTop()
	if top.follow || top.scrollAwayCount != 0 || pill(top) {
		t.Fatalf("transition=ScrollToTop-dead-zone follow=%v count=%d pill=%v", top.follow, top.scrollAwayCount, pill(top))
	}
	top.ScrollToItem(4) // search jumps use this same direct item navigation path.
	if top.follow || top.scrollAwayCount != len(top.items) || !pill(top) {
		t.Fatalf("transition=item-search-jump follow=%v count=%d pill=%v", top.follow, top.scrollAwayCount, pill(top))
	}

	topApp := newTestApp(80, 24)
	topApp.chat.SetSize(topApp.layout.chatRect.Width, topApp.layout.chatHeight)
	for i := 0; i < 12; i++ {
		topApp.chat.AppendUser(fmt.Sprintf("top row %d", i))
	}
	topApp.chat.Render(topApp.layout.chatRect.Width, topApp.layout.chatHeight)
	topApp.chat.ScrollToTop()
	pillX := topApp.layout.chatRect.Width / 2
	pillY := topApp.layout.chatHeight - 1
	if topApp.pillClickHits(pillX, pillY) ||
		strings.Contains(xansi.Strip(topApp.chat.Render(topApp.layout.chatRect.Width, topApp.layout.chatHeight)), "bottom ↓") {
		t.Fatalf("transition=ScrollToTop-dead-zone expected=render-and-hitbox-hidden actual=visible hit=%v", topApp.pillClickHits(pillX, pillY))
	}

	searchApp := newTestApp(80, 24)
	searchApp.chat.SetSize(searchApp.layout.chatRect.Width, searchApp.layout.chatHeight)
	for i := 0; i < 12; i++ {
		content := fmt.Sprintf("search row %d", i)
		if i == 4 {
			content += " needle"
		}
		searchApp.chat.AppendUser(content)
	}
	searchApp.chat.Render(searchApp.layout.chatRect.Width, searchApp.layout.chatHeight)
	searchApp.openSearch()
	_ = searchApp.handleSearchKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("needle")})
	if searchApp.search.MatchCount() != 1 || searchApp.chat.follow ||
		searchApp.chat.scrollAwayCount != len(searchApp.chat.items) {
		t.Fatalf("transition=search-jump matches=%d follow=%v count=%d items=%d", searchApp.search.MatchCount(), searchApp.chat.follow, searchApp.chat.scrollAwayCount, len(searchApp.chat.items))
	}

	collapse := newChat(12)
	collapse.ScrollUp(1)
	collapse.AppendToolStart("g11a-read", "Read", `{"file_path":"/tmp/a.go"}`)
	collapse.UpdateToolResult("g11a-read", "Read", "package a")
	if !strings.Contains(xansi.Strip(collapse.Render(80, 6)), "1 new message") {
		t.Fatal("transition=projection-collapse expected=one-before-second actual=missing")
	}
	collapse.AppendToolStart("g11a-grep", "Grep", `{"pattern":"TODO","path":"/tmp"}`)
	if !strings.Contains(xansi.Strip(collapse.Render(80, 6)), "2 new messages") {
		t.Fatal("transition=projection-collapse expected=two-before-collapse actual=missing")
	}
	collapse.UpdateToolResult("g11a-grep", "Grep", "Found 1 file")
	if len(collapse.items) != 13 ||
		!strings.Contains(xansi.Strip(collapse.Render(80, 6)), "1 new message") {
		t.Fatalf("transition=projection-collapse items=%d baseline=%d expected=current-count-regression-to-one", len(collapse.items), collapse.scrollAwayCount)
	}

	empty := NewChatView(defaultStyles())
	empty.SetSize(80, 6)
	empty.ScrollToTop()
	if empty.follow || empty.scrollAwayCount != 0 || pill(empty) {
		t.Fatalf("transition=empty-top-dead-zone follow=%v count=%d pill=%v", empty.follow, empty.scrollAwayCount, pill(empty))
	}
	nonScrollable := newChat(1)
	nonScrollable.ScrollToTop()
	if nonScrollable.follow || nonScrollable.scrollAwayCount != 0 || pill(nonScrollable) {
		t.Fatalf("transition=non-scrollable-top-dead-zone follow=%v count=%d pill=%v", nonScrollable.follow, nonScrollable.scrollAwayCount, pill(nonScrollable))
	}

	// Thread switching is in-memory presentation restoration: it preserves the
	// current dead-zone values rather than reconstructing an unseen baseline.
	app := New(Config{Resumed: true})
	updateAppSilent(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	for i := 0; i < 12; i++ {
		app.chat.AppendSystem("history")
	}
	app.chat.Render(80, app.layout.chatHeight)
	app.chat.ScrollToTop()
	if err := app.switchThreadView("child", engine.ThreadModeReplayOnly); err != nil {
		t.Fatal(err)
	}
	if err := app.switchThreadView(fallbackLeaderThreadID, engine.ThreadModeLiveAttach); err != nil {
		t.Fatal(err)
	}
	inMemoryHit := app.pillClickHits(app.layout.chatRect.Width/2, app.layout.chatHeight-1)
	if app.chat.follow || app.chat.scrollAwayCount != 0 || inMemoryHit ||
		strings.Contains(xansi.Strip(app.chat.Render(app.layout.chatRect.Width, app.layout.chatHeight)), "bottom ↓") {
		t.Fatalf("transition=in-memory-restore follow=%v count=%d hitbox=%v", app.chat.follow, app.chat.scrollAwayCount, inMemoryHit)
	}
}

func TestG11ADurableRestoredAwayCurrentDeadZone(t *testing.T) {
	dir := t.TempDir()
	eng := engine.NewQueryEngine(engine.QueryEngineConfig{
		SessionID: "g11a-durable", ThreadID: "leader", CWD: dir,
		TranscriptDir: filepath.Join(dir, "transcripts"),
	})
	t.Cleanup(eng.Close)
	messages := make([]*schema.Message, 0, 24)
	for i := 0; i < 12; i++ {
		messages = append(messages,
			&schema.Message{Role: schema.User, Content: fmt.Sprintf("durable prompt %d", i)},
			&schema.Message{Role: schema.Assistant, Content: fmt.Sprintf("durable answer %d", i)},
		)
	}
	eng.SetResumedMessages(messages)
	if err := session.SaveSessionViewState(eng.GetTranscriptDir(), eng.SessionID(), session.PersistedSessionViewState{
		SessionID: eng.SessionID(), ActiveThreadID: "leader",
		Threads: []session.PersistedThreadViewState{{ThreadID: "leader", Follow: false}},
	}); err != nil {
		t.Fatal(err)
	}
	app := New(Config{Engine: eng, Resumed: true})
	updateAppSilent(app, tea.WindowSizeMsg{Width: 80, Height: 24})
	if err := app.resetAndRestoreSessionViews(); err != nil {
		t.Fatal(err)
	}
	if len(app.chat.items) == 0 {
		t.Fatal("transition=durable-restored-away expected=nonempty-projection actual=empty")
	}
	durableHit := app.pillClickHits(app.layout.chatRect.Width/2, app.layout.chatHeight-1)
	if app.chat.follow || app.chat.scrollAwayCount != 0 || durableHit ||
		strings.Contains(xansi.Strip(app.chat.Render(app.layout.chatRect.Width, app.layout.chatHeight)), "bottom ↓") {
		t.Fatalf("transition=durable-restored-away follow=%v count=%d hitbox=%v items=%d", app.chat.follow, app.chat.scrollAwayCount, durableHit, len(app.chat.items))
	}
}

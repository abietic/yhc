package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/internal/tui/terminalcap"
)

func TestAgentMonitorRendersDistinctStatesAcrossResponsiveWidths(t *testing.T) {
	snapshot, catalog := agentMonitorFixture()
	panel := NewTeamsPanel(defaultStyles())
	panel.SetSnapshotProvider(func() engine.AppStateSnapshot { return snapshot })
	panel.SetThreadCatalogProvider(func() engine.RuntimeThreadCatalogSnapshot { return catalog })
	panel.Show()

	for _, width := range []int{40, 80, 140} {
		view := panel.Overlay(strings.Repeat("\n", 32), width, 32)
		plain := stripANSIForTest(view)
		for _, want := range []string{
			"foreground", "background", "backgrounded", "waiting-input",
			"paused", "completed", "failed", "aborted",
		} {
			if !strings.Contains(plain, want) {
				t.Fatalf("width %d omitted state %q:\n%s", width, want, plain)
			}
		}
		for _, line := range strings.Split(view, "\n") {
			if got := xansi.StringWidth(line); got > width {
				t.Fatalf("width %d rendered line width %d: %q", width, got, line)
			}
		}
		if width >= 80 {
			for _, want := range []string{"attention:2", "current: Read", "outcome: done", "outcome: quota exhausted"} {
				if !strings.Contains(plain, want) {
					t.Fatalf("width %d omitted monitor metadata %q:\n%s", width, want, plain)
				}
			}
		}
	}
}

func TestAgentMonitorNoColorReducedMotionKeepsTextualMeaning(t *testing.T) {
	caps := interactiveTerminalCaps()
	caps.Color = terminalcap.ColorNone
	app := New(Config{Resumed: true, ReducedMotion: true, TerminalCaps: &caps})
	app.width, app.height = 80, 30
	app.updateLayout()
	snapshot, catalog := agentMonitorFixture()
	app.teamsPanel.SetSnapshotProvider(func() engine.AppStateSnapshot { return snapshot })
	app.teamsPanel.SetThreadCatalogProvider(func() engine.RuntimeThreadCatalogSnapshot { return catalog })
	app.enterTeams()

	view := app.renderView()
	if strings.Contains(view, "\x1b") {
		t.Fatalf("NO_COLOR monitor contains terminal styles: %q", view)
	}
	for _, want := range []string{"foreground", "backgrounded", "waiting-input", "completed", "failed", "aborted"} {
		if !strings.Contains(view, want) {
			t.Fatalf("NO_COLOR monitor omitted %q:\n%s", want, view)
		}
	}
	if cmd := app.handleTeamsDialogKey(tea.KeyPressMsg{Code: tea.KeyExtended, Text: string([]rune{'r'})}); cmd != nil {
		t.Fatal("read-only refresh unexpectedly scheduled runtime work")
	}
}

func TestAgentMonitorPeekHasStableControlsAndRejectsStalePage(t *testing.T) {
	snapshot := p142cSnapshot()
	catalog := p142cCatalog()
	panel := NewTeamsPanel(defaultStyles())
	panel.SetSnapshotProvider(func() engine.AppStateSnapshot { return snapshot })
	panel.SetThreadCatalogProvider(func() engine.RuntimeThreadCatalogSnapshot { return catalog })
	panel.SetTranscriptSelectionProvider(func(agentID string) (agentTranscriptSelection, bool) {
		for _, task := range snapshot.Tasks {
			if task.SourceID == agentID {
				mode := engine.ThreadModeReplayOnly
				return agentTranscriptSelectionFromTask(task, mode), true
			}
		}
		return agentTranscriptSelection{}, false
	})
	panel.SetTranscriptProvider(func(request engine.AgentTranscriptPageRequest) (engine.AgentTranscriptPage, bool, error) {
		page := p142cPage(request, engine.ThreadModeReplayOnly)
		page.Messages = []engine.AgentTranscriptMessage{p142cMessage(request.AgentID+"-row", request.AgentID+" transcript")}
		return page, true, nil
	})
	panel.Show()

	_, alphaCmd := panel.HandleKeyWithCmd(tea.KeyPressMsg{Code: tea.KeyTab}, 24)
	if alphaCmd == nil {
		t.Fatal("peek did not start the lazy alpha page")
	}
	before := panel.renderDetailView(72, 24)
	footerLine := monitorFooterLine(before)
	if footerLine < 0 {
		t.Fatalf("peek controls missing before load:\n%s", stripANSIForTest(before))
	}
	if compact := stripANSIForTest(panel.renderDetailView(32, 20)); !strings.Contains(compact, "Enter switch") {
		t.Fatalf("compact peek hid the switch action:\n%s", compact)
	}
	alphaLoaded := alphaCmd().(agentTranscriptPageLoadedMsg)

	panel.HandleKeyWithCmd(tea.KeyPressMsg{Code: tea.KeyEsc}, 24)
	panel.HandleKeyWithCmd(tea.KeyPressMsg{Code: tea.KeyDown}, 24)
	_, betaCmd := panel.HandleKeyWithCmd(tea.KeyPressMsg{Code: tea.KeyTab}, 24)
	if betaCmd == nil {
		t.Fatal("peek did not start the lazy beta page")
	}
	if panel.applyTranscriptPage(alphaLoaded) {
		t.Fatal("stale alpha preview applied after beta selection")
	}
	if !panel.applyTranscriptPage(betaCmd().(agentTranscriptPageLoadedMsg)) {
		t.Fatal("current beta preview did not apply")
	}
	after := panel.renderDetailView(72, 24)
	if monitorFooterLine(after) != footerLine {
		t.Fatalf("peek controls shifted after async load: before=%d after=%d", footerLine, monitorFooterLine(after))
	}
	plain := stripANSIForTest(after)
	if !strings.Contains(plain, "agent-b transcript") || strings.Contains(plain, "agent-a transcript") {
		t.Fatalf("peek crossed Agent selection boundary:\n%s", plain)
	}
}

func TestAgentMonitorSwitchAndReturnPreserveLeaderDraftCursorAndFocus(t *testing.T) {
	app, catalog, details := newThreadNavigationTestApp(t)
	snapshot := threadNavigationTaskSnapshot()
	app.taskAgentSnapshotProvider = func() engine.AppStateSnapshot { return snapshot }
	app.teamsPanel.SetSnapshotProvider(app.taskAgentSnapshotProvider)
	app.teamsPanel.SetThreadCatalogProvider(app.threadCatalogProvider)
	app.teamsPanel.SetDetailProvider(app.agentDetailProvider)

	app.textarea.SetValue("leader draft")
	app.textarea.SetCursorColumn(3)
	app.textarea.Focus()
	app.enterTeams()
	app.handleTeamsDialogKey(tea.KeyPressMsg{Code: tea.KeyTab})
	app.handleTeamsDialogKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	app.handleTeamsDialogKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.activeThreadViewID() != "leader-thread" || app.textarea.Value() != "leader draft" || !app.textarea.Focused() {
		t.Fatalf("closing peek changed leader state: thread=%q draft=%q focused=%v", app.activeThreadViewID(), app.textarea.Value(), app.textarea.Focused())
	}

	app.enterTeams()
	app.handleTeamsDialogKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.activeThreadViewID() != "child-beta" {
		t.Fatalf("monitor switch selected %q, want child-beta; catalog=%#v details=%#v", app.activeThreadViewID(), catalog.Threads, details)
	}
	app.textarea.SetValue("child draft")
	if err := app.activateThreadByID("leader-thread"); err != nil {
		t.Fatal(err)
	}
	line := app.textarea.LineInfo()
	if app.textarea.Value() != "leader draft" || line.StartColumn+line.ColumnOffset != 3 || !app.textarea.Focused() {
		t.Fatalf("leader restore = draft:%q cursor:%d focused:%v", app.textarea.Value(), line.StartColumn+line.ColumnOffset, app.textarea.Focused())
	}
}

func TestAgentMonitorRefreshRetainsSelectionAndShowsCompletion(t *testing.T) {
	snapshot, catalog := agentMonitorFixture()
	panel := NewTeamsPanel(defaultStyles())
	panel.SetSnapshotProvider(func() engine.AppStateSnapshot { return snapshot })
	panel.SetThreadCatalogProvider(func() engine.RuntimeThreadCatalogSnapshot { return catalog })
	panel.Show()
	for index := range panel.items {
		if panel.items[index].id == "bg" {
			panel.cursor = index
		}
	}

	task := snapshot.Tasks["agent:bg"]
	task.Status = "completed"
	task.Progress.Summary = "background work complete"
	task.CompletedAt = time.Now()
	snapshot.Tasks["agent:bg"] = task
	snapshot.Revision++
	for index := range catalog.Threads {
		if catalog.Threads[index].AgentID == "bg" {
			catalog.Threads[index].Status = engine.RuntimeThreadCompleted
			catalog.Threads[index].CompletedAt = task.CompletedAt
		}
	}
	panel.Refresh()
	if panel.items[panel.cursor].id != "bg" {
		t.Fatalf("refresh moved selection to %q", panel.items[panel.cursor].id)
	}
	plain := stripANSIForTest(panel.Overlay(strings.Repeat("\n", 30), 80, 30))
	if !strings.Contains(plain, "completed") || !strings.Contains(plain, "outcome: background work complete") {
		t.Fatalf("completion was not projected:\n%s", plain)
	}
}

func monitorFooterLine(view string) int {
	for index, line := range strings.Split(stripANSIForTest(view), "\n") {
		if strings.Contains(line, "Enter switch") {
			return index
		}
	}
	return -1
}

func threadNavigationTaskSnapshot() engine.AppStateSnapshot {
	base := time.Date(2026, 7, 10, 18, 0, 0, 0, time.UTC)
	return engine.AppStateSnapshot{Revision: 3, Tasks: map[string]engine.AppStateTask{
		"agent:alpha": {
			ID: "agent:alpha", Kind: engine.AppStateTaskLocalAgent, SourceID: "agent-alpha", SessionID: "session-alpha",
			ThreadID: "child-alpha", Name: "alpha scout", Task: "inspect runtime", Status: "completed", Generation: 1, StartedAt: base,
		},
		"agent:beta": {
			ID: "agent:beta", Kind: engine.AppStateTaskLocalAgent, SourceID: "agent-beta", SessionID: "session-beta",
			ThreadID: "child-beta", Name: "beta builder", Task: "build feature", Status: "running", DisplayMode: "background", Generation: 1, StartedAt: base.Add(time.Second),
		},
	}}
}

func agentMonitorFixture() (engine.AppStateSnapshot, engine.RuntimeThreadCatalogSnapshot) {
	base := time.Now().Add(-90 * time.Second)
	type row struct {
		id, name, status, mode, summary, tool, errText string
		threadStatus                                   engine.RuntimeThreadStatus
		attention                                      int
		terminal                                       bool
	}
	rows := []row{
		{id: "f", name: "f", status: "running", mode: "foreground", summary: "reading", tool: "Read", threadStatus: engine.RuntimeThreadRunning},
		{id: "bg", name: "bg", status: "running", mode: "background", summary: "building", tool: "Bash", threadStatus: engine.RuntimeThreadRunning},
		{id: "det", name: "det", status: "running", mode: "backgrounded", summary: "testing", tool: "Bash", threadStatus: engine.RuntimeThreadRunning},
		{id: "ask", name: "ask", status: "running", mode: "foreground", summary: "needs approval", threadStatus: engine.RuntimeThreadWaitingInput, attention: 2},
		{id: "pause", name: "pause", status: "paused", mode: "background", summary: "paused work", threadStatus: engine.RuntimeThreadPaused},
		{id: "done", name: "done", status: "completed", summary: "done", threadStatus: engine.RuntimeThreadCompleted, terminal: true},
		{id: "fail", name: "fail", status: "failed", errText: "quota exhausted", threadStatus: engine.RuntimeThreadFailed, terminal: true},
		{id: "abort", name: "abort", status: "aborted", errText: "user aborted", threadStatus: engine.RuntimeThreadAborted, terminal: true},
	}
	snapshot := engine.AppStateSnapshot{Revision: 7, Tasks: make(map[string]engine.AppStateTask, len(rows))}
	catalog := engine.RuntimeThreadCatalogSnapshot{Revision: 7, ActiveThreadID: "leader", Threads: make([]engine.RuntimeThreadCatalogEntry, 0, len(rows)+1)}
	catalog.Threads = append(catalog.Threads, engine.RuntimeThreadCatalogEntry{ThreadID: "leader", Status: engine.RuntimeThreadRunning, Mode: engine.ThreadModeLiveAttach})
	for index, item := range rows {
		started := base.Add(time.Duration(index) * time.Second)
		completed := time.Time{}
		if item.terminal {
			completed = started.Add(30 * time.Second)
		}
		snapshot.Tasks["agent:"+item.id] = engine.AppStateTask{
			ID: "agent:" + item.id, Kind: engine.AppStateTaskLocalAgent, SourceID: item.id, SessionID: "session-" + item.id,
			ThreadID: "thread-" + item.id, Name: item.name, Task: item.summary, Status: item.status, DisplayMode: item.mode,
			Error: item.errText, Generation: 1, StartedAt: started, CompletedAt: completed,
			Progress: engine.AppStateTaskProgress{LastToolName: item.tool, Summary: item.summary},
		}
		catalog.Threads = append(catalog.Threads, engine.RuntimeThreadCatalogEntry{
			ThreadID: "thread-" + item.id, SessionID: "session-" + item.id, AgentID: item.id, Name: item.name,
			Status: item.threadStatus, Mode: engine.ThreadModeLiveAttach, PermissionCount: item.attention,
			StartedAt: started, CompletedAt: completed,
		})
	}
	return snapshot, catalog
}

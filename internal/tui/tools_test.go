package tui

import (
	"strings"
	"testing"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/permission"
)

func TestRenderToolHeaderFormatsFunctionCall(t *testing.T) {
	header := renderToolHeader(defaultStyles(), "Read", ToolSuccess, `{"file_path":"/tmp/main.go","limit":80,"offset":1072}`, 0)
	plain := stripANSIForTest(header)
	if !strings.Contains(plain, "● Read") {
		t.Fatalf("unexpected header: %q", plain)
	}
	if !strings.Contains(plain, "main.go") {
		t.Fatalf("expected path in header: %q", plain)
	}
}

func TestRenderToolBodyCollapsedPreview(t *testing.T) {
	output := strings.Join([]string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}, "\n")
	body := renderToolBody(defaultStyles(), "Read", output, false, ToolSuccess, 80)
	plain := stripANSIForTest(body)
	if !strings.Contains(plain, "⎿") {
		t.Fatalf("expected result gutter, got %q", plain)
	}
	if !strings.Contains(plain, "Read 9 lines") {
		t.Fatalf("expected read summary, got %q", plain)
	}
}

func TestRenderToolBodyExpandedPreview(t *testing.T) {
	output := strings.Join([]string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}, "\n")
	body := renderToolBody(defaultStyles(), "Read", output, true, ToolSuccess, 80)
	plain := stripANSIForTest(body)
	if strings.Contains(plain, "ctrl+o to expand") {
		t.Fatalf("expanded output should not include expand hint: %q", plain)
	}
	if !strings.Contains(plain, "nine") {
		t.Fatalf("expanded output should include all lines: %q", plain)
	}
}

func TestAlignStatusLineRightAlignsModel(t *testing.T) {
	line := alignStatusLine("left", "model", 20)
	if len(line) != 20 {
		t.Fatalf("expected width 20, got %d: %q", len(line), line)
	}
	if !strings.HasSuffix(line, "model") {
		t.Fatalf("expected right suffix, got %q", line)
	}
}

func TestThinkingMessageCollapsesAfterFinish(t *testing.T) {
	chat := NewChatView()
	chat.SetSize(100, 20)
	chat.StreamThinkingDelta("Looking at the code and deciding what to do next.")
	live := stripANSIForTest(chat.Render(100, 20))
	if !strings.Contains(live, "Thinking...") || !strings.Contains(live, "Looking at the code") {
		t.Fatalf("expected expanded live thinking, got %q", live)
	}
	chat.FinishThinking()
	collapsed := stripANSIForTest(chat.Render(100, 20))
	if !strings.Contains(collapsed, "Thinking (") || strings.Contains(collapsed, "Looking at the code") {
		t.Fatalf("expected collapsed thinking summary, got %q", collapsed)
	}
	chat.ToggleExpand()
	expanded := stripANSIForTest(chat.Render(100, 20))
	if !strings.Contains(expanded, "Looking at the code") || !strings.Contains(expanded, "ctrl+o to expand") {
		t.Fatalf("expected expanded finished thinking, got %q", expanded)
	}
}

func TestCommandModeShowsHintsInEditor(t *testing.T) {
	app := New(Config{Model: "test-model"})
	app.width = 100
	app.height = 30
	app.updateLayout()
	app.inputMode = InputCommand
	app.textarea.SetValue("/h")
	app.updateCommandHints()
	view := stripANSIForTest(app.View())
	if !strings.Contains(view, "/help") || !strings.Contains(view, "List available commands") {
		t.Fatalf("expected command hint popup in view, got %q", view)
	}
}

func TestTogglePlanModeUpdatesEngine(t *testing.T) {
	eng := engine.NewQueryEngine(engine.QueryEngineConfig{CWD: t.TempDir()})
	app := New(Config{Engine: eng, Model: "test-model"})
	app.togglePlanMode() // default → plan
	if app.permMode != permission.ModePlan || eng.PermissionMode() != permission.ModePlan {
		t.Fatalf("expected plan mode on, app=%v engine=%q", app.permMode, eng.PermissionMode())
	}
	app.togglePlanMode() // plan → bypassPermissions
	if app.permMode != permission.ModeBypassPermissions || eng.PermissionMode() != permission.ModeBypassPermissions {
		t.Fatalf("expected bypass mode, app=%v engine=%q", app.permMode, eng.PermissionMode())
	}
	app.togglePlanMode() // bypassPermissions → default
	if app.permMode != permission.ModeDefault || eng.PermissionMode() != permission.ModeDefault {
		t.Fatalf("expected default mode, app=%v engine=%q", app.permMode, eng.PermissionMode())
	}
}

func TestShellResultUpdatesBashTool(t *testing.T) {
	app := New(Config{Model: "test-model"})
	app.chat.SetSize(100, 20)
	app.chat.AppendToolStart("shell_1", "Bash", `{"command":"echo hi"}`)
	_, _ = app.Update(shellResultMsg{toolID: "shell_1", result: "hi"})
	view := stripANSIForTest(app.chat.Render(100, 20))
	if !strings.Contains(view, "Bash") || !strings.Contains(view, "echo hi") || !strings.Contains(view, "⎿") {
		t.Fatalf("expected shell tool result, got %q", view)
	}
}

func TestBareSlashCommandModeDoesNotPanic(t *testing.T) {
	app := New(Config{Model: "test-model"})
	app.inputMode = InputCommand
	app.textarea.SetValue("/")
	app.updateCommandHints()
	if len(app.commandHints) == 0 {
		t.Fatal("expected bare slash to show command hints")
	}
}

func TestTaskProgressEventUpdatesTaskTree(t *testing.T) {
	app := New(Config{Model: "test-model"})
	app.width = 100
	app.height = 30
	app.running = true
	app.updateLayout()

	err := app.handleEngineEvent(engine.QueryEvent{
		Type: engine.EventTaskProgress,
		TaskProgress: &engine.TaskProgressEvent{
			Type:         "system",
			Subtype:      "task_progress",
			TaskID:       "agent-1234567890",
			ToolUseID:    "toolu-1",
			Description:  "Investigate flaky tests",
			LastToolName: "Grep",
			Usage:        engine.TaskProgressUsage{ToolUses: 2, TotalTokens: 512, DurationMS: 1500},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	plain := stripANSIForTest(app.View())
	if !strings.Contains(plain, "Investigate flaky tests") || !strings.Contains(plain, "Grep") {
		t.Fatalf("expected visible task progress with description and last tool, got %q", plain)
	}
}

func TestTaskProgressTreeFallsBackToUsageWhenLastToolMissing(t *testing.T) {
	app := New(Config{Model: "test-model"})
	app.width = 100
	app.height = 30
	app.running = true
	app.updateLayout()

	err := app.handleEngineEvent(engine.QueryEvent{
		Type: engine.EventTaskProgress,
		TaskProgress: &engine.TaskProgressEvent{
			Type:        "system",
			Subtype:     "task_progress",
			TaskID:      "agent-usage",
			Description: "Summarize logs",
			Usage:       engine.TaskProgressUsage{ToolUses: 3, TotalTokens: 1200, DurationMS: 2000},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	plain := stripANSIForTest(app.renderTaskTree())
	if !strings.Contains(plain, "Summarize logs") || !strings.Contains(plain, "(3 tools)") {
		t.Fatalf("expected task tree usage fallback, got %q", plain)
	}
}

func TestTaskProgressClearsOnTerminalInterruptionAndMaxTurns(t *testing.T) {
	for _, tc := range []struct {
		name string
		evt  engine.QueryEvent
	}{
		{name: "terminal", evt: engine.QueryEvent{Type: engine.EventTerminal}},
		{name: "interruption", evt: engine.QueryEvent{Type: engine.EventUserInterruption}},
		{name: "max turns", evt: engine.QueryEvent{Type: engine.EventMaxTurnsReached, MaxTurnsInfo: &engine.MaxTurnsInfo{TurnCount: 3, MaxTurns: 3}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New(Config{Model: "test-model"})
			app.activeTasks["agent-stale"] = &taskEntry{taskID: "agent-stale", description: "stale agent"}
			app.running = true

			if err := app.handleEngineEvent(tc.evt); err != nil {
				t.Fatal(err)
			}
			if len(app.activeTasks) != 0 {
				t.Fatalf("expected active tasks cleared after %s, got %#v", tc.name, app.activeTasks)
			}
		})
	}
}

func TestTaskLifecycleEventRendersLocalTaskListEntry(t *testing.T) {
	app := New(Config{Model: "test-model"})
	app.width = 100
	app.height = 30
	app.running = true
	app.updateLayout()

	if err := app.handleEngineEvent(engine.QueryEvent{
		Type: engine.EventTaskLifecycle,
		TaskLifecycle: &engine.TaskLifecycleEvent{
			Phase:      "created",
			TaskID:     "1",
			Subject:    "Add focused tests",
			ActiveForm: "Writing focused tests",
			Status:     "pending",
		},
	}); err != nil {
		t.Fatal(err)
	}
	plain := stripANSIForTest(app.renderTaskTree())
	if !strings.Contains(plain, "Add focused tests") || !strings.Contains(plain, "[pending]") {
		t.Fatalf("expected pending local task entry, got %q", plain)
	}

	if err := app.handleEngineEvent(engine.QueryEvent{
		Type: engine.EventTaskLifecycle,
		TaskLifecycle: &engine.TaskLifecycleEvent{
			Phase:      "updated",
			TaskID:     "1",
			Subject:    "Add focused tests",
			ActiveForm: "Writing focused tests",
			Status:     "in_progress",
		},
	}); err != nil {
		t.Fatal(err)
	}
	plain = stripANSIForTest(app.renderTaskTree())
	if !strings.Contains(plain, "Writing focused tests") || !strings.Contains(plain, "[in_progress]") {
		t.Fatalf("expected active-form in-progress local task entry, got %q", plain)
	}

	if err := app.handleEngineEvent(engine.QueryEvent{Type: engine.EventTerminal}); err != nil {
		t.Fatal(err)
	}
	if len(app.activeTasks) != 0 {
		t.Fatalf("expected terminal cleanup of local task entries, got %#v", app.activeTasks)
	}
}

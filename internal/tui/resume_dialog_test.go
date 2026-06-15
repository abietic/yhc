package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/cloudwego/eino/schema"
	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/session"
	"github.com/abietic/yhc/engine/transcript"
)

func TestResumeCommandOpensSessionPicker(t *testing.T) {
	dir := t.TempDir()
	transcriptDir := filepath.Join(dir, "transcripts")
	writePickerSession(t, transcriptDir, "session-older", "older migration discussion", time.Now().Add(-2*time.Hour))
	writePickerSession(t, transcriptDir, "session-newer", "newer permission work", time.Now().Add(-10*time.Minute))

	eng := engine.NewQueryEngine(engine.QueryEngineConfig{SessionID: "session-current", TranscriptDir: transcriptDir, CWD: dir})
	t.Cleanup(eng.Close)
	app := New(Config{Engine: eng})
	cmd := app.sendSlashCommand("/resume")
	if cmd == nil || app.state != StateResume {
		t.Fatalf("/resume did not open picker: state=%v", app.state)
		return
	}
	loaded, ok := cmd().(resumeSessionsLoadedMsg)
	if !ok {
		t.Fatalf("unexpected picker load message")
	}
	app.Update(loaded)
	if len(app.resume.filtered) != 2 {
		t.Fatalf("picker sessions = %#v", app.resume.filtered)
	}
	if app.resume.filtered[0].SessionID != "session-newer" {
		t.Fatalf("sessions not sorted by last activity: %#v", app.resume.filtered)
	}
	view := app.resume.Overlay("", 100, 30)
	if !strings.Contains(view, "newer permission work") || !strings.Contains(view, "10m ago") {
		t.Fatalf("picker does not show summary and activity: %q", view)
	}
	resumeCmd := app.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if resumeCmd == nil {
		t.Fatal("selecting a session did not start resume")
		return
	}
	started, ok := resumeCmd().(engineStartMsg)
	if !ok {
		t.Fatal("selection returned unexpected command")
	}
	for event := range started.events {
		app.handleEngineEvent(event)
	}
	if eng.SessionID() != "session-newer" {
		t.Fatalf("picker resumed %q, want session-newer", eng.SessionID())
	}
}

func TestResumePickerFiltersAndSelectsSession(t *testing.T) {
	dialog := NewResumeDialog(defaultStyles())
	dialog.Show("session-current")
	dialog.SetSessions([]session.SessionInfo{
		{SessionID: "session-current", Summary: "current"},
		{SessionID: "session-one", Summary: "permission fixes"},
		{SessionID: "session-two", Summary: "MCP transport"},
	}, nil)

	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("mcp")})
	if len(dialog.filtered) != 1 || dialog.filtered[0].SessionID != "session-two" {
		t.Fatalf("unexpected filtered sessions: %#v", dialog.filtered)
	}
	id, done, _ := dialog.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if !done || id != "session-two" {
		t.Fatalf("selection = %q, done=%v", id, done)
	}
}

func writePickerSession(t *testing.T, dir, id, prompt string, modified time.Time) {
	t.Helper()
	recorder := transcript.NewRecorder(id, dir)
	if err := recorder.ReplaceWithReplacements([]*schema.Message{
		{Role: schema.User, Content: prompt},
		{Role: schema.Assistant, Content: "answer"},
	}, nil); err != nil {
		t.Fatal(err)
		return
	}
	if err := recorder.Flush(); err != nil {
		t.Fatal(err)
		return
	}
	if err := os.Chtimes(recorder.Path(), modified, modified); err != nil {
		t.Fatal(err)
		return
	}
}

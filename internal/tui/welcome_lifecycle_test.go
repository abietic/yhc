package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestWelcomeStateRetainsPreSubmitEditingNavigationAndControl(t *testing.T) {
	t.Run("rune editing stays on welcome", func(t *testing.T) {
		app := New(Config{})

		app.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("h")})
		if app.state != StateWelcome {
			t.Fatalf("state after typing = %v, want welcome", app.state)
		}
		if got := app.textarea.Value(); got != "h" {
			t.Fatalf("textarea after typing = %q", got)
		}

		app.handleKey(tea.KeyMsg{Type: tea.KeyBackspace})
		if app.state != StateWelcome {
			t.Fatalf("state after backspace = %v, want welcome", app.state)
		}
		if got := app.textarea.Value(); got != "" {
			t.Fatalf("textarea after backspace = %q", got)
		}
	})

	t.Run("navigation stays on welcome", func(t *testing.T) {
		app := New(Config{})
		app.textarea.SetValue("hello")

		app.handleKey(tea.KeyMsg{Type: tea.KeyLeft})
		if app.state != StateWelcome {
			t.Fatalf("state after left = %v, want welcome", app.state)
		}
		if got := app.textarea.Value(); got != "hello" {
			t.Fatalf("textarea after left = %q", got)
		}
	})

	t.Run("command and shell mode triggers stay on welcome", func(t *testing.T) {
		commandApp := New(Config{})
		commandApp.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
		if commandApp.state != StateWelcome {
			t.Fatalf("state after slash trigger = %v, want welcome", commandApp.state)
		}
		if commandApp.inputMode != InputCommand {
			t.Fatalf("input mode after slash trigger = %v", commandApp.inputMode)
		}
		if got := commandApp.textarea.Value(); got != "/" {
			t.Fatalf("textarea after slash trigger = %q", got)
		}

		shellApp := New(Config{})
		shellApp.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!")})
		if shellApp.state != StateWelcome {
			t.Fatalf("state after shell trigger = %v, want welcome", shellApp.state)
		}
		if shellApp.inputMode != InputShell {
			t.Fatalf("input mode after shell trigger = %v", shellApp.inputMode)
		}
	})

	t.Run("first ctrl+c stays on welcome", func(t *testing.T) {
		app := New(Config{})

		app.handleKey(tea.KeyMsg{Type: tea.KeyCtrlC})
		if app.state != StateWelcome {
			t.Fatalf("state after first ctrl+c = %v, want welcome", app.state)
		}
		if app.quitting {
			t.Fatal("first ctrl+c should not quit")
		}
		if app.lastCtrlC.IsZero() {
			t.Fatal("first ctrl+c did not record quit warning timestamp")
		}

		app.lastCtrlC = time.Now()
		app.handleKey(tea.KeyMsg{Type: tea.KeyCtrlC})
		if !app.quitting {
			t.Fatal("second ctrl+c should still quit from welcome")
		}
	})
}

func TestWelcomeEmptySubmitDoesNotDismiss(t *testing.T) {
	app := New(Config{})

	cmd := app.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("empty enter returned unexpected command")
	}
	if app.state != StateWelcome {
		t.Fatalf("state after empty enter = %v, want welcome", app.state)
	}
	if len(app.chat.items) != 0 {
		t.Fatalf("chat items after empty enter = %d", len(app.chat.items))
	}
}

func TestWelcomeFirstNormalSubmitTransitionsToChat(t *testing.T) {
	app := New(Config{})
	app.textarea.SetValue("hello welcome")

	cmd := app.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("normal submit should not return a command without an engine")
	}
	if app.state != StateChat {
		t.Fatalf("state after normal submit = %v, want chat", app.state)
	}
	if len(app.chat.items) == 0 {
		t.Fatal("normal submit did not append chat items")
	}
	user, ok := app.chat.items[0].(*UserMessage)
	if !ok || user.content != "hello welcome" {
		t.Fatalf("first chat item = %#v", app.chat.items[0])
	}
}

func TestWelcomeFirstSlashSubmitTransitionsToChat(t *testing.T) {
	app := New(Config{})
	app.inputMode = InputCommand
	app.textarea.SetValue("/unknown")

	cmd := app.sendMessage()
	if cmd != nil {
		t.Fatal("slash submit should not return a command without an engine")
	}
	if app.state != StateChat {
		t.Fatalf("state after slash submit = %v, want chat", app.state)
	}
	if len(app.chat.items) == 0 {
		t.Fatal("slash submit did not append chat items")
	}
	user, ok := app.chat.items[0].(*UserMessage)
	if !ok || user.content != "/unknown" {
		t.Fatalf("first chat item = %#v", app.chat.items[0])
	}
}

func TestWelcomeFirstShellSubmitTransitionsToChat(t *testing.T) {
	app := New(Config{})
	app.inputMode = InputShell
	app.textarea.SetValue("pwd")

	cmd := app.sendMessage()
	if cmd == nil {
		t.Fatal("shell submit did not return shell command")
	}
	if app.state != StateChat {
		t.Fatalf("state after shell submit = %v, want chat", app.state)
	}
	if len(app.chat.items) == 0 {
		t.Fatal("shell submit did not append chat items")
	}
	user, ok := app.chat.items[0].(*UserMessage)
	if !ok || user.content != "!pwd" {
		t.Fatalf("first chat item = %#v", app.chat.items[0])
	}
}

func TestResumedConfigStartsInChat(t *testing.T) {
	app := New(Config{Resumed: true})

	if app.state != StateChat {
		t.Fatalf("resumed state = %v, want chat", app.state)
	}

	app.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("h")})
	if app.state != StateChat {
		t.Fatalf("state after resumed typing = %v, want chat", app.state)
	}
	if got := app.textarea.Value(); got != "h" {
		t.Fatalf("textarea after resumed typing = %q", got)
	}
}

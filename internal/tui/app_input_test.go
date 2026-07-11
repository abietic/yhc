package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/abietic/yhc/internal/tui/keybindings"
)

func updateApp(t *testing.T, app *App, msg tea.Msg) {
	t.Helper()
	model, _ := app.Update(msg)
	if model != app {
		t.Fatalf("Update returned model %T, want original app", model)
	}
}

func submittedUserContent(t *testing.T, app *App) string {
	t.Helper()
	if len(app.chat.items) == 0 {
		t.Fatal("submission did not append a chat item")
	}
	user, ok := app.chat.items[0].(*UserMessage)
	if !ok {
		t.Fatalf("first chat item = %T, want *UserMessage", app.chat.items[0])
	}
	return user.content
}

func TestAppUpdateSubmitKeys(t *testing.T) {
	tests := []struct {
		name  string
		input string
		key   tea.KeyType
	}{
		{name: "single line enter", input: "hello", key: tea.KeyEnter},
		{name: "multiline enter", input: "first line\nsecond line", key: tea.KeyEnter},
		{name: "terminal ctrl m variant", input: "from ctrl-m", key: tea.KeyCtrlM},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := New(Config{})
			app.textarea.SetValue(tt.input)

			updateApp(t, app, tea.KeyMsg{Type: tt.key})

			if got := submittedUserContent(t, app); got != tt.input {
				t.Fatalf("submitted payload = %q, want %q", got, tt.input)
			}
			if got := app.textarea.Value(); got != "" {
				t.Fatalf("textarea after submit = %q, want empty", got)
			}
		})
	}
}

func TestAppUpdateCtrlJThenEnterSubmitsExactMultilinePayload(t *testing.T) {
	app := New(Config{})
	updateApp(t, app, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("first line")})
	updateApp(t, app, tea.KeyMsg{Type: tea.KeyCtrlJ})
	updateApp(t, app, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("second line")})

	const want = "first line\nsecond line"
	if got := app.textarea.Value(); got != want {
		t.Fatalf("textarea before submit = %q, want %q", got, want)
	}

	updateApp(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	if got := submittedUserContent(t, app); got != want {
		t.Fatalf("submitted payload = %q, want %q", got, want)
	}
	if got := app.textarea.Value(); got != "" {
		t.Fatalf("textarea after submit = %q, want empty", got)
	}
}

func TestAppUpdateRuneInputDoesNotSubmit(t *testing.T) {
	tests := []struct {
		name string
		msg  tea.KeyMsg
		want string
	}{
		{
			name: "pasted multiline runes",
			msg:  tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("pasted\ntext"), Paste: true},
			want: "pasted\ntext",
		},
		{
			name: "ime multi-rune input",
			msg:  tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("你好")},
			want: "你好",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := New(Config{})
			updateApp(t, app, tt.msg)

			if got := app.textarea.Value(); got != tt.want {
				t.Fatalf("textarea = %q, want %q", got, tt.want)
			}
			if len(app.chat.items) != 0 {
				t.Fatalf("chat items = %d, want no submission", len(app.chat.items))
			}
		})
	}
}

func TestAppUpdateWhitespaceEnterRemainsNoOp(t *testing.T) {
	app := New(Config{})
	app.textarea.SetValue(" \t\n ")
	want := app.textarea.Value()

	updateApp(t, app, tea.KeyMsg{Type: tea.KeyEnter})

	if got := app.textarea.Value(); got != want {
		t.Fatalf("textarea = %q, want whitespace input preserved", got)
	}
	if len(app.chat.items) != 0 {
		t.Fatalf("chat items = %d, want no submission", len(app.chat.items))
	}
}

func TestDefaultResolverRetainsDistinguishableShiftEnterCompatibility(t *testing.T) {
	resolver := keybindings.NewResolver()
	for _, keyName := range resolver.GetKeysForAction(keybindings.ContextChat, keybindings.ActionChatNewline) {
		if keyName == "shift+enter" {
			return
		}
	}
	t.Fatal("newline binding does not retain shift+enter compatibility")
}

func TestViewDoesNotMutateEditorState(t *testing.T) {
	app := prepareViewSizedApp(New(Config{}))
	app.state = StateChat
	app.textarea.SetValue("first\nsecond")
	beforeValue := app.textarea.Value()
	beforeLayout := app.layout

	view := app.View()

	if !strings.Contains(view, "[2 lines]") {
		t.Fatalf("view does not contain multiline indicator: %q", view)
	}
	if got := app.textarea.Value(); got != beforeValue {
		t.Fatalf("View changed textarea from %q to %q", beforeValue, got)
	}
	if app.layout != beforeLayout {
		t.Fatalf("View changed layout from %#v to %#v", beforeLayout, app.layout)
	}
}

func TestMultilineStatusAdvertisesSupportedKeys(t *testing.T) {
	app := prepareViewSizedApp(New(Config{}))
	app.textarea.SetValue("first\nsecond")

	status := app.renderStatus()
	if !strings.Contains(status, "enter send") || !strings.Contains(status, "ctrl+j newline") {
		t.Fatalf("multiline status = %q", status)
	}
	if strings.Contains(status, "ctrl+enter") {
		t.Fatalf("multiline status advertises unsupported ctrl+enter: %q", status)
	}
}

package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPermissionDialogDisplaysToolTitle(t *testing.T) {
	dialog := NewPermissionDialog(defaultStyles())
	dialog.Show("Bash", `{"command":"go test ./..."}`, `only Bash command "go test ./..."`, make(chan PermissionResponse, 1))
	view := dialog.Overlay("", 100, 30)
	if !strings.Contains(view, "Bash command") {
		t.Fatalf("permission dialog did not display tool-specific title: %q", view)
	}
}

func TestPermissionDialogShowsArrowIndicator(t *testing.T) {
	dialog := NewPermissionDialog(defaultStyles())
	dialog.Show("Read", `{"file_path":"/tmp/test.go"}`, "", make(chan PermissionResponse, 1))
	view := dialog.Overlay("", 100, 30)
	plain := stripANSIForTest(view)
	if !strings.Contains(plain, "❯") {
		t.Fatalf("expected ❯ selection indicator, got %q", plain)
	}
	if !strings.Contains(plain, "Yes") {
		t.Fatalf("expected Yes option, got %q", plain)
	}
	if !strings.Contains(plain, "No") {
		t.Fatalf("expected No option, got %q", plain)
	}
}

func TestPermissionDialogArrowKeyNavigation(t *testing.T) {
	ch := make(chan PermissionResponse, 1)
	dialog := NewPermissionDialog(defaultStyles())
	dialog.Show("Bash", `{"command":"echo hi"}`, "", ch)

	// Initial selection is 0 (Yes)
	if dialog.selectedIdx != 0 {
		t.Fatalf("expected initial selectedIdx=0, got %d", dialog.selectedIdx)
	}

	// Press down to move to index 1
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyDown})
	if dialog.selectedIdx != 1 {
		t.Fatalf("expected selectedIdx=1 after down, got %d", dialog.selectedIdx)
	}

	// Press down again to move to index 2 (No)
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyDown})
	if dialog.selectedIdx != 2 {
		t.Fatalf("expected selectedIdx=2 after second down, got %d", dialog.selectedIdx)
	}

	// Press down at bottom wraps to 0
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyDown})
	if dialog.selectedIdx != 0 {
		t.Fatalf("expected selectedIdx=0 after wrap, got %d", dialog.selectedIdx)
	}

	// Press up at top wraps to last
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyUp})
	if dialog.selectedIdx != 2 {
		t.Fatalf("expected selectedIdx=2 after up wrap, got %d", dialog.selectedIdx)
	}
}

func TestPermissionDialogEnterSelectsOption(t *testing.T) {
	ch := make(chan PermissionResponse, 1)
	dialog := NewPermissionDialog(defaultStyles())
	dialog.Show("Read", `{}`, "", ch)

	// Move to "No" (index 2)
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyDown})
	dialog.HandleKey(tea.KeyMsg{Type: tea.KeyDown})

	// Press enter
	done, _ := dialog.HandleKey(tea.KeyMsg{Type: tea.KeyEnter})
	if !done {
		t.Fatal("expected dialog to close after enter")
	}

	resp := <-ch
	if resp != PermissionDeny {
		t.Fatalf("expected PermissionDeny from No option, got %d", resp)
	}
}

func TestPermissionDialogSingleKeyAccelerators(t *testing.T) {
	ch := make(chan PermissionResponse, 1)
	dialog := NewPermissionDialog(defaultStyles())
	dialog.Show("Bash", `{}`, "", ch)

	// 'a' should still work as accelerator for Allow
	done, _ := dialog.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	if !done {
		t.Fatal("expected 'a' accelerator to close dialog")
	}
	resp := <-ch
	if resp != PermissionAllow {
		t.Fatalf("expected PermissionAllow from 'a' key, got %d", resp)
	}
}

func TestPermissionDialogToolSpecificTitle(t *testing.T) {
	tests := []struct {
		tool     string
		expected string
	}{
		{"Bash", "Bash command"},
		{"Read", "File access"},
		{"Write", "File access"},
		{"Edit", "File access"},
		{"Agent", "Agent dispatch"},
		{"WebFetch", "Tool use"},
	}
	for _, tt := range tests {
		got := dialogTitle(tt.tool)
		if got != tt.expected {
			t.Errorf("dialogTitle(%q) = %q, want %q", tt.tool, got, tt.expected)
		}
	}
}

func TestPermissionDialogSessionScopeInOptions(t *testing.T) {
	dialog := NewPermissionDialog(defaultStyles())
	dialog.Show("Bash", `{"command":"go test ./..."}`, `Bash command "go test"`, make(chan PermissionResponse, 1))

	view := dialog.Overlay("", 100, 30)
	plain := stripANSIForTest(view)
	if !strings.Contains(plain, `don't ask again for Bash command "go test"`) {
		t.Fatalf("expected session scope in option label, got %q", plain)
	}
}

func TestBuildOptionsGeneric(t *testing.T) {
	opts := buildOptions("Read", "")
	if len(opts) != 3 {
		t.Fatalf("expected 3 options, got %d", len(opts))
	}
	if opts[0].response != PermissionAllow {
		t.Fatalf("first option should be Allow, got %d", opts[0].response)
	}
	if opts[1].response != PermissionAllowSession {
		t.Fatalf("second option should be AllowSession, got %d", opts[1].response)
	}
	if opts[2].response != PermissionDeny {
		t.Fatalf("third option should be Deny, got %d", opts[2].response)
	}
}

func TestPermissionDialogRepeatedToolHasOnlyOneCallChoices(t *testing.T) {
	dialog := NewPermissionDialog(defaultStyles())
	dialog.ShowRepeatedTool("Bash", "This is a repeated identical tool call.", 3, make(chan PermissionResponse, 1))
	plain := stripANSIForTest(dialog.Overlay("", 100, 30))
	for _, expected := range []string{"Repeated tool call", "Run this call once", "Stop and change strategy", "Attempt 3"} {
		if !strings.Contains(plain, expected) {
			t.Fatalf("repeated-tool dialog missing %q: %q", expected, plain)
		}
	}
	if strings.Contains(plain, "don't ask again") {
		t.Fatalf("repeated-tool dialog exposed persistent permission: %q", plain)
	}
}

func TestPermissionDialogRepeatedToolRejectsSessionAndAlwaysShortcuts(t *testing.T) {
	ch := make(chan PermissionResponse, 1)
	dialog := NewPermissionDialog(defaultStyles())
	dialog.ShowRepeatedTool("Bash", "repeated", 3, ch)
	for _, msg := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune{'s'}}, {Type: tea.KeyRunes, Runes: []rune{'A'}}} {
		done, _ := dialog.HandleKey(msg)
		if done {
			t.Fatalf("shortcut %q closed repeated-tool dialog", msg.String())
		}
	}
	select {
	case response := <-ch:
		t.Fatalf("repeated-tool shortcut produced response %v", response)
	default:
	}
}

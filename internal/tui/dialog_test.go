package tui

import (
	"strings"
	"testing"
)

func TestPermissionDialogDisplaysSessionScope(t *testing.T) {
	dialog := NewPermissionDialog(defaultStyles())
	dialog.Show("Bash", `{"command":"go test ./..."}`, `only Bash command "go test ./..."`, make(chan PermissionResponse, 1))
	view := dialog.Overlay("", 100, 30)
	if !strings.Contains(view, "Session scope:") || !strings.Contains(view, "only Bash command") {
		t.Fatalf("permission dialog did not display session scope: %q", view)
	}
}

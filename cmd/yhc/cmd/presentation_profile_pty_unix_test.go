//go:build unix

package cmd

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/abietic/yhc/engine/plugins"
)

// The linked application changes the view while forwarding input and commands
// to the standard session model, including its Ctrl+D action.
type markedTerminalModel struct{ tea.Model }

func (m markedTerminalModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, command := m.Model.Update(msg)
	return markedTerminalModel{next}, command
}

func (m markedTerminalModel) View() tea.View {
	view := m.Model.View()
	view.SetContent("linked terminal application\n" + view.Content)
	return view
}

func TestLinkedTerminalApplicationPTY(t *testing.T) {
	if os.Getenv(terminalLifecycleHelperEnv) == "linked" {
		prepareInspectionCLIProject(t)
		profile, err := plugins.NewRuntimeProfile(plugins.NewTUIModule("example.marked", plugins.TerminalApplication{
			Driver:    "bubble-tea",
			WrapModel: func(base tea.Model) tea.Model { return markedTerminalModel{base} },
		}))
		if err != nil {
			t.Fatal(err)
		}
		profile, err = profile.WithCore(plugins.CoreSelection{TUI: "example.marked"})
		if err != nil {
			t.Fatal(err)
		}
		os.Args = []string{"yhc", "--provider", "openai", "--model", "gpt-4o", "--api-key", "fixture", "--base-url", "http://127.0.0.1:1"}
		if err := ExecuteWithProfile(t.Context(), profile); err != nil {
			t.Fatal(err)
		}
		return
	}
	output, err := runTerminalLifecycleChild(t, "linked", 0x04, "linked terminal application")
	if err != nil || !strings.Contains(output, "\x1b[?1049l") || !strings.Contains(output, "Resume this session with:") {
		t.Fatalf("linked terminal failed to restore the terminal and close its session: %v, output bytes=%d", err, len(output))
	}
}

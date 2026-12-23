package tui

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/services"
	"github.com/abietic/yhc/tools"
)

func TestCommandHintsUseTUICommands(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	app := New(Config{})
	// Match whole names so /model never counts as /mode.
	command := regexp.MustCompile(`(?:^|[\s(])/([a-zA-Z][a-zA-Z0-9_-]*)`)
	check := func(hint string) {
		t.Helper()
		for _, match := range command.FindAllStringSubmatch(hint, -1) {
			if app.commandRegistry.GetFor(commands.EntrypointTUI, match[1]) == nil {
				t.Errorf("unavailable command /%s in %q", match[1], hint)
			}
		}
	}
	check(app.welcomeTip)
	for _, tip := range welcomeTips {
		check(tip)
	}
	for _, tip := range services.NewTipRegistry().AllTips() {
		check(tip.Content)
	}
	for _, msg := range []string{"rate limit", "connection refused", "unauthorized", "context length exceeded", "missing config"} {
		for _, action := range ClassifyError(msg).Suggestions {
			check(action.Label + " " + action.Command + " " + action.Description)
		}
	}
}

func TestWelcomeShowsPermissionModeExample(t *testing.T) {
	useReturningUserHome(t)
	const example = "/permissions mode plan"
	app := sizedWelcomeApp(40, 24, Config{})
	for _, tip := range welcomeTips {
		app.welcomeTip = tip
		if !strings.Contains(xansi.Strip(app.renderWelcome()), example) {
			continue
		}
		result, err := app.commandRegistry.Dispatch(t.Context(), commands.EntrypointTUI, app.commandCapabilityContext(), example)
		if err != nil || result == nil || result.Action != commands.ActionChangeMode || result.Data["mode"] != "plan" {
			t.Fatalf("dispatch %q = %#v, %v", example, result, err)
		}
		return
	}
	t.Fatal("no complete example for changing permission mode at minimum width")
}

func TestNetworkErrorRetryHint(t *testing.T) {
	entry := ClassifyError("connection refused")
	view := xansi.Strip(renderErrorEntry(entry, true, 100, defaultStyles()))
	if strings.Contains(view, "/retry") || !strings.Contains(view, "resend") {
		t.Fatalf("expected manual retry guidance:\n%s", view)
	}
}

func TestMCPSetupHint(t *testing.T) {
	app := newTestApp(80, 24)
	app.sendSlashCommand("/mcp")
	if app.state != StateMCPSettings {
		t.Fatalf("/mcp did not open the server panel: %v", app.state)
	}
	panel := app.mcpSettings
	check := func(view string) {
		t.Helper()
		if strings.Contains(view, "/mcp add") || strings.Contains(view, "a add") ||
			!strings.Contains(view, "MCP config") || !strings.Contains(view, "restart YHC") {
			t.Errorf("expected file-based MCP setup guidance:\n%s", view)
		}
	}
	check(xansi.Strip(app.renderView()))
	panel.servers = []mcpServerEntry{{name: "example"}}
	panel.HandleKey(tea.KeyPressMsg{Code: 'a', Text: "a"}, 24)
	view := xansi.Strip(panel.renderServerListView(72, 24))
	check(view)
	for _, hint := range []string{"a setup", "d disconnect", "r reconnect"} {
		if !strings.Contains(view, hint) {
			t.Errorf("missing %q in:\n%s", hint, view)
		}
	}
}

func TestMCPDisconnectHintAfterServerDisappears(t *testing.T) {
	panel := NewMCPSettingsPanel(defaultStyles())
	panel.SetManager(tools.NewMCPToolManager())
	panel.Show()
	// The selected server disappeared from the manager since the last render.
	panel.servers = []mcpServerEntry{{name: "gone"}}
	panel.HandleKey(tea.KeyPressMsg{Code: 'd', Text: "d"}, 24)
	if !strings.Contains(panel.feedback, "Disconnect failed") || len(panel.servers) != 0 {
		t.Fatalf("stale disconnect: %q, servers = %v", panel.feedback, panel.servers)
	}
}

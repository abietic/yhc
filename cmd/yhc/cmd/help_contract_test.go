package cmd

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/provider"
)

func TestRuntimeHelpDescribesSupportedInputs(t *testing.T) {
	root := newRootCommand()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "yhc [prompt]") || !strings.Contains(out.String(), "yhc -p") || !strings.Contains(out.String(), "yhc exec") {
		t.Errorf("root help must require exec or -p for a positional prompt")
	}
	for _, cmd := range []*cobra.Command{root, findCommand(t, root, "exec")} {
		if !strings.Contains(cmd.Flags().Lookup("provider").Usage, provider.PublicProviderNames) {
			t.Errorf("%s --provider omits supported aliases", cmd.CommandPath())
		}
		modes := cmd.Flags().Lookup("permission-mode").Usage
		if strings.Contains(modes, string(permission.ModeBubble)) {
			t.Errorf("%s offers a subagent-only mode", cmd.CommandPath())
		}
		for _, mode := range []permission.Mode{
			permission.ModeDefault, permission.ModePlan, permission.ModeAcceptEdits,
			permission.ModeBypassPermissions, permission.ModeDontAsk, permission.ModeAuto,
		} {
			if !strings.Contains(modes, string(mode)) {
				t.Errorf("%s --permission-mode omits %s", cmd.CommandPath(), mode)
			}
		}
		yolo := cmd.Flags().Lookup("yolo").Usage
		if !strings.Contains(yolo, string(permission.ModeBypassPermissions)) || !strings.Contains(yolo, "deny") {
			t.Errorf("%s --yolo hides the remaining policy checks: %s", cmd.CommandPath(), yolo)
		}
		tools := cmd.Flags().Lookup("tools").Usage
		if !strings.Contains(tools, "MCP") || strings.Contains(tools, "enables all") {
			t.Errorf("%s --tools must distinguish built-ins from MCP: %s", cmd.CommandPath(), tools)
		}
	}
}

func TestDocumentedCLIEntrypoints(t *testing.T) {
	data, err := os.ReadFile("../../../docs/architecture/platform/entrypoints-and-transports.md")
	if err != nil {
		t.Fatal(err)
	}
	// The first column lists command paths. Flags and arguments belong in the usage column.
	documented := make(map[string]bool)
	path := regexp.MustCompile("`(yhc [a-z][-a-z0-9 ]*)`")
	for line := range strings.Lines(string(data)) {
		if !strings.HasPrefix(line, "| `yhc") {
			continue
		}
		cell, _, _ := strings.Cut(line[1:], "|")
		for _, match := range path.FindAllStringSubmatch(cell, -1) {
			documented[match[1]] = true
		}
	}
	var check func(*cobra.Command)
	check = func(parent *cobra.Command) {
		for _, cmd := range parent.Commands() {
			if !cmd.IsAvailableCommand() {
				continue
			}
			if cmd.HasAvailableSubCommands() {
				check(cmd)
				continue
			}
			if !documented[cmd.CommandPath()] {
				t.Errorf("public command missing from entrypoint table: %s", cmd.CommandPath())
			}
			delete(documented, cmd.CommandPath())
		}
	}
	check(newRootCommand())
	for name := range documented {
		t.Errorf("entrypoint table lists an unknown or hidden command: %s", name)
	}
}

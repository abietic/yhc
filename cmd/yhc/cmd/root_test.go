package cmd

import (
	"context"
	"os"
	"testing"

	"github.com/spf13/pflag"

	"github.com/abietic/yhc/engine"
	"github.com/abietic/yhc/engine/commands"
	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/tools"
)

func TestEnvFlagEnabled(t *testing.T) {
	const name = "EINO_AGENT_TEST_BOOLEAN"
	t.Cleanup(func() { _ = os.Unsetenv(name) })
	for _, value := range []string{"1", "true", "YES", "on"} {
		if err := os.Setenv(name, value); err != nil {
			t.Fatal(err)
		}
		if !envFlagEnabled(name) {
			t.Fatalf("envFlagEnabled(%q) = false", value)
		}
	}
	if err := os.Setenv(name, "false"); err != nil {
		t.Fatal(err)
	}
	if envFlagEnabled(name) {
		t.Fatal("envFlagEnabled(false) = true")
	}
}

func TestToolsFlagPreservesExplicitEmptySelection(t *testing.T) {
	flags := pflag.NewFlagSet("tools", pflag.ContinueOnError)
	var values []string
	flags.StringSliceVar(&values, "tools", nil, "")
	if err := flags.Parse([]string{"--tools="}); err != nil {
		t.Fatal(err)
	}
	if !flags.Changed("tools") {
		t.Fatal("expected explicit empty --tools flag to be marked changed")
	}
	selection := tools.ParseToolSelection(values)
	if selection.Preset != "" || len(selection.Names) != 0 {
		t.Fatalf("explicit empty --tools parsed as %#v", selection)
	}
}

func TestPlainREPLHandleAction(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name       string
		action     commands.CommandAction
		data       map[string]any
		wantReturn string
	}{
		{"quit returns quit", commands.ActionQuit, nil, "quit"},
		{"prompt returns prompt", commands.ActionPrompt, nil, "prompt"},
		{"clear returns empty", commands.ActionClear, nil, ""},
		{"change_model returns empty", commands.ActionChangeModel, map[string]any{"model": "test"}, ""},
		{"change_mode returns empty", commands.ActionChangeMode, map[string]any{"mode": "plan"}, ""},
		{"set_effort returns empty", commands.ActionSetEffort, map[string]any{"level": "high"}, ""},
		{"export returns empty", commands.ActionExport, nil, ""},
		{"toggle_vim returns empty", commands.ActionToggleVim, nil, ""},
		{"branch returns empty", commands.ActionBranch, nil, ""},
		{"undo returns empty", commands.ActionUndo, map[string]any{"count": 1}, ""},
		{"logout returns empty", commands.ActionLogout, nil, ""},
		{"add_dir returns empty", commands.ActionAddDir, map[string]any{"path": "/tmp"}, ""},
		{"set_fast_mode returns empty", commands.ActionSetFastMode, map[string]any{"enabled": true}, ""},
	}

	cfg := engine.QueryEngineConfig{
		PermissionMode: permission.ModeDefault,
	}
	eng := engine.NewQueryEngine(cfg)
	defer eng.Close()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := &commands.CommandResult{
				Action: tt.action,
				Output: "test output",
				Data:   tt.data,
			}
			got := plainREPLHandleAction(ctx, eng, result)
			if got != tt.wantReturn {
				t.Errorf("plainREPLHandleAction(%s) = %q, want %q", tt.action, got, tt.wantReturn)
			}
		})
	}
}

func TestPlainREPLHandleAction_PlanModeWithDescription(t *testing.T) {
	ctx := context.Background()
	cfg := engine.QueryEngineConfig{
		PermissionMode: permission.ModeDefault,
	}
	eng := engine.NewQueryEngine(cfg)
	defer eng.Close()

	result := &commands.CommandResult{
		Action: commands.ActionPlanMode,
		Data:   map[string]any{"enable": true, "description": "build a plan"},
	}
	got := plainREPLHandleAction(ctx, eng, result)
	if got != "prompt" {
		t.Errorf("plan mode with description should return prompt, got %q", got)
	}
	if result.Output != "build a plan" {
		t.Errorf("plan mode should set output to description, got %q", result.Output)
	}
}

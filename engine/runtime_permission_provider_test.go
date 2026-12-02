package engine

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func selectedPermissionProfile(t *testing.T, module plugins.RuntimeModule) *plugins.RuntimeProfile {
	t.Helper()
	profile, err := plugins.NewRuntimeProfile(module)
	if err != nil {
		t.Fatal(err)
	}
	profile, err = profile.WithCore(plugins.CoreSelection{Permission: module.Name})
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

func TestRuntimePermissionProviderOnlyNarrowsRegisteredActions(t *testing.T) {
	var calls atomic.Int32
	profile := selectedPermissionProfile(t, plugins.NewPermissionModule(
		"test.permission-deny",
		func(_ context.Context, action plugins.PermissionAction) error {
			calls.Add(1)
			if action.Tool == "Write" {
				return errors.New("test write veto")
			}
			return nil
		},
	))
	eng := NewQueryEngine(QueryEngineConfig{
		CWD:            t.TempDir(),
		RuntimeProfile: profile,
		CanUseTool: func(context.Context, string, map[string]any, *ToolUseContext) (bool, string) {
			t.Fatal("legacy callback must not run after runtime veto")
			return true, ""
		},
	})
	t.Cleanup(eng.Close)

	allowed, reason := eng.wrappedCanUseTool(
		context.Background(),
		"Write",
		map[string]any{"file_path": "created.txt", "content": "content"},
		nil,
	)
	if allowed || !strings.Contains(reason, "test write veto") || calls.Load() != 1 {
		t.Fatalf("runtime veto = (%v, %q), calls=%d", allowed, reason, calls.Load())
	}

	// An existing deny remains authoritative even after the plugin passes it.
	eng.permissionRules = permission.NewRulesEngine([]permission.PermissionRule{{
		ToolName: "Bash", InputPattern: "echo denied", Action: permission.ActionDeny,
		Source: permission.SourceLocal,
	}})
	allowed, reason = eng.wrappedCanUseTool(
		context.Background(),
		"Bash",
		map[string]any{"command": "echo denied"},
		nil,
	)
	if allowed || reason != "permission rule denied tool use" || calls.Load() != 2 {
		t.Fatalf("existing deny was weakened: (%v, %q), calls=%d", allowed, reason, calls.Load())
	}
}

func TestRuntimePermissionProviderEnablesPolicyWithoutLegacyCallback(t *testing.T) {
	defaultProfile, err := plugins.NewRuntimeProfile()
	if err != nil {
		t.Fatal(err)
	}
	defaultEngine := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), RuntimeProfile: defaultProfile})
	t.Cleanup(defaultEngine.Close)
	if defaultEngine.wrappedCanUseTool != nil {
		t.Fatal("default profile unexpectedly installed a permission callback")
	}

	restricted, err := defaultProfile.WithCore(plugins.CoreSelection{Permission: "yhc.read-only"})
	if err != nil {
		t.Fatal(err)
	}
	eng := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), RuntimeProfile: restricted})
	t.Cleanup(eng.Close)
	if eng.wrappedCanUseTool == nil {
		t.Fatal("read-only profile did not install an invocation boundary")
	}
	allowed, reason := eng.wrappedCanUseTool(
		context.Background(),
		"Write",
		map[string]any{"file_path": "created.txt", "content": "content"},
		nil,
	)
	if allowed || !strings.Contains(reason, "read-only") {
		t.Fatalf("read-only profile allowed Write: (%v, %q)", allowed, reason)
	}
}

func TestRuntimePermissionProviderSeesRegisteredMCPMetadata(t *testing.T) {
	var got plugins.PermissionAction
	profile := selectedPermissionProfile(t, plugins.NewPermissionModule(
		"test.mcp-policy",
		func(_ context.Context, action plugins.PermissionAction) error {
			got = action
			return errors.New("mcp veto")
		},
	))
	registry := tools.NewBuiltinRegistry()
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "mcp__demo__write", ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"value": {Type: schema.String, Required: true},
		})},
		Capabilities: tools.ToolCapabilities{
			Declared: true, Origin: tools.ToolOriginMCP, ActionKind: tools.ToolActionWrite,
		},
	})
	eng := NewQueryEngine(QueryEngineConfig{CWD: t.TempDir(), RuntimeProfile: profile, ToolRegistry: registry})
	t.Cleanup(eng.Close)
	allowed, reason := eng.wrappedCanUseTool(
		context.Background(), "mcp__demo__write", map[string]any{"value": "x"}, nil,
	)
	if allowed || !strings.Contains(reason, "mcp veto") || got.Tool != "mcp__demo__write" || got.ReadOnly {
		t.Fatalf("MCP policy action=%#v outcome=(%v,%q)", got, allowed, reason)
	}
}

func TestRuntimePermissionProviderVetoesExitPlanModeBeforeApproval(t *testing.T) {
	profile := selectedPermissionProfile(t, plugins.NewPermissionModule(
		"test.exit-plan-veto",
		func(_ context.Context, action plugins.PermissionAction) error {
			if action.Tool == "ExitPlanMode" {
				return errors.New("exit plan veto")
			}
			return nil
		},
	))
	var prompts atomic.Int32
	eng := NewQueryEngine(QueryEngineConfig{
		CWD:            t.TempDir(),
		RuntimeProfile: profile,
		PermissionPrompt: func(context.Context, PermissionPromptRequest) PermissionInteractionResult {
			prompts.Add(1)
			return PermissionInteractionResult{Decision: PermissionAllowOnce}
		},
	})
	t.Cleanup(eng.Close)
	eng.planState = PlanState{Phase: PlanPhaseActive}
	allowed, reason := eng.wrappedCanUseTool(context.Background(), "ExitPlanMode", map[string]any{}, nil)
	if allowed || !strings.Contains(reason, "exit plan veto") || prompts.Load() != 0 {
		t.Fatalf("ExitPlanMode veto = (%v,%q), prompts=%d", allowed, reason, prompts.Load())
	}
}

func TestDirectQueryRuntimeProfileCannotBypassPermissionProvider(t *testing.T) {
	var base *plugins.RuntimeProfile
	profile, err := base.WithCore(plugins.CoreSelection{Permission: "yhc.read-only"})
	if err != nil {
		t.Fatal(err)
	}
	var executed, prompted atomic.Bool
	events, terminal := collectEvents(t.Context(), QueryParams{
		RuntimeProfile: profile,
		Messages:       []*schema.Message{{Role: schema.User, Content: "show current directory"}},
		SystemPrompt:   &schema.Message{Role: schema.System, Content: "Use the tool."},
		QuerySource:    QuerySourceSDK,
		ChatModel:      &singleToolCallModel{toolName: "Bash", args: `{"command":"pwd"}`},
		ToolRegistry:   tools.NewBuiltinRegistry(),
		CanUseTool: func(context.Context, string, map[string]any, *ToolUseContext) (bool, string) {
			prompted.Store(true)
			return true, ""
		},
		ToolExecutor: func(context.Context, string, string) (string, error) { executed.Store(true); return "unexpected", nil },
	})
	if terminal.Reason != TerminalCompleted || prompted.Load() || executed.Load() {
		t.Fatalf("terminal=%+v prompted=%t executed=%t", terminal, prompted.Load(), executed.Load())
	}
	for _, evt := range events {
		if evt.Type == EventToolResult && evt.ToolResultMessage != nil && strings.Contains(evt.ToolResultMessage.Content, "read-only") {
			return
		}
	}
	t.Fatal("missing tool result identifying the module that denied execution")
}

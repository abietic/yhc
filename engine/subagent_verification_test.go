package engine

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/abietic/yhc/engine/permission"
	"github.com/abietic/yhc/engine/plugins"
	"github.com/abietic/yhc/tools"
	"github.com/cloudwego/eino/schema"
)

func TestRootAndChildDispatchSelectedHostTool(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, entry := range []string{"root", "child"} {
		t.Run(entry, func(t *testing.T) {
			var builds, dispatched atomic.Int32
			const lookup = "CatalogLookup"
			profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{Name: "catalog", Tools: func() []tools.ToolImpl {
				builds.Add(1)
				return []tools.ToolImpl{{
					Info: &schema.ToolInfo{Name: lookup}, IsReadOnly: true,
					Execute: func(string) (string, error) { dispatched.Add(1); return "catalog item", nil },
				}}
			}})
			if err != nil {
				t.Fatal(err)
			}
			model := &p170ToolSequenceModel{first: []schema.ToolCall{{
				ID: "lookup", Type: "function", Function: schema.FunctionCall{Name: lookup, Arguments: "{}"},
			}}}
			eng, err := OpenQueryEngine(QueryEngineConfig{
				CWD: t.TempDir(), TranscriptDir: t.TempDir(),
				RuntimeProfile: profile, ChatModel: model, Model: "gpt-4o", PermissionMode: permission.ModeBypassPermissions,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer eng.Close()
			if entry == "root" {
				stream, admission := eng.SubmitMessage(t.Context(), "lookup")
				if admission.Err != nil {
					t.Fatal(admission.Err)
				}
				for range stream {
				}
			} else if _, err := eng.subagentExecutor.ExecuteAgent(t.Context(), tools.AgentExecOptions{
				Task: "lookup", SubagentType: "general-purpose", AllowedTools: []string{lookup},
			}); err != nil {
				t.Fatal(err)
			}
			schemas := model.toolSnapshots()
			if builds.Load() != 1 || dispatched.Load() != 1 || len(schemas) != 2 || !slices.Contains(schemas[0], lookup) {
				t.Fatalf("registry builds=%d calls=%d tool schemas=%v", builds.Load(), dispatched.Load(), schemas)
			}
		})
	}
}

func TestVerificationAgentCapabilityContract(t *testing.T) {
	registry := tools.NewRegistry()
	var bashCalls atomic.Int32
	var writeCalls atomic.Int32
	for _, name := range []string{"Read", "Glob", "Grep", "WebFetch", "WebSearch"} {
		registry.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: name}, IsReadOnly: true})
	}
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "Bash"},
		ExecuteCtx: func(context.Context, string) (string, error) {
			bashCalls.Add(1)
			return "verification command ran", nil
		},
	})
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "Write"},
		ExecuteCtx: func(context.Context, string) (string, error) {
			writeCalls.Add(1)
			return "unexpected write", nil
		},
	})

	mdl := &p170ToolSequenceModel{first: []schema.ToolCall{{
		ID: "verification-bash", Type: "function",
		Function: schema.FunctionCall{Name: "Bash", Arguments: `{"command":"go test ./..."}`},
	}}}
	executor := NewSubAgentExecutor(mdl, registry, t.TempDir())

	if got, want := poolToolNames(executor.buildScopedTools(nil, "verification")), []string{"Read", "Glob", "Grep", "WebFetch", "WebSearch", "Bash"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("verification default tools = %q, want %q", got, want)
	}
	if got, want := poolToolNames(executor.buildScopedTools([]string{"Bash", "Read", "Write"}, "verification")), []string{"Read", "Bash"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("verification caller-scoped tools = %q, want %q", got, want)
	}

	result, err := executor.ExecuteAgent(context.Background(), tools.AgentExecOptions{
		Task:         "original task, changed files, and approach",
		SubagentType: "verification",
		AllowedTools: []string{"Bash", "Write"},
	})
	if err != nil {
		t.Fatalf("run verification child: %v", err)
	}
	if result == nil || result.Result != "done" {
		t.Fatalf("verification result = %#v", result)
	}
	if bashCalls.Load() != 1 {
		t.Fatalf("Bash calls = %d, want 1", bashCalls.Load())
	}
	if writeCalls.Load() != 0 {
		t.Fatalf("Write calls = %d, want 0", writeCalls.Load())
	}

	snapshots := mdl.toolSnapshots()
	if len(snapshots) == 0 {
		t.Fatal("child model received no bound tools")
	}
	for _, names := range snapshots {
		if !slices.Equal(names, []string{"Bash"}) {
			t.Fatalf("provider-visible tools = %q, want only Bash", names)
		}
	}
	deniedModel := &p170ToolSequenceModel{first: []schema.ToolCall{{
		ID: "verification-denied-bash", Type: "function",
		Function: schema.FunctionCall{Name: "Bash", Arguments: `{"command":"go test ./..."}`},
	}}}
	deniedExecutor := NewSubAgentExecutor(deniedModel, registry, t.TempDir())

	deniedExecutor.ParentCanUseTool = func(context.Context, string, map[string]any, *ToolUseContext) (bool, string) {
		return false, "parent denied verification command"
	}
	result, err = deniedExecutor.ExecuteAgent(context.Background(), tools.AgentExecOptions{
		Task:         "original task, changed files, and approach",
		SubagentType: "verification",
		AllowedTools: []string{"Bash"},
	})
	if err != nil {
		t.Fatalf("run denied verification child: %v", err)
	}
	if result == nil {
		t.Fatalf("denied verification result = %#v", result)
	}
	denied := false
	for _, message := range result.Messages {
		if message.Role == schema.Tool && strings.Contains(message.Content, "parent denied verification command") {
			denied = true
		}
	}
	if !denied {
		t.Fatal("child did not receive the inherited permission denial")
	}
	if bashCalls.Load() != 1 {
		t.Fatalf("denied Bash call ran: calls = %d, want 1", bashCalls.Load())
	}
}

func TestSubagentRefreshesSharedRegistryWithinFrozenToolScope(t *testing.T) {
	registry := tools.NewRegistry()
	for _, name := range []string{"Old", "Blocked", "Agent"} {
		registry.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: name}})
	}
	registry.Register(tools.ToolImpl{
		Info: &schema.ToolInfo{Name: "Refresh"},
		ExecuteCtx: func(context.Context, string) (string, error) {
			registry.Unregister("Old")
			registry.Register(tools.ToolImpl{Info: &schema.ToolInfo{Name: "New"}})
			return "registry refreshed", nil
		},
	})

	model := &p170ToolSequenceModel{first: []schema.ToolCall{{
		ID: "refresh", Type: "function",
		Function: schema.FunctionCall{Name: "Refresh", Arguments: "{}"},
	}}}
	executor := NewSubAgentExecutor(model, registry, t.TempDir())
	executor.ParentCanUseTool = func(context.Context, string, map[string]any, *ToolUseContext) (bool, string) {
		return true, ""
	}

	result, err := executor.ExecuteAgent(t.Context(), tools.AgentExecOptions{
		Task:         "refresh the tool catalog",
		SubagentType: "general-purpose",
		AllowedTools: []string{"Refresh", "Old", "New"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.Result != "done" {
		t.Fatalf("result = %#v", result)
	}

	snapshots := model.toolSnapshots()
	if len(snapshots) != 2 {
		t.Fatalf("model bindings = %q, want two rounds", snapshots)
	}
	if want := []string{"Old", "Refresh"}; !slices.Equal(snapshots[0], want) {
		t.Fatalf("first model tool scope = %q, want %q", snapshots[0], want)
	}
	if want := []string{"New", "Refresh"}; !slices.Equal(snapshots[1], want) {
		t.Fatalf("refreshed model tool scope = %q, want %q", snapshots[1], want)
	}
	for _, snapshot := range snapshots {
		if slices.Contains(snapshot, "Blocked") || slices.Contains(snapshot, "Agent") {
			t.Fatalf("frozen child scope leaked into model tools: %q", snapshot)
		}
	}
}
